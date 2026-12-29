package ingestion_test

import (
	"testing"

	"github.com/jscodelab/mybasics-expenses/internal/ingestion"
)

var parserTestCases = []struct {
	name       string
	body       string
	wantAmount float64
	wantDesc   string
	wantDate   string // YYYY-MM-DD
	wantHour   string // HH:MM:00
}{
	{
		name: "COP amount, digital service, Pattern B (time before date)",
		body: "¡Listo!Todo salió bien con tus movimientosBancolombia: Compraste COP16.000,00 en\r\n" +
			"PRIME VIDEO DL, el 18:06 a las 08/02/2026. Esta compra esta asociada a T.Cred\r\n*3801.",
		wantAmount: 16000.00,
		wantDesc:   "PRIME VIDEO DL",
		wantDate:   "2026-02-08",
		wantHour:   "18:06:00",
	},
	{
		name: "$ amount, supermarket, debit card, Pattern A",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Compraste $118.324,00\r\n" +
			"en CARULLA CALLE 140 con tu T.Deb *6889, el 10/02/2026 a las 11:12.",
		wantAmount: 118324.00,
		wantDesc:   "CARULLA CALLE 140",
		wantDate:   "2026-02-10",
		wantHour:   "11:12:00",
	},
	{
		name: "COP amount, rideshare, credit card, Pattern A",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Compraste COP13.773,00\r\n" +
			"en UBER RIDES con tu T.Cred *7439, el 11/02/2026 a las 18:12.",
		wantAmount: 13773.00,
		wantDesc:   "UBER RIDES",
		wantDate:   "2026-02-11",
		wantHour:   "18:12:00",
	},
	{
		name: "$ amount, gas station, debit card, Pattern A",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Compraste $75.303,00 en\r\n" +
			"MOBIL EDS UNO con tu T.Deb *6889, el 14/02/2026 a las 13:23.",
		wantAmount: 75303.00,
		wantDesc:   "MOBIL EDS UNO",
		wantDate:   "2026-02-14",
		wantHour:   "13:23:00",
	},
	{
		name: "$ amount, multi-word description, debit card, Pattern A",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Compraste $211.744,00\r\n" +
			"en LA PLAZA DE ANDRES con tu T.Deb *6889, el 14/02/2026 a las 16:14.",
		wantAmount: 211744.00,
		wantDesc:   "LA PLAZA DE ANDRES",
		wantDate:   "2026-02-14",
		wantHour:   "16:14:00",
	},
	{
		name: "COP amount, streaming service, Pattern B (time before date)",
		body: "¡Listo!Todo salió bien con tus movimientosBancolombia: Compraste COP18.500,00 en\r\n" +
			"SPOTIFY, el 19:02 a las 14/02/2026. Esta compra esta asociada a T.Cred *3801.",
		wantAmount: 18500.00,
		wantDesc:   "SPOTIFY",
		wantDate:   "2026-02-14",
		wantHour:   "19:02:00",
	},
	{
		name: "$ amount, cinema, debit card, Pattern A",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Compraste $43.100,00 en\r\n" +
			"CINEMAS PALATINO con tu T.Deb *6889, el 14/02/2026 a las 19:47.",
		wantAmount: 43100.00,
		wantDesc:   "CINEMAS PALATINO",
		wantDate:   "2026-02-14",
		wantHour:   "19:47:00",
	},
	{
		name: "$ amount, incoming transfer, Pattern E",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Recibiste una\r\n" +
			"transferencia por $650,000 de LEILA ALBARRACIN en tu cuenta **9881, el\r\n" +
			"01/03/2026 a las 17:46.",
		wantAmount: 650000.00,
		wantDesc:   "LEILA ALBARRACIN",
		wantDate:   "2026-03-01",
		wantHour:   "17:46:00",
	},
	{
		name: "$ amount, ATM withdrawal, debit card double asterisk, Pattern F",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Retiraste $100.000,00\r\n" +
			"en CARULLCL140 de tu T.Deb **6889 el 08/03/2026 a las 15:16.",
		wantAmount: 100000.00,
		wantDesc:   "CARULLCL140",
		wantDate:   "2026-03-08",
		wantHour:   "15:16:00",
	},
	{
		name: "US amount format, bank transfer payment, Pattern G",
		body: "¡Listo!Todo salió bien con tus movimientosBancolombia: Pagaste $3,221,000.00 a\r\n" +
			"Banco Davivienda S.A. Zona P desde tu producto *9881 el 05/03/2026 11:43:26.",
		wantAmount: 3221000.00,
		wantDesc:   "Banco Davivienda S.A. Zona P",
		wantDate:   "2026-03-05",
		wantHour:   "11:43:26",
	},
	{
		name: "$ amount, outgoing account transfer, Pattern H",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Transferiste $980,000\r\n" +
			"desde tu cuenta *9881 a la cuenta *06800000888 el 30/03/2026 a las 11:35.",
		wantAmount: 980000.00,
		wantDesc:   "Transferencia a cuenta *06800000888",
		wantDate:   "2026-03-30",
		wantHour:   "11:35:00",
	},
	{
		name: "$ large amount, outgoing account transfer, Pattern H",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Transferiste $3,290,000\r\n" +
			"desde tu cuenta *9881 a la cuenta *009547670 el 30/03/2026 a las 11:39.",
		wantAmount: 3290000.00,
		wantDesc:   "Transferencia a cuenta *009547670",
		wantDate:   "2026-03-30",
		wantHour:   "11:39:00",
	},
	{
		name: "$ small amount, outgoing account transfer long account, Pattern H",
		body: "¡Listo! Todo salió bien con tus movimientos Bancolombia: Transferiste $200,000\r\n" +
			"desde tu cuenta *9881 a la cuenta *166370091489 el 30/03/2026 a las 11:34.",
		wantAmount: 200000.00,
		wantDesc:   "Transferencia a cuenta *166370091489",
		wantDate:   "2026-03-30",
		wantHour:   "11:34:00",
	},
}

func TestParseBancolombiaBody(t *testing.T) {
	for _, tc := range parserTestCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ingestion.ParseBancolombiaBody(tc.body)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Amount != tc.wantAmount {
				t.Errorf("amount: want %.2f, got %.2f", tc.wantAmount, got.Amount)
			}
			if got.Description != tc.wantDesc {
				t.Errorf("description: want %q, got %q", tc.wantDesc, got.Description)
			}
			if got.Date.Format("2006-01-02") != tc.wantDate {
				t.Errorf("date: want %s, got %s", tc.wantDate, got.Date.Format("2006-01-02"))
			}
			if got.Hour != tc.wantHour {
				t.Errorf("hour: want %s, got %s", tc.wantHour, got.Hour)
			}
		})
	}
}

func TestParseBancolombiaBody_Unrecognized(t *testing.T) {
	_, err := ingestion.ParseBancolombiaBody("Este es un correo genérico sin transacción.")
	if err == nil {
		t.Fatal("expected error for unrecognized body, got nil")
	}
}

// Patterns C and D had no coverage in the project this came from. C is a credit
// card payment; D carries the bank's own typo ("Tranferiste") and, like B, puts
// the time before the date.
func TestParseBancolombiaBody_PatternC_CreditCardPayment(t *testing.T) {
	body := "Bancolombia: Pagaste $120.000,00 en NETFLIX con tu T.Cred *4321, " +
		"el 15/07/2026 a las 10:30"

	got, err := ingestion.ParseBancolombiaBody(body)
	if err != nil {
		t.Fatalf("ParseBancolombiaBody returned error: %v", err)
	}
	if got.Amount != 120000 {
		t.Errorf("Amount = %v, want 120000", got.Amount)
	}
	if got.Description != "NETFLIX" {
		t.Errorf("Description = %q, want NETFLIX", got.Description)
	}
	if got.Date.Format("2006-01-02") != "2026-07-15" {
		t.Errorf("Date = %v, want 2026-07-15", got.Date)
	}
	if got.Hour != "10:30:00" {
		t.Errorf("Hour = %q, want 10:30:00", got.Hour)
	}
}

func TestParseBancolombiaBody_PatternD_TransferWithTheBanksTypo(t *testing.T) {
	// "Tranferiste" is misspelled by the bank, and the time comes before the date.
	body := "Bancolombia: Tranferiste $75.500,00 en NEQUI, el 14:05 a las 20/07/2026"

	got, err := ingestion.ParseBancolombiaBody(body)
	if err != nil {
		t.Fatalf("ParseBancolombiaBody returned error: %v", err)
	}
	if got.Amount != 75500 {
		t.Errorf("Amount = %v, want 75500", got.Amount)
	}
	if got.Description != "NEQUI" {
		t.Errorf("Description = %q, want NEQUI", got.Description)
	}
	if got.Date.Format("2006-01-02") != "2026-07-20" {
		t.Errorf("Date = %v, want the date despite the inverted order", got.Date)
	}
	if got.Hour != "14:05:00" {
		t.Errorf("Hour = %q, want 14:05:00", got.Hour)
	}
}

// An unparseable date must fail rather than silently become the zero time, which
// would land the movement in year 1.
func TestParseBancolombiaBody_RejectsAnImpossibleDate(t *testing.T) {
	body := "Bancolombia: Compraste $10.000,00 en TIENDA con tu T.Deb *1234, " +
		"el 45/13/2026 a las 10:30"

	if _, err := ingestion.ParseBancolombiaBody(body); err == nil {
		t.Fatal("expected an error for an impossible date")
	}
}
