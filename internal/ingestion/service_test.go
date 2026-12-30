package ingestion

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jscodelab/mybasics-expenses/internal/mail"
	"github.com/jscodelab/mybasics-expenses/internal/movement"
)

// --- doubles ----------------------------------------------------------------

type stubMailClient struct {
	messages []*mail.Message
	err      error
	captured mail.Filter
}

func (s *stubMailClient) ListMessages(f mail.Filter) ([]*mail.Message, error) {
	s.captured = f
	return s.messages, s.err
}

// createCall records what the service asked the repository to persist, so the
// tests can assert on ownership and mail provenance.
type createCall struct {
	userID int
	mov    movement.Movement
}

type dupCall struct {
	userID        int
	mailUID       uint32
	mailMessageID string
}

type fakeMovementRepo struct {
	creates  []createCall
	dupCalls []dupCall

	// alreadyIngested is keyed by "userID/uid/messageID", mirroring how the
	// database scopes uq_mail_source.
	alreadyIngested map[string]bool

	createErr error
	dupErr    error
}

func key(userID int, uid uint32, msgID string) string {
	return string(rune(userID)) + "/" + string(rune(uid)) + "/" + msgID
}

func (f *fakeMovementRepo) Create(_ context.Context, userID int, m *movement.Movement) (*movement.Movement, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	f.creates = append(f.creates, createCall{userID: userID, mov: *m})
	return m, nil
}

func (f *fakeMovementRepo) IsAlreadyCreated(_ context.Context, userID int, uid uint32, msgID string) (bool, error) {
	f.dupCalls = append(f.dupCalls, dupCall{userID: userID, mailUID: uid, mailMessageID: msgID})
	if f.dupErr != nil {
		return false, f.dupErr
	}
	return f.alreadyIngested[key(userID, uid, msgID)], nil
}

func (f *fakeMovementRepo) FindAll(context.Context, movement.Filter) ([]movement.Movement, error) {
	return nil, nil
}

func (f *fakeMovementRepo) FindByID(context.Context, int, int64) (*movement.Movement, error) {
	return nil, nil
}

func (f *fakeMovementRepo) Update(context.Context, int, int64, movement.UpdateRequest) (*movement.Movement, error) {
	return nil, nil
}

func (f *fakeMovementRepo) Delete(context.Context, int, int64) error { return nil }

func (f *fakeMovementRepo) MonthlySummary(context.Context, int) ([]movement.MonthlySummary, error) {
	return nil, nil
}

// --- fixtures ---------------------------------------------------------------

// purchase builds a notification body the parser recognises (pattern A).
func purchase(amount, merchant string) string {
	return "MiBanco: Compraste $" + amount + " en " + merchant +
		" con tu T.Deb *1234, el 15/07/2026 a las 10:30"
}

func msg(uid uint32, msgID, body, txType string) *mail.Message {
	return &mail.Message{UID: uid, MessageID: msgID, Body: body, TransactionType: txType}
}

func newService(repo movement.Repository, msgs []*mail.Message, cfg Config) (Service, *stubMailClient) {
	client := &stubMailClient{messages: msgs}
	return NewService(client, repo, cfg, nil), client
}

const testUser = 2

func baseConfig() Config {
	return Config{
		FromEmails: []string{"alerts@bank.example"},
		Limit:      10,
		CategoryID: 10,
		Mailbox:    "INBOX",
		UserID:     testUser,
	}
}

// --- happy path -------------------------------------------------------------

func TestSync_SavesEachParsedMessage(t *testing.T) {
	repo := &fakeMovementRepo{}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
		msg(2, "<b@bank>", purchase("30.000,00", "UBER"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Processed != 2 || res.Saved != 2 || res.Errors != 0 {
		t.Errorf("got processed=%d saved=%d errors=%d, want 2/2/0",
			res.Processed, res.Saved, res.Errors)
	}
	if len(repo.creates) != 2 {
		t.Fatalf("persisted %d movements, want 2", len(repo.creates))
	}

	first := repo.creates[0].mov
	if first.Amount != 16000 {
		t.Errorf("Amount = %v, want 16000 from the Colombian format", first.Amount)
	}
	if first.Description != "CARULLA" {
		t.Errorf("Description = %q, want the merchant", first.Description)
	}
	if first.Date.Format("2006-01-02") != "2026-07-15" {
		t.Errorf("Date = %v, want the date from the body", first.Date)
	}
	if first.Hour == nil || *first.Hour != "10:30:00" {
		t.Errorf("Hour = %v, want it normalised to HH:MM:SS", first.Hour)
	}
}

// Provenance is what makes the next run able to skip this message, so it has to
// reach the repository.
func TestSync_RecordsWhichEmailEachMovementCameFrom(t *testing.T) {
	repo := &fakeMovementRepo{}
	svc, _ := newService(repo, []*mail.Message{
		msg(4821, "<x@bank>", purchase("10.000,00", "EXITO"), "Compraste"),
	}, baseConfig())

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	got := repo.creates[0].mov
	if got.MailUID == nil || *got.MailUID != 4821 {
		t.Errorf("MailUID = %v, want 4821", got.MailUID)
	}
	if got.MailMessageID == nil || *got.MailMessageID != "<x@bank>" {
		t.Errorf("MailMessageID = %v, want the message id", got.MailMessageID)
	}
}

// --- ownership --------------------------------------------------------------

// Every write and every duplicate check must carry the configured owner. With
// no authentication on the endpoint this is the only thing that keeps ingested
// movements attached to an account at all.
func TestSync_SavesUnderTheConfiguredUser(t *testing.T) {
	repo := &fakeMovementRepo{}
	cfg := baseConfig()
	cfg.UserID = 7
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("5.000,00", "D1"), "Compraste"),
	}, cfg)

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if repo.creates[0].userID != 7 {
		t.Errorf("Create got userID %d, want 7", repo.creates[0].userID)
	}
	if len(repo.dupCalls) != 1 || repo.dupCalls[0].userID != 7 {
		t.Errorf("IsAlreadyCreated got %+v, want it scoped to user 7", repo.dupCalls)
	}
}

// --- deduplication ----------------------------------------------------------

// An email a previous run already saved is skipped silently: not re-saved, not
// an error, and not counted as a candidate.
func TestSync_SkipsAnAlreadyIngestedMessage(t *testing.T) {
	repo := &fakeMovementRepo{
		alreadyIngested: map[string]bool{key(testUser, 1, "<a@bank>"): true},
	}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
		msg(2, "<b@bank>", purchase("30.000,00", "UBER"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Saved != 1 {
		t.Errorf("Saved = %d, want only the new message saved", res.Saved)
	}
	if res.Errors != 0 {
		t.Errorf("Errors = %d, want a skip not to count as an error", res.Errors)
	}
	// processed counts new candidates, so the duplicate is discounted.
	if res.Processed != 1 {
		t.Errorf("Processed = %d, want the duplicate discounted from the count", res.Processed)
	}
	if len(repo.creates) != 1 || repo.creates[0].mov.Description != "UBER" {
		t.Errorf("persisted %+v, want only the UBER movement", repo.creates)
	}
}

// Running twice over the same mailbox must not double the movements. This is
// the behaviour the whole mail_uid/mail_message_id pair exists for.
func TestSync_IsIdempotentAcrossRuns(t *testing.T) {
	repo := &fakeMovementRepo{alreadyIngested: map[string]bool{}}
	messages := []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
		msg(2, "<b@bank>", purchase("30.000,00", "UBER"), "Compraste"),
	}
	svc, _ := newService(repo, messages, baseConfig())

	first, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("first Sync returned error: %v", err)
	}
	if first.Saved != 2 {
		t.Fatalf("first run saved %d, want 2", first.Saved)
	}

	// Mark what the first run persisted, the way the database would.
	for _, c := range repo.creates {
		repo.alreadyIngested[key(c.userID, *c.mov.MailUID, *c.mov.MailMessageID)] = true
	}

	second, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("second Sync returned error: %v", err)
	}

	if second.Saved != 0 {
		t.Errorf("second run saved %d, want 0 — the same emails were already ingested", second.Saved)
	}
	if second.Errors != 0 {
		t.Errorf("second run reported %d errors, want 0", second.Errors)
	}
	if len(repo.creates) != 2 {
		t.Errorf("%d movements persisted in total, want 2 across both runs", len(repo.creates))
	}
}

// An IMAP UID is only unique within one mailbox, so the same UID belonging to a
// different user is a different message and must still be ingested. Getting
// this wrong would silently drop a second user's movements.
func TestSync_DoesNotTreatAnotherUsersUIDAsADuplicate(t *testing.T) {
	repo := &fakeMovementRepo{
		// User 9 already ingested UID 1; user 2 has not.
		alreadyIngested: map[string]bool{key(9, 1, "<a@bank>"): true},
	}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Saved != 1 {
		t.Errorf("Saved = %d, want the message saved for this user despite another user holding the same UID", res.Saved)
	}
}

func TestSync_CountsADuplicateCheckFailureAsAnError(t *testing.T) {
	repo := &fakeMovementRepo{dupErr: errors.New("db down")}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Errors != 1 || res.Saved != 0 {
		t.Errorf("got errors=%d saved=%d, want 1/0", res.Errors, res.Saved)
	}
	if len(repo.creates) != 0 {
		t.Error("nothing should be persisted when the duplicate check fails")
	}
}

// --- failures that must not abort the run -----------------------------------

// A promotional email from the same sender is not a transaction. It counts as
// an error but the run carries on, which is why a healthy run over a long
// mailbox history can still report many errors.
func TestSync_KeepsGoingWhenAMessageDoesNotParse(t *testing.T) {
	repo := &fakeMovementRepo{}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<promo@bank>", "Conoce nuestros nuevos productos", "No Especificada"),
		msg(2, "<b@bank>", purchase("30.000,00", "UBER"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Errors != 1 || res.Saved != 1 {
		t.Errorf("got errors=%d saved=%d, want 1/1", res.Errors, res.Saved)
	}
	if len(res.Details) != 1 {
		t.Fatalf("Details has %d entries, want one naming the failed uid", len(res.Details))
	}
	if want := "uid=1"; res.Details[0][:5] != want {
		t.Errorf("Details[0] = %q, want it to start with %q", res.Details[0], want)
	}
}

func TestSync_KeepsGoingWhenAMovementCannotBeSaved(t *testing.T) {
	repo := &fakeMovementRepo{createErr: errors.New("constraint violation")}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
		msg(2, "<b@bank>", purchase("30.000,00", "UBER"), "Compraste"),
	}, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Errors != 2 || res.Saved != 0 {
		t.Errorf("got errors=%d saved=%d, want both messages to fail without aborting", res.Errors, res.Saved)
	}
}

// A mailbox that cannot be reached is the one failure that does abort: there is
// nothing to iterate over.
func TestSync_ReturnsAnErrorWhenTheMailboxCannotBeRead(t *testing.T) {
	client := &stubMailClient{err: mail.ErrAuthFailed}
	svc := NewService(client, &fakeMovementRepo{}, baseConfig(), nil)

	if _, err := svc.Sync(context.Background()); err == nil {
		t.Fatal("expected an error when the mail client fails")
	}
}

func TestSync_HandlesAnEmptyMailbox(t *testing.T) {
	repo := &fakeMovementRepo{}
	svc, _ := newService(repo, nil, baseConfig())

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}
	if res.Processed != 0 || res.Saved != 0 || res.Errors != 0 {
		t.Errorf("got %+v, want everything at zero", res)
	}
}

// --- filter and defaults ----------------------------------------------------

func TestSync_PassesTheConfiguredFilterToTheMailClient(t *testing.T) {
	cfg := baseConfig()
	cfg.FromEmails = []string{"one@bank.example", "two@bank.example"}
	cfg.Mailbox = "Archive"
	cfg.Limit = 25
	svc, client := newService(&fakeMovementRepo{}, nil, cfg)

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if len(client.captured.From) != 2 {
		t.Errorf("From = %v, want both senders", client.captured.From)
	}
	if client.captured.Mailbox != "Archive" {
		t.Errorf("Mailbox = %q, want Archive", client.captured.Mailbox)
	}
	if client.captured.Limit != 25 {
		t.Errorf("Limit = %d, want 25", client.captured.Limit)
	}
	// No date window: every run sweeps the whole mailbox, bounded only by Limit.
	if !client.captured.DateFrom.IsZero() || !client.captured.DateTo.IsZero() {
		t.Errorf("got a date window %v–%v, want none",
			client.captured.DateFrom, client.captured.DateTo)
	}
}

func TestSync_AppliesDefaultsForAnUnsetLimitAndMailbox(t *testing.T) {
	// A sender is set because it is now required; what this test is about is
	// the Limit and Mailbox defaults, not the sender filter.
	svc, client := newService(&fakeMovementRepo{}, nil, Config{
		UserID:     testUser,
		FromEmails: []string{"alerts@bank.example"},
	})

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if client.captured.Limit != 3000 {
		t.Errorf("Limit = %d, want the 3000 default", client.captured.Limit)
	}
	if client.captured.Mailbox != "INBOX" {
		t.Errorf("Mailbox = %q, want INBOX", client.captured.Mailbox)
	}
}

// --- category assignment ----------------------------------------------------

func TestSync_FallsBackToTheDefaultCategoryWithoutAResolver(t *testing.T) {
	repo := &fakeMovementRepo{}
	cfg := baseConfig()
	cfg.CategoryID = 10
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "UNKNOWN MERCHANT"), "Compraste"),
	}, cfg)

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if repo.creates[0].mov.CategoryID != 10 {
		t.Errorf("CategoryID = %d, want the configured default", repo.creates[0].mov.CategoryID)
	}
}

func TestSync_UsesTheResolverWhenOneIsGiven(t *testing.T) {
	repo := &fakeMovementRepo{}
	resolver := NewCategoryResolver(
		[]Rule{{Keyword: "CARULLA", CategoryName: "Alimentacion"}},
		map[string]int64{"Alimentacion": 2},
		10,
	)
	client := &stubMailClient{messages: []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
		msg(2, "<b@bank>", purchase("30.000,00", "SOMETHING ELSE"), "Compraste"),
	}}
	svc := NewService(client, repo, baseConfig(), resolver)

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if repo.creates[0].mov.CategoryID != 2 {
		t.Errorf("CategoryID = %d, want the resolved category", repo.creates[0].mov.CategoryID)
	}
	if repo.creates[1].mov.CategoryID != 10 {
		t.Errorf("CategoryID = %d, want the default when no rule matches", repo.creates[1].mov.CategoryID)
	}
}

// --- movement type ----------------------------------------------------------

func TestResolveMovementType(t *testing.T) {
	for _, tc := range []struct {
		transactionType string
		want            string
	}{
		{"Compraste", "E"},
		{"Pagaste", "E"},
		{"Transferiste", "E"},
		{"Retiraste", "E"},
		{"Recibiste", "I"},
		// The parser's own fallback when the body has no recognisable verb.
		// Anything outside the expense list becomes income, which means a
		// template change at the bank would turn purchases into income rather
		// than fail visibly. Pinned here so the behaviour is at least known.
		{"No Especificada", "I"},
		{"", "I"},
	} {
		t.Run(tc.transactionType, func(t *testing.T) {
			if got := resolveMovementType(tc.transactionType); got != tc.want {
				t.Errorf("resolveMovementType(%q) = %q, want %q", tc.transactionType, got, tc.want)
			}
		})
	}
}

func TestSync_BooksAReceivedTransferAsIncome(t *testing.T) {
	repo := &fakeMovementRepo{}
	body := "MiBanco: Recibiste una transferencia por $500.000,00 de JUAN PEREZ " +
		"en tu cuenta **1234, el 15/07/2026 a las 09:00"
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", body, "Recibiste"),
	}, baseConfig())

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	got := repo.creates[0].mov
	if got.Type != "I" {
		t.Errorf("Type = %q, want I for a received transfer", got.Type)
	}
	if got.Amount != 500000 {
		t.Errorf("Amount = %v, want 500000", got.Amount)
	}
}

// The date comes from the email body, not from the message header, and carries
// no timezone.
func TestSync_TakesTheDateFromTheBodyNotTheHeader(t *testing.T) {
	repo := &fakeMovementRepo{}
	m := msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste")
	m.Date = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) // header says otherwise
	svc, _ := newService(repo, []*mail.Message{m}, baseConfig())

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if got := repo.creates[0].mov.Date.Format("2006-01-02"); got != "2026-07-15" {
		t.Errorf("Date = %s, want the body's date", got)
	}
}

// --- the time window --------------------------------------------------------

var bogota = func() *time.Location {
	loc, err := time.LoadLocation("America/Bogota")
	if err != nil {
		return time.FixedZone("-05", -5*60*60)
	}
	return loc
}()

func sinceTime(h, m int) *time.Duration {
	d := time.Duration(h)*time.Hour + time.Duration(m)*time.Minute
	return &d
}

// withClock builds a service whose "now" is pinned, so the window lands on a
// known day without waiting for the clock.
func withClock(repo movement.Repository, msgs []*mail.Message, cfg Config, now time.Time) (Service, *stubMailClient) {
	client := &stubMailClient{messages: msgs}
	svc := NewService(client, repo, cfg, nil)
	svc.(*service).now = func() time.Time { return now }
	return svc, client
}

// dated returns a parseable purchase whose envelope Date is t — that is the
// timestamp the window compares against.
func dated(uid uint32, t time.Time) *mail.Message {
	m := msg(uid, "<"+t.Format("150405")+"@bank>", purchase("10.000,00", "TIENDA"), "Compraste")
	m.Date = t
	return m
}

func TestSync_WithoutAWindowSweepsEverything(t *testing.T) {
	cfg := baseConfig() // SinceTimeOfDay stays nil
	repo := &fakeMovementRepo{}
	svc, client := withClock(repo, []*mail.Message{
		dated(1, time.Date(2020, 1, 1, 3, 0, 0, 0, bogota)),
	}, cfg, time.Date(2026, 12, 28, 20, 0, 0, 0, bogota))

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if !client.captured.DateFrom.IsZero() {
		t.Errorf("DateFrom = %v, want no lower bound", client.captured.DateFrom)
	}
	if res.Saved != 1 || res.Skipped != 0 {
		t.Errorf("got saved=%d skipped=%d, want a six-year-old message still ingested", res.Saved, res.Skipped)
	}
	if res.Window != "" {
		t.Errorf("Window = %q, want it empty when no window applies", res.Window)
	}
}

func TestSync_WindowKeepsOnlyWhatArrivedAfterIt(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 0)
	cfg.Location = bogota

	now := time.Date(2026, 12, 28, 20, 0, 0, 0, bogota)
	repo := &fakeMovementRepo{}
	svc, client := withClock(repo, []*mail.Message{
		dated(1, time.Date(2026, 12, 28, 5, 59, 0, 0, bogota)), // one minute early
		dated(2, time.Date(2026, 12, 28, 6, 0, 0, 0, bogota)),  // exactly 06:00 — included
		dated(3, time.Date(2026, 12, 28, 14, 30, 0, 0, bogota)),
		dated(4, time.Date(2026, 12, 27, 23, 0, 0, 0, bogota)), // yesterday
	}, cfg, now)

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if res.Saved != 2 {
		t.Errorf("Saved = %d, want the 06:00 and 14:30 messages", res.Saved)
	}
	if res.Skipped != 2 {
		t.Errorf("Skipped = %d, want the 05:59 and yesterday ones", res.Skipped)
	}
	// Out of window is not a failure.
	if res.Errors != 0 {
		t.Errorf("Errors = %d, want skipping to be silent", res.Errors)
	}
	// processed counts candidates, so the skipped ones come off it.
	if res.Processed != 2 {
		t.Errorf("Processed = %d, want the skipped messages discounted", res.Processed)
	}

	// The fetch itself is narrowed too, so the server does most of the work.
	wantFrom := time.Date(2026, 12, 28, 6, 0, 0, 0, bogota)
	if !client.captured.DateFrom.Equal(wantFrom) {
		t.Errorf("DateFrom = %v, want %v", client.captured.DateFrom, wantFrom)
	}
}

// The window has to be computed in the configured zone, not the process's. The
// container runs in UTC and the bank is in Colombia: at 20:00 in Bogota it is
// already the next day in UTC, so reading "today" as container time would sweep
// the wrong date entirely — the bug this test exists to prevent.
func TestSync_WindowIsComputedInTheConfiguredTimezone(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 0)
	cfg.Location = bogota

	// 01:58 UTC on the 29th is 20:58 on the 28th in Bogota.
	now := time.Date(2026, 12, 29, 1, 58, 0, 0, time.UTC)

	repo := &fakeMovementRepo{}
	svc, client := withClock(repo, []*mail.Message{
		dated(1, time.Date(2026, 12, 28, 10, 0, 0, 0, bogota)), // today, after 06:00
	}, cfg, now)

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	gotDay := client.captured.DateFrom.In(bogota).Format("2006-01-02 15:04")
	if gotDay != "2026-12-28 06:00" {
		t.Errorf("window starts at %s, want 2026-12-28 06:00 — reading the clock in "+
			"UTC would have produced the 29th", gotDay)
	}
	if res.Saved != 1 {
		t.Errorf("Saved = %d, want today's message kept", res.Saved)
	}
}

// Nil Location must not silently mean "the machine's zone": it means UTC, and
// the caller is expected to set it.
func TestSync_WindowFallsBackToUTCWithoutALocation(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 0)
	cfg.Location = nil

	now := time.Date(2026, 12, 28, 20, 0, 0, 0, time.UTC)
	svc, client := withClock(&fakeMovementRepo{}, nil, cfg, now)

	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	want := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	if !client.captured.DateFrom.Equal(want) {
		t.Errorf("DateFrom = %v, want %v", client.captured.DateFrom, want)
	}
}

// The window must follow the calendar, not the moment the process booted.
func TestSync_WindowMovesWithTheDay(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 0)
	cfg.Location = bogota

	client := &stubMailClient{}
	svc := NewService(client, &fakeMovementRepo{}, cfg, nil)

	day := time.Date(2026, 12, 28, 20, 0, 0, 0, bogota)
	svc.(*service).now = func() time.Time { return day }
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}
	first := client.captured.DateFrom

	svc.(*service).now = func() time.Time { return day.Add(24 * time.Hour) }
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}
	second := client.captured.DateFrom

	if !second.Equal(first.Add(24 * time.Hour)) {
		t.Errorf("window went from %v to %v, want it to advance exactly one day", first, second)
	}
}

// A message with no envelope Date cannot be placed in time. Dropping it would
// lose a real movement over missing metadata, so it is kept and left to the
// duplicate check.
func TestSync_KeepsAMessageWithNoDate(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 0)
	cfg.Location = bogota

	m := msg(1, "<nodate@bank>", purchase("10.000,00", "TIENDA"), "Compraste") // Date stays zero
	svc, _ := withClock(&fakeMovementRepo{}, []*mail.Message{m}, cfg,
		time.Date(2026, 12, 28, 20, 0, 0, 0, bogota))

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}
	if res.Saved != 1 {
		t.Errorf("Saved = %d, want a message without a Date kept rather than dropped", res.Saved)
	}
}

// The response has to say which window ran, so "nothing new" can be told apart
// from "swept the wrong day".
func TestSync_ReportsTheWindowItApplied(t *testing.T) {
	cfg := baseConfig()
	cfg.SinceTimeOfDay = sinceTime(6, 30)
	cfg.Location = bogota

	svc, _ := withClock(&fakeMovementRepo{}, nil, cfg,
		time.Date(2026, 12, 28, 20, 0, 0, 0, bogota))

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	want := time.Date(2026, 12, 28, 6, 30, 0, 0, bogota).Format(time.RFC3339)
	if res.Window != want {
		t.Errorf("Window = %q, want %q", res.Window, want)
	}
}
