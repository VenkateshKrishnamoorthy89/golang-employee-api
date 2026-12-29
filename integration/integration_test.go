//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/database"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/migrations"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/repository"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
	"github.com/google/uuid"
)

func disposableConfig(t *testing.T) config.Config {
	t.Helper()
	if os.Getenv("EMPLOYEE_API_INTEGRATION") != "disposable" {
		t.Skip("set EMPLOYEE_API_INTEGRATION=disposable only after configuring isolated test services")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Postgres.Name, "employee_api_test") ||
		os.Getenv("EMPLOYEE_API_TEST_REDIS_ADDR") != cfg.Redis.Address {
		t.Fatal("use a database named employee_api_test* and explicitly confirm the disposable Redis address")
	}
	return cfg
}

func TestPostgresMigrationsEmployeesAndAccounts(t *testing.T) {
	cfg := disposableConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := database.ConnectPostgres(ctx, cfg.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrations.Apply(ctx, db); err != nil || applied != 0 {
		t.Fatal("migration replay was not a no-op")
	}

	suffix := uuid.NewString()[:8]
	department := "integration-" + suffix
	employees := repository.NewEmployeeRepository(db)
	first, err := employees.Create(ctx, models.Employee{Name: "A", Department: department, Salary: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer employees.Delete(ctx, first.ID)
	second, err := employees.Create(ctx, models.Employee{Name: "B", Department: department, Salary: 200})
	if err != nil {
		t.Fatal(err)
	}
	defer employees.Delete(ctx, second.ID)
	page, err := employees.List(ctx, models.EmployeeQuery{Page: 1, Limit: 1, Department: department, Sort: "salary", Order: "desc"})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != second.ID {
		t.Fatal("filtered, sorted page did not match stored employees")
	}
	page, err = employees.List(ctx, models.EmployeeQuery{Page: 3, Limit: 1, Department: department, Sort: "salary", Order: "desc"})
	if err != nil || page.Total != 2 || len(page.Items) != 0 {
		t.Fatal("empty page lost the filtered total")
	}
	first.Salary = 300
	if _, err := employees.Update(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got, err := employees.Get(ctx, first.ID); err != nil || got != first {
		t.Fatal("updated employee did not round-trip")
	}
	if err := employees.Delete(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := employees.Get(ctx, second.ID); !errors.Is(err, models.ErrNotFound) {
		t.Fatal("deleted employee remained readable")
	}

	users := repository.NewUserRepository(db)
	auth := service.NewAuthService(cfg.JWT, users, nil)
	credentials := models.Credentials{Username: "integration_" + suffix, Password: "test-only-password"}
	user, err := auth.Register(ctx, credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, "DELETE FROM public.users WHERE username=$1", user.Username)
	if got, err := users.Get(ctx, user.Username); err != nil ||
		got.Role != models.RoleUser || !got.Active || got.PasswordHash == credentials.Password || len(got.PasswordHash) != 60 {
		t.Fatal("registered account was not stored with a bcrypt hash and ordinary role")
	}
	credentials.Username = strings.ToUpper(credentials.Username)
	if _, err := auth.Register(ctx, credentials); !errors.Is(err, models.ErrConflict) {
		t.Fatal("canonical duplicate username was accepted")
	}
}

func TestRedisRotationAndCache(t *testing.T) {
	cfg := disposableConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := database.ConnectRedis(ctx, cfg.Redis)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	sessions := repository.NewRefreshSessions(client)
	old := uuid.NewString()
	if err := sessions.Start(ctx, old, time.Minute); err != nil {
		t.Fatal(err)
	}
	defer sessions.Revoke(ctx, old)

	var winners atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replacement := uuid.NewString()
			<-start
			rotated, err := sessions.Rotate(ctx, old, replacement, time.Minute)
			if err != nil {
				t.Error(err)
			}
			if rotated {
				winners.Add(1)
				defer sessions.Revoke(ctx, replacement)
			}
		}()
	}
	close(start)
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatal("Redis did not allow exactly one rotation")
	}

	retry := uuid.NewString()
	existing := uuid.NewString()
	for _, id := range []string{retry, existing} {
		if err := sessions.Start(ctx, id, time.Minute); err != nil {
			t.Fatal(err)
		}
		defer sessions.Revoke(ctx, id)
	}
	if rotated, err := sessions.Rotate(ctx, retry, existing, time.Minute); err == nil || rotated {
		t.Fatal("rotation unexpectedly overwrote the existing replacement")
	}
	newID := uuid.NewString()
	defer sessions.Revoke(ctx, newID)
	if rotated, err := sessions.Rotate(ctx, retry, newID, time.Minute); err != nil || !rotated {
		t.Fatal("failed replacement write consumed the original session")
	}

	cache := repository.NewEmployeeCache(client)
	generation, err := cache.Generation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	key := "employee-api:test:" + uuid.NewString()
	if err := cache.Set(ctx, key, []byte("cached"), time.Minute); err != nil {
		t.Fatal(err)
	}
	defer client.Del(ctx, key)
	if data, err := cache.Get(ctx, key); err != nil || string(data) != "cached" {
		t.Fatal("could not read cache entry")
	}
	if err := cache.Invalidate(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err := cache.Generation(ctx); err != nil || current == generation {
		t.Fatal("cache invalidation did not change generation")
	}
}
