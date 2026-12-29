package routes

import (
	"context"
	"net/http"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/handlers"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/middleware"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/service"
)

func New(employee *service.EmployeeService, auth *service.AuthService, ready func(context.Context) bool) http.Handler {
	mux := http.NewServeMux()
	employees := handlers.NewEmployeeHandler(employee)
	accounts := handlers.NewAuthHandler(auth)
	protected := func(handler http.HandlerFunc, roles ...string) http.Handler {
		return middleware.JWTAuth(auth.ValidateAccess, middleware.RequireRole(handler, roles...))
	}

	authRoutes := map[string]http.HandlerFunc{
		"/api/v1/auth/register": accounts.Register,
		"/api/v1/auth/login":    accounts.Login,
		"/api/v1/auth/refresh":  accounts.Refresh,
		"/api/v1/auth/logout":   accounts.Logout,
	}
	for path, handler := range authRoutes {
		mux.HandleFunc("POST "+path, handler)
		mux.HandleFunc(path, methodNotAllowed("POST"))
	}

	const collection = "/api/v1/employees"
	const resource = collection + "/{id}"
	mux.Handle("GET "+collection, protected(employees.List, models.RoleUser, models.RoleAdmin))
	mux.Handle("POST "+collection, protected(employees.Create, models.RoleAdmin))
	mux.HandleFunc(collection, methodNotAllowed("GET, HEAD, POST"))
	mux.Handle("GET "+resource, protected(employees.Get, models.RoleUser, models.RoleAdmin))
	mux.Handle("PUT "+resource, protected(employees.Update, models.RoleAdmin))
	mux.Handle("DELETE "+resource, protected(employees.Delete, models.RoleAdmin))
	mux.HandleFunc(resource, methodNotAllowed("GET, HEAD, PUT, DELETE"))

	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		handlers.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if !ready(ctx) {
			handlers.WriteError(w, http.StatusServiceUnavailable, "dependencies not ready")
			return
		}
		handlers.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("/health/live", methodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/health/ready", methodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		handlers.WriteError(w, http.StatusNotFound, "route not found")
	})
	return middleware.Logging(mux)
}

func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", allow)
		handlers.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
