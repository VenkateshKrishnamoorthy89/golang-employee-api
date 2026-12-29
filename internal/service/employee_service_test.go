package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

func TestEmployeeCache(t *testing.T) {
	ctx := context.Background()
	store := &countingEmployees{}
	cache := &memoryCache{entries: map[string][]byte{}}
	employees := NewEmployeeService(store, cache)
	query := models.EmployeeQuery{Page: 1, Limit: 20, Sort: "id", Order: "asc"}
	list := func() {
		t.Helper()
		if _, err := employees.List(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	list()
	list()
	if store.reads != 1 || cache.ttl != time.Minute {
		t.Fatal("expected a cache fill and then a hit")
	}
	originalKey := cache.lastKey
	query.Department = "Support"
	list()
	if store.reads != 2 || originalKey == cache.lastKey {
		t.Fatal("filter did not vary the cache key")
	}
	cache.entries[cache.lastKey] = []byte("{")
	list()
	if store.reads != 3 {
		t.Fatal("malformed cache entry did not fall back to SQL")
	}
	salary := 0
	input := models.EmployeeInput{Name: "Example", Department: "Support", Salary: &salary}
	if _, err := employees.Create(ctx, input); err != nil {
		t.Fatal(err)
	}
	list()
	if store.reads != 4 {
		t.Fatal("create did not invalidate the list")
	}
	if _, err := employees.Update(ctx, 1, input); err != nil {
		t.Fatal(err)
	}
	list()
	if err := employees.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}
	list()
	if store.reads != 6 {
		t.Fatal("update or deletion did not invalidate the list")
	}
	cache.failed = true
	list()
	if store.reads != 7 || employees.Delete(ctx, 1) != nil {
		t.Fatal("cache failure should leave reads and committed writes usable")
	}
}

type countingEmployees struct {
	EmployeeStore
	reads int
}

func (s *countingEmployees) List(_ context.Context, query models.EmployeeQuery) (models.EmployeePage, error) {
	s.reads++
	return models.EmployeePage{Items: []models.Employee{}, Page: query.Page, Limit: query.Limit}, nil
}

func (*countingEmployees) Create(_ context.Context, e models.Employee) (models.Employee, error) {
	return e, nil
}

func (*countingEmployees) Update(_ context.Context, e models.Employee) (models.Employee, error) {
	return e, nil
}

func (*countingEmployees) Delete(context.Context, int) error { return nil }

type memoryCache struct {
	entries    map[string][]byte
	generation int
	lastKey    string
	ttl        time.Duration
	failed     bool
}

func (c *memoryCache) Generation(context.Context) (string, error) {
	if c.failed {
		return "", errors.New("cache unavailable")
	}
	return strconv.Itoa(c.generation), nil
}

func (c *memoryCache) Get(_ context.Context, key string) ([]byte, error) {
	return c.entries[key], nil
}

func (c *memoryCache) Set(_ context.Context, key string, body []byte, ttl time.Duration) error {
	c.entries[key], c.lastKey, c.ttl = body, key, ttl
	return nil
}

func (c *memoryCache) Invalidate(context.Context) error {
	if c.failed {
		return errors.New("cache unavailable")
	}
	c.generation++
	return nil
}
