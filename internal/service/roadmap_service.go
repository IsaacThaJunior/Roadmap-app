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

var ErrRoadmapForbidden = errors.New("roadmap does not belong to this user")

// interfaces consumed by RoadmapService
type roadmapPersister interface {
	CreateRoadmap(projectID string, structure []byte) (*database.Roadmap, error)
	GetRoadmapByProjectID(projectID string) (*database.Roadmap, error)
}

type projectGetter interface {
	GetProjectByID(projectID string) (*database.Project, error)
}

type roadmapAIProvider interface {
	GenerateRoadmap(ctx context.Context, formData repo.FormData) (*Roadmap, error)
	GenerateProRoadmap(ctx context.Context, formData repo.FormData) (*Roadmap, error)
}

type RoadmapService struct {
	roadmapRepo roadmapPersister
	projectRepo projectGetter
	aiService   roadmapAIProvider
}

func NewRoadmapService(roadmapRepo roadmapPersister, projectRepo projectGetter, aiService roadmapAIProvider) *RoadmapService {
	return &RoadmapService{roadmapRepo: roadmapRepo, projectRepo: projectRepo, aiService: aiService}
}

// GenerateAndSaveRoadmap generates a roadmap using the appropriate prompt depth
// for the user's plan, then persists it. Pro users receive the enhanced prompt
// with time estimates; free users receive the standard prompt.
func (s *RoadmapService) GenerateAndSaveRoadmap(ctx context.Context, projectID string, formData repo.FormData, plan string) (*database.Roadmap, error) {
	var generated *Roadmap
	var err error
	if plan == "pro" {
		generated, err = s.aiService.GenerateProRoadmap(ctx, formData)
	} else {
		generated, err = s.aiService.GenerateRoadmap(ctx, formData)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to generate roadmap: %w", err)
	}
	structureBytes, err := json.Marshal(generated)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize roadmap: %w", err)
	}
	saved, err := s.roadmapRepo.CreateRoadmap(projectID, structureBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to save roadmap: %w", err)
	}
	return saved, nil
}

func (s *RoadmapService) GetRoadmap(ctx context.Context, projectID string, userID uuid.UUID) (*database.Roadmap, error) {
	project, err := s.projectRepo.GetProjectByID(projectID)
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	if project.UserID != userID {
		return nil, ErrRoadmapForbidden
	}
	roadmap, err := s.roadmapRepo.GetRoadmapByProjectID(projectID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch roadmap: %w", err)
	}
	return roadmap, nil
}
