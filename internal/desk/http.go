package desk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const cookieName = "grant_desk_session"
const maxFile = 5 << 20

type Server struct {
	store      *Store
	objects    *Objects
	demo       bool
	secure     bool
	origin     string
	static     fs.FS
	dummyHash  []byte
	gate       sync.Mutex
	attempts   map[string]int
	nextWindow time.Time
}

func NewServer(store *Store, objects *Objects, static fs.FS) (*Server, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte("hash-for-unknown-accounts-only"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	s := &Server{store: store, objects: objects, static: static, dummyHash: dummy,
		demo: os.Getenv("DESK_DEMO_MODE") == "true", secure: os.Getenv("DESK_SECURE_COOKIES") != "false",
		origin: strings.TrimRight(os.Getenv("DESK_ORIGIN"), "/"), attempts: map[string]int{}}
	return s, nil
}

type endpoint func(http.ResponseWriter, *http.Request) error
type authorized func(http.ResponseWriter, *http.Request, User) error

func (s *Server) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /api/health", s.handle(s.health))
	router.HandleFunc("GET /api/session", s.handle(s.session))
	router.HandleFunc("POST /api/session", s.handle(s.login))
	router.HandleFunc("POST /api/session/demo", s.handle(s.demoLogin))
	router.HandleFunc("DELETE /api/session", s.handle(s.logout))
	router.HandleFunc("GET /api/workspace", s.handle(s.guard("", s.workspace)))
	router.HandleFunc("GET /api/applications/{id}", s.handle(s.guard("", s.detail)))
	router.HandleFunc("POST /api/applications", s.handle(s.guard("coordinator", s.create)))
	router.HandleFunc("POST /api/applications/{id}/assignments", s.handle(s.guard("coordinator", s.assign)))
	router.HandleFunc("PUT /api/applications/{id}/review", s.handle(s.guard("reviewer", s.review)))
	router.HandleFunc("POST /api/applications/{id}/decision", s.handle(s.guard("coordinator", s.decide)))
	router.HandleFunc("POST /api/applications/{id}/attachments", s.handle(s.guard("coordinator", s.upload)))
	router.HandleFunc("GET /api/attachments/{id}", s.handle(s.guard("", s.download)))
	router.HandleFunc("/api/", s.handle(func(http.ResponseWriter, *http.Request) error { return errNotFound }))
	router.Handle("/",
		http.HandlerFunc(s.site),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "private, no-store")
		}
		router.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) handle(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			if err := s.checkMutation(r); err != nil {
				writeJSON(w, http.StatusForbidden, map[string]string{"code": "forbidden"})
				return
			}
		}
		if err := fn(w, r); err != nil {
			if item, ok := problemFor(err); ok {
				writeJSON(w, item.status, map[string]string{"code": item.code})
				return
			}
			log.Printf("request failed: %s %T", r.Method, err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"code": "service"})
		}
	}
}

func (s *Server) checkMutation(r *http.Request) error {
	if r.Header.Get("X-Desk-Request") != "1" {
		return errForbidden
	}
	if source := r.Header.Get("Sec-Fetch-Site"); source != "" && source != "same-origin" {
		return errForbidden
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		return errForbidden
	}
	return nil
}

func readJSON(w http.ResponseWriter, r *http.Request, input any) error {
	content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || content != "application/json" {
		return errInvalid
	}
	body := http.MaxBytesReader(w, r.Body, 32<<10)
	defer body.Close()
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err = dec.Decode(input); err != nil {
		return errInvalid
	}
	if err = dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errInvalid
	}
	return nil
}

func (s *Server) current(r *http.Request) (User, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return User{}, errAuth
	}
	return s.store.readSession(r.Context(), cookie.Value)
}

func (s *Server) guard(role string, fn authorized) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		user, err := s.current(r)
		if err != nil {
			return err
		}
		if role != "" && role != user.Role {
			return errForbidden
		}
		if id := r.PathValue("id"); id != "" && !idPattern.MatchString(id) {
			return errNotFound
		}
		return fn(w, r, user)
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	ctx, done := context.WithTimeout(r.Context(), 2*time.Second)
	defer done()
	if err := s.store.Ping(ctx); err != nil {
		return err
	}
	if err := s.objects.Ping(ctx); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	return nil
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) error {
	user, err := s.current(r)
	if errors.Is(err, errAuth) {
		writeJSON(w, http.StatusOK, map[string]any{"user": nil, "demo": s.demo})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "demo": s.demo})
	return nil
}

func (s *Server) setSession(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode})
}

func (s *Server) consumeAttempt(r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	s.gate.Lock()
	defer s.gate.Unlock()
	if !time.Now().Before(s.nextWindow) {
		s.attempts = map[string]int{}
		s.nextWindow = time.Now().Add(time.Minute)
	}
	if s.attempts[ip] >= 20 || (len(s.attempts) >= 2048 && s.attempts[ip] == 0) {
		return false
	}
	s.attempts[ip]++
	return true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	if !s.consumeAttempt(r) {
		return errThrottle
	}
	var input struct{ Email, Password string }
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(email) || len(input.Password) > 72 {
		return errCredentials
	}
	user, digest, err := s.store.userByEmail(r.Context(), email)
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return err
	}
	if missing {
		digest = s.dummyHash
	}
	if bcrypt.CompareHashAndPassword(digest, []byte(input.Password)) != nil || missing {
		return errCredentials
	}
	return s.authenticated(w, r, user)
}

func (s *Server) demoLogin(w http.ResponseWriter, r *http.Request) error {
	if !s.demo {
		return errNotFound
	}
	if !s.consumeAttempt(r) {
		return errThrottle
	}
	var input struct{ Role string }
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	email := map[string]string{"coordinator": demoCoordinator, "reviewer": demoReviewer, "reviewer2": demoSecond}[input.Role]
	if email == "" {
		return errInvalid
	}
	user, _, err := s.store.userByEmail(r.Context(), email)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	return s.authenticated(w, r, user)
}

func (s *Server) authenticated(w http.ResponseWriter, r *http.Request, user User) error {
	if old, err := r.Cookie(cookieName); err == nil {
		if err = s.store.removeSession(r.Context(), old.Value); err != nil {
			return err
		}
	}
	raw, err := s.store.newSession(r.Context(), user)
	if err != nil {
		return err
	}
	s.setSession(w, raw, int(sessionLife.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "demo": s.demo})
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if old, err := r.Cookie(cookieName); err == nil {
		if err = s.store.removeSession(r.Context(), old.Value); err != nil {
			return err
		}
	}
	s.setSession(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) workspace(w http.ResponseWriter, r *http.Request, user User) error {
	value, err := s.store.Workspace(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, value)
	return nil
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request, user User) error {
	value, err := s.store.Detail(r.Context(), user, r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, value)
	return nil
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, user User) error {
	var input ApplicationInput
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	if err := input.validate(); err != nil {
		return err
	}
	id, err := s.store.CreateApplication(r.Context(), user, input)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
	return nil
}

func (s *Server) assign(w http.ResponseWriter, r *http.Request, user User) error {
	var input struct {
		ReviewerID string `json:"reviewerId"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	if !idPattern.MatchString(input.ReviewerID) {
		return errInvalid
	}
	if err := s.store.Assign(r.Context(), user, r.PathValue("id"), input.ReviewerID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) review(w http.ResponseWriter, r *http.Request, user User) error {
	var input struct {
		Scores
		Submit bool `json:"submit"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	input.Notes = strings.TrimSpace(input.Notes)
	if err := validateScores(input.Scores, input.Submit); err != nil {
		return err
	}
	if err := s.store.SaveReview(r.Context(), user, r.PathValue("id"), input.Scores, input.Submit); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request, user User) error {
	var input struct{ Decision, Note string }
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	input.Note = strings.TrimSpace(input.Note)
	if (input.Decision != "approved" && input.Decision != "declined") || !length(input.Note, 3, 1500) {
		return errInvalid
	}
	if err := s.store.Decide(r.Context(), user, r.PathValue("id"), input.Decision, input.Note); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request, user User) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxFile+65536)
	parts, err := r.MultipartReader()
	if err != nil {
		return errInvalid
	}
	file, err := parts.NextPart()
	if err != nil {
		return errInvalid
	}
	defer file.Close()
	name, err := attachmentName(file.FileName())
	if err != nil || file.FormName() != "file" || file.FileName() == "" {
		return errInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFile+1))
	if err != nil || len(data) > maxFile {
		return errFileSize
	}
	if _, err = parts.NextPart(); !errors.Is(err, io.EOF) {
		return errInvalid
	}
	kind, err := mediaType(data)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	result, err := s.store.AddAttachment(ctx, s.objects, user, r.PathValue("id"), name, kind, data)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, result)
	return nil
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, user User) error {
	item, key, err := s.store.GetAttachment(r.Context(), user, r.PathValue("id"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	body, err := s.objects.Get(ctx, key)
	if err != nil {
		return err
	}
	defer body.Close()
	w.Header().Set("Content-Disposition", disposition(item.Filename))
	w.Header().Set("Content-Type", item.Type)
	w.Header().Set("Content-Length", strconv.FormatInt(item.Size, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method != "HEAD" {
		if _, err = io.Copy(w, io.LimitReader(body, item.Size)); err != nil {
			log.Printf("attachment download interrupted: %T", err)
		}
	}
	return nil
}

func (s *Server) site(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/" {
		http.Redirect(w, r, "/tr", http.StatusFound)
		return
	}
	if r.URL.Path == "/tr" || r.URL.Path == "/en" {
		document, err := fs.ReadFile(s.static, "index.html")
		if err != nil {
			http.Error(w, "Web build unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != "HEAD" {
			_, _ = fmt.Fprint(w, strings.Replace(string(document), "lang=\"tr\"", "lang=\""+r.URL.Path[1:]+"\"", 1))
		}
		return
	}
	file := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if !fs.ValidPath(file) || !strings.Contains(path.Base(file), ".") {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(file, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFileFS(w, r, s.static, file)
}
