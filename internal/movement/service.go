package movement

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Service defines the business logic for movements. Every operation is scoped
// to a single user via userID (for lists, it travels inside Filter.UserID).
type Service interface {
	CreateMovement(ctx context.Context, userID int, req CreateRequest) (*Movement, error)
	ListMovements(ctx context.Context, f Filter) (*GroupedList, error)
	ListExpenses(ctx context.Context, f Filter) (*ExpenseList, error)
	GetMovement(ctx context.Context, userID int, id int64) (*Movement, error)
	UpdateMovement(ctx context.Context, userID int, id int64, req UpdateRequest) (*Movement, error)
	DeleteMovement(ctx context.Context, userID int, id int64) error
	GetMonthlySummary(ctx context.Context, userID int) ([]MonthlySummary, error)
}

type service struct {
	repo Repository
}

// NewService creates a new movement Service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) CreateMovement(ctx context.Context, userID int, req CreateRequest) (*Movement, error) {
	if req.Amount <= 0 {
		return nil, errors.New("amount must be greater than zero")
	}
	if req.Description == "" {
		return nil, errors.New("description is required")
	}
	if req.CategoryID == 0 {
		return nil, errors.New("category_id is required")
	}
	if req.Type == "" {
		req.Type = "E"
	}
	if req.Type != "I" && req.Type != "E" {
		return nil, errors.New("type must be 'I' (ingreso) or 'E' (egreso)")
	}

	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return nil, fmt.Errorf("invalid date format, expected YYYY-MM-DD: %w", err)
	}

	m := &Movement{
		CategoryID:  req.CategoryID,
		Type:        req.Type,
		Amount:      req.Amount,
		Description: req.Description,
		Date:        date,
	}
	if req.Hour != "" {
		m.Hour = &req.Hour
	}

	return s.repo.Create(ctx, userID, m)
}

func (s *service) ListMovements(ctx context.Context, f Filter) (*GroupedList, error) {
	movements, err := s.repo.FindAll(ctx, f)
	if err != nil {
		return nil, err
	}

	groups := s.groupMovements(f, movements)

	// The grand total is the sum of the nodes, which is the same as the sum of
	// every movement — computed from the nodes so the two can never disagree.
	out := &GroupedList{Groups: groups}
	for _, g := range groups {
		out.Total += g.Total
	}

	return out, nil
}

// groupMovements turns a flat result into the nodes a client paints. Without a
// category filter that is one node holding everything, so "all categories"
// renders the same way a single selected category does; with a filter it is one
// node per category, each carrying the sum of the movements inside it.
func (s *service) groupMovements(f Filter, movements []Movement) []GroupedByCategory {
	if len(f.CategoryIDs) == 0 {
		all := GroupedByCategory{
			Category:  AllCategoriesLabel,
			Movements: movements,
		}
		for _, m := range movements {
			all.Total += m.Amount
		}
		if all.Movements == nil {
			all.Movements = []Movement{}
		}
		return []GroupedByCategory{all}
	}

	groupMap := make(map[string]*GroupedByCategory)
	for _, m := range movements {
		g, ok := groupMap[m.Category]
		if !ok {
			g = &GroupedByCategory{Category: m.Category}
			groupMap[m.Category] = g
		}
		g.Movements = append(g.Movements, m)
		g.Total += m.Amount
	}

	result := make([]GroupedByCategory, 0, len(groupMap))
	for _, g := range groupMap {
		result = append(result, *g)
	}

	// Map iteration order is random, which would reshuffle the nodes between
	// identical requests and make a client's rendering jump around. Sort by
	// category name so the order is stable.
	slices.SortFunc(result, func(a, b GroupedByCategory) int {
		return strings.Compare(a.Category, b.Category)
	})

	return result
}

func (s *service) ListExpenses(ctx context.Context, f Filter) (*ExpenseList, error) {
	typeE := "E"
	f.Type = &typeE
	movements, err := s.repo.FindAll(ctx, f)
	if err != nil {
		return nil, err
	}
	if movements == nil {
		movements = []Movement{}
	}

	// Total of the expenses matching the filter — summed in memory from the same
	// list being returned, no extra query.
	var total float64
	for _, m := range movements {
		total += m.Amount
	}

	return &ExpenseList{Total: total, Movements: movements}, nil
}

func (s *service) GetMovement(ctx context.Context, userID int, id int64) (*Movement, error) {
	return s.repo.FindByID(ctx, userID, id)
}

func (s *service) UpdateMovement(ctx context.Context, userID int, id int64, req UpdateRequest) (*Movement, error) {
	if req.Type != nil && *req.Type != "I" && *req.Type != "E" {
		return nil, errors.New("type must be 'I' (ingreso) or 'E' (egreso)")
	}
	return s.repo.Update(ctx, userID, id, req)
}

func (s *service) DeleteMovement(ctx context.Context, userID int, id int64) error {
	return s.repo.Delete(ctx, userID, id)
}

func (s *service) GetMonthlySummary(ctx context.Context, userID int) ([]MonthlySummary, error) {
	return s.repo.MonthlySummary(ctx, userID)
}
