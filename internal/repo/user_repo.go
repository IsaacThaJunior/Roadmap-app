package repo

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/roadmap/internal/database"
)

var ErrDuplicateEmail = errors.New("email already exists")
var ErrEmailNotFound = errors.New("email not found")

type AuthRepo struct {
	db  *database.Queries
	ctx context.Context
}

func NewAuthRepo(db *database.Queries) *AuthRepo {
	return &AuthRepo{
		db:  db,
		ctx: context.Background(),
	}
}

func (a *AuthRepo) CreateUser(email, hashedPassword string) (*database.User, error) {
	user, err := a.db.CreateUser(a.ctx, database.CreateUserParams{
		ID:             uuid.New(),
		Email:          email,
		HashedPassword: hashedPassword,
		Plan:           "free",
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicateEmail
		}
		return nil, err
	}
	return &user, nil
}

func (a *AuthRepo) GetUserByEmail(email string) (*database.User, error) {
	user, err := a.db.GetUserByEmail(a.ctx, email)
	if err != nil {
		return nil, ErrEmailNotFound
	}

	return &user, nil
}

func (a *AuthRepo) GetUserByID(id string) (*database.User, error) {
	realID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	user, err := a.db.GetUserByID(a.ctx, realID)
	if err != nil {
		return nil, err
	}

	return &user, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (a *AuthRepo) GetUserPlan(userID string) (string, error) {
	user, err := a.GetUserByID(userID)
	if err != nil {
		return "", err
	}

	return user.Plan, nil
}
