package desk

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed schema.sql
var schema string

type Store struct{ Pool *pgxpool.Pool }

func (s *Store) Ping(ctx context.Context) error {
	var exists bool
	return s.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM applications)").Scan(&exists)
}

func (s *Store) Migrate(ctx context.Context) error {
	return s.transaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(4190001)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version integer PRIMARY KEY, applied_at timestamptz DEFAULT now())`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = 1)").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		if _, err := tx.Exec(ctx, schema); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES(1)")
		return err
	})
}

func (s *Store) transaction(ctx context.Context, callback func(pgx.Tx) error) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err = callback(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && len(email) <= 254
}

func (s *Store) CreateUser(ctx context.Context, email, name, password, role string) error {
	email, name = strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(name)
	if !validEmail(email) || !length(name, 2, 80) || len(password) < 12 || len(password) > 72 ||
		(role != "coordinator" && role != "reviewer") {
		return errInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, "INSERT INTO users(email,name,password_hash,role) VALUES($1,$2,$3,$4)", email, name, hash, role)
	return err
}

// Access to a profile and access to an application are resolved independently.
func (s *Store) userByEmail(ctx context.Context, email string) (User, []byte, error) {
	var user User
	var digest []byte
	err := s.Pool.QueryRow(ctx, "SELECT id,name,role,password_hash FROM users WHERE email=$1", email).
		Scan(&user.ID, &user.Name, &user.Role, &digest)
	return user, digest, err
}

const sessionLife = 8 * time.Hour

func (s *Store) newSession(ctx context.Context, user User) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	_, err := s.Pool.Exec(ctx, "INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '8 hours')", digest[:], user.ID)
	return token, err
}

func (s *Store) readSession(ctx context.Context, token string) (User, error) {
	if len(token) != 64 {
		return User{}, errAuth
	}
	digest := sha256.Sum256([]byte(token))
	var user User
	err := s.Pool.QueryRow(ctx, `SELECT u.id,u.name,u.role FROM users u JOIN sessions s ON s.user_id=u.id
		WHERE s.token_hash=$1 AND s.expires_at>now()`, digest[:]).Scan(&user.ID, &user.Name, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, errAuth
	}
	return user, err
}

func (s *Store) removeSession(ctx context.Context, token string) error {
	digest := sha256.Sum256([]byte(token))
	_, err := s.Pool.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", digest[:])
	return err
}

const allowed = `($2='coordinator' OR EXISTS (
	SELECT 1 FROM reviews owned WHERE owned.application_id=a.id AND owned.reviewer_id=$1))`

const appSelect = `SELECT a.id,a.reference,a.title,a.title_tr,a.organization,a.category,a.amount,a.summary,a.summary_tr,
	a.created_at,COALESCE(a.decision,''),a.decision_note,
	(SELECT count(*)::int FROM reviews r WHERE r.application_id=a.id),
	(SELECT count(*)::int FROM reviews r WHERE r.application_id=a.id AND r.submitted_at IS NOT NULL),
	COALESCE((SELECT CASE WHEN mine.submitted_at IS NOT NULL THEN 'submitted'
		WHEN mine.impact IS NOT NULL OR mine.feasibility IS NOT NULL OR mine.budget IS NOT NULL OR mine.notes<>'' THEN 'draft'
		ELSE 'pending' END FROM reviews mine WHERE mine.application_id=a.id AND mine.reviewer_id=$1),'')
	FROM applications a WHERE ` + allowed

type scanner interface{ Scan(...any) error }

func scanApp(row scanner) (Application, error) {
	var a Application
	err := row.Scan(&a.ID, &a.Ref, &a.Title, &a.TitleTR, &a.Organization, &a.Category, &a.Amount, &a.Summary, &a.SummaryTR,
		&a.CreatedAt, &a.Decision, &a.DecisionNote, &a.Assigned, &a.Submitted, &a.MyReview)
	a.Stage = stage(a.Decision, a.Assigned, a.Submitted)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errNotFound
	}
	return a, err
}

func (s *Store) Workspace(ctx context.Context, user User) (Workspace, error) {
	w := Workspace{User: user, Applications: []Application{}, Reviewers: []User{}, Events: []Event{}}
	rows, err := s.Pool.Query(ctx, appSelect+" ORDER BY a.created_at DESC,a.reference DESC", user.ID, user.Role)
	if err != nil {
		return w, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			return w, err
		}
		w.Applications = append(w.Applications, a)
	}
	if err = rows.Err(); err != nil {
		return w, err
	}
	if user.Role == "coordinator" {
		list, err := s.Pool.Query(ctx, "SELECT id,name,role FROM users WHERE role='reviewer' ORDER BY name,id")
		if err != nil {
			return w, err
		}
		defer list.Close()
		for list.Next() {
			var reviewer User
			if err = list.Scan(&reviewer.ID, &reviewer.Name, &reviewer.Role); err != nil {
				return w, err
			}
			w.Reviewers = append(w.Reviewers, reviewer)
		}
		if err = list.Err(); err != nil {
			return w, err
		}
	}
	w.Events, err = s.events(ctx, user, "", 100)
	return w, err
}

func (s *Store) Detail(ctx context.Context, user User, id string) (Detail, error) {
	a, err := scanApp(s.Pool.QueryRow(ctx, appSelect+" AND a.id=$3", user.ID, user.Role, id))
	d := Detail{Application: a, Reviews: []Review{}, Attachments: []Attachment{}, Events: []Event{}}
	if err != nil {
		return d, err
	}
	reviews, err := s.Pool.Query(ctx, `SELECT r.reviewer_id,u.name,
		CASE WHEN r.reviewer_id=$1 OR r.submitted_at IS NOT NULL THEN r.impact END,
		CASE WHEN r.reviewer_id=$1 OR r.submitted_at IS NOT NULL THEN r.feasibility END,
		CASE WHEN r.reviewer_id=$1 OR r.submitted_at IS NOT NULL THEN r.budget END,
		CASE WHEN r.reviewer_id=$1 OR r.submitted_at IS NOT NULL THEN r.notes ELSE '' END,r.submitted_at
		FROM reviews r JOIN users u ON u.id=r.reviewer_id
		WHERE r.application_id=$3 AND ($2='coordinator' OR r.reviewer_id=$1) ORDER BY u.name,u.id`, user.ID, user.Role, id)
	if err != nil {
		return d, err
	}
	defer reviews.Close()
	for reviews.Next() {
		var review Review
		if err = reviews.Scan(&review.ReviewerID, &review.Name, &review.Impact, &review.Feasibility, &review.Budget, &review.Notes, &review.SubmittedAt); err != nil {
			return d, err
		}
		d.Reviews = append(d.Reviews, review)
	}
	if err = reviews.Err(); err != nil {
		return d, err
	}
	attachments, err := s.Pool.Query(ctx, `SELECT id,filename,content_type,size_bytes FROM attachments WHERE application_id=$1 ORDER BY created_at,id`, id)
	if err != nil {
		return d, err
	}
	defer attachments.Close()
	for attachments.Next() {
		var item Attachment
		if err = attachments.Scan(&item.ID, &item.Filename, &item.Type, &item.Size); err != nil {
			return d, err
		}
		d.Attachments = append(d.Attachments, item)
	}
	if err = attachments.Err(); err != nil {
		return d, err
	}
	d.Events, err = s.events(ctx, user, id, 75)
	return d, err
}

func (s *Store) events(ctx context.Context, user User, appID string, limit int) ([]Event, error) {
	items := []Event{}
	rows, err := s.Pool.Query(ctx, `SELECT e.id,e.application_id,a.title,a.title_tr,e.action,u.name,e.created_at FROM audit_events e
		JOIN applications a ON a.id=e.application_id JOIN users u ON u.id=e.actor_id
		WHERE ($2='coordinator' OR e.actor_id=$1) AND (NULLIF($3,'')::uuid IS NULL OR e.application_id=NULLIF($3,'')::uuid)
		ORDER BY e.id DESC LIMIT $4`, user.ID, user.Role, appID, limit)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var item Event
		if err = rows.Scan(&item.ID, &item.ApplicationID, &item.Title, &item.TitleTR, &item.Action, &item.Actor, &item.At); err != nil {
			return items, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func audit(ctx context.Context, tx pgx.Tx, appID, actorID, action string) error {
	_, err := tx.Exec(ctx, "INSERT INTO audit_events(application_id,actor_id,action) VALUES($1,$2,$3)", appID, actorID, action)
	return err
}

type ApplicationInput struct {
	Title        string `json:"title"`
	TitleTR      string `json:"titleTr"`
	Organization string `json:"organization"`
	Category     string `json:"category"`
	Amount       int64  `json:"amount"`
	Summary      string `json:"summary"`
	SummaryTR    string `json:"summaryTr"`
}

func (input *ApplicationInput) validate() error {
	input.Title, input.TitleTR, input.Organization = strings.TrimSpace(input.Title), strings.TrimSpace(input.TitleTR), strings.TrimSpace(input.Organization)
	input.Summary, input.SummaryTR = strings.TrimSpace(input.Summary), strings.TrimSpace(input.SummaryTR)
	if !length(input.Title, 3, 140) || !length(input.TitleTR, 0, 140) || !length(input.Organization, 2, 120) ||
		!length(input.Summary, 12, 3000) || !length(input.SummaryTR, 0, 3000) || !category(input.Category) ||
		input.Amount < 1 || input.Amount > 100000000 {
		return errInvalid
	}
	return nil
}

func (s *Store) CreateApplication(ctx context.Context, user User, input ApplicationInput) (string, error) {
	var id string
	err := s.transaction(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO applications(title,title_tr,organization,category,amount,summary,summary_tr)
			VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, input.Title, input.TitleTR, input.Organization, input.Category, input.Amount, input.Summary, input.SummaryTR).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, id, user.ID, "application_created")
	})
	return id, err
}

func lockOpen(ctx context.Context, tx pgx.Tx, id string) error {
	var decision string
	err := tx.QueryRow(ctx, "SELECT COALESCE(decision,'') FROM applications WHERE id=$1 FOR UPDATE", id).Scan(&decision)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if decision != "" {
		return errLocked
	}
	return nil
}

func (s *Store) Assign(ctx context.Context, user User, id, reviewerID string) error {
	return s.transaction(ctx, func(tx pgx.Tx) error {
		if err := lockOpen(ctx, tx, id); err != nil {
			return err
		}
		var valid bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role='reviewer')", reviewerID).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return errNotFound
		}
		inserted, err := tx.Exec(ctx, "INSERT INTO reviews(application_id,reviewer_id) VALUES($1,$2) ON CONFLICT DO NOTHING", id, reviewerID)
		if err != nil {
			return err
		}
		if inserted.RowsAffected() != 1 {
			return errDuplicate
		}
		return audit(ctx, tx, id, user.ID, "reviewer_assigned")
	})
}

func (s *Store) SaveReview(ctx context.Context, user User, id string, scores Scores, submit bool) error {
	return s.transaction(ctx, func(tx pgx.Tx) error {
		// Check assignment before looking up the workflow state of a private application.
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM reviews WHERE application_id=$1 AND reviewer_id=$2)", id, user.ID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errNotFound
		}
		if err := lockOpen(ctx, tx, id); err != nil {
			return err
		}
		updated, err := tx.Exec(ctx, `UPDATE reviews SET impact=$3,feasibility=$4,budget=$5,notes=$6,
			submitted_at=CASE WHEN $7 THEN statement_timestamp() END
			WHERE application_id=$1 AND reviewer_id=$2 AND submitted_at IS NULL`, id, user.ID, scores.Impact, scores.Feasibility, scores.Budget, scores.Notes, submit)
		if err != nil {
			return err
		}
		if updated.RowsAffected() != 1 {
			return errLocked
		}
		if submit {
			return audit(ctx, tx, id, user.ID, "review_submitted")
		}
		return nil
	})
}

func (s *Store) Decide(ctx context.Context, user User, id, decision, note string) error {
	return s.transaction(ctx, func(tx pgx.Tx) error {
		if err := lockOpen(ctx, tx, id); err != nil {
			return err
		}
		var assigned, submitted int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int,count(submitted_at)::int FROM reviews WHERE application_id=$1`, id).Scan(&assigned, &submitted); err != nil {
			return err
		}
		if assigned == 0 || submitted != assigned {
			return errIncomplete
		}
		if _, err := tx.Exec(ctx, `UPDATE applications SET decision=$2,decision_note=$3,decided_at=statement_timestamp() WHERE id=$1`, id, decision, note); err != nil {
			return err
		}
		return audit(ctx, tx, id, user.ID, "decision_"+decision)
	})
}

func (s *Store) GetAttachment(ctx context.Context, user User, id string) (Attachment, string, error) {
	var item Attachment
	var key string
	err := s.Pool.QueryRow(ctx, `SELECT f.id,f.filename,f.content_type,f.size_bytes,f.object_key
		FROM attachments f JOIN applications a ON a.id=f.application_id WHERE `+allowed+" AND f.id=$3", user.ID, user.Role, id).
		Scan(&item.ID, &item.Filename, &item.Type, &item.Size, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNotFound
	}
	return item, key, err
}

func (s *Store) AddAttachment(ctx context.Context, objects *Objects, user User, appID, name, kind string, data []byte) (Attachment, error) {
	f := Attachment{Filename: name, Type: kind, Size: int64(len(data))}
	if err := s.Pool.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&f.ID); err != nil {
		return f, err
	}
	key := objectKey(appID, f.ID)
	uploaded := false
	err := s.transaction(ctx, func(tx pgx.Tx) error {
		if err := lockOpen(ctx, tx, appID); err != nil {
			return err
		}
		if err := objects.Put(ctx, key, kind, data); err != nil {
			return err
		}
		uploaded = true
		if _, err := tx.Exec(ctx, `INSERT INTO attachments(id,application_id,object_key,filename,content_type,size_bytes)
			VALUES($1,$2,$3,$4,$5,$6)`, f.ID, appID, key, name, kind, f.Size); err != nil {
			return err
		}
		return audit(ctx, tx, appID, user.ID, "attachment_added")
	})
	if err != nil && uploaded {
		// A failed commit can have an unknown outcome. Keep the private object when metadata cannot be checked.
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var retained bool
		if s.Pool.QueryRow(cleanup, "SELECT EXISTS(SELECT 1 FROM attachments WHERE id=$1)", f.ID).Scan(&retained) == nil {
			if !retained {
				_ = objects.Delete(cleanup, key)
			} else {
				return f, nil
			}
		}
	}
	return f, err
}
