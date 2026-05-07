package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/repo"
	"github.com/roadmap/internal/sender"
	"github.com/roadmap/internal/service"
)

// interface consumed by GuestHandler
type guestSvc interface {
	GetOrCreateSession(existingToken, ip string) (string, error)
	GenerateRoadmap(ctx context.Context, token string, formData repo.FormData) (*service.GuestRoadmapResult, error)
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

// GenerateRoadmap handles POST /api/v1/guest/roadmap.
// Rate limiting (3 req / 15 min per IP) is applied at the router level.
// The per-session daily cap (1 roadmap) is enforced inside GuestService.
func (h *GuestHandler) GenerateRoadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ip := middleware.GuestClientIP(r)
	existingToken, _ := middleware.GuestSessionFromContext(ctx)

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

	formData := repo.FormData{
		AppType:         req.AppType,
		ExperienceLevel: req.ExperienceLevel,
		Description:     req.Description,
	}

	result, err := h.svc.GenerateRoadmap(ctx, token, formData)
	if err != nil {
		if errors.Is(err, service.ErrGuestLimitReached) {
			sender.RespondWithError(ctx, w, http.StatusTooManyRequests, err)
			return
		}
		if errors.Is(err, service.ErrGuestSessionInvalid) {
			sender.RespondWithError(ctx, w, http.StatusUnauthorized, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	// Write the session cookie so the browser carries it automatically.
	middleware.SetGuestSessionCookie(w, token)

	sender.RespondWithJSON(w, http.StatusCreated, guestGenerateResponse{
		SessionToken: result.SessionToken,
		Roadmap:      result.Roadmap,
		Upgrade: upgradePrompt{
			Message:  "Create a free account to save this roadmap, get 3 total projects, and ask 5 follow-up questions.",
			Endpoint: "/api/v1/guest/claim",
		},
	})
}

// ClaimRoadmap handles POST /api/v1/guest/claim.
// Requires a valid JWT (user must have just registered). Accepts the session
// token in the request body, creates a proper project + roadmap for the user,
// and returns the new roadmap.
func (h *GuestHandler) ClaimRoadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userID, ok := middleware.UserIDFromContext(ctx)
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
		if errors.Is(err, service.ErrGuestSessionInvalid) {
			sender.RespondWithError(ctx, w, http.StatusNotFound, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	// Clear the guest cookie — they're a real user now.
	middleware.ClearGuestSessionCookie(w)

	sender.RespondWithJSON(w, http.StatusCreated, roadmapResponse{
		ID:        roadmap.ID,
		ProjectID: roadmap.ProjectID,
		Structure: json.RawMessage(roadmap.Structure),
		CreatedAt: roadmap.CreatedAt,
	})
}
