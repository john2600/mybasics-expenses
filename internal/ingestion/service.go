package ingestion

import (
	"context"
	"fmt"
	"log"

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
}

// SyncResult summarizes the result of a sync run.
type SyncResult struct {
	Processed int      `json:"processed"`
	Saved     int      `json:"saved"`
	Errors    int      `json:"errors"`
	Details   []string `json:"details,omitempty"`
}

// expenseTransactionTypes is the list of Bancolombia keywords that represent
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

// Service reads Bancolombia notification emails and saves them as movements.
type Service interface {
	Sync(ctx context.Context) (*SyncResult, error)
}

type service struct {
	mailClient mail.Client
	movRepo    movement.Repository
	cfg        Config
	resolver   *CategoryResolver // nil → always uses cfg.CategoryID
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
	}
}

func (s *service) Sync(ctx context.Context) (*SyncResult, error) {
	limit := s.cfg.Limit
	if limit <= 0 {
		limit = 3000
	}
	mailbox := s.cfg.Mailbox
	if mailbox == "" {
		mailbox = "INBOX"
	}

	messages, err := s.mailClient.ListMessages(mail.Filter{
		From:    s.cfg.FromEmails,
		Mailbox: mailbox,
		Limit:   uint32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("fetching emails: %w", err)
	}

	result := &SyncResult{Processed: len(messages)}

	for _, msg := range messages {
		parsed, err := ParseBancolombiaBody(msg.Body)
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
