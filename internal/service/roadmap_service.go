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

type RoadmapService struct {
	roadmapRepo *repo.RoadmapRepo
	projectRepo *repo.ProjectRepo
	aiService   *AIService
}

func NewRoadmapService(roadmapRepo *repo.RoadmapRepo, projectRepo *repo.ProjectRepo, aiService *AIService) *RoadmapService {
	return &RoadmapService{
		roadmapRepo: roadmapRepo,
		projectRepo: projectRepo,
		aiService:   aiService,
	}
}

// GenerateAndSaveRoadmap calls the AI to produce the hierarchy, then persists
// it to the database. This is what the project handler calls right after a
// project is created.
func (s *RoadmapService) GenerateAndSaveRoadmap(ctx context.Context, projectID string, formData repo.FormData) (*database.Roadmap, error) {
	generated, err := s.aiService.GenerateRoadmap(ctx, formData)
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

// GetRoadmap verifies the roadmap belongs to the requesting user before
// returning it. The ownership check prevents users from reading each other's
// roadmaps.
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
