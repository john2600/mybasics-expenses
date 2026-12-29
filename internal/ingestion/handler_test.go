package ingestion_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
		Details: []string{"uid=4821: no recognizable Bancolombia transaction found"}}}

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
