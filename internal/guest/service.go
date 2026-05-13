package guest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/domain"
)

var ErrGuestLimitReached = errors.New("you've already generated a roadmap today — create a free account to get 3 more")
var ErrGuestSessionInvalid = errors.New("guest session not found or expired — please refresh the page")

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
	GenerateGuestRoadmap(ctx context.Context, formData domain.FormData) (*domain.Roadmap, error)
}

type guestProjectCreator interface {
	CreateProject(userID string, formData domain.FormData) (*database.Project, error)
}

type guestRoadmapCreator interface {
	CreateRoadmap(projectID string, structure []byte) (*database.Roadmap, error)
}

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

func (s *GuestService) GetOrCreateSession(existingToken, ip string) (string, error) {
	if existingToken != "" {
		session, err := s.guestRepo.GetSession(existingToken)
		if err == nil {
			return session.SessionToken, nil
		}
	}
	session, err := s.guestRepo.CreateSession(ip)
	if err != nil {
		return "", fmt.Errorf("failed to create guest session: %w", err)
	}
	return session.SessionToken, nil
}

func (s *GuestService) GenerateRoadmap(ctx context.Context, token string, formData domain.FormData) (*GuestRoadmapResult, error) {
	if err := s.guestRepo.CheckAndReserve(token); err != nil {
		if errors.Is(err, ErrGuestRoadmapAlreadyGenerated) {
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

	if err := s.guestRepo.MarkGenerated(token); err != nil {
		return nil, fmt.Errorf("failed to record generation: %w", err)
	}

	return &GuestRoadmapResult{
		SessionToken: token,
		Roadmap:      json.RawMessage(structureBytes),
	}, nil
}

func (s *GuestService) ClaimRoadmap(ctx context.Context, token, userID string) (*database.Roadmap, error) {
	guestRM, err := s.guestRepo.GetRoadmap(token)
	if err != nil {
		return nil, ErrGuestSessionInvalid
	}

	var formData domain.FormData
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
