package ingestion

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParsedMovement holds data extracted from a Bancolombia notification email.
type ParsedMovement struct {
	Amount      float64
	Description string
	Date        time.Time
	Hour        string // format HH:MM:00
}

var (
	// Pattern A: "Compraste [$|COP|USD]AMOUNT en DESCRIPTION con tu T.Deb/Cred *CARD, el DATE a las HOUR"
	// Used for standard debit/credit card transactions.
	rePatternA = regexp.MustCompile(
		`Compraste\s+(?:\$|COP|USD)?\s*([\d.]+,\d{2})\s+en\s+(.+?)\s+con\s+tu\s+T\.\w+\s+\*\d+,?\s+el\s+(\d{2}/\d{2}/\d{4})\s+a\s+las\s+(\d{2}:\d{2})`,
	)
	// Pattern B: "Compraste [COP|USD]AMOUNT en DESCRIPTION, el HOUR a las DATE"
	// Used for digital/international services where time comes before date.
	rePatternB = regexp.MustCompile(
		`Compraste\s+(?:\$|COP|USD)?\s*([\d.]+,\d{2})\s+en\s+(.+?),\s+el\s+(\d{2}:\d{2})\s+a\s+las\s+(\d{2}/\d{2}/\d{4})`,
	)

	// Pattern A: "Compraste [$|COP|USD]AMOUNT en DESCRIPTION con tu T.Deb/Cred *CARD, el DATE a las HOUR"
	// Used for standard debit/credit card transactions.
	rePatternC = regexp.MustCompile(
		`Pagaste\s+(?:\$|COP|USD)?\s*([\d.]+,\d{2})\s+en\s+(.+?)\s+con\s+tu\s+T\.\w+\s+\*\d+,?\s+el\s+(\d{2}/\d{2}/\d{4})\s+a\s+las\s+(\d{2}:\d{2})`,
	)
	// Pattern D: "Tranferiste [COP|USD]AMOUNT en DESCRIPTION, el HOUR a las DATE"
	// Used for digital/international services where time comes before date.
	rePatternD = regexp.MustCompile(
		`Tranferiste\s+(?:\$|COP|USD)?\s*([\d.]+,\d{2})\s+en\s+(.+?),\s+el\s+(\d{2}:\d{2})\s+a\s+las\s+(\d{2}/\d{2}/\d{4})`,
	)

	// Pattern E: "Recibiste una transferencia por [$|COP]AMOUNT de DESCRIPTION en tu cuenta **XXXX, el DATE a las HOUR"
	// Used for incoming transfers.
	rePatternE = regexp.MustCompile(
		`Recibiste\s+una\s+transferencia\s+por\s+(?:\$|COP|USD)?\s*([\d.,]+)\s+de\s+(.+?)\s+en\s+tu\s+cuenta\s+\*+\d+,?\s+el\s+(\d{2}/\d{2}/\d{4})\s+a\s+las\s+(\d{2}:\d{2})`,
	)

	// Pattern F: "Retiraste [$|COP|USD]AMOUNT en DESCRIPTION de tu T.Deb/Cred **CARD el DATE a las HOUR"
	// Used for ATM/cash withdrawals. Note: double asterisk (**) and no comma before "el".
	rePatternF = regexp.MustCompile(
		`Retiraste\s+(?:\$|COP|USD)?\s*([\d.]+,\d{2})\s+en\s+(.+?)\s+de\s+tu\s+T\.\w+\s+\*+\d+\s+el\s+(\d{2}/\d{2}/\d{4})\s+a\s+las\s+(\d{2}:\d{2})`,
	)

	// Pattern G: "Pagaste [$|COP|USD]AMOUNT a DESCRIPTION desde tu producto *XXXX el DATE HH:MM:SS"
	// Used for bank-to-bank transfers (PSE/ACH). Amount uses US format (3,221,000.00).
	// Datetime has no "a las" separator and time includes seconds.
	rePatternG = regexp.MustCompile(
		`Pagaste\s+(?:\$|COP|USD)?\s*([\d.,]+)\s+a\s+(.+?)\s+desde\s+tu\s+producto\s+\*+\d+\s+el\s+(\d{2}/\d{2}/\d{4})\s+(\d{2}:\d{2}:\d{2})`,
	)

	// Pattern H: "Transferiste [$|COP]AMOUNT desde tu cuenta *XXXX a la cuenta *YYYY el DATE a las HOUR"
	// Used for outgoing account-to-account transfers. Description is the destination account.
	rePatternH = regexp.MustCompile(
		`Transferiste\s+(?:\$|COP|USD)?\s*([\d.,]+)\s+desde\s+tu\s+cuenta\s+\*\d+\s+a\s+la\s+cuenta\s+\*(\S+)\s+el\s+(\d{2}/\d{2}/\d{4})\s+a\s+las\s+(\d{2}:\d{2})`,
	)
)

// ParseBancolombiaBody extracts a movement from a Bancolombia notification email body.
// Returns an error if no recognizable transaction pattern is found.
func ParseBancolombiaBody(body string) (*ParsedMovement, error) {
	// Normalize line breaks so the regex can match across wrapped lines.
	normalized := strings.ReplaceAll(body, "\r\n", " ")
	normalized = strings.ReplaceAll(normalized, "\n", " ")

	// Try Pattern A first (most common: with "con tu T.Deb/Cred").
	if m := rePatternA.FindStringSubmatch(normalized); m != nil {
		// m[1]=amount, m[2]=description, m[3]=date, m[4]=hour
		return buildParsed(m[1], m[2], m[3], m[4])
	}

	// Try Pattern B (digital services: time comes before date).
	if m := rePatternB.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[4], m[3])
	}

	// Try Pattern C: "Pagaste ... con tu T.Deb/Cred, el DATE a las HOUR"
	if m := rePatternC.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[3], m[4])
	}

	// Try Pattern D: "Tranferiste ... el HOUR a las DATE"
	if m := rePatternD.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[4], m[3])
	}

	// Try Pattern E: "Recibiste una transferencia por $AMOUNT de DESCRIPTION en tu cuenta **XXXX, el DATE a las HOUR"
	if m := rePatternE.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[3], m[4])
	}

	// Try Pattern F: "Retiraste $AMOUNT en DESCRIPTION de tu T.Deb **CARD el DATE a las HOUR"
	if m := rePatternF.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[3], m[4])
	}

	// Try Pattern G: "Pagaste $AMOUNT a DESCRIPTION desde tu producto *XXXX el DATE HH:MM:SS"
	if m := rePatternG.FindStringSubmatch(normalized); m != nil {
		return buildParsed(m[1], m[2], m[3], m[4])
	}

	// Try Pattern H: "Transferiste $AMOUNT desde tu cuenta *XXXX a la cuenta *YYYY el DATE a las HOUR"
	if m := rePatternH.FindStringSubmatch(normalized); m != nil {
		// m[2] is the destination account — use it as description.
		return buildParsed(m[1], "Transferencia a cuenta *"+m[2], m[3], m[4])
	}

	return nil, fmt.Errorf("no recognizable Bancolombia transaction found in body: %s", body)
}

func buildParsed(rawAmount, description, rawDate, rawHour string) (*ParsedMovement, error) {
	amount, err := parseAmount(rawAmount)
	if err != nil {
		return nil, fmt.Errorf("parsing amount %q: %w", rawAmount, err)
	}

	date, err := time.Parse("02/01/2006", rawDate)
	if err != nil {
		return nil, fmt.Errorf("parsing date %q: %w", rawDate, err)
	}

	// Normalize hour to HH:MM:SS — some patterns already include seconds.
	hour := rawHour
	if len(rawHour) == 5 { // HH:MM
		hour = rawHour + ":00"
	}

	return &ParsedMovement{
		Amount:      amount,
		Description: strings.TrimSpace(description),
		Date:        date,
		Hour:        hour,
	}, nil
}

// parseAmount converts a Bancolombia amount string to float64.
// Three formats are handled:
//   - Colombian: "16.000,00"    → dot=thousands, comma=decimal   → 16000.00
//   - US/PSE:    "3,221,000.00" → comma=thousands, dot=decimal   → 3221000.00
//   - Transfer:  "650,000"      → comma=thousands, no decimal    → 650000.00
func parseAmount(raw string) (float64, error) {
	hasDot := strings.Contains(raw, ".")
	hasComma := strings.Contains(raw, ",")

	switch {
	case hasDot && hasComma:
		// Determine which is the decimal separator by which comes last.
		lastDot := strings.LastIndex(raw, ".")
		lastComma := strings.LastIndex(raw, ",")
		if lastComma > lastDot {
			// Colombian: "16.000,00" — dot=thousands, comma=decimal.
			cleaned := strings.ReplaceAll(raw, ".", "")
			cleaned = strings.ReplaceAll(cleaned, ",", ".")
			return strconv.ParseFloat(cleaned, 64)
		}
		// US/PSE: "3,221,000.00" — comma=thousands, dot=decimal.
		cleaned := strings.ReplaceAll(raw, ",", "")
		return strconv.ParseFloat(cleaned, 64)

	case hasDot && !hasComma:
		// Plain decimal: "100.00"
		return strconv.ParseFloat(raw, 64)

	default:
		// Comma-only: "650,000" — comma=thousands, no decimal.
		cleaned := strings.ReplaceAll(raw, ",", "")
		return strconv.ParseFloat(cleaned, 64)
	}
}
