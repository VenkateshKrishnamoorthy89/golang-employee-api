package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

const employeesPath = "/api/v1/employees"
const authPath = "/api/v1/auth"
const testPassword = "test-only-password"

func TestEmployeeCRUDAndPermissions(t *testing.T) {
	api, store := testRouter(t)
	ordinary := registerAndLogin(t, api)
	admin := login(t, api, "test_admin")
	payload := `{"name":"Example","department":"Support","salary":0}`

	for _, tc := range []struct {
		method, path, token string
		status              int
	}{
		{"GET", employeesPath, "", 401},
		{"GET", employeesPath, "invalid", 401},
		{"GET", employeesPath, ordinary.RefreshToken, 401},
		{"POST", employeesPath, ordinary.AccessToken, 403},
		{"PUT", employeesPath + "/1", ordinary.AccessToken, 403},
		{"DELETE", employeesPath + "/1", ordinary.AccessToken, 403},
		{"PATCH", employeesPath + "/1", admin.AccessToken, 405},
	} {
		response := request(api, tc.method, tc.path, tc.token, payload)
		assertStatus(t, response, tc.status)
		if tc.status == 405 && response.Header().Get("Allow") != "GET, HEAD, PUT, DELETE" {
			t.Fatal("missing Allow header")
		}
	}

	created := request(api, "POST", employeesPath, admin.AccessToken, payload)
	assertStatus(t, created, 201)
	location := created.Header().Get("Location")
	if location != employeesPath+"/1" {
		t.Fatal("missing employee location")
	}
	read := request(api, "GET", location, ordinary.AccessToken, "")
	assertStatus(t, read, 200)
	var employee models.Employee
	decode(t, read, &employee)
	if employee.Name != "Example" || employee.Salary != 0 {
		t.Fatal("employee creation or retrieval did not round-trip")
	}

	list := request(api, "GET", employeesPath+"?page=2&limit=10&department=Support&sort=salary&order=desc", ordinary.AccessToken, "")
	assertStatus(t, list, 200)
	var page models.EmployeePage
	decode(t, list, &page)
	want := models.EmployeeQuery{Page: 2, Limit: 10, Department: "Support", Sort: "salary", Order: "desc"}
	if store.query != want || page.Page != 2 || page.Limit != 10 || page.Total != 1 || page.Items == nil {
		t.Fatal("list options or metadata were not propagated")
	}
	assertStatus(t, request(api, "PUT", location, admin.AccessToken,
		`{"name":"Renamed","department":"Engineering","salary":1200}`), 200)
	if store.employees[1].Name != "Renamed" || store.employees[1].Salary != 1200 {
		t.Fatal("employee update did not reach the store")
	}
	assertStatus(t, request(api, "DELETE", location, admin.AccessToken, ""), 204)
	assertStatus(t, request(api, "DELETE", location, admin.AccessToken, ""), 404)
	assertStatus(t, request(api, "GET", location, ordinary.AccessToken, ""), 404)
}

func TestRequestValidationAndHealth(t *testing.T) {
	api, _ := testRouter(t)
	admin := login(t, api, "test_admin")
	for _, tc := range []struct {
		name, method, path, payload string
		status                      int
	}{
		{"missing salary", "POST", employeesPath, `{"name":"X","department":"Y"}`, 400},
		{"invalid salary", "POST", employeesPath, `{"name":"X","department":"Y","salary":-1}`, 400},
		{"unknown field", "POST", employeesPath, `{"name":"X","department":"Y","salary":0,"extra":1}`, 400},
		{"blank name", "POST", employeesPath, `{"name":" ","department":"Y","salary":0}`, 400},
		{"trailing JSON", "POST", employeesPath, `{}{}`, 400},
		{"body too large", "POST", employeesPath, `{"name":"` + strings.Repeat("a", 17<<10) + `"}`, 413},
		{"bad identifier", "GET", employeesPath + "/-1", "", 400},
		{"oversized page", "GET", employeesPath + "?page=10001", "", 400},
		{"oversized limit", "GET", employeesPath + "?limit=101", "", 400},
		{"bad number", "GET", employeesPath + "?limit=bad", "", 400},
		{"unknown sort", "GET", employeesPath + "?sort=bogus", "", 400},
		{"unknown ordering", "GET", employeesPath + "?order=sideways", "", 400},
		{"injected role", "POST", authPath + "/register", `{"username":"test_other","password":"` + testPassword + `","role":"admin"}`, 400},
		{"health live", "GET", "/health/live", "", 200},
		{"health ready", "GET", "/health/ready", "", 200},
		{"legacy route", "POST", "/api/v1/login", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertStatus(t, request(api, tc.method, tc.path, admin.AccessToken, tc.payload), tc.status)
		})
	}
	badMedia := httptest.NewRecorder()
	api.ServeHTTP(badMedia, httptest.NewRequest("POST", authPath+"/register", strings.NewReader("{}")))
	assertStatus(t, badMedia, 415)
}

func TestRegistrationLoginAndConcurrentRotation(t *testing.T) {
	api, _ := testRouter(t)
	tokens := registerAndLogin(t, api)
	assertStatus(t, request(api, "POST", authPath+"/register", "", credentials(" ordinary ", testPassword)), 409)
	assertStatus(t, request(api, "POST", authPath+"/register", "", credentials("bad_user", "short")), 400)
	assertStatus(t, request(api, "POST", authPath+"/login", "", credentials("ordinary", "incorrect")), 401)
	assertStatus(t, request(api, "POST", authPath+"/refresh", "", refreshBody(tokens.AccessToken)), 401)

	const attempts = 8
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, attempts)
	for range attempts {
		go func() {
			<-start
			responses <- request(api, "POST", authPath+"/refresh", "", refreshBody(tokens.RefreshToken))
		}()
	}
	close(start)
	var replacement models.TokenPair
	winners := 0
	for range attempts {
		response := <-responses
		if response.Code == 200 {
			winners++
			decode(t, response, &replacement)
		} else {
			assertStatus(t, response, 401)
		}
	}
	if winners != 1 || replacement.RefreshToken == tokens.RefreshToken || replacement.RefreshToken == "" {
		t.Fatalf("expected exactly one replacement session, got %d", winners)
	}
	assertStatus(t, request(api, "POST", authPath+"/refresh", "", refreshBody(tokens.RefreshToken)), 401)
	for range 2 {
		assertStatus(t, request(api, "POST", authPath+"/logout", "", refreshBody(replacement.RefreshToken)), 204)
	}
	assertStatus(t, request(api, "POST", authPath+"/refresh", "", refreshBody(replacement.RefreshToken)), 401)
	assertStatus(t, request(api, "GET", employeesPath, replacement.AccessToken, ""), 200)
}

func testRouter(t *testing.T) (http.Handler, *memoryEmployees) {
	t.Helper()
	admin, err := service.NewAccount(models.Credentials{Username: "test_admin", Password: testPassword}, models.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	admin.Active = true
	users := &memoryUsers{users: map[string]models.User{admin.Username: admin}}
	sessions := &memorySessions{ids: map[string]bool{}}
	employees := &memoryEmployees{employees: map[int]models.Employee{}}
	auth := service.NewAuthService(
		config.JWT{Secret: strings.Repeat("k", 32), Issuer: "test", Audience: "test", AccessTTL: time.Minute, RefreshTTL: time.Hour},
		users, sessions,
	)
	return New(service.NewEmployeeService(employees, nil), auth, func(context.Context) bool { return true }), employees
}

func registerAndLogin(t *testing.T, api http.Handler) models.TokenPair {
	t.Helper()
	response := request(api, "POST", authPath+"/register", "", credentials(" Ordinary ", testPassword))
	assertStatus(t, response, 201)
	var user models.User
	decode(t, response, &user)
	if user.Username != "ordinary" || user.Role != models.RoleUser || strings.Contains(response.Body.String(), "password") {
		t.Fatal("registration returned unexpected fields or role")
	}
	return login(t, api, "ORDINARY")
}

func login(t *testing.T, api http.Handler, username string) models.TokenPair {
	t.Helper()
	response := request(api, "POST", authPath+"/login", "", credentials(username, testPassword))
	assertStatus(t, response, 200)
	var tokens models.TokenPair
	decode(t, response, &tokens)
	if tokens.AccessToken == "" || tokens.RefreshToken == "" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing tokens or token response cache control")
	}
	return tokens
}

func credentials(username, password string) string {
	data, _ := json.Marshal(models.Credentials{Username: username, Password: password})
	return string(data)
}

func refreshBody(token string) string {
	data, _ := json.Marshal(models.RefreshRequest{RefreshToken: token})
	return string(data)
}

func request(api http.Handler, method, path, accessToken, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		r.Header.Set("Authorization", "Bearer "+accessToken)
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	return w
}

func assertStatus(t *testing.T, response *httptest.ResponseRecorder, want int) {
	t.Helper()
	if response.Code != want {
		t.Fatalf("status = %d, want %d", response.Code, want)
	}
	if want >= 400 {
		var body map[string]string
		decode(t, response, &body)
		if body["error"] == "" || response.Header().Get("Content-Type") != "application/json" {
			t.Fatal("missing JSON error response")
		}
	}
	if want == 204 && response.Body.Len() != 0 {
		t.Fatal("204 response had a body")
	}
}

func decode(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatal("could not decode JSON response")
	}
}

type memoryEmployees struct {
	employees map[int]models.Employee
	nextID    int
	query     models.EmployeeQuery
}

func (s *memoryEmployees) List(_ context.Context, query models.EmployeeQuery) (models.EmployeePage, error) {
	s.query = query
	return models.EmployeePage{Items: []models.Employee{}, Page: query.Page, Limit: query.Limit, Total: int64(len(s.employees))}, nil
}

func (s *memoryEmployees) Get(_ context.Context, id int) (models.Employee, error) {
	if employee, ok := s.employees[id]; ok {
		return employee, nil
	}
	return models.Employee{}, models.ErrNotFound
}

func (s *memoryEmployees) Create(_ context.Context, employee models.Employee) (models.Employee, error) {
	s.nextID++
	employee.ID = s.nextID
	s.employees[employee.ID] = employee
	return employee, nil
}

func (s *memoryEmployees) Update(ctx context.Context, employee models.Employee) (models.Employee, error) {
	if _, err := s.Get(ctx, employee.ID); err != nil {
		return models.Employee{}, err
	}
	s.employees[employee.ID] = employee
	return employee, nil
}

func (s *memoryEmployees) Delete(ctx context.Context, id int) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	delete(s.employees, id)
	return nil
}

type memoryUsers struct {
	mu    sync.Mutex
	users map[string]models.User
}

func (s *memoryUsers) Create(_ context.Context, user models.User) (models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.users[user.Username]; exists {
		return models.User{}, models.ErrConflict
	}
	user.Active = true
	s.users[user.Username] = user
	return user, nil
}

func (s *memoryUsers) Get(_ context.Context, username string) (models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.users[username]; ok {
		return user, nil
	}
	return models.User{}, models.ErrNotFound
}

type memorySessions struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (s *memorySessions) Start(_ context.Context, id string, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids[id] = true
	return nil
}

func (s *memorySessions) Rotate(_ context.Context, oldID, newID string, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ids[oldID] {
		return false, nil
	}
	delete(s.ids, oldID)
	s.ids[newID] = true
	return true, nil
}

func (s *memorySessions) Revoke(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ids, id)
	return nil
}
