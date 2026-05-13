package guest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/roadmap/internal/auth"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/domain"
	"github.com/roadmap/internal/project"
	"github.com/roadmap/internal/sender"
)

type guestSvc interface {
	GetOrCreateSession(existingToken, ip string) (string, error)
	GenerateRoadmap(ctx context.Context, token string, formData domain.FormData) (*GuestRoadmapResult, error)
	ClaimRoadmap(ctx context.Context, token, userID string) (*database.Roadmap, error)
}

type GuestHandler struct {
	svc guestSvc
}

func NewGuestHandler(svc guestSvc) *GuestHandler {
	return &GuestHandler{svc: svc}
}

type guestGenerateRequest struct {
	AppType         string `json:"app_type"`
	ExperienceLevel string `json:"experience_level"`
	Description     string `json:"description"`
}

type guestGenerateResponse struct {
	SessionToken string          `json:"session_token"`
	Roadmap      json.RawMessage `json:"roadmap"`
	Upgrade      upgradePrompt   `json:"upgrade"`
}

type upgradePrompt struct {
	Message  string `json:"message"`
	Endpoint string `json:"claim_endpoint"`
}

type guestClaimRequest struct {
	SessionToken string `json:"session_token"`
}

func (h *GuestHandler) GenerateRoadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ip := GuestClientIP(r)
	existingToken, _ := GuestSessionFromContext(ctx)

	token, err := h.svc.GetOrCreateSession(existingToken, ip)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	var req guestGenerateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}
	if req.AppType == "" || req.ExperienceLevel == "" || req.Description == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("app_type, experience_level, and description are required"))
		return
	}

	formData := domain.FormData{
		AppType:         req.AppType,
		ExperienceLevel: req.ExperienceLevel,
		Description:     req.Description,
	}

	result, err := h.svc.GenerateRoadmap(ctx, token, formData)
	if err != nil {
		if errors.Is(err, ErrGuestLimitReached) {
			sender.RespondWithError(ctx, w, http.StatusTooManyRequests, err)
			return
		}
		if errors.Is(err, ErrGuestSessionInvalid) {
			sender.RespondWithError(ctx, w, http.StatusUnauthorized, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	SetGuestSessionCookie(w, token)

	sender.RespondWithJSON(w, http.StatusCreated, guestGenerateResponse{
		SessionToken: result.SessionToken,
		Roadmap:      result.Roadmap,
		Upgrade: upgradePrompt{
			Message:  "Create a free account to save this roadmap, get 3 total projects, and ask 5 follow-up questions.",
			Endpoint: "/api/v1/guest/claim",
		},
	})
}

func (h *GuestHandler) ClaimRoadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}

	var req guestClaimRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}
	if req.SessionToken == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("session_token is required"))
		return
	}

	roadmap, err := h.svc.ClaimRoadmap(ctx, req.SessionToken, userID.String())
	if err != nil {
		if errors.Is(err, ErrGuestSessionInvalid) {
			sender.RespondWithError(ctx, w, http.StatusNotFound, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	ClearGuestSessionCookie(w)

	sender.RespondWithJSON(w, http.StatusCreated, project.RoadmapResponse{
		ID:        roadmap.ID,
		ProjectID: roadmap.ProjectID,
		Structure: json.RawMessage(roadmap.Structure),
		CreatedAt: roadmap.CreatedAt,
	})
}
