package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/handlers"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
)

type claimsKey struct{}

func JWTAuth(validate func(string) (*models.Claims, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			if claims, err := validate(parts[1]); err == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, claims)))
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		handlers.WriteError(w, http.StatusUnauthorized, "valid bearer access token required")
	})
}
