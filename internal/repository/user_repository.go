package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VenkateshKrishnamoorthy89/golang-employee-api/internal/models"
	"github.com/lib/pq"
)

type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, user models.User) (models.User, error) {
	err := r.db.QueryRowContext(ctx,
		"INSERT INTO public.users (username, password_hash, role) VALUES ($1, $2, $3) RETURNING is_active",
		user.Username, user.PasswordHash, user.Role).Scan(&user.Active)
	var constraint *pq.Error
	if errors.As(err, &constraint) && constraint.Code == "23505" {
		return models.User{}, models.ErrConflict
	}
	return user, err
}

func (r *UserRepository) Get(ctx context.Context, username string) (models.User, error) {
	var user models.User
	err := r.db.QueryRowContext(ctx,
		"SELECT username, password_hash, role, is_active FROM public.users WHERE username = $1", username).
		Scan(&user.Username, &user.PasswordHash, &user.Role, &user.Active)
	if errors.Is(err, sql.ErrNoRows) {
		err = models.ErrNotFound
	}
	return user, err
}
