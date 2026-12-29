package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestAccessTokenValidation(t *testing.T) {
	cfg := config.JWT{
		Secret: strings.Repeat("k", 32), Issuer: "test-issuer", Audience: "test-audience",
		AccessTTL: 2 * time.Minute, RefreshTTL: time.Hour,
	}
	service := NewAuthService(cfg, nil, nil)
	user := models.User{Username: "ordinary", Role: models.RoleUser}
	pair, _, err := service.tokenPair(user)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := service.ValidateAccess(pair.AccessToken)
	if err != nil || claims.Subject != user.Username || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != cfg.AccessTTL {
		t.Fatal("issued access token did not contain the configured claims")
	}
	if _, err := service.ValidateAccess(pair.RefreshToken); !errors.Is(err, models.ErrUnauthorized) {
		t.Fatal("refresh token accepted as access token")
	}

	tests := []struct {
		name   string
		change func(*models.Claims)
		method jwt.SigningMethod
		key    string
	}{
		{name: "expired", change: func(c *models.Claims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }},
		{name: "missing expiration", change: func(c *models.Claims) { c.ExpiresAt = nil }},
		{name: "wrong issuer", change: func(c *models.Claims) { c.Issuer = "unexpected" }},
		{name: "wrong audience", change: func(c *models.Claims) { c.Audience = jwt.ClaimStrings{"unexpected"} }},
		{name: "missing purpose", change: func(c *models.Claims) { c.TokenType = "" }},
		{name: "wrong algorithm", method: jwt.SigningMethodHS384},
		{name: "wrong key", key: strings.Repeat("z", 32)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bad := models.Claims{
				Role: models.RoleUser, TokenType: accessPurpose,
				RegisteredClaims: jwt.RegisteredClaims{
					Subject: user.Username, ID: uuid.NewString(), Issuer: cfg.Issuer,
					Audience: jwt.ClaimStrings{cfg.Audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
				},
			}
			if test.change != nil {
				test.change(&bad)
			}
			method := test.method
			if method == nil {
				method = jwt.SigningMethodHS256
			}
			key := test.key
			if key == "" {
				key = cfg.Secret
			}
			token, err := jwt.NewWithClaims(method, bad).SignedString([]byte(key))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.ValidateAccess(token); !errors.Is(err, models.ErrUnauthorized) {
				t.Fatal("invalid token accepted")
			}
		})
	}
}
