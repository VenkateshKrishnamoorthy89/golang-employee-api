package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

const (
	employeeCacheTTL     = time.Minute
	employeeCacheTimeout = 250 * time.Millisecond
)

type EmployeeStore interface {
	List(context.Context, models.EmployeeQuery) (models.EmployeePage, error)
	Get(context.Context, int) (models.Employee, error)
	Create(context.Context, models.Employee) (models.Employee, error)
	Update(context.Context, models.Employee) (models.Employee, error)
	Delete(context.Context, int) error
}

type employeeCache interface {
	Generation(context.Context) (string, error)
	Get(context.Context, string) ([]byte, error)
	Set(context.Context, string, []byte, time.Duration) error
	Invalidate(context.Context) error
}

type EmployeeService struct {
	store EmployeeStore
	cache employeeCache
}

func NewEmployeeService(store EmployeeStore, cache employeeCache) *EmployeeService {
	return &EmployeeService{store: store, cache: cache}
}

func (s *EmployeeService) List(ctx context.Context, query models.EmployeeQuery) (models.EmployeePage, error) {
	query.Department = strings.TrimSpace(query.Department)
	if query.Page < 1 || query.Page > 10000 || query.Limit < 1 || query.Limit > 100 ||
		utf8.RuneCountInString(query.Department) > 80 || strings.ContainsFunc(query.Department, unicode.IsControl) {
		return models.EmployeePage{}, fmt.Errorf("%w: page must be 1–10000, limit 1–100 and department at most 80 characters", models.ErrInvalidInput)
	}
	switch query.Sort {
	case "id", "name", "department", "salary":
	default:
		return models.EmployeePage{}, fmt.Errorf("%w: sort must be id, name, department or salary", models.ErrInvalidInput)
	}
	if query.Order != "asc" && query.Order != "desc" {
		return models.EmployeePage{}, fmt.Errorf("%w: order must be asc or desc", models.ErrInvalidInput)
	}

	key := ""
	if s.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, employeeCacheTimeout)
		generation, err := s.cache.Generation(cacheCtx)
		if err == nil {
			filter := sha256.Sum256([]byte(query.Department))
			key = fmt.Sprintf("employee-api:employees:%s:%d:%d:%s:%s:%x",
				generation, query.Page, query.Limit, query.Sort, query.Order, filter)
			data, err := s.cache.Get(cacheCtx, key)
			var page models.EmployeePage
			if err == nil && data != nil && json.Unmarshal(data, &page) == nil &&
				page.Items != nil && page.Page == query.Page && page.Limit == query.Limit && page.Total >= 0 {
				cancel()
				return page, nil
			}
		}
		cancel()
	}

	page, err := s.store.List(ctx, query)
	if err != nil {
		return page, err
	}
	if key != "" {
		if data, err := json.Marshal(page); err == nil {
			cacheCtx, cancel := context.WithTimeout(ctx, employeeCacheTimeout)
			defer cancel()
			_ = s.cache.Set(cacheCtx, key, data, employeeCacheTTL)
		}
	}
	return page, nil
}

func (s *EmployeeService) Get(ctx context.Context, id int) (models.Employee, error) {
	return s.store.Get(ctx, id)
}

func (s *EmployeeService) Create(ctx context.Context, input models.EmployeeInput) (models.Employee, error) {
	employee, err := employeeFromInput(0, input)
	if err != nil {
		return models.Employee{}, err
	}
	created, err := s.store.Create(ctx, employee)
	if err == nil {
		s.invalidate(ctx)
	}
	return created, err
}

func (s *EmployeeService) Update(ctx context.Context, id int, input models.EmployeeInput) (models.Employee, error) {
	employee, err := employeeFromInput(id, input)
	if err != nil {
		return models.Employee{}, err
	}
	updated, err := s.store.Update(ctx, employee)
	if err == nil {
		s.invalidate(ctx)
	}
	return updated, err
}

func (s *EmployeeService) Delete(ctx context.Context, id int) error {
	if err := s.store.Delete(ctx, id); err != nil {
		return err
	}
	s.invalidate(ctx)
	return nil
}

func (s *EmployeeService) invalidate(ctx context.Context) {
	if s.cache == nil {
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, employeeCacheTimeout)
	defer cancel()
	if err := s.cache.Invalidate(cacheCtx); err != nil {
		slog.WarnContext(ctx, "employee cache invalidation failed")
	}
}

func employeeFromInput(id int, input models.EmployeeInput) (models.Employee, error) {
	name := strings.TrimSpace(input.Name)
	department := strings.TrimSpace(input.Department)
	if name == "" || utf8.RuneCountInString(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		return models.Employee{}, fmt.Errorf("%w: name must be 1–120 characters without control characters", models.ErrInvalidInput)
	}
	if department == "" || utf8.RuneCountInString(department) > 80 || strings.ContainsFunc(department, unicode.IsControl) {
		return models.Employee{}, fmt.Errorf("%w: department must be 1–80 characters without control characters", models.ErrInvalidInput)
	}
	if input.Salary == nil || *input.Salary < 0 || *input.Salary > math.MaxInt32 {
		return models.Employee{}, fmt.Errorf("%w: salary must be an integer from 0 to 2147483647", models.ErrInvalidInput)
	}
	return models.Employee{ID: id, Name: name, Department: department, Salary: *input.Salary}, nil
}
