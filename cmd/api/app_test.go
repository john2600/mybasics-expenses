package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/jscodelab/mybasics-expenses/internal/category"
	"github.com/jscodelab/mybasics-expenses/internal/movement"
)

func TestGetEnv(t *testing.T) {
	t.Setenv("MYBASICS_TEST_KEY", "from-env")
	if got := getEnv("MYBASICS_TEST_KEY", "fallback"); got != "from-env" {
		t.Errorf("got = %q, want the environment value", got)
	}

	if got := getEnv("MYBASICS_TEST_MISSING", "fallback"); got != "fallback" {
		t.Errorf("got = %q, want the fallback", got)
	}

	// An empty variable counts as unset, so a blank env var cannot silently
	// blank out a default like the database name.
	t.Setenv("MYBASICS_TEST_EMPTY", "")
	if got := getEnv("MYBASICS_TEST_EMPTY", "fallback"); got != "fallback" {
		t.Errorf("got = %q, want the fallback for an empty value", got)
	}
}

// mockedDB returns a *sql.DB backed by sqlmock, enough for the init* wiring
// which stores the handle without dialling.
func mockedDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("opening sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestInitWiring_BuildsEveryModuleInDependencyOrder(t *testing.T) {
	db, _ := mockedDB(t)

	app := &Application{}
	app.Database.DB = db
	app.initSessions()
	app.initIncomes()
	app.initBalances()
	app.initCategories()
	app.initMovements()
	app.initReports()
	app.initAnalytics()
	app.initUsers()
	app.initTokens()
	app.initUserService()
	app.initSecurity()

	// A nil handler here would panic only later, when NewRouter registers its
	// routes — this catches a wiring gap at the point it is introduced.
	checks := []struct {
		name string
		got  any
	}{
		{"Sessions", app.Sessions},
		{"Incomes.Handlers", app.Incomes.Handlers},
		{"Balances.Handlers", app.Balances.Handlers},
		{"Categories.Handlers", app.Categories.Handlers},
		{"Movements.Handlers", app.Movements.Handlers},
		{"Reports.Handlers", app.Reports.Handlers},
		{"Analytics.Handlers", app.Analytics.Handlers},
		{"Users.Repos", app.Users.Repos},
		{"Users.Handlers", app.Users.Handlers},
		{"Tokens.Services", app.Tokens.Services},
		{"Security.Handlers", app.Security.Handlers},
		{"Security.Auth", app.Security.Auth},
	}
	for _, c := range checks {
		if c.got == nil {
			t.Errorf("%s is nil after wiring", c.name)
		}
	}
}

func TestInitBalances_IsWiredWithTheIncomesRepository(t *testing.T) {
	// balance is the one module built from two repositories: the available
	// balance needs the fixed income and its cut day. initIncomes must run
	// first, and this pins that ordering requirement.
	db, _ := mockedDB(t)

	app := &Application{}
	app.Database.DB = db
	app.initIncomes()
	app.initBalances()

	if app.Incomes.Repos == nil {
		t.Fatal("the incomes repository balance depends on was not built")
	}
	if app.Balances.Services == nil {
		t.Error("the balance service was not built")
	}
}

func TestInitMailer_ReadsTheEnvironment(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "2525")
	t.Setenv("SMTP_USERNAME", "user")
	t.Setenv("SMTP_PASSWORD", "pass")
	t.Setenv("SMTP_FROM", "MyBasics <no-reply@example.com>")

	app := &Application{}
	if err := app.initMailer(); err != nil {
		t.Fatalf("initMailer returned error: %v", err)
	}
	if app.Mailer.Sender == nil {
		t.Error("no mailer was built")
	}
}

func TestInitMailer_RejectsANonNumericPort(t *testing.T) {
	t.Setenv("SMTP_PORT", "not-a-number")

	app := &Application{}
	err := app.initMailer()
	if err == nil {
		t.Fatal("expected an error for a malformed SMTP_PORT")
	}
	if !strings.Contains(err.Error(), "SMTP_PORT") {
		t.Errorf("err = %v, want it to name the offending variable", err)
	}
}

func TestInitDataBase_FailsFastWhenTheServerIsUnreachable(t *testing.T) {
	// Port 1 is reserved and never has a listener, so the ping fails at once.
	t.Setenv("DB_HOST", "127.0.0.1")
	t.Setenv("DB_PORT", "1")
	t.Setenv("DB_USER", "root")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_NAME", "mybasics_expenses")

	app := &Application{}
	if err := app.initDataBase(); err == nil {
		t.Fatal("expected an error when the database is unreachable")
	}
}

func TestNewApp_StopsAtTheFirstFailure(t *testing.T) {
	t.Setenv("DB_HOST", "127.0.0.1")
	t.Setenv("DB_PORT", "1")

	app, err := NewApp()
	if err == nil {
		t.Fatal("expected NewApp to fail when the database is unreachable")
	}
	// A half-built Application must never be handed back: the caller would
	// dereference nil handlers.
	if app != nil {
		t.Error("a partially wired Application was returned alongside the error")
	}
}

func TestHealthCheck_OKWhenTheDatabaseAnswers(t *testing.T) {
	db, mock := mockedDB(t)
	mock.ExpectPing()

	app := &Application{}
	app.Database.DB = db

	rec := httptest.NewRecorder()
	app.healthCheck(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestHealthCheck_DegradedWhenThePingFails(t *testing.T) {
	db, mock := mockedDB(t)
	mock.ExpectPing().WillReturnError(errPingFailed)

	app := &Application{}
	app.Database.DB = db

	rec := httptest.NewRecorder()
	app.healthCheck(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	// 503 rather than 500: the process is alive but cannot serve, which is what
	// a load balancer needs in order to take it out of rotation.
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"degraded"`) {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestCorsMiddleware_AnswersPreflightWithoutReachingTheHandler(t *testing.T) {
	called := false
	h := corsMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/v1/movements", nil))

	if called {
		t.Error("the preflight request reached the handler")
	}
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	// Authorization must be allowed or the browser never sends the bearer token.
	if h := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(h, "Authorization") {
		t.Errorf("Allow-Headers = %q, want it to include Authorization", h)
	}
}

func TestCorsMiddleware_PassesOtherMethodsThrough(t *testing.T) {
	called := false
	h := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movements", nil))

	if !called {
		t.Error("a normal request did not reach the handler")
	}
	if rec.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("no CORS origin header on a normal response")
	}
}

func TestRun_ReturnsTheWiringErrorInsteadOfExiting(t *testing.T) {
	// run returns an error rather than calling log.Fatal deep inside, so the
	// deferred cleanup gets a chance to execute. With an unreachable database
	// it must fail before binding a port — otherwise a broken deploy would
	// come up listening and answer every request with a 500.
	t.Setenv("DB_HOST", "127.0.0.1")
	t.Setenv("DB_PORT", "1")

	if err := run(); err == nil {
		t.Fatal("expected run to fail when the database is unreachable")
	}
}

// --- ingestion wiring -------------------------------------------------------

// stubCategoryRepo serves the category list initIngestion reads to build the
// resolver's name→id map, without touching a database.
type stubCategoryRepo struct {
	cats []category.Category
	err  error
}

func (s stubCategoryRepo) FindAll(context.Context) ([]category.Category, error) {
	return s.cats, s.err
}

func (stubCategoryRepo) FindByID(context.Context, int64) (*category.Category, error) {
	return nil, nil
}

func (stubCategoryRepo) Create(context.Context, *category.Category) (*category.Category, error) {
	return nil, nil
}

func (stubCategoryRepo) Update(context.Context, int64, category.UpdateRequest) (*category.Category, error) {
	return nil, nil
}

func (stubCategoryRepo) Delete(context.Context, int64) error { return nil }

func TestIngestionConfig_ReadsTheEnvironment(t *testing.T) {
	t.Setenv("INGESTION_FROM", "alerts@bank.example,notifications@bank.example")
	t.Setenv("INGESTION_LIMIT", "25")
	t.Setenv("INGESTION_CATEGORY_ID", "7")
	t.Setenv("INGESTION_MAILBOX", "Archive")
	t.Setenv("INGESTION_USER_ID", "42")

	cfg := ingestionConfig()

	if len(cfg.FromEmails) != 2 || cfg.FromEmails[0] != "alerts@bank.example" {
		t.Errorf("FromEmails = %v, want the comma-separated list split in two", cfg.FromEmails)
	}
	if cfg.Limit != 25 {
		t.Errorf("Limit = %d, want 25", cfg.Limit)
	}
	if cfg.CategoryID != 7 {
		t.Errorf("CategoryID = %d, want 7", cfg.CategoryID)
	}
	if cfg.Mailbox != "Archive" {
		t.Errorf("Mailbox = %q, want Archive", cfg.Mailbox)
	}
	if cfg.UserID != 42 {
		t.Errorf("UserID = %d, want 42", cfg.UserID)
	}
}

func TestIngestionConfig_FallsBackToTheDefaults(t *testing.T) {
	cfg := ingestionConfig()

	// There is deliberately no default sender: naming one would tie this
	// component to a particular institution, and an empty list is matched as an
	// empty substring, which every message satisfies. The service refuses to run
	// without senders rather than sweeping the mailbox — see
	// ingestion.ErrNoSenderConfigured.
	if len(cfg.FromEmails) != 0 {
		t.Errorf("FromEmails = %v, want none without INGESTION_FROM", cfg.FromEmails)
	}
	if cfg.Limit != 3000 {
		t.Errorf("Limit = %d, want the 3000 default", cfg.Limit)
	}
	if cfg.CategoryID != 10 {
		t.Errorf("CategoryID = %d, want the 10 default", cfg.CategoryID)
	}
	if cfg.Mailbox != "INBOX" {
		t.Errorf("Mailbox = %q, want INBOX", cfg.Mailbox)
	}
	if cfg.UserID != 2 {
		t.Errorf("UserID = %d, want the local account the mailbox belongs to", cfg.UserID)
	}
}

// A malformed or non-positive value must not silently become a zero limit (which
// would fetch nothing) or user 0 (which would save movements to nobody).
func TestIngestionConfig_RejectsUnusableNumbers(t *testing.T) {
	for _, tc := range []struct{ name, limit, category, user string }{
		{"not numeric", "many", "lots", "someone"},
		{"zero", "0", "0", "0"},
		{"negative", "-5", "-1", "-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("INGESTION_LIMIT", tc.limit)
			t.Setenv("INGESTION_CATEGORY_ID", tc.category)
			t.Setenv("INGESTION_USER_ID", tc.user)

			cfg := ingestionConfig()

			if cfg.Limit != 3000 {
				t.Errorf("Limit = %d, want the default instead of an unusable value", cfg.Limit)
			}
			if cfg.CategoryID != 10 {
				t.Errorf("CategoryID = %d, want the default", cfg.CategoryID)
			}
			if cfg.UserID != 2 {
				t.Errorf("UserID = %d, want the default", cfg.UserID)
			}
		})
	}
}

func TestCategoryIDsByName(t *testing.T) {
	got := categoryIDsByName([]category.Category{
		{ID: 2, Name: "Alimentacion"},
		{ID: 4, Name: "Restaurante"},
	})

	if len(got) != 2 || got["Alimentacion"] != 2 || got["Restaurante"] != 4 {
		t.Errorf("got = %v, want each name mapped to its id", got)
	}
	if len(categoryIDsByName(nil)) != 0 {
		t.Error("an empty category list should produce an empty map")
	}
}

func TestInitIngestion_WiresTheServiceAndHandler(t *testing.T) {
	db, _ := mockedDB(t)
	app := &Application{}
	app.Database.DB = db
	app.Categories.Repos = stubCategoryRepo{cats: []category.Category{{ID: 10, Name: "Otros gastos"}}}
	app.Movements.Repos = movement.NewMySQLRepository(db)

	if err := app.initIngestion(); err != nil {
		t.Fatalf("initIngestion returned error: %v", err)
	}
	if app.Ingestion.Services == nil {
		t.Error("no ingestion service was built")
	}
	if app.Ingestion.Handlers == nil {
		t.Error("no ingestion handler was built")
	}
}

// The categories feed the resolver's name→id map, so failing to read them would
// quietly send every ingested movement to the fallback category. Boot loudly
// instead.
func TestInitIngestion_FailsWhenTheCategoriesCannotBeRead(t *testing.T) {
	db, _ := mockedDB(t)
	app := &Application{}
	app.Database.DB = db
	app.Categories.Repos = stubCategoryRepo{err: errors.New("boom")}
	app.Movements.Repos = movement.NewMySQLRepository(db)

	err := app.initIngestion()
	if err == nil {
		t.Fatal("expected an error when the category list cannot be read")
	}
	if !strings.Contains(err.Error(), "categories") {
		t.Errorf("err = %v, want it to name what failed", err)
	}
}

func TestParseSinceTimeOfDay(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want time.Duration
		nil_ bool
	}{
		{in: "06:00", want: 6 * time.Hour},
		{in: "00:00", want: 0},
		{in: "23:59", want: 23*time.Hour + 59*time.Minute},
		{in: " 06:30 ", want: 6*time.Hour + 30*time.Minute}, // trimmed
		// Unset means no window, which is the behaviour from before the window
		// existed: sweep the whole mailbox.
		{in: "", nil_: true},
		// A malformed value must not become midnight — that would silently widen
		// the window to the whole day instead of failing visibly.
		{in: "6am", nil_: true},
		{in: "25:00", nil_: true},
		{in: "06:00:00", nil_: true},
	} {
		t.Run(tc.in, func(t *testing.T) {
			got := parseSinceTimeOfDay(tc.in)
			if tc.nil_ {
				if got != nil {
					t.Errorf("got %v, want nil (no window)", *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("got nil, want %v", tc.want)
			}
			if *got != tc.want {
				t.Errorf("got %v, want %v", *got, tc.want)
			}
		})
	}
}

func TestIngestionLocation(t *testing.T) {
	// The default is Colombia, not the machine's zone: the movements, the bank
	// and the person reading them are all there, while the container is in UTC.
	loc := ingestionLocation()
	if loc.String() != "America/Bogota" {
		t.Errorf("default location = %q, want America/Bogota", loc)
	}

	t.Setenv("INGESTION_TIMEZONE", "UTC")
	if got := ingestionLocation(); got.String() != "UTC" {
		t.Errorf("location = %q, want the configured UTC", got)
	}

	// An unknown zone must not take the machine's: it falls back to UTC, which
	// is at least predictable, and logs why.
	t.Setenv("INGESTION_TIMEZONE", "Mars/Olympus_Mons")
	if got := ingestionLocation(); got != time.UTC {
		t.Errorf("location = %q, want UTC as the fallback", got)
	}
}

func TestIngestionConfig_CarriesTheWindow(t *testing.T) {
	t.Setenv("INGESTION_SINCE_TIME", "06:00")
	t.Setenv("INGESTION_TIMEZONE", "America/Bogota")

	cfg := ingestionConfig()

	if cfg.SinceTimeOfDay == nil {
		t.Fatal("SinceTimeOfDay is nil, want the configured 06:00")
	}
	if *cfg.SinceTimeOfDay != 6*time.Hour {
		t.Errorf("SinceTimeOfDay = %v, want 6h", *cfg.SinceTimeOfDay)
	}
	if cfg.Location == nil || cfg.Location.String() != "America/Bogota" {
		t.Errorf("Location = %v, want America/Bogota", cfg.Location)
	}
}

func TestParseFromEmails(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{"empty yields nothing, never an empty entry", "", nil},
		{"only separators yield nothing", ",,  ,", nil},
		{"one domain", "alerts.example.com", []string{"alerts.example.com"}},
		{"several, trimmed", " a.example.com , b.example.org ",
			[]string{"a.example.com", "b.example.org"}},
		{"blank entries are dropped", "a.example.com,,b.example.org",
			[]string{"a.example.com", "b.example.org"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseFromEmails(tc.raw)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}
