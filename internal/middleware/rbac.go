package middleware

import (
	"net/http"
	"slices"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/handlers"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

func RequireRole(next http.Handler, allowed ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := r.Context().Value(claimsKey{}).(*models.Claims)
		if !ok || !slices.Contains(allowed, claims.Role) {
			handlers.WriteError(w, http.StatusForbidden, "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}
