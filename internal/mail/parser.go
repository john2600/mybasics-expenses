package mail

import "regexp"

// reTransactionType matches a notification keyword in the body.
//
// The body is expected to name its issuer before the verb, as the notification
// templates do:
//
//	"<Issuer>: Compraste COP16.000,00 en PRIME VIDEO DL..."
//	"<Issuer>: Pagaste $50.000,00 a..."
//	"<Issuer>: Transferiste $100.000,00 a..."
//	"<Issuer>: Recibiste $30.000,00 de..."
//
// The issuer itself is matched generically rather than by name: this package
// knows the shape of a notification, not which institution sent it. Requiring
// *some* issuer prefix is deliberate — it is what keeps a bare verb in
// promotional copy from being read as a transaction — but which word appears
// there is not this code's business. The sender is narrowed by configuration
// instead (INGESTION_FROM), which is where an institution's identity belongs.
var reTransactionType = regexp.MustCompile(`(?:[\p{L}]+):\s*(Pagaste|Transferiste|Compraste|Recibiste|Retiraste)`)

// ParseTransactionType extracts the transaction keyword from a notification
// body. Returns "No Especificada" if none is found.
func ParseTransactionType(body string) string {
	m := reTransactionType.FindStringSubmatch(body)
	if len(m) < 2 {
		return "No Especificada"
	}
	return m[1]
}
