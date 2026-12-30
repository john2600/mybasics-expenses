package mail

import "testing"

// ParseTransactionType decides, downstream, whether a movement is an expense or
// an income, so its fallback matters as much as its matches.
func TestParseTransactionType(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{
			name: "purchase",
			body: "MiBanco: Compraste COP16.000,00 en PRIME VIDEO DL con tu T.Deb *1234",
			want: "Compraste",
		},
		{
			name: "payment",
			body: "MiBanco: Pagaste $50.000,00 a CLARO desde tu producto *1234",
			want: "Pagaste",
		},
		{
			name: "transfer out",
			body: "MiBanco: Transferiste $100.000,00 desde tu cuenta *1234",
			want: "Transferiste",
		},
		{
			name: "transfer in",
			body: "MiBanco: Recibiste una transferencia por $30.000,00 de JUAN",
			want: "Recibiste",
		},
		{
			name: "withdrawal",
			body: "MiBanco: Retiraste $200.000,00 en CAJERO de tu T.Deb **1234",
			want: "Retiraste",
		},
		{
			name: "extra whitespace after the colon",
			body: "MiBanco:   Compraste $1.000,00 en TIENDA",
			want: "Compraste",
		},
		{
			// The regex requires *some* issuer prefix before the verb, but not
			// any particular one. A body that uses the verb without a prefix
			// does not match — which is why a template change at the sender
			// surfaces here rather than as a parse error.
			name: "verb without an issuer prefix",
			body: "Compraste $16.000,00 en CARULLA",
			want: "No Especificada",
		},
		{
			name: "promotional email",
			body: "Conoce nuestros nuevos productos de ahorro",
			want: "No Especificada",
		},
		{
			name: "empty body",
			body: "",
			want: "No Especificada",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseTransactionType(tc.body); got != tc.want {
				t.Errorf("ParseTransactionType() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestParseTransactionType_IsIssuerAgnostic pins what makes this package
// reusable: the issuer name carries no meaning here. Any institution whose
// template puts its name before the verb parses the same way, so adding a
// second bank is a configuration change (INGESTION_FROM) and not a code change.
func TestParseTransactionType_IsIssuerAgnostic(t *testing.T) {
	for _, issuer := range []string{"MiBanco", "Davivienda", "Nequi", "BBVA"} {
		body := issuer + ": Compraste $16.000,00 en CARULLA con tu T.Deb *1234"
		if got := ParseTransactionType(body); got != "Compraste" {
			t.Errorf("issuer %q: got %q, want %q", issuer, got, "Compraste")
		}
	}
}
