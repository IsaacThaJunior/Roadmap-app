package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/repo"
)

var ErrGuestLimitReached = errors.New("you've already generated a roadmap today — create a free account to get 3 more")
var ErrGuestSessionInvalid = errors.New("guest session not found or expired — please refresh the page")

// interfaces consumed by GuestService

type guestStorer interface {
	CreateSession(ip string) (*database.GuestSession, error)
	GetSession(token string) (*database.GuestSession, error)
	CheckAndReserve(token string) error
	MarkGenerated(token string) error
	SaveRoadmap(token string, formDataBytes, structureBytes []byte) (*database.GuestRoadmap, error)
	GetRoadmap(token string) (*database.GuestRoadmap, error)
	ClaimRoadmap(token string, userID uuid.UUID) error
}

type guestAIProvider interface {
	GenerateGuestRoadmap(ctx context.Context, formData repo.FormData) (*Roadmap, error)
}

type guestProjectCreator interface {
	CreateProject(userID string, formData repo.FormData) (*database.Project, error)
}

type guestRoadmapCreator interface {
	CreateRoadmap(projectID string, structure []byte) (*database.Roadmap, error)
}

// GuestService orchestrates roadmap generation and claim for unauthenticated sessions.
type GuestService struct {
	guestRepo   guestStorer
	aiService   guestAIProvider
	projectRepo guestProjectCreator
	roadmapRepo guestRoadmapCreator
}

func NewGuestService(
	guestRepo guestStorer,
	aiService guestAIProvider,
	projectRepo guestProjectCreator,
	roadmapRepo guestRoadmapCreator,
) *GuestService {
	return &GuestService{
		guestRepo:   guestRepo,
		aiService:   aiService,
		projectRepo: projectRepo,
		roadmapRepo: roadmapRepo,
	}
}

type GuestRoadmapResult struct {
	SessionToken string          `json:"session_token"`
	Roadmap      json.RawMessage `json:"roadmap"`
}

// GetOrCreateSession returns the existing session token if valid, or creates a
// new one. Call this on every guest request before any other service method.
func (s *GuestService) GetOrCreateSession(existingToken, ip string) (string, error) {
	if existingToken != "" {
		session, err := s.guestRepo.GetSession(existingToken)
		if err == nil {
			return session.SessionToken, nil
		}
		// Session expired or invalid — fall through and create a fresh one.
	}
	session, err := s.guestRepo.CreateSession(ip)
	if err != nil {
		return "", fmt.Errorf("failed to create guest session: %w", err)
	}
	return session.SessionToken, nil
}

// GenerateRoadmap enforces the 1-per-day limit, calls the lightweight AI prompt,
// and persists the result against the session token.
func (s *GuestService) GenerateRoadmap(ctx context.Context, token string, formData repo.FormData) (*GuestRoadmapResult, error) {
	// Enforce the per-session daily limit (DB-level check).
	if err := s.guestRepo.CheckAndReserve(token); err != nil {
		if errors.Is(err, repo.ErrGuestRoadmapAlreadyGenerated) {
			return nil, ErrGuestLimitReached
		}
		return nil, ErrGuestSessionInvalid
	}

	roadmap, err := s.aiService.GenerateGuestRoadmap(ctx, formData)
	if err != nil {
		return nil, fmt.Errorf("failed to generate roadmap: %w", err)
	}

	structureBytes, err := json.Marshal(roadmap)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize roadmap: %w", err)
	}

	formDataBytes, err := json.Marshal(formData)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize form data: %w", err)
	}

	if _, err := s.guestRepo.SaveRoadmap(token, formDataBytes, structureBytes); err != nil {
		return nil, fmt.Errorf("failed to save guest roadmap: %w", err)
	}

	// Flip the flag only after everything succeeds so a DB/AI failure doesn't
	// burn the daily slot.
	if err := s.guestRepo.MarkGenerated(token); err != nil {
		return nil, fmt.Errorf("failed to record generation: %w", err)
	}

	return &GuestRoadmapResult{
		SessionToken: token,
		Roadmap:      json.RawMessage(structureBytes),
	}, nil
}

// ClaimRoadmap re-links a guest roadmap to a newly created user account,
// creating a proper project + roadmap row so the user can use the full app.
func (s *GuestService) ClaimRoadmap(ctx context.Context, token, userID string) (*database.Roadmap, error) {
	guestRM, err := s.guestRepo.GetRoadmap(token)
	if err != nil {
		return nil, ErrGuestSessionInvalid
	}

	var formData repo.FormData
	if err := json.Unmarshal(guestRM.FormData, &formData); err != nil {
		return nil, fmt.Errorf("failed to read saved form data: %w", err)
	}

	project, err := s.projectRepo.CreateProject(userID, formData)
	if err != nil {
		return nil, fmt.Errorf("failed to create project from guest roadmap: %w", err)
	}

	saved, err := s.roadmapRepo.CreateRoadmap(project.ID.String(), guestRM.Structure)
	if err != nil {
		return nil, fmt.Errorf("failed to save claimed roadmap: %w", err)
	}

	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID: %w", err)
	}
	if err := s.guestRepo.ClaimRoadmap(token, uid); err != nil {
		return nil, fmt.Errorf("failed to mark roadmap as claimed: %w", err)
	}

	return saved, nil
}
