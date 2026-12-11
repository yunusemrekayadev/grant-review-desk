package desk

import (
	"errors"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type Application struct {
	ID           string    `json:"id"`
	Ref          int64     `json:"reference"`
	Title        string    `json:"title"`
	TitleTR      string    `json:"titleTr"`
	Organization string    `json:"organization"`
	Category     string    `json:"category"`
	Amount       int64     `json:"amount"`
	Summary      string    `json:"summary"`
	SummaryTR    string    `json:"summaryTr"`
	CreatedAt    time.Time `json:"createdAt"`
	Decision     string    `json:"decision"`
	DecisionNote string    `json:"decisionNote"`
	Assigned     int       `json:"assigned"`
	Submitted    int       `json:"submitted"`
	Stage        string    `json:"stage"`
	MyReview     string    `json:"myReview"`
}

type Scores struct {
	Impact      *int   `json:"impact"`
	Feasibility *int   `json:"feasibility"`
	Budget      *int   `json:"budget"`
	Notes       string `json:"notes"`
}

type Review struct {
	Scores
	ReviewerID  string     `json:"reviewerId"`
	Name        string     `json:"name"`
	SubmittedAt *time.Time `json:"submittedAt"`
}

type Attachment struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
}

type Event struct {
	ID            int64     `json:"id"`
	ApplicationID string    `json:"applicationId"`
	Title         string    `json:"title"`
	TitleTR       string    `json:"titleTr"`
	Action        string    `json:"action"`
	Actor         string    `json:"actor"`
	At            time.Time `json:"createdAt"`
}

type Workspace struct {
	User         User          `json:"user"`
	Applications []Application `json:"applications"`
	Reviewers    []User        `json:"reviewers"`
	Events       []Event       `json:"events"`
}

type Detail struct {
	Application Application  `json:"application"`
	Reviews     []Review     `json:"reviews"`
	Attachments []Attachment `json:"attachments"`
	Events      []Event      `json:"events"`
}

type problem struct {
	code   string
	status int
}

func (e *problem) Error() string { return e.code }

var (
	errInvalid     = &problem{"invalid", 422}
	errNotFound    = &problem{"not_found", 404}
	errAuth        = &problem{"sign_in_required", 401}
	errForbidden   = &problem{"forbidden", 403}
	errLocked      = &problem{"locked", 409}
	errIncomplete  = &problem{"reviews_pending", 409}
	errDuplicate   = &problem{"already_assigned", 409}
	errCredentials = &problem{"credentials", 401}
	errFileType    = &problem{"file_type", 422}
	errFileSize    = &problem{"file_size", 413}
	errThrottle    = &problem{"too_many_attempts", 429}
)

var idPattern = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func stage(decision string, assigned, submitted int) string {
	if decision != "" {
		return decision
	}
	if assigned == 0 {
		return "intake"
	}
	if assigned == submitted {
		return "ready"
	}
	return "review"
}

func category(value string) bool {
	return value == "education" || value == "environment" || value == "community" || value == "arts"
}

func length(value string, min, max int) bool {
	n := utf8.RuneCountInString(value)
	return n >= min && n <= max && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func validateScores(value Scores, submit bool) error {
	for _, score := range []*int{value.Impact, value.Feasibility, value.Budget} {
		if score == nil {
			if submit {
				return errInvalid
			}
		} else if *score < 1 || *score > 5 {
			return errInvalid
		}
	}
	if !length(value.Notes, 0, 2000) {
		return errInvalid
	}
	return nil
}

func attachmentName(raw string) (string, error) {
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(raw, "\\", "/")))
	if !length(name, 1, 220) || name == "." || name == ".." || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errInvalid
	}
	return name, nil
}

func mediaType(body []byte) (string, error) {
	if len(body) == 0 {
		return "", errFileSize
	}
	switch kind := http.DetectContentType(body); kind {
	case "application/pdf", "image/png", "image/jpeg":
		return kind, nil
	default:
		return "", errFileType
	}
}

func disposition(name string) string {
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}

func problemFor(err error) (*problem, bool) {
	var value *problem
	ok := errors.As(err, &value)
	return value, ok
}
