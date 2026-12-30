package ingestion_test

import (
	"testing"

	"github.com/jscodelab/mybasics-expenses/internal/ingestion"
)

// testCategoryIDs are the fake DB IDs used across all resolver tests.
var testCategoryIDs = map[string]int64{
	"Retiro":        1,
	"Alimentacion":  2,
	"Cafeteria":     3,
	"Transporte":    4,
	"Entrenimiento": 5,
	"Educacion":     6,
	"Salud":         7,
	"Restaurante":   8,
	"Arriendo":      9,
}

const defaultID int64 = 99

// testRules mirrors the real categorias.md entries used in the test cases below.
var testRules = []ingestion.Rule{
	{Keyword: "CARULLCL140", CategoryName: "Retiro"},
	{Keyword: "CARUCL140_2", CategoryName: "Retiro"},
	{Keyword: "AUTOEXICOU3", CategoryName: "Retiro"},
	{Keyword: "CARULLA", CategoryName: "Alimentacion"},
	{Keyword: "JUMBO", CategoryName: "Alimentacion"},
	{Keyword: "EXITO", CategoryName: "Alimentacion"},
	{Keyword: "RAPPI", CategoryName: "Alimentacion"},
	{Keyword: "OXXO", CategoryName: "Cafeteria"},
	{Keyword: "JUAN VALDEZ", CategoryName: "Cafeteria"},
	{Keyword: "UBER", CategoryName: "Transporte"},
	{Keyword: "PRIME VIDEO DL", CategoryName: "Entrenimiento"},
	{Keyword: "AMAZON PRIME", CategoryName: "Entrenimiento"},
	{Keyword: "PRIME", CategoryName: "Entrenimiento"},
	{Keyword: "SPOTIFY", CategoryName: "Entrenimiento"},
	{Keyword: "COURSERA", CategoryName: "Educacion"},
	{Keyword: "CLAUDE.AI", CategoryName: "Educacion"},
	{Keyword: "Udemy", CategoryName: "Educacion"},
	{Keyword: "CRUZ VERDE", CategoryName: "Salud"},
	{Keyword: "LA PLAZA DE ANDRES", CategoryName: "Restaurante"},
	{Keyword: "TORO BURGER", CategoryName: "Restaurante"},
	{Keyword: "ARCHIES", CategoryName: "Restaurante"},
	{Keyword: "Banco Davivienda", CategoryName: "Arriendo"},
}

func newTestResolver() *ingestion.CategoryResolver {
	return ingestion.NewCategoryResolver(testRules, testCategoryIDs, defaultID)
}

var resolveTestCases = []struct {
	name        string
	description string
	wantID      int64
}{
	// ── Retiro: specific keywords must win over CARULLA ──────────────────────
	{
		name:        "CARULLCL140 maps to Retiro, not Alimentacion",
		description: "CARULLCL140",
		wantID:      1,
	},
	{
		name:        "CARUCL140_2 maps to Retiro",
		description: "CARUCL140_2",
		wantID:      1,
	},
	{
		name:        "AUTOEXICOU3 maps to Retiro",
		description: "AUTOEXICOU3",
		wantID:      1,
	},

	// ── Alimentacion ─────────────────────────────────────────────────────────
	{
		name:        "CARULLA with extra text maps to Alimentacion",
		description: "CARULLA CALLE 140",
		wantID:      2,
	},
	{
		name:        "JUMBO maps to Alimentacion",
		description: "JUMBO NORTE",
		wantID:      2,
	},
	{
		name:        "EXITO maps to Alimentacion",
		description: "EXITO BULEVAR",
		wantID:      2,
	},
	{
		name:        "RAPPI maps to Alimentacion",
		description: "RAPPI EXPRESS",
		wantID:      2,
	},

	// ── Cafeteria ────────────────────────────────────────────────────────────
	{
		name:        "OXXO maps to Cafeteria",
		description: "OXXO TIENDA 42",
		wantID:      3,
	},
	{
		name:        "JUAN VALDEZ multi-word keyword maps to Cafeteria",
		description: "JUAN VALDEZ UNICENTRO",
		wantID:      3,
	},

	// ── Transporte ───────────────────────────────────────────────────────────
	{
		name:        "UBER RIDES maps to Transporte",
		description: "UBER RIDES",
		wantID:      4,
	},

	// ── Entrenimiento: longer keyword wins ───────────────────────────────────
	{
		name:        "PRIME VIDEO DL wins over PRIME",
		description: "PRIME VIDEO DL",
		wantID:      5,
	},
	{
		name:        "AMAZON PRIME wins over PRIME",
		description: "AMAZON PRIME",
		wantID:      5,
	},
	{
		name:        "PRIME alone maps to Entrenimiento",
		description: "PRIME",
		wantID:      5,
	},
	{
		name:        "SPOTIFY maps to Entrenimiento",
		description: "SPOTIFY",
		wantID:      5,
	},

	// ── Educacion ────────────────────────────────────────────────────────────
	{
		name:        "COURSERA maps to Educacion",
		description: "COURSERA",
		wantID:      6,
	},
	{
		name:        "CLAUDE.AI SUBSCRIPTI maps to Educacion",
		description: "CLAUDE.AI SUBSCRIPTI",
		wantID:      6,
	},
	{
		name:        "Udemy case-insensitive maps to Educacion",
		description: "udemy monthly",
		wantID:      6,
	},

	// ── Salud ────────────────────────────────────────────────────────────────
	{
		name:        "CRUZ VERDE maps to Salud",
		description: "CRUZ VERDE COUNTRY",
		wantID:      7,
	},

	// ── Restaurante ──────────────────────────────────────────────────────────
	{
		name:        "LA PLAZA DE ANDRES multi-word maps to Restaurante",
		description: "LA PLAZA DE ANDRES",
		wantID:      8,
	},
	{
		name:        "TORO BURGER maps to Restaurante",
		description: "TORO BURGER CHAPINERO",
		wantID:      8,
	},

	// ── Arriendo ─────────────────────────────────────────────────────────────
	{
		name:        "Banco Davivienda transfer maps to Arriendo",
		description: "Banco Davivienda S.A. Zona P",
		wantID:      9,
	},

	// ── Fallback ─────────────────────────────────────────────────────────────
	{
		name:        "unknown merchant returns defaultID",
		description: "MERCADO LIBRE",
		wantID:      defaultID,
	},
	{
		name:        "empty description returns defaultID",
		description: "",
		wantID:      defaultID,
	},
}

func TestCategoryResolver_Resolve(t *testing.T) {
	cr := newTestResolver()
	for _, tc := range resolveTestCases {
		t.Run(tc.name, func(t *testing.T) {
			got := cr.Resolve(tc.description)
			if got != tc.wantID {
				t.Errorf("Resolve(%q) = %d, want %d", tc.description, got, tc.wantID)
			}
		})
	}
}

func TestCategoryResolver_UnknownCategoryInRules(t *testing.T) {
	// Rule references a category that isn't in the DB map → falls back to default.
	rules := []ingestion.Rule{
		{Keyword: "NETFLIX", CategoryName: "CategoriaQueNoExiste"},
	}
	cr := ingestion.NewCategoryResolver(rules, map[string]int64{}, defaultID)
	if got := cr.Resolve("NETFLIX MONTHLY"); got != defaultID {
		t.Errorf("expected default %d, got %d", defaultID, got)
	}
}

func TestCategoryResolver_LongestKeywordWins(t *testing.T) {
	// Explicit ordering test: ensure longest match wins regardless of rule insertion order.
	rules := []ingestion.Rule{
		{Keyword: "CARULLA", CategoryName: "Alimentacion"}, // shorter, added first
		{Keyword: "CARULLCL140", CategoryName: "Retiro"},   // longer, added second
	}
	ids := map[string]int64{"Alimentacion": 2, "Retiro": 1}
	cr := ingestion.NewCategoryResolver(rules, ids, defaultID)

	if got := cr.Resolve("CARULLCL140"); got != 1 {
		t.Errorf("CARULLCL140 should resolve to Retiro (1), got %d", got)
	}
	if got := cr.Resolve("CARULLA NORTE"); got != 2 {
		t.Errorf("CARULLA NORTE should resolve to Alimentacion (2), got %d", got)
	}
}
