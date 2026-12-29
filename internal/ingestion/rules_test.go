package ingestion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The 44 rules ship compiled into the binary, so a malformed categorias.json
// breaks categorisation at runtime with no file to inspect. This is the test
// that keeps that file honest.
func TestDefaultRules_LoadsTheEmbeddedFile(t *testing.T) {
	rules, err := DefaultRules()
	if err != nil {
		t.Fatalf("DefaultRules returned error: %v", err)
	}
	if len(rules) == 0 {
		t.Fatal("no rules were loaded from the embedded file")
	}

	for _, r := range rules {
		if strings.TrimSpace(r.Keyword) == "" {
			t.Errorf("rule %+v has an empty keyword", r)
		}
		if strings.TrimSpace(r.CategoryName) == "" {
			t.Errorf("rule %+v has an empty category", r)
		}
	}
}

// A rule pointing at a category that does not exist in the database falls back
// to the default silently, which makes it dead weight. These are the names the
// migrations seed, so a rule naming anything else is a mistake worth catching
// here rather than discovering as a pile of "Otros gastos".
func TestDefaultRules_EveryCategoryExistsInTheSeededSet(t *testing.T) {
	seeded := map[string]bool{
		"Cafeteria": true, "Alimentacion": true, "Retiro": true, "Restaurante": true,
		"Compras varias": true, "Compra online": true, "Entrenimiento": true,
		"Salud": true, "Educacion": true, "Otros gastos": true, "Pago online": true,
		"Transporte": true, "Ropa": true, "Hogar": true, "Arriendo": true,
		"Compras Hogar": true, "Impuestos": true, "Donaciones/Ayudas": true,
		"Parqueadero": true, "Gasolina": true,
	}

	rules, err := DefaultRules()
	if err != nil {
		t.Fatalf("DefaultRules returned error: %v", err)
	}

	for _, r := range rules {
		if !seeded[r.CategoryName] {
			t.Errorf("rule %q points at category %q, which no migration seeds",
				r.Keyword, r.CategoryName)
		}
	}
}

func TestParseRulesFile_ReadsAnExternalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	content := `{"rules":[
		{"keyword":"UBER","category":"Transporte"},
		{"keyword":"  ","category":"Ignored"},
		{"keyword":"EXITO","category":"   "},
		{"keyword":"  CARULLA  ","category":"  Alimentacion  "}
	]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	rules, err := ParseRulesFile(path)
	if err != nil {
		t.Fatalf("ParseRulesFile returned error: %v", err)
	}

	// Entries with a blank keyword or category are dropped, and the rest are
	// trimmed.
	if len(rules) != 2 {
		t.Fatalf("got %d rules, want the two usable ones: %+v", len(rules), rules)
	}
	if rules[1].Keyword != "CARULLA" || rules[1].CategoryName != "Alimentacion" {
		t.Errorf("got %+v, want both fields trimmed", rules[1])
	}
}

func TestParseRulesFile_ReportsAMissingFile(t *testing.T) {
	_, err := ParseRulesFile(filepath.Join(t.TempDir(), "absent.json"))
	if err == nil {
		t.Fatal("expected an error for a file that does not exist")
	}
	if !strings.Contains(err.Error(), "reading rules file") {
		t.Errorf("err = %v, want it to name the operation", err)
	}
}

func TestParseRulesFile_ReportsMalformedJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}

	_, err := ParseRulesFile(path)
	if err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
	if !strings.Contains(err.Error(), "decoding rules") {
		t.Errorf("err = %v, want it to name the operation", err)
	}
}
