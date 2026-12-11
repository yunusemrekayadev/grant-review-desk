package desk

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkflowStages(t *testing.T) {
	for _, test := range []struct {
		decision            string
		assigned, submitted int
		want                string
	}{
		{"", 0, 0, "intake"}, {"", 2, 1, "review"}, {"", 2, 2, "ready"}, {"approved", 2, 2, "approved"}, {"declined", 1, 1, "declined"},
	} {
		if got := stage(test.decision, test.assigned, test.submitted); got != test.want {
			t.Errorf("stage(%q,%d,%d) = %s, want %s", test.decision, test.assigned, test.submitted, got, test.want)
		}
	}
}

func TestReviewValidation(t *testing.T) {
	five, six := 5, 6
	valid := Scores{Impact: &five, Feasibility: &five, Budget: &five, Notes: "Clear proposal."}
	if err := validateScores(valid, true); err != nil {
		t.Fatal(err)
	}
	if err := validateScores(Scores{}, false); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Scores{{Impact: &six, Feasibility: &five, Budget: &five}, {Impact: &five}, {Notes: strings.Repeat("x", 2001)}} {
		if err := validateScores(invalid, true); !errors.Is(err, errInvalid) {
			t.Fatalf("expected validation error, got %v", err)
		}
	}
}

func TestAttachmentNamesAndContent(t *testing.T) {
	name, err := attachmentName("folder/another\\Bütçe.pdf")
	if err != nil || name != "Bütçe.pdf" {
		t.Fatalf("filename=%q, err=%v", name, err)
	}
	if result := disposition(name); !strings.Contains(result, "filename*=") {
		t.Fatalf("non-ASCII name was not encoded: %s", result)
	}
	if _, err = attachmentName("a\r\nb.pdf"); !errors.Is(err, errInvalid) {
		t.Fatalf("unexpected filename outcome %v", err)
	}
	if got, err := mediaType([]byte("%PDF-1.7\n")); err != nil || got != "application/pdf" {
		t.Fatalf("pdf = %q %v", got, err)
	}
	if _, err = mediaType([]byte("plain text")); !errors.Is(err, errFileType) {
		t.Fatalf("unsupported type outcome %v", err)
	}
}

func TestMutationOrigin(t *testing.T) {
	server := Server{origin: "https://review.example"}
	req := httptest.NewRequest("POST", "https://review.example/api/session", nil)
	if !errors.Is(server.checkMutation(req), errForbidden) {
		t.Fatal("missing client request marker was accepted")
	}
	req.Header.Set("X-Desk-Request", "1")
	req.Header.Set("Origin", "https://other.example")
	if !errors.Is(server.checkMutation(req), errForbidden) {
		t.Fatal("foreign origin was accepted")
	}
	req.Header.Set("Origin", "https://review.example")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if err := server.checkMutation(req); err != nil {
		t.Fatal(err)
	}
}
