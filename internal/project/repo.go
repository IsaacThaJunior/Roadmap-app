package project

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/domain"
)

type ProjectRepo struct {
	db  *database.Queries
	ctx context.Context
}

func NewProject(db *database.Queries) *ProjectRepo {
	return &ProjectRepo{
		db:  db,
		ctx: context.Background(),
	}
}

func parseID(id string) (uuid.UUID, error) {
	realID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return realID, nil
}

func (p *ProjectRepo) CreateProject(userID string, formData domain.FormData) (*database.Project, error) {
	realUserID, err := parseID(userID)
	if err != nil {
		return nil, err
	}

	formDataJSON, err := json.Marshal(formData)
	if err != nil {
		return nil, err
	}

	project, err := p.db.CreateProject(p.ctx, database.CreateProjectParams{
		ID:       uuid.New(),
		UserID:   realUserID,
		FormData: formDataJSON,
	})
	if err != nil {
		return nil, err
	}

	return &project, nil
}

func (p *ProjectRepo) GetProjectsByUserID(userID string) ([]database.Project, error) {
	realUserID, err := parseID(userID)
	if err != nil {
		return nil, err
	}

	projects, err := p.db.GetProjectsByUserID(p.ctx, realUserID)
	if err != nil {
		return nil, err
	}

	return projects, nil
}

func (p *ProjectRepo) GetProjectByID(projectID string) (*database.Project, error) {
	realProjectID, err := parseID(projectID)
	if err != nil {
		return nil, err
	}

	project, err := p.db.GetProjectByID(p.ctx, realProjectID)
	if err != nil {
		return nil, err
	}

	return &project, nil
}

func (p *ProjectRepo) GetProjectCountByUserID(userID string) (int, error) {
	realUserID, err := parseID(userID)
	if err != nil {
		return 0, err
	}
	count, err := p.db.CountProjectsByUserID(p.ctx, realUserID)
	if err != nil {
		return 0, err
	}
	return int(count), nil
}
