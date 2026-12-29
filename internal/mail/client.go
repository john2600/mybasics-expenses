package mail

import (
	"crypto/tls"
	"fmt"
	htmlpkg "html"
	"io"
	"log"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	gomail "github.com/emersion/go-message/mail"
)

var reHTMLTag = regexp.MustCompile(`<[^>]+>`)

const (
	// dialTimeout bounds the whole TCP connect + TLS handshake + server
	// greeting read, so a network hiccup can't hang the request.
	dialTimeout = 15 * time.Second
	// dialAttempts is the total number of connection attempts before giving up.
	// Transient EOFs (e.g. flaky NAT) usually clear on the next try.
	dialAttempts = 3
)

// Client reads messages from a mail server.
type Client interface {
	ListMessages(f Filter) ([]*Message, error)
}

type imapClient struct {
	cfg Config
}

// NewIMAPClient creates a Client backed by an IMAP server.
// A new TLS connection is opened on every call to ListMessages.
func NewIMAPClient(cfg Config) Client {
	return &imapClient{cfg: cfg}
}

// dial opens a TLS IMAP connection with a bounded timeout and retries a few
// times on failure. Gmail (and flaky NAT layers) occasionally drop the socket
// during the TLS handshake or greeting, surfacing as a transient EOF; a retry
// almost always succeeds. The dialer timeout also covers the greeting read, so
// the call can never hang indefinitely.
func (c *imapClient) dial(addr string) (*client.Client, error) {
	dialer := &net.Dialer{Timeout: dialTimeout}
	tlsConfig := &tls.Config{ServerName: c.cfg.Host}

	var lastErr error
	for attempt := 1; attempt <= dialAttempts; attempt++ {
		conn, err := client.DialWithDialerTLS(dialer, addr, tlsConfig)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		log.Printf("imap dial attempt %d/%d to %s failed: %v", attempt, dialAttempts, addr, err)
		if attempt < dialAttempts {
			time.Sleep(time.Duration(attempt) * time.Second) // linear backoff: 1s, 2s
		}
	}
	return nil, lastErr
}

func (c *imapClient) ListMessages(f Filter) ([]*Message, error) {
	addr := fmt.Sprintf("%s:%s", c.cfg.Host, c.cfg.Port)
	conn, err := c.dial(addr)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", addr, err)
	}
	defer conn.Logout() //nolint:errcheck

	if err := conn.Login(c.cfg.Username, c.cfg.Password); err != nil {
		return nil, ErrAuthFailed
	}

	mbox, err := conn.Select(f.Mailbox, true) // read-only
	if err != nil {
		return nil, fmt.Errorf("selecting mailbox %q: %w", f.Mailbox, err)
	}

	if mbox.Messages == 0 {
		return []*Message{}, nil
	}

	seqset, err := buildSeqSet(conn, f)
	if err != nil {
		return nil, err
	}
	if seqset == nil {
		return []*Message{}, nil
	}

	section := &imap.BodySectionName{Peek: true}
	items := []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope, section.FetchItem()}

	ch := make(chan *imap.Message, f.Limit)
	fetchErr := make(chan error, 1)
	go func() {
		fetchErr <- conn.Fetch(seqset, items, ch)
	}()

	var result []*Message
	for msg := range ch {
		m := toMessage(msg, section)
		if m != nil {
			result = append(result, m)
		}
	}

	if err := <-fetchErr; err != nil {
		return nil, fmt.Errorf("fetching messages: %w", err)
	}

	return result, nil
}

func toMessage(msg *imap.Message, section *imap.BodySectionName) *Message {
	if msg == nil || msg.Envelope == nil {
		return nil
	}

	env := msg.Envelope
	m := &Message{
		UID:       msg.Uid,
		MessageID: env.MessageId,
		SeqNum:    msg.SeqNum,
		Subject:   env.Subject,
		Date:      env.Date,
	}

	for _, a := range env.From {
		if a.PersonalName != "" {
			m.From = append(m.From, fmt.Sprintf("%s <%s@%s>", a.PersonalName, a.MailboxName, a.HostName))
		} else {
			m.From = append(m.From, fmt.Sprintf("%s@%s", a.MailboxName, a.HostName))
		}
	}

	if r := msg.GetBody(section); r != nil {
		raw, readErr := io.ReadAll(r)
		if readErr != nil {
			log.Printf("mail: reading raw body of seq %d: %v", msg.SeqNum, readErr)
		} else {
			body, err := extractTextBody(strings.NewReader(string(raw)))
			if err != nil {
				log.Printf("mail: parsing body of seq %d: %v", msg.SeqNum, err)
			}
			// Fallback: if MIME parser returned empty, search raw content directly.
			if body == "" {
				body = extractRawText(string(raw))
				if body != "" {
					log.Printf("mail: seq %d used raw fallback extractor", msg.SeqNum)
				}
			}
			m.Body = body
			m.TransactionType = ParseTransactionType(body)
			if m.TransactionType != "" {
				log.Printf("mail: seq %d transaction_type=%q", msg.SeqNum, m.TransactionType)
			}
		}
	}

	return m
}

// buildSeqSet uses IMAP SEARCH to apply all active filters and returns the
// last f.Limit matching sequence numbers. When multiple From addresses are
// provided, one search is run per address and results are merged (OR logic).
func buildSeqSet(conn *client.Client, f Filter) (*imap.SeqSet, error) {
	froms := f.From
	if len(froms) == 0 {
		froms = []string{""} // single search with no From filter
	}

	seen := make(map[uint32]struct{})
	var ids []uint32

	for _, from := range froms {
		criteria := imap.NewSearchCriteria()
		if from != "" {
			criteria.Header.Add("From", from)
		}
		if !f.DateFrom.IsZero() {
			criteria.Since = f.DateFrom
		}
		if !f.DateTo.IsZero() {
			criteria.Before = f.DateTo
		}

		found, err := conn.Search(criteria)
		if err != nil {
			return nil, fmt.Errorf("searching messages (from=%q): %w", from, err)
		}
		for _, id := range found {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}

	if len(ids) == 0 {
		return nil, nil
	}

	// Keep only the last f.Limit results.
	if uint32(len(ids)) > f.Limit {
		ids = ids[uint32(len(ids))-f.Limit:]
	}

	set := new(imap.SeqSet)
	for _, id := range ids {
		set.AddNum(id)
	}
	return set, nil
}

// extractTextBody parses a raw RFC 822 message and returns the text content.
// It prefers text/plain; falls back to text/html with tag stripping.
func extractTextBody(r io.Reader) (string, error) {
	mr, err := gomail.CreateReader(r)
	if err != nil {
		return "", fmt.Errorf("creating mail reader: %w", err)
	}

	// Log top-level content type to diagnose unexpected MIME structures.
	topCT, _, _ := mr.Header.ContentType()
	log.Printf("mail: top-level content-type=%q", topCT)

	var htmlFallback string

	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Printf("mail: NextPart error: %v", err)
			break
		}

		var ct string
		switch h := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ = h.ContentType()
		case *gomail.AttachmentHeader:
			ct, _, _ = h.ContentType()
			log.Printf("mail: attachment part content-type=%q", ct)
		default:
			log.Printf("mail: skipping unknown part type=%T", p.Header)
			continue
		}
		log.Printf("mail: found part content-type=%q", ct)

		if strings.HasPrefix(ct, "text/plain") {
			body, err := io.ReadAll(p.Body)
			if err != nil {
				continue
			}
			return strings.TrimSpace(string(body)), nil
		}

		if strings.HasPrefix(ct, "text/html") && htmlFallback == "" {
			body, err := io.ReadAll(p.Body)
			if err != nil {
				continue
			}
			htmlFallback = stripHTML(string(body))
		}
	}

	return htmlFallback, nil
}

// extractRawText is a fallback extractor that searches the raw email content
// for Bancolombia transaction text when the MIME parser returns empty.
// It strips HTML tags from the raw content and returns the cleaned text.
func extractRawText(raw string) string {
	// Normalize line endings.
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")

	// If it looks like HTML, strip tags first.
	if strings.Contains(normalized, "<html") || strings.Contains(normalized, "<HTML") {
		return stripHTML(normalized)
	}

	// Otherwise return as-is with whitespace collapsed.
	fields := strings.Fields(normalized)
	return strings.Join(fields, " ")
}

// stripHTML removes HTML tags and decodes entities, returning plain text.
func stripHTML(html string) string {
	text := reHTMLTag.ReplaceAllString(html, " ")
	text = htmlpkg.UnescapeString(text)
	// Collapse whitespace
	fields := strings.Fields(text)
	return strings.Join(fields, " ")
}
