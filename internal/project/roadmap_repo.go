package project

import (
	"context"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
)

type RoadmapRepo struct {
	db  *database.Queries
	ctx context.Context
}

func NewRoadmapRepo(db *database.Queries) *RoadmapRepo {
	return &RoadmapRepo{
		db:  db,
		ctx: context.Background(),
	}
}

func (r *RoadmapRepo) CreateRoadmap(projectID string, structure []byte) (*database.Roadmap, error) {
	realProjectID, err := parseID(projectID)
	if err != nil {
		return nil, err
	}

	roadmap, err := r.db.CreateRoadmap(r.ctx, database.CreateRoadmapParams{
		ID:        uuid.New(),
		ProjectID: realProjectID,
		Structure: structure,
	})
	if err != nil {
		return nil, err
	}

	return &roadmap, nil
}

func (r *RoadmapRepo) GetRoadmapByID(roadmapID string) (*database.Roadmap, error) {
	realRoadmapID, err := parseID(roadmapID)
	if err != nil {
		return nil, err
	}

	roadmap, err := r.db.GetRoadmapByID(r.ctx, realRoadmapID)
	if err != nil {
		return nil, err
	}

	return &roadmap, nil
}

func (r *RoadmapRepo) GetRoadmapByProjectID(projectID string) (*database.Roadmap, error) {
	realProjectID, err := parseID(projectID)
	if err != nil {
		return nil, err
	}

	roadmap, err := r.db.GetRoadmapByProjectID(r.ctx, realProjectID)
	if err != nil {
		return nil, err
	}

	return &roadmap, nil
}
