package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/config"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/utils"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	accessPurpose  = "access"
	refreshPurpose = "refresh"
)

type UserStore interface {
	Create(context.Context, models.User) (models.User, error)
	Get(context.Context, string) (models.User, error)
}

type SessionStore interface {
	Start(context.Context, string, time.Duration) error
	Rotate(context.Context, string, string, time.Duration) (bool, error)
	Revoke(context.Context, string) error
}

type AuthService struct {
	jwt      config.JWT
	users    UserStore
	sessions SessionStore
}

func NewAuthService(cfg config.JWT, users UserStore, sessions SessionStore) *AuthService {
	return &AuthService{jwt: cfg, users: users, sessions: sessions}
}

// NewAccount constructs a validated account for registration or local provisioning.
func NewAccount(credentials models.Credentials, role string) (models.User, error) {
	username := normalizeUsername(credentials.Username)
	if username == "" {
		return models.User{}, fmt.Errorf("%w: username must contain 3–64 ASCII letters, digits or underscores", models.ErrInvalidInput)
	}
	password := credentials.Password
	if len(password) < 12 || len(password) > 72 || !utf8.ValidString(password) ||
		strings.TrimSpace(password) == "" || strings.ContainsFunc(password, unicode.IsControl) {
		return models.User{}, fmt.Errorf("%w: password must contain 12–72 UTF-8 bytes without control characters", models.ErrInvalidInput)
	}
	if role != models.RoleUser && role != models.RoleAdmin {
		return models.User{}, models.ErrInvalidInput
	}
	hash, err := utils.HashPassword(password)
	if err != nil {
		return models.User{}, err
	}
	return models.User{Username: username, PasswordHash: hash, Role: role}, nil
}

func (s *AuthService) Register(ctx context.Context, credentials models.Credentials) (models.User, error) {
	user, err := NewAccount(credentials, models.RoleUser)
	if err != nil {
		return models.User{}, err
	}
	created, err := s.users.Create(ctx, user)
	if err != nil && !errors.Is(err, models.ErrConflict) {
		return models.User{}, models.ErrUnavailable
	}
	return created, err
}

func (s *AuthService) Login(ctx context.Context, credentials models.Credentials) (models.TokenPair, error) {
	username := normalizeUsername(credentials.Username)
	if username == "" || len(credentials.Password) == 0 || len(credentials.Password) > 72 {
		return models.TokenPair{}, models.ErrUnauthorized
	}
	user, err := s.activeUser(ctx, username)
	if err != nil {
		return models.TokenPair{}, err
	}
	if !utils.CheckPassword(credentials.Password, user.PasswordHash) {
		return models.TokenPair{}, models.ErrUnauthorized
	}
	pair, refreshID, err := s.tokenPair(user)
	if err != nil {
		return models.TokenPair{}, err
	}
	if err := s.sessions.Start(ctx, refreshID, s.jwt.RefreshTTL); err != nil {
		return models.TokenPair{}, models.ErrUnavailable
	}
	return pair, nil
}

func (s *AuthService) Refresh(ctx context.Context, encoded string) (models.TokenPair, error) {
	claims, err := s.validate(encoded, refreshPurpose)
	if err != nil {
		return models.TokenPair{}, err
	}
	user, err := s.activeUser(ctx, claims.Subject)
	if err != nil {
		return models.TokenPair{}, err
	}
	pair, id, err := s.tokenPair(user)
	if err != nil {
		return models.TokenPair{}, err
	}
	rotated, err := s.sessions.Rotate(ctx, claims.ID, id, s.jwt.RefreshTTL)
	if err != nil {
		return models.TokenPair{}, models.ErrUnavailable
	}
	if !rotated {
		return models.TokenPair{}, models.ErrUnauthorized
	}
	return pair, nil
}

func (s *AuthService) Logout(ctx context.Context, encoded string) error {
	claims, err := s.validate(encoded, refreshPurpose)
	if err != nil {
		return err
	}
	if err := s.sessions.Revoke(ctx, claims.ID); err != nil {
		return models.ErrUnavailable
	}
	return nil
}

func (s *AuthService) ValidateAccess(encoded string) (*models.Claims, error) {
	return s.validate(encoded, accessPurpose)
}

func (s *AuthService) activeUser(ctx context.Context, username string) (models.User, error) {
	user, err := s.users.Get(ctx, username)
	if errors.Is(err, models.ErrNotFound) {
		return models.User{}, models.ErrUnauthorized
	}
	if err != nil {
		return models.User{}, models.ErrUnavailable
	}
	if !user.Active {
		return models.User{}, models.ErrUnauthorized
	}
	return user, nil
}

func (s *AuthService) tokenPair(user models.User) (models.TokenPair, string, error) {
	now := time.Now()
	refreshID := uuid.NewString()
	access, err := s.sign(user, accessPurpose, uuid.NewString(), now, s.jwt.AccessTTL)
	if err != nil {
		return models.TokenPair{}, "", err
	}
	refresh, err := s.sign(user, refreshPurpose, refreshID, now, s.jwt.RefreshTTL)
	if err != nil {
		return models.TokenPair{}, "", err
	}
	return models.TokenPair{AccessToken: access, RefreshToken: refresh}, refreshID, nil
}

func (s *AuthService) sign(user models.User, purpose, id string, now time.Time, ttl time.Duration) (string, error) {
	claims := models.Claims{
		Role:      user.Role,
		TokenType: purpose,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: user.Username, ID: id, Issuer: s.jwt.Issuer,
			Audience: jwt.ClaimStrings{s.jwt.Audience},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.jwt.Secret))
}

func (s *AuthService) validate(encoded, purpose string) (*models.Claims, error) {
	claims := &models.Claims{}
	token, err := jwt.ParseWithClaims(encoded, claims, func(*jwt.Token) (any, error) {
		return []byte(s.jwt.Secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(),
		jwt.WithIssuer(s.jwt.Issuer), jwt.WithAudience(s.jwt.Audience))
	if err != nil || !token.Valid || claims.TokenType != purpose || claims.Subject == "" ||
		normalizeUsername(claims.Subject) != claims.Subject ||
		(claims.Role != models.RoleUser && claims.Role != models.RoleAdmin) {
		return nil, models.ErrUnauthorized
	}
	if _, err := uuid.Parse(claims.ID); err != nil {
		return nil, models.ErrUnauthorized
	}
	return claims, nil
}

func normalizeUsername(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) < 3 || len(value) > 64 {
		return ""
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return ""
		}
	}
	return strings.ToLower(value)
}
