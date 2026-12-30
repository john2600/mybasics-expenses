package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/alexedwards/scs/mysqlstore"
	"github.com/alexedwards/scs/v2"

	"github.com/jscodelab/mybasics-expenses/internal/analytics"
	"github.com/jscodelab/mybasics-expenses/internal/balance"
	"github.com/jscodelab/mybasics-expenses/internal/category"
	"github.com/jscodelab/mybasics-expenses/internal/incomes"
	"github.com/jscodelab/mybasics-expenses/internal/ingestion"
	"github.com/jscodelab/mybasics-expenses/internal/mail"
	"github.com/jscodelab/mybasics-expenses/internal/mailer"
	"github.com/jscodelab/mybasics-expenses/internal/movement"
	"github.com/jscodelab/mybasics-expenses/internal/platform/database"
	"github.com/jscodelab/mybasics-expenses/internal/reports"
	"github.com/jscodelab/mybasics-expenses/internal/security"
	"github.com/jscodelab/mybasics-expenses/internal/users"
)

// Application holds the shared infrastructure (DB, session manager) and, grouped
// per module, each module's repository / service / handler. Wire it by calling
// initializeApp, which runs every init* in the right order.
type Application struct {
	Configs struct {
	}

	Sessions *scs.SessionManager

	Database struct {
		DB *sql.DB
	}

	// Mailer sends outbound email (e.g. via Mailtrap sandbox in dev). Behind the
	// mailer.Mailer interface, so consumers depend on the abstraction.
	Mailer struct {
		Sender mailer.Mailer
	}

	Incomes struct {
		Repos    incomes.Repository
		Services incomes.Service
		Handlers *incomes.Handler
	}

	Balances struct {
		Repos    balance.Repository
		Services balance.Service
		Handlers *balance.Handler
	}

	Categories struct {
		Repos    category.Repository
		Services category.Service
		Handlers *category.Handler
	}

	Movements struct {
		Repos    movement.Repository
		Services movement.Service
		Handlers *movement.Handler
	}

	Reports struct {
		Repos    reports.Repository
		Services reports.Service
		Handlers *reports.Handler
	}

	Analytics struct {
		Repos    analytics.Repository
		Services analytics.Service
		Handlers *analytics.Handler
	}

	Users struct {
		Mailer   mailer.Mailer
		Repos    users.Repository
		Services users.Service
		Handlers *users.Handler
	}

	// Security has no repo/service — just the middleware handler built from the
	// session manager.
	Security struct {
		Handlers *security.Security
		Auth     *security.AuthHandler
	}

	Tokens struct {
		Repos    security.TokenRepository
		Services security.TokenService
	}

	// Ingestion has no repository of its own: it writes through the movement
	// repository and reads from a mailbox, not from a table.
	Ingestion struct {
		Services ingestion.Service
		Handlers *ingestion.Handler
	}
}

func (app *Application) initDataBase() error {
	db, err := database.NewMySQL(database.Config{
		Host:     getEnv("DB_HOST", "localhost"),
		Port:     getEnv("DB_PORT", "3306"),
		User:     getEnv("DB_USER", "root"),
		Password: getEnv("DB_PASSWORD", ""),
		Name:     getEnv("DB_NAME", "mybasics_expenses"),
	})
	if err != nil {
		return fmt.Errorf("connecting to database: %w", err)
	}

	// Keep the pool open for the app's lifetime — do NOT db.Close() here (the
	// caller closes it at shutdown).
	app.Database.DB = db
	return nil
}

func (app *Application) initMailer() error {
	port, err := strconv.Atoi(getEnv("SMTP_PORT", "587"))
	if err != nil {
		return fmt.Errorf("invalid SMTP_PORT: %w", err)
	}
	// New only builds the client; it does not dial. Missing credentials fail
	// later on Send, not at startup, so the app boots even without SMTP set.
	m, err := mailer.New(mailer.Config{
		Host:     getEnv("SMTP_HOST", "sandbox.smtp.mailtrap.io"),
		Port:     port,
		Username: getEnv("SMTP_USERNAME", ""),
		Password: getEnv("SMTP_PASSWORD", ""),
		From:     getEnv("SMTP_FROM", "MyBasics-Expenses <no-reply@example.com>"),
	})
	if err != nil {
		return fmt.Errorf("initializing mailer: %w", err)
	}
	app.Mailer.Sender = m
	return nil
}

func (app *Application) initSessions() {
	sm := scs.New()
	sm.Store = mysqlstore.New(app.Database.DB)
	sm.Lifetime = 12 * time.Hour
	app.Sessions = sm
}

func (app *Application) initIncomes() {
	app.Incomes.Repos = incomes.NewMySQLRepository(app.Database.DB)
	app.Incomes.Services = incomes.NewService(app.Incomes.Repos)
	app.Incomes.Handlers = incomes.NewHandler(app.Incomes.Services)
}

func (app *Application) initBalances() {
	app.Balances.Repos = balance.NewMySQLRepository(app.Database.DB)
	// balance also needs the incomes repository (fixed income + cut day) — so
	// initIncomes must run before this.
	app.Balances.Services = balance.NewService(app.Balances.Repos, app.Incomes.Repos)
	app.Balances.Handlers = balance.NewHandler(app.Balances.Services)
}

func (app *Application) initCategories() {
	app.Categories.Repos = category.NewMySQLRepository(app.Database.DB)
	app.Categories.Services = category.NewService(app.Categories.Repos)
	app.Categories.Handlers = category.NewHandler(app.Categories.Services)
}

func (app *Application) initMovements() {
	app.Movements.Repos = movement.NewMySQLRepository(app.Database.DB)
	app.Movements.Services = movement.NewService(app.Movements.Repos)
	app.Movements.Handlers = movement.NewHandler(app.Movements.Services)
}

func (app *Application) initReports() {
	app.Reports.Repos = reports.NewMySQLRepository(app.Database.DB)
	app.Reports.Services = reports.NewService(app.Reports.Repos)
	app.Reports.Handlers = reports.NewHandler(app.Reports.Services)
}

func (app *Application) initAnalytics() {
	app.Analytics.Repos = analytics.NewMySQLRepository(app.Database.DB)
	app.Analytics.Services = analytics.NewService(app.Analytics.Repos)
	app.Analytics.Handlers = analytics.NewHandler(app.Analytics.Services)
}

func (app *Application) initUsers() {
	app.Users.Mailer = app.Mailer.Sender
	app.Users.Repos = users.NewMySQLRepository(app.Database.DB)
}

func (app *Application) initTokens() {
	// The token service looks up users by email via a UserFinder adapter, so it
	// needs the users repository (initUsers) to run first.
	app.Tokens.Repos = security.NewMySQLTokenRepository(app.Database.DB)
	app.Tokens.Services = security.NewTokenService(app.Tokens.Repos, users.NewUserFinder(app.Users.Repos))
}

func (app *Application) initUserService() {
	// The user service depends on the token service (activation flow), so this
	// runs after initTokens.
	app.Users.Services = users.NewService(app.Users.Repos, app.Mailer.Sender, app.Tokens.Services)
	app.Users.Handlers = users.NewHandler(app.Users.Services, app.Sessions)
}

func (app *Application) initSecurity() {
	app.Security.Handlers = security.NewHandler(app.Sessions)
	// New token-based authentication endpoints. Needs the token service
	// (initTokens), which runs before initSecurity.
	app.Security.Auth = security.NewAuthHandler(app.Tokens.Services)
}

// parseFromEmails reads the accepted senders from a comma-separated list.
//
// There is no default on purpose. Which institution sends the notifications is
// not something this code knows: the component parses notification emails, and
// naming a particular sender here would tie it to one. The value comes from
// INGESTION_FROM instead, which is where an institution's identity belongs.
//
// Entries are expected to be domains rather than full addresses, because the
// IMAP `HEADER From` criterion matches by substring: a domain keeps working
// when the sender moves its alerts to a new subdomain, which has happened
// before and silently froze the ingestion for two weeks when the filter named
// a full address.
//
// Empty entries are dropped and an empty list yields nil rather than [""].
// That distinction matters: an empty substring matches *every* sender, so a
// blank INGESTION_FROM would otherwise turn the sender filter into "read the
// whole mailbox". The service refuses to run without senders instead.
func parseFromEmails(raw string) []string {
	var out []string
	for _, e := range strings.Split(raw, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// ingestionConfig reads the ingestion parameters from the environment.
// Kept separate from initIngestion so the parsing is testable without a
// database or a mailbox.
func ingestionConfig() ingestion.Config {
	limit, err := strconv.Atoi(getEnv("INGESTION_LIMIT", "3000"))
	if err != nil || limit <= 0 {
		limit = 3000
	}
	categoryID, err := strconv.ParseInt(getEnv("INGESTION_CATEGORY_ID", "10"), 10, 64)
	if err != nil || categoryID <= 0 {
		categoryID = 10
	}
	// No authentication on this endpoint yet, so the owner of what the mailbox
	// holds is configured rather than taken from the request. 2 is the local
	// account the mailbox belongs to.
	userID, err := strconv.Atoi(getEnv("INGESTION_USER_ID", "2"))
	if err != nil || userID <= 0 {
		userID = 2
	}

	return ingestion.Config{
		FromEmails:     parseFromEmails(getEnv("INGESTION_FROM", "")),
		Limit:          limit,
		CategoryID:     categoryID,
		Mailbox:        getEnv("INGESTION_MAILBOX", "INBOX"),
		UserID:         userID,
		SinceTimeOfDay: parseSinceTimeOfDay(getEnv("INGESTION_SINCE_TIME", "")),
		Location:       ingestionLocation(),
	}
}

// parseSinceTimeOfDay turns an "HH:MM" value into an offset from midnight, used
// to narrow a run to the messages that arrived from that time today onward. An
// empty or unparseable value returns nil, which means no window — the run sweeps
// the whole mailbox, which is the behaviour this had before the window existed.
func parseSinceTimeOfDay(v string) *time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}

	t, err := time.Parse("15:04", v)
	if err != nil {
		log.Printf("ingestion: ignoring INGESTION_SINCE_TIME=%q: want HH:MM", v)
		return nil
	}

	d := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	return &d
}

// ingestionLocation is the timezone the window is computed in. It is not
// cosmetic: the container runs in UTC and the bank is in Colombia, so "today at
// 06:00" read as container time is 01:00 local — and between 19:00 and midnight
// local it is not even the same day. The image installs tzdata, so the zone
// resolves; if it ever does not, this falls back to UTC and says so rather than
// silently sweeping the wrong day.
func ingestionLocation() *time.Location {
	name := getEnv("INGESTION_TIMEZONE", "America/Bogota")

	loc, err := time.LoadLocation(name)
	if err != nil {
		log.Printf("ingestion: timezone %q unavailable (%v); falling back to UTC, "+
			"so INGESTION_SINCE_TIME will be read as UTC", name, err)
		return time.UTC
	}
	return loc
}

// categoryIDsByName indexes categories by name for the resolver, which matches
// rules to categories by name rather than by id.
func categoryIDsByName(cats []category.Category) map[string]int64 {
	ids := make(map[string]int64, len(cats))
	for _, c := range cats {
		ids[c.Name] = c.ID
	}
	return ids
}

// initIngestion wires the email-to-movements ingestion. The category name→id
// map is read once here: the resolver does not refresh it, so a category added
// to the database later is only picked up after a restart.
func (app *Application) initIngestion() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cats, err := app.Categories.Repos.FindAll(ctx)
	if err != nil {
		return fmt.Errorf("loading categories for ingestion: %w", err)
	}

	rules, err := ingestion.DefaultRules()
	if err != nil {
		return fmt.Errorf("loading ingestion rules: %w", err)
	}

	cfg := ingestionConfig()
	resolver := ingestion.NewCategoryResolver(rules, categoryIDsByName(cats), cfg.CategoryID)

	mailClient := mail.NewIMAPClient(mail.Config{
		Host:     getEnv("IMAP_HOST", "imap.gmail.com"),
		Port:     getEnv("IMAP_PORT", "993"),
		Username: getEnv("IMAP_USER", ""),
		Password: getEnv("IMAP_PASSWORD", ""),
	})

	app.Ingestion.Services = ingestion.NewService(mailClient, app.Movements.Repos, cfg, resolver)
	app.Ingestion.Handlers = ingestion.NewHandler(app.Ingestion.Services)
	return nil
}

// NewApp builds and wires the whole application in dependency order: DB and
// sessions first, then incomes (balance depends on it), then the remaining
// modules. It returns the wired *Application ready to serve.
func NewApp() (*Application, error) {
	app := &Application{}

	if err := app.initDataBase(); err != nil {
		return nil, err
	}
	app.initSessions()

	if err := app.initMailer(); err != nil {
		return nil, err
	}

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

	// Last: it reads the categories through the repository wired by
	// initCategories and writes through the one wired by initMovements.
	if err := app.initIngestion(); err != nil {
		return nil, err
	}

	return app, nil
}

// getEnv returns the environment variable value or a fallback when unset.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
