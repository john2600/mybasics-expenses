package ingestion

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jscodelab/mybasics-expenses/internal/mail"
	"github.com/jscodelab/mybasics-expenses/internal/movement"
)

// Config holds the parameters for the ingestion service.
type Config struct {
	FromEmails []string // sender emails to filter (OR logic)
	Limit      int      // max messages to fetch per run
	CategoryID int64    // default category assigned to saved movements
	Mailbox    string   // IMAP mailbox to read from

	// UserID owns every movement a run saves, and scopes the duplicate check.
	//
	// The endpoint has no authentication yet, so there is no logged-in user to
	// read it from: it is configured, not derived from the request. One mailbox
	// belongs to one person, so until the endpoint is behind auth — or a mailbox
	// can be mapped to an account — this is the owner of whatever the mailbox
	// holds. Scoping the dedup by it is what keeps a second user's mailbox from
	// colliding with this one's IMAP UIDs.
	UserID int

	// SinceTimeOfDay narrows a run to the messages that arrived from that time
	// of day onward, on the day the run happens. nil means no window: the run
	// sweeps the whole mailbox, bounded only by Limit.
	//
	// It is a time of day rather than a timestamp because the window has to be
	// recomputed on every run: the process is long-lived, so a value fixed at
	// startup would keep pointing at the day the API booted.
	SinceTimeOfDay *time.Duration

	// Location is the timezone the window is computed in. It matters more than
	// it looks: the container runs in UTC while the bank, the movements and the
	// person reading them are in Colombia, so "today at 06:00" in container time
	// is 01:00 local — and for five hours a day it is not even the same day.
	// Defaults to UTC when nil, which is almost never what you want.
	Location *time.Location
}

// SyncResult summarizes the result of a sync run.
type SyncResult struct {
	Processed int      `json:"processed"`
	Saved     int      `json:"saved"`
	Errors    int      `json:"errors"`
	Skipped   int      `json:"skipped,omitempty"`
	Details   []string `json:"details,omitempty"`

	// Window echoes the lower bound a run applied, so a caller can tell "nothing
	// new" apart from "swept the wrong day". Empty when no window was set.
	Window string `json:"window,omitempty"`
}

// expenseTransactionTypes is the list of notification keywords that represent
// outgoing money (gastos). Anything not in this list is treated as income.
var expenseTransactionTypes = []string{"Compraste", "Pagaste", "Transferiste", "Retiraste"}

// resolveMovementType returns "E" (expense) if the transaction type is in the
// expense list, or "I" (income) otherwise.
func resolveMovementType(transactionType string) string {
	for _, t := range expenseTransactionTypes {
		if t == transactionType {
			return "E"
		}
	}
	return "I"
}

// Service reads transaction notification emails and saves them as movements.
// featureEnabled gates the whole email-ingestion feature.
//
// It lives here, in the business layer, and is deliberately NOT read from the
// environment or from Config. Enabling it therefore takes a code change and a
// deploy: it cannot be flipped by whoever edits the deployment configuration or
// sets an environment variable. That is the point. Sync is a POST that writes
// movements and opens a connection to a real mailbox, and it carries no
// authentication yet (see cmd/api/router.go), so while that is true the switch
// belongs with the people who can read this code rather than with anyone who
// can reach the config.
//
// It is a var rather than a const only so the tests can exercise both states.
// Nothing in the running program ever writes to it.
var featureEnabled = false

type Service interface {
	Sync(ctx context.Context) (*SyncResult, error)
}

type service struct {
	mailClient mail.Client
	movRepo    movement.Repository
	cfg        Config
	resolver   *CategoryResolver // nil → always uses cfg.CategoryID

	// now is the clock, injectable so the window can be tested without waiting
	// for a particular hour to come around.
	now func() time.Time
}

// NewService creates an ingestion Service.
// Pass a CategoryResolver to enable automatic category detection from descriptions;
// pass nil to fall back to cfg.CategoryID for every movement.
func NewService(mailClient mail.Client, movRepo movement.Repository, cfg Config, resolver *CategoryResolver) Service {
	return &service{
		mailClient: mailClient,
		movRepo:    movRepo,
		cfg:        cfg,
		resolver:   resolver,
		now:        time.Now,
	}
}

// windowStart returns the lower bound for this run: the configured time of day,
// on today's date, in the configured timezone. The zero time means no window.
func (s *service) windowStart() time.Time {
	if s.cfg.SinceTimeOfDay == nil {
		return time.Time{}
	}

	loc := s.cfg.Location
	if loc == nil {
		loc = time.UTC
	}

	now := s.now().In(loc)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	return midnight.Add(*s.cfg.SinceTimeOfDay)
}

func (s *service) Sync(ctx context.Context) (*SyncResult, error) {
	// Checked before anything else on purpose: with the feature off no mailbox
	// is contacted and no movement is written, so turning it off is a real stop
	// rather than a filter applied to the result.
	if !featureEnabled {
		return nil, ErrFeatureDisabled
	}

	// Checked before the fetch for the same reason as the flag: an empty sender
	// list is matched as an empty substring, which every message satisfies, so
	// running anyway would sweep the whole mailbox rather than the notifications.
	if len(s.cfg.FromEmails) == 0 {
		return nil, ErrNoSenderConfigured
	}

	limit := s.cfg.Limit
	if limit <= 0 {
		limit = 3000
	}
	mailbox := s.cfg.Mailbox
	if mailbox == "" {
		mailbox = "INBOX"
	}

	since := s.windowStart()

	messages, err := s.mailClient.ListMessages(mail.Filter{
		From:    s.cfg.FromEmails,
		Mailbox: mailbox,
		Limit:   uint32(limit),
		// IMAP SEARCH SINCE has day granularity, so this narrows the fetch to
		// the right day but not to the right hour. The time of day is enforced
		// per message below.
		DateFrom: since,
	})
	if err != nil {
		return nil, fmt.Errorf("fetching emails: %w", err)
	}

	result := &SyncResult{Processed: len(messages)}
	if !since.IsZero() {
		result.Window = since.Format(time.RFC3339)
	}

	for _, msg := range messages {
		// What IMAP could not filter: anything the server returned from earlier
		// in the day. The envelope Date is used rather than the time written in
		// the body because it carries a timezone, so the comparison is exact.
		if !since.IsZero() && !msg.Date.IsZero() && msg.Date.Before(since) {
			result.Processed--
			result.Skipped++
			log.Printf("ingestion: skip uid=%d (before the window: %s)",
				msg.UID, msg.Date.Format(time.RFC3339))
			continue
		}

		parsed, err := ParseTransactionBody(msg.Body)
		if err != nil {
			result.Errors++
			result.Details = append(result.Details,
				fmt.Sprintf("uid=%d: %v", msg.UID, err))
			log.Printf("ingestion: skip uid=%d subject=%q: %v", msg.UID, msg.Subject, err)
			continue
		}

		exists, err := s.movRepo.IsAlreadyCreated(ctx, s.cfg.UserID, msg.UID, msg.MessageID)
		if err != nil {
			result.Errors++
			result.Details = append(result.Details,
				fmt.Sprintf("uid=%d: checking duplicate: %v", msg.UID, err))
			log.Printf("ingestion: error checking duplicate uid=%d: %v", msg.UID, err)
			continue
		}
		if exists {
			log.Printf("ingestion: skip uid=%d (already created)", msg.UID)
			result.Processed--
			continue
		}

		transactionType := msg.TransactionType
		mailUID := msg.UID
		mailMsgID := msg.MessageID
		hour := parsed.Hour

		categoryID := s.cfg.CategoryID
		if s.resolver != nil {
			categoryID = s.resolver.Resolve(parsed.Description)
		}

		// transactionType is not persisted: the movements table has no such
		// column and never did. The verb lives only long enough to decide E/I.
		m := &movement.Movement{
			CategoryID:    categoryID,
			Type:          resolveMovementType(transactionType),
			Amount:        parsed.Amount,
			Description:   parsed.Description,
			Date:          parsed.Date,
			Hour:          &hour,
			MailUID:       &mailUID,
			MailMessageID: &mailMsgID,
		}

		if _, err := s.movRepo.Create(ctx, s.cfg.UserID, m); err != nil {
			result.Errors++
			result.Details = append(result.Details,
				fmt.Sprintf("uid=%d: saving movement: %v", msg.UID, err))
			log.Printf("ingestion: error saving uid=%d: %v", msg.UID, err)
			continue
		}

		result.Saved++
	}

	return result, nil
}
