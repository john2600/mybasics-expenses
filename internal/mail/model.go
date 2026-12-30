package mail

import "time"

// Message represents a single email message.
type Message struct {
	UID             uint32    `json:"uid"`
	MessageID       string    `json:"message_id"`
	SeqNum          uint32    `json:"seq_num"`
	Subject         string    `json:"subject"`
	From            []string  `json:"from"`
	Date            time.Time `json:"date"`
	Body            string    `json:"body"`
	TransactionType string    `json:"transaction_type,omitempty"`
}

// Config holds the IMAP connection credentials.
type Config struct {
	Host     string
	Port     string
	Username string
	Password string
}

// Filter controls which messages are fetched.
type Filter struct {
	Mailbox  string
	Limit    uint32
	From     []string  // optional: filter by sender addresses (OR logic)
	DateFrom time.Time // inclusive lower bound
	DateTo   time.Time // exclusive upper bound
}
