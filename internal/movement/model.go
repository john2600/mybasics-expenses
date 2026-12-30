package movement

import "time"

// Movement represents a single financial movement (income or expense).
type Movement struct {
	ID          int64     `json:"id"`
	CategoryID  int64     `json:"category_id"`
	Category    string    `json:"category,omitempty"`
	Type        string    `json:"type"` // 'I' = ingreso, 'E' = egreso
	Amount      float64   `json:"amount"`
	Description string    `json:"description"`
	Date        time.Time `json:"date"`
	Hour        *string   `json:"hour,omitempty"` // format HH:MM:SS, optional
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	// MailUID and MailMessageID record the email a movement was ingested from.
	// Both are nil for the movements a user enters by hand. They are kept out of
	// the JSON on purpose: provenance is a storage concern that the dedup check
	// needs, and adding fields to a response every movement endpoint shares
	// would change the contract the frontend consumes for no benefit to it.
	MailUID       *uint32 `json:"-"`
	MailMessageID *string `json:"-"`
}

// CreateRequest is the payload for creating a new movement.
type CreateRequest struct {
	CategoryID  int64   `json:"category_id"`
	Type        string  `json:"type"` // 'I' or 'E'
	Amount      float64 `json:"amount"`
	Description string  `json:"description"`
	Date        string  `json:"date"` // Expected format: YYYY-MM-DD
	Hour        string  `json:"hour"` // Expected format: HH:MM or HH:MM:SS, optional
}

// UpdateRequest is the payload for partially updating a movement.
type UpdateRequest struct {
	CategoryID  *int64   `json:"category_id,omitempty"`
	Type        *string  `json:"type,omitempty"`
	Amount      *float64 `json:"amount,omitempty"`
	Description *string  `json:"description,omitempty"`
	Date        *string  `json:"date,omitempty"` // Expected format: YYYY-MM-DD
	Hour        *string  `json:"hour,omitempty"`
}

// Filter holds query parameters for listing movements.
type Filter struct {
	UserID int // owner scope; set by the handler, not from client input
	// CategoryIDs narrows the result to these categories. Empty means every
	// category; one or more produce an IN clause. Repeating ?category_id= in
	// the query string is what fills it.
	CategoryIDs []int64
	Type        *string
	DateFrom    *time.Time
	DateTo      *time.Time
	Limit       *int
}

// AllCategoriesLabel is the Category of the single group returned when no
// category filter was given. Listing without a filter is presented as one node
// holding everything rather than one node per category, so a client can paint
// the response group by group without special-casing the unfiltered request.
const AllCategoriesLabel = "all_categories"

// Totals splits a set of movements by type and nets them. Income ('I') and
// expense ('E') are never added together: a single figure covering both is
// meaningless, since the two move money in opposite directions. Balance is
// always Incomes - Expenses, the same definition and sign the balance module
// uses, so the two endpoints speak one vocabulary.
type Totals struct {
	Incomes  float64 `json:"incomes"`
	Expenses float64 `json:"expenses"`
	Balance  float64 `json:"balance"`
}

// add accumulates one movement into the right side and re-nets the balance, so
// Balance cannot drift out of step with the two figures it is derived from.
func (t *Totals) add(m Movement) {
	if m.Type == "I" {
		t.Incomes += m.Amount
	} else {
		t.Expenses += m.Amount
	}
	t.Balance = t.Incomes - t.Expenses
}

// addTotals folds one node's totals into an outer set, used to roll the groups
// up into the response-level figures.
func (t *Totals) addTotals(o Totals) {
	t.Incomes += o.Incomes
	t.Expenses += o.Expenses
	t.Balance = t.Incomes - t.Expenses
}

// GroupedList is what listing movements returns: the nodes a client paints one
// by one, plus the totals across all of them. The top-level figures are the sum
// of the nodes', so asking for restaurante and alimentacion answers "how much
// did these two cost together" in Expenses without the client adding anything up.
type GroupedList struct {
	Totals
	Groups []GroupedByCategory `json:"groups"`
}

// GroupedByCategory holds the movements of one category and their subtotals.
// A category is not intrinsically income or expense — the type lives on the
// movement, not on the category — so a node carries both figures even though in
// practice most categories only ever see one of them.
type GroupedByCategory struct {
	Category string `json:"category"`
	Totals
	Movements []Movement `json:"movements"`
}

// MonthlySummary holds the aggregated movement total per month.
type MonthlySummary struct {
	Year  int     `json:"year"`
	Month int     `json:"month"`
	Total float64 `json:"total"`
}

// ExpenseList is the flat expenses listing plus the total amount of the
// expenses matching the applied filter. The total is summed in memory from the
// same expenses being returned (no extra query). With no filter it is the total
// of all expenses.
type ExpenseList struct {
	Total     float64    `json:"total"`
	Movements []Movement `json:"movements"`
}
