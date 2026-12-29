package ingestion

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

//go:embed categorias.json
var defaultRulesJSON []byte

// Rule maps a merchant keyword to a category name.
type Rule struct {
	Keyword      string // matched case-insensitively against movement description
	CategoryName string // must match a category name in the DB
}

// CategoryResolver maps movement descriptions to category IDs using a
// keyword list. Rules are sorted longest-first so more specific keywords
// always win over partial matches (e.g. "CARULLCL140" beats "CARULLA").
type CategoryResolver struct {
	rules             []Rule
	categoryIDs       map[string]int64 // uppercase name → id
	defaultCategoryID int64
}

// rulesFile is the JSON schema for categorias.json.
type rulesFile struct {
	Rules []struct {
		Keyword  string `json:"keyword"`
		Category string `json:"category"`
	} `json:"rules"`
}

// DefaultRules returns the rules embedded at compile time from categorias.json.
// Use this in production — no filesystem dependency.
func DefaultRules() ([]Rule, error) {
	return parseRulesJSON(defaultRulesJSON, "categorias.json")
}

// ParseRulesFile reads rules from an external JSON file.
// Useful for overriding the defaults at runtime via INGESTION_RULES_FILE.
func ParseRulesFile(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading rules file %q: %w", path, err)
	}
	return parseRulesJSON(data, path)
}

// parseRulesJSON decodes a JSON rules payload with the shape:
//
//	{ "rules": [ { "keyword": "UBER", "category": "Transporte" }, ... ] }
//
// Entries with an empty keyword or category are skipped.
func parseRulesJSON(data []byte, source string) ([]Rule, error) {
	var rf rulesFile
	if err := json.Unmarshal(data, &rf); err != nil {
		return nil, fmt.Errorf("decoding rules from %q: %w", source, err)
	}

	rules := make([]Rule, 0, len(rf.Rules))
	for _, r := range rf.Rules {
		if strings.TrimSpace(r.Keyword) == "" || strings.TrimSpace(r.Category) == "" {
			continue
		}
		rules = append(rules, Rule{
			Keyword:      strings.TrimSpace(r.Keyword),
			CategoryName: strings.TrimSpace(r.Category),
		})
	}
	return rules, nil
}

// NewCategoryResolver creates a resolver from pre-parsed rules and a
// category name→id map. Rules are sorted longest-keyword-first so more
// specific patterns take precedence over shorter overlapping ones.
func NewCategoryResolver(rules []Rule, categoryIDs map[string]int64, defaultCategoryID int64) *CategoryResolver {
	sorted := make([]Rule, len(rules))
	copy(sorted, rules)
	sort.Slice(sorted, func(i, j int) bool {
		return len(sorted[i].Keyword) > len(sorted[j].Keyword)
	})

	normalized := make(map[string]int64, len(categoryIDs))
	for k, v := range categoryIDs {
		normalized[strings.ToUpper(k)] = v
	}

	return &CategoryResolver{
		rules:             sorted,
		categoryIDs:       normalized,
		defaultCategoryID: defaultCategoryID,
	}
}

// Resolve returns the category ID for the given movement description.
// Matching is case-insensitive. Returns defaultCategoryID if no rule
// matches or the matched category name is not in the DB.
func (cr *CategoryResolver) Resolve(description string) int64 {
	upper := strings.ToUpper(description)
	for _, r := range cr.rules {
		if strings.Contains(upper, strings.ToUpper(r.Keyword)) {
			if id, ok := cr.categoryIDs[strings.ToUpper(r.CategoryName)]; ok {
				return id
			}
		}
	}
	return cr.defaultCategoryID
}
