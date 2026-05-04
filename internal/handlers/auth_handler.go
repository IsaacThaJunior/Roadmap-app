package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/repo"
	"github.com/roadmap/internal/sender"
)

type AuthHandler struct {
	authRepo *repo.AuthRepo
	mw       *middleware.Handler
}

type parameters struct {
	Password string `json:"password"`
	Email    string `json:"email"`
}

type JsonResponse struct {
	Email string `json:"email"`
	Token string `json:"token"`
	ID    string `json:"id"`
	Plan  string `json:"plan"`
}

var ErrEmaiAndPasswordRequired = errors.New("Email and password are required")

func NewAuthHandler(authRepo *repo.AuthRepo, mw *middleware.Handler) *AuthHandler {
	return &AuthHandler{
		authRepo: authRepo,
		mw:       mw,
	}
}

func (a *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err := decoder.Decode(&params)

	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	if params.Password == "" || params.Email == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, ErrEmaiAndPasswordRequired)
		return
	}

	hashedPassword, err := middleware.HashPassword(params.Password)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	log.Print(hashedPassword)

	user, err := a.authRepo.CreateUser(params.Email, hashedPassword)

	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	token, err := a.mw.GenerateJWT(user.ID)

	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusCreated, JsonResponse{
		Email: user.Email,
		Token: token,
		ID:    user.ID.String(),
		Plan:  user.Plan,
	})
}
