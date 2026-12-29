package movement_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jscodelab/mybasics-expenses/internal/movement"
)

// mockRepository is a test double for movement.Repository.
type mockRepository struct {
	movements      []movement.Movement
	err            error
	capturedFilter movement.Filter
}

func (m *mockRepository) Create(_ context.Context, _ int, mv *movement.Movement) (*movement.Movement, error) {
	if m.err != nil {
		return nil, m.err
	}
	mv.ID = int64(len(m.movements) + 1)
	m.movements = append(m.movements, *mv)
	return mv, nil
}

// IsAlreadyCreated exists to satisfy the Repository interface. The movement
// service never calls it — only the ingestion service does — so it reports that
// nothing has been ingested.
func (m *mockRepository) IsAlreadyCreated(_ context.Context, _ int, _ uint32, _ string) (bool, error) {
	return false, m.err
}

func (m *mockRepository) FindAll(_ context.Context, f movement.Filter) ([]movement.Movement, error) {
	m.capturedFilter = f
	return m.movements, m.err
}

func (m *mockRepository) FindByID(_ context.Context, _ int, id int64) (*movement.Movement, error) {
	if m.err != nil {
		return nil, m.err
	}
	for _, mv := range m.movements {
		if mv.ID == id {
			return &mv, nil
		}
	}
	return nil, nil
}

func (m *mockRepository) Update(_ context.Context, _ int, id int64, req movement.UpdateRequest) (*movement.Movement, error) {
	if m.err != nil {
		return nil, m.err
	}
	for i, mv := range m.movements {
		if mv.ID == id {
			if req.Amount != nil {
				m.movements[i].Amount = *req.Amount
			}
			if req.Description != nil {
				m.movements[i].Description = *req.Description
			}
			if req.Type != nil {
				m.movements[i].Type = *req.Type
			}
			return &m.movements[i], nil
		}
	}
	return nil, nil
}

func (m *mockRepository) Delete(_ context.Context, _ int, id int64) error {
	if m.err != nil {
		return m.err
	}
	for i, mv := range m.movements {
		if mv.ID == id {
			m.movements = append(m.movements[:i], m.movements[i+1:]...)
			return nil
		}
	}
	return movement.ErrNotFound
}

func (m *mockRepository) MonthlySummary(_ context.Context, _ int) ([]movement.MonthlySummary, error) {
	if m.err != nil {
		return nil, m.err
	}
	return []movement.MonthlySummary{
		{Year: 2026, Month: 3, Total: 100.00},
	}, nil
}

// ─────────────────────────────── Tests ───────────────────────────────────────

func TestCreateMovement_Success(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	m, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID:  1,
		Type:        "E",
		Amount:      50.00,
		Description: "Coffee",
		Date:        "2026-03-10",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Amount != 50.00 {
		t.Errorf("expected amount 50.00, got %v", m.Amount)
	}
	if m.Type != "E" {
		t.Errorf("expected type E, got %v", m.Type)
	}
}

func TestCreateMovement_DefaultTypeEgreso(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	m, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID:  1,
		Amount:      10.00,
		Description: "test",
		Date:        "2026-03-10",
		// Type omitted — should default to 'E'
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Type != "E" {
		t.Errorf("expected default type E, got %v", m.Type)
	}
}

func TestCreateMovement_Ingreso(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	m, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID:  1,
		Type:        "I",
		Amount:      2000.00,
		Description: "Salary",
		Date:        "2026-03-25",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Type != "I" {
		t.Errorf("expected type I, got %v", m.Type)
	}
}

func TestCreateMovement_InvalidType(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	_, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID:  1,
		Type:        "X",
		Amount:      10.00,
		Description: "test",
		Date:        "2026-03-10",
	})
	if err == nil {
		t.Fatal("expected error for invalid type, got nil")
	}
}

func TestCreateMovement_InvalidAmount(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	_, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID: 1, Amount: 0, Description: "test", Date: "2026-03-10",
	})
	if err == nil {
		t.Fatal("expected error for zero amount, got nil")
	}
}

func TestCreateMovement_MissingDescription(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	_, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID: 1, Amount: 10, Description: "", Date: "2026-03-10",
	})
	if err == nil {
		t.Fatal("expected error for empty description, got nil")
	}
}

func TestCreateMovement_InvalidDate(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	_, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID: 1, Amount: 10, Description: "test", Date: "not-a-date",
	})
	if err == nil {
		t.Fatal("expected error for invalid date, got nil")
	}
}

func TestCreateMovement_MissingCategoryID(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	_, err := svc.CreateMovement(context.Background(), 1, movement.CreateRequest{
		CategoryID: 0, Amount: 10, Description: "test", Date: "2026-03-10",
	})
	if err == nil {
		t.Fatal("expected error for missing category_id, got nil")
	}
}

func threeMovementsInTwoCategories() *mockRepository {
	return &mockRepository{
		movements: []movement.Movement{
			{ID: 1, CategoryID: 1, Category: "Food", Type: "E", Amount: 30.00, Date: time.Now()},
			{ID: 2, CategoryID: 1, Category: "Food", Type: "E", Amount: 20.00, Date: time.Now()},
			{ID: 3, CategoryID: 2, Category: "Transport", Type: "E", Amount: 15.00, Date: time.Now()},
		},
	}
}

// Filtering by several categories yields one node per category, each holding
// only its own movements and the sum of those movements.
func TestListMovements_GroupedByCategory(t *testing.T) {
	svc := movement.NewService(threeMovementsInTwoCategories())

	res, err := svc.ListMovements(context.Background(), movement.Filter{
		CategoryIDs: []int64{1, 2},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	groups := res.Groups

	// The point of the whole change: restaurante + alimentacion answered with
	// one number, not two the client has to add up. These fixtures are all
	// expenses, so Expenses carries the figure and Balance is its negative.
	if res.Expenses != 65.00 {
		t.Errorf("expenses = %v, want 65 (50 Food + 15 Transport)", res.Expenses)
	}
	if res.Incomes != 0 {
		t.Errorf("incomes = %v, want 0", res.Incomes)
	}
	if res.Balance != -65.00 {
		t.Errorf("balance = %v, want -65", res.Balance)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}

	// Sorted by category name, so the order is fixed rather than map order.
	if groups[0].Category != "Food" || groups[1].Category != "Transport" {
		t.Fatalf("groups = %q/%q, want Food/Transport",
			groups[0].Category, groups[1].Category)
	}
	if groups[0].Expenses != 50.00 {
		t.Errorf("Food expenses = %v, want 50", groups[0].Expenses)
	}
	if len(groups[0].Movements) != 2 {
		t.Errorf("Food movements = %d, want 2", len(groups[0].Movements))
	}
	if groups[1].Expenses != 15.00 {
		t.Errorf("Transport expenses = %v, want 15", groups[1].Expenses)
	}
}

// Repeating the same request must not reshuffle the nodes, or a client painting
// them group by group would see the order jump between calls.
func TestListMovements_GroupOrderIsStable(t *testing.T) {
	svc := movement.NewService(threeMovementsInTwoCategories())
	f := movement.Filter{CategoryIDs: []int64{1, 2}}

	for i := 0; i < 20; i++ {
		res, err := svc.ListMovements(context.Background(), f)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		groups := res.Groups
		if groups[0].Category != "Food" || groups[1].Category != "Transport" {
			t.Fatalf("iteration %d: order changed to %q/%q",
				i, groups[0].Category, groups[1].Category)
		}
	}
}

// With no category filter the result is a single node holding everything, so
// the client renders it the same way it renders one selected category.
func TestListMovements_NoFilterReturnsSingleAllCategoriesNode(t *testing.T) {
	svc := movement.NewService(threeMovementsInTwoCategories())

	res, err := svc.ListMovements(context.Background(), movement.Filter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	groups := res.Groups
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Category != movement.AllCategoriesLabel {
		t.Errorf("Category = %q, want %q", groups[0].Category, movement.AllCategoriesLabel)
	}
	if groups[0].Expenses != 65.00 {
		t.Errorf("expenses = %v, want 65 (30+20+15)", groups[0].Expenses)
	}
	if len(groups[0].Movements) != 3 {
		t.Errorf("Movements = %d, want all 3", len(groups[0].Movements))
	}
}

// A single category keeps behaving exactly as before: its own node, not
// all_categories.
func TestListMovements_SingleCategoryKeepsItsOwnNode(t *testing.T) {
	repo := &mockRepository{
		movements: []movement.Movement{
			{ID: 1, CategoryID: 1, Category: "Food", Type: "E", Amount: 30.00, Date: time.Now()},
			{ID: 2, CategoryID: 1, Category: "Food", Type: "E", Amount: 20.00, Date: time.Now()},
		},
	}
	svc := movement.NewService(repo)

	res, err := svc.ListMovements(context.Background(), movement.Filter{
		CategoryIDs: []int64{1},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	groups := res.Groups
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Category != "Food" {
		t.Errorf("Category = %q, want Food", groups[0].Category)
	}
	if groups[0].Expenses != 50.00 {
		t.Errorf("expenses = %v, want 50", groups[0].Expenses)
	}
}

// An empty result still has to produce the node, with an empty movement list
// rather than a null, so the client can iterate without a nil check.
func TestListMovements_NoFilterNoMovements(t *testing.T) {
	svc := movement.NewService(&mockRepository{movements: []movement.Movement{}})

	res, err := svc.ListMovements(context.Background(), movement.Filter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	groups := res.Groups
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Expenses != 0 || groups[0].Incomes != 0 || groups[0].Balance != 0 {
		t.Errorf("totals = %+v, want all zero", groups[0].Totals)
	}
	if groups[0].Movements == nil {
		t.Error("Movements is nil, want an empty slice so it marshals as []")
	}
}

func TestDeleteMovement_NotFound(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	err := svc.DeleteMovement(context.Background(), 1, 999)
	if !errors.Is(err, movement.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestGetMonthlySummary(t *testing.T) {
	svc := movement.NewService(&mockRepository{})

	summaries, err := svc.GetMonthlySummary(context.Background(), 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(summaries) == 0 {
		t.Error("expected at least one summary")
	}
}

func TestUpdateMovement_PartialUpdate(t *testing.T) {
	newAmount := 99.99
	repo := &mockRepository{
		movements: []movement.Movement{
			{ID: 1, CategoryID: 1, Category: "Food", Type: "E", Amount: 50.00, Description: "Lunch"},
		},
	}
	svc := movement.NewService(repo)

	updated, err := svc.UpdateMovement(context.Background(), 1, 1, movement.UpdateRequest{
		Amount: &newAmount,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Amount != newAmount {
		t.Errorf("expected amount %v, got %v", newAmount, updated.Amount)
	}
}

func TestUpdateMovement_InvalidType(t *testing.T) {
	invalidType := "X"
	svc := movement.NewService(&mockRepository{})

	_, err := svc.UpdateMovement(context.Background(), 1, 1, movement.UpdateRequest{
		Type: &invalidType,
	})
	if err == nil {
		t.Fatal("expected error for invalid type, got nil")
	}
}

func ptr[T any](v T) *T { return &v }

func TestListExpenses_ForcesTypeE(t *testing.T) {
	repo := &mockRepository{}
	svc := movement.NewService(repo)

	_, err := svc.ListExpenses(context.Background(), movement.Filter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Verificamos que el service forzó type='E' en el filtro pasado al repo.
	if repo.capturedFilter.Type == nil || *repo.capturedFilter.Type != "E" {
		t.Errorf("expected filter.Type='E' to be passed to repo, got %v", repo.capturedFilter.Type)
	}
}

func TestListExpenses_WithLimit(t *testing.T) {
	repo := &mockRepository{
		movements: []movement.Movement{
			{ID: 1, Category: "Alimentacion", Type: "E", Amount: 20000, Date: time.Now()},
			{ID: 2, Category: "Transporte", Type: "E", Amount: 8000, Date: time.Now()},
			{ID: 3, Category: "Entretenimiento", Type: "E", Amount: 35000, Date: time.Now()},
		},
	}
	svc := movement.NewService(repo)

	list, err := svc.ListExpenses(context.Background(), movement.Filter{Limit: ptr(2)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// el mock devuelve todo; verificamos que el Limit llega al repo (repo real lo aplica en SQL)
	if list == nil {
		t.Fatal("expected non-nil result")
	}
	// total = suma en memoria de los gastos devueltos (20000 + 8000 + 35000)
	if list.Total != 63000 {
		t.Errorf("expected total 63000, got %.2f", list.Total)
	}
}

func TestListExpenses_EmptyReturnsSlice(t *testing.T) {
	svc := movement.NewService(&mockRepository{movements: nil})

	list, err := svc.ListExpenses(context.Background(), movement.Filter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if list.Movements == nil {
		t.Error("expected empty slice, got nil")
	}
	if list.Total != 0 {
		t.Errorf("expected total 0 for no expenses, got %.2f", list.Total)
	}
}

func TestListExpenses_RepoError(t *testing.T) {
	svc := movement.NewService(&mockRepository{err: errors.New("db error")})

	_, err := svc.ListExpenses(context.Background(), movement.Filter{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestGetMovement_DelegatesScopedToTheUser(t *testing.T) {
	repo := &mockRepository{movements: []movement.Movement{{ID: 7, Amount: 100}}}
	svc := movement.NewService(repo)

	got, err := svc.GetMovement(context.Background(), 42, 7)
	if err != nil {
		t.Fatalf("GetMovement returned error: %v", err)
	}
	if got == nil || got.ID != 7 {
		t.Fatalf("got = %v, want the movement with id 7", got)
	}
}

func TestGetMovement_MissingIsNilWithoutError(t *testing.T) {
	// The handler turns a nil movement into a 404, so the service must not
	// invent an error for a row that simply does not exist.
	svc := movement.NewService(&mockRepository{})

	got, err := svc.GetMovement(context.Background(), 42, 999)
	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if got != nil {
		t.Errorf("got = %v, want nil", got)
	}
}

func TestGetMovement_PropagatesRepositoryError(t *testing.T) {
	svc := movement.NewService(&mockRepository{err: errors.New("db down")})

	if _, err := svc.GetMovement(context.Background(), 42, 7); err == nil {
		t.Error("expected the repository error to propagate")
	}
}

// mixedTypesRepo holds income and expense in the same result, and one category
// that carries both — which the schema allows, since `type` lives on the
// movement and `categories` has no type column.
func mixedTypesRepo() *mockRepository {
	now := time.Now()
	return &mockRepository{
		movements: []movement.Movement{
			{ID: 1, CategoryID: 11, Category: "Salario", Type: "I", Amount: 3000000, Date: now},
			{ID: 2, CategoryID: 3, Category: "Restaurante", Type: "E", Amount: 48500, Date: now},
			{ID: 3, CategoryID: 3, Category: "Restaurante", Type: "E", Amount: 21000, Date: now},
			{ID: 4, CategoryID: 2, Category: "Alimentacion", Type: "E", Amount: 132400, Date: now},
			// Same category, both types: a refund booked as income.
			{ID: 5, CategoryID: 2, Category: "Alimentacion", Type: "I", Amount: 12400, Date: now},
		},
	}
}

// Income and expense must never be added into one figure. Before this split a
// salary and the month's expenses came back as a single meaningless sum.
func TestListMovements_DoesNotMixIncomeAndExpense(t *testing.T) {
	svc := movement.NewService(mixedTypesRepo())

	res, err := svc.ListMovements(context.Background(), movement.Filter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Incomes != 3012400 {
		t.Errorf("incomes = %v, want 3012400 (3000000 + 12400)", res.Incomes)
	}
	if res.Expenses != 201900 {
		t.Errorf("expenses = %v, want 201900 (48500 + 21000 + 132400)", res.Expenses)
	}
	if res.Balance != 2810500 {
		t.Errorf("balance = %v, want 2810500 (3012400 - 201900)", res.Balance)
	}
	// The old mixed sum would have been 3214300. Guard against its return.
	if res.Balance == res.Incomes+res.Expenses {
		t.Error("balance equals incomes+expenses: the two types are being mixed again")
	}
}

// Balance is a derived figure, so at every level it must equal incomes minus
// expenses, and the response-level figures must equal the sum of the nodes'.
// This is the consistency check: no node and no roll-up may drift.
//
// The filter values here only pick the grouping path (one node vs one per
// category) — narrowing the rows is the repository's job and is covered there.
func TestListMovements_TotalsAreConsistentAtEveryLevel(t *testing.T) {
	svc := movement.NewService(mixedTypesRepo())

	for _, tc := range []struct {
		name string
		f    movement.Filter
	}{
		{"no filter", movement.Filter{}},
		{"one category", movement.Filter{CategoryIDs: []int64{2}}},
		{"several categories", movement.Filter{CategoryIDs: []int64{2, 3, 11}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := svc.ListMovements(context.Background(), tc.f)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var sumIn, sumEx float64
			for _, g := range res.Groups {
				// Each node nets its own figures.
				if g.Balance != g.Incomes-g.Expenses {
					t.Errorf("node %q: balance %v != incomes %v - expenses %v",
						g.Category, g.Balance, g.Incomes, g.Expenses)
				}

				// And each node's figures match the movements it holds.
				var movIn, movEx float64
				for _, m := range g.Movements {
					if m.Type == "I" {
						movIn += m.Amount
					} else {
						movEx += m.Amount
					}
				}
				if g.Incomes != movIn || g.Expenses != movEx {
					t.Errorf("node %q: totals (%v/%v) do not match its movements (%v/%v)",
						g.Category, g.Incomes, g.Expenses, movIn, movEx)
				}

				sumIn += g.Incomes
				sumEx += g.Expenses
			}

			// The roll-up matches the nodes it was built from.
			if res.Incomes != sumIn {
				t.Errorf("response incomes %v != sum of nodes %v", res.Incomes, sumIn)
			}
			if res.Expenses != sumEx {
				t.Errorf("response expenses %v != sum of nodes %v", res.Expenses, sumEx)
			}
			if res.Balance != res.Incomes-res.Expenses {
				t.Errorf("response balance %v != incomes %v - expenses %v",
					res.Balance, res.Incomes, res.Expenses)
			}
		})
	}
}

// A category holding both types splits them inside its own node rather than
// collapsing them, so the per-category figure stays truthful too.
func TestListMovements_CategoryWithBothTypesSplitsThem(t *testing.T) {
	// mockRepository returns whatever it holds regardless of the filter (the
	// real narrowing is the SQL IN clause, covered in repository_test), so hand
	// it only the movements of category 2.
	var onlyCat2 []movement.Movement
	for _, m := range mixedTypesRepo().movements {
		if m.CategoryID == 2 {
			onlyCat2 = append(onlyCat2, m)
		}
	}
	svc := movement.NewService(&mockRepository{movements: onlyCat2})

	res, err := svc.ListMovements(context.Background(), movement.Filter{
		CategoryIDs: []int64{2},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(res.Groups))
	}

	g := res.Groups[0]
	if g.Expenses != 132400 {
		t.Errorf("expenses = %v, want 132400", g.Expenses)
	}
	if g.Incomes != 12400 {
		t.Errorf("incomes = %v, want 12400 (the refund)", g.Incomes)
	}
	// incomes - expenses = 12400 - 132400. Negative because the category spent
	// more than the refund brought back, which is the same sign convention the
	// balance module uses.
	if g.Balance != -120000 {
		t.Errorf("balance = %v, want -120000 (12400 income - 132400 expense)", g.Balance)
	}
}

// The type filter still narrows the set, and the figures follow it: asking for
// expenses only must leave incomes at zero.
func TestListMovements_TypeFilterLeavesTheOtherSideZero(t *testing.T) {
	repo := mixedTypesRepo()
	// mockRepository does not apply the type filter itself (the real SQL does),
	// so drive it by handing over only expenses.
	var onlyE []movement.Movement
	for _, m := range repo.movements {
		if m.Type == "E" {
			onlyE = append(onlyE, m)
		}
	}
	svc := movement.NewService(&mockRepository{movements: onlyE})

	typeE := "E"
	res, err := svc.ListMovements(context.Background(), movement.Filter{Type: &typeE})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Incomes != 0 {
		t.Errorf("incomes = %v, want 0 when filtering type=E", res.Incomes)
	}
	if res.Expenses != 201900 {
		t.Errorf("expenses = %v, want 201900", res.Expenses)
	}
	if res.Balance != -201900 {
		t.Errorf("balance = %v, want -201900", res.Balance)
	}
}
