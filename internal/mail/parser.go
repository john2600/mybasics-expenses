package mail

import "regexp"

// reTransactionType matches a notification keyword in the body.
//
// The pattern pins the issuer prefix the notification template puts before the
// verb, as the real messages carry it:
//
//	"<Issuer>: Compraste COP16.000,00 en PRIME VIDEO DL..."
//	"<Issuer>: Pagaste $50.000,00 a..."
//	"<Issuer>: Transferiste $100.000,00 a..."
//	"<Issuer>: Recibiste $30.000,00 de..."
//
// Requiring the prefix is deliberate: it is what keeps a bare verb in
// promotional copy from being read as a transaction. The trade-off is that a
// template change at the sender stops the verb from matching — see the trap
// described under "Movement type" in docs/API_INGESTION.md.
var reTransactionType = regexp.MustCompile(`Bancolombia:\s*(Pagaste|Transferiste|Compraste|Recibiste|Retiraste)`)

// ParseTransactionType extracts the transaction keyword from a notification
// body. Returns "No Especificada" if none is found.
func ParseTransactionType(body string) string {
	m := reTransactionType.FindStringSubmatch(body)
	if len(m) < 2 {
		return "No Especificada"
	}
	return m[1]
}
