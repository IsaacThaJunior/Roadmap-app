package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/roadmap/internal/logctx"
	"github.com/roadmap/internal/repo"
	"github.com/roadmap/internal/sender"
	"github.com/roadmap/internal/service"
)

type AuthHandler struct {
	authRepo *repo.AuthRepo
	svc       *service.Handler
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

func NewAuthHandler(authRepo *repo.AuthRepo,  svc *service.Handler) *AuthHandler {
	return &AuthHandler{
		authRepo: authRepo,
		svc:       svc,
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

	hashedPassword, err := service.HashPassword(params.Password)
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
	logctx.Get(ctx).SetUserID(user.ID)

	token, err := a.svc.GenerateJWT(user.ID)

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

func (a *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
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

	user, err := a.authRepo.GetUserByEmail(params.Email)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusNotFound, err)
		return
	}

	exists := service.CheckPassword(params.Password, user.HashedPassword)
	if !exists {
		sender.RespondWithError(ctx, w, http.StatusNotFound, errors.New("Not found"))
		return
	}
	logctx.Get(ctx).SetUserID(user.ID)

	token, err := a.svc.GenerateJWT(user.ID)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusOK, JsonResponse{
		Email: user.Email,
		Token: token,
		ID:    user.ID.String(),
	})
}
