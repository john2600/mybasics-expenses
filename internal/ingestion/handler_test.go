package ingestion_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/jscodelab/mybasics-expenses/internal/ingestion"
)

type stubService struct {
	result *ingestion.SyncResult
	err    error
	calls  int
}

func (s *stubService) Sync(context.Context) (*ingestion.SyncResult, error) {
	s.calls++
	return s.result, s.err
}

func newTestServer(svc ingestion.Service) http.Handler {
	r := chi.NewRouter()
	ingestion.NewHandler(svc).RegisterRoutes(r)
	return r
}

func post(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ingestion/sync", nil))
	return rec
}

func TestSync_ReturnsTheRunSummary(t *testing.T) {
	svc := &stubService{result: &ingestion.SyncResult{Processed: 12, Saved: 9, Errors: 1,
		Details: []string{"uid=4821: no recognizable transaction found"}}}

	rec := post(t, newTestServer(svc))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if svc.calls != 1 {
		t.Errorf("service called %d times, want once", svc.calls)
	}

	// The envelope wraps everything under data — no handler writes raw JSON.
	var body struct {
		Data ingestion.SyncResult `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if body.Data.Processed != 12 || body.Data.Saved != 9 || body.Data.Errors != 1 {
		t.Errorf("got %+v, want the summary the service returned", body.Data)
	}
	if len(body.Data.Details) != 1 {
		t.Errorf("Details = %v, want the per-uid message carried through", body.Data.Details)
	}
}

// Details is omitted when empty so a clean run does not ship a null field.
func TestSync_OmitsDetailsOnACleanRun(t *testing.T) {
	svc := &stubService{result: &ingestion.SyncResult{Processed: 3, Saved: 3}}

	rec := post(t, newTestServer(svc))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); contains(got, "details") {
		t.Errorf("body = %s, want no details field when there were no errors", got)
	}
}

// Any failure — bad IMAP credentials included — becomes a generic 500. The real
// cause is logged server-side and deliberately not shown to the client.
func TestSync_HidesTheRealCauseBehindA500(t *testing.T) {
	svc := &stubService{err: errors.New("imap: authentication failed for user@example.com")}

	rec := post(t, newTestServer(svc))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := rec.Body.String(); contains(body, "authentication failed") || contains(body, "@example.com") {
		t.Errorf("body = %s, want the internal detail kept out of the response", body)
	}
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

// --- feature flag -----------------------------------------------------------

// TestSync_AnswersNotAvailableWhileTheFeatureIsOff pins the wire contract the
// frontend reads while ingestion is gated: a success status, a short message,
// and no payload. The status is 201 by request, so that a caller can tell the
// deployment is up; see docs/API_INGESTION.md.
func TestSync_AnswersNotAvailableWhileTheFeatureIsOff(t *testing.T) {
	svc := &stubService{err: ingestion.ErrFeatureDisabled}

	rec := post(t, newTestServer(svc))

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}

	var body struct {
		Data    any    `json:"data"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	if body.Message != "Not available" {
		t.Errorf("message = %q, want %q", body.Message, "Not available")
	}
	if body.Data != nil {
		t.Errorf("data = %v, want nothing: a gated feature reports no run", body.Data)
	}
	// The sentinel must not reach the client as an error: the caller is not
	// looking at a failure, and the wording stays out of the error channel.
	if body.Error != "" {
		t.Errorf("error = %q, want empty", body.Error)
	}
}

// TestSync_DoesNotLeakWhyTheFeatureIsOff guards the one thing that would make
// this endpoint useful to someone probing it: the response must say nothing
// about the mailbox, the configured user or the flag itself.
func TestSync_DoesNotLeakWhyTheFeatureIsOff(t *testing.T) {
	svc := &stubService{err: ingestion.ErrFeatureDisabled}

	rec := post(t, newTestServer(svc))

	for _, leak := range []string{"mailbox", "imap", "flag", "disabled", "user", "feature"} {
		if strings.Contains(strings.ToLower(rec.Body.String()), leak) {
			t.Errorf("response body mentions %q: %s", leak, rec.Body.String())
		}
	}
}
