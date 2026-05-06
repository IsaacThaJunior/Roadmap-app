package repo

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

// CreateRoadmap inserts the AI-generated hierarchy into the roadmaps table and
// returns the saved record.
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

// GetRoadmapByID fetches a roadmap by its own ID.
// Used by the conversation service to load the hierarchy for AI context.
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

// GetRoadmapByProjectID fetches the roadmap linked to a specific project,
// used when a user revisits their idea. Returns the full hierarchy.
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
