package mail

import "regexp"

// reTransactionType matches Bancolombia notification keywords in the body.
// Examples:
//
//	"Bancolombia: Compraste COP16.000,00 en PRIME VIDEO DL..."
//	"Bancolombia: Pagaste $50.000,00 a..."
//	"Bancolombia: Transferiste $100.000,00 a..."
//	"Bancolombia: Recibiste $30.000,00 de..."
var reTransactionType = regexp.MustCompile(`Bancolombia:\s*(Pagaste|Transferiste|Compraste|Recibiste|Retiraste)`)

// ParseTransactionType extracts the transaction keyword from a Bancolombia
// notification body. Returns an empty string if none is found.
func ParseTransactionType(body string) string {
	m := reTransactionType.FindStringSubmatch(body)
	if len(m) < 2 {
		return "No Especificada"
	}
	return m[1]
}
