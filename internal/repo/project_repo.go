package repo

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
)

type ProjectRepo struct {
	db  *database.Queries
	ctx context.Context
}

type FormData struct {
	AppType string `json:"app_type"` // e.g., "mobile", "web", "desktop"
	// Platform        string `json:"platform"`         // e.g., "iOS", "Android", "React", "Vue"
	ExperienceLevel string `json:"experience_level"` // e.g., "beginner", "intermediate", "advanced"
	Description     string `json:"description"`      // project description
}

func NewProject(db *database.Queries) *ProjectRepo {
	return &ProjectRepo{
		db:  db,
		ctx: context.Background(),
	}
}

func parseID(id string) (uuid.UUID, error) {
	RealUserID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}

	return RealUserID, nil
}

func (p *ProjectRepo) CreateProject(userID string, formData FormData) (*database.Project, error) {
	// First parse the userID
	RealUserID, err := parseID(userID)
	if err != nil {
		return nil, err
	}

	// Marshall the data into JSON
	formDataJSON, err := json.Marshal(formData)
	if err != nil {
		return nil, err
	}

	project, err := p.db.CreateProject(p.ctx, database.CreateProjectParams{
		ID:       uuid.New(),
		UserID:   RealUserID,
		FormData: formDataJSON,
	})

	if err != nil {
		return nil, err
	}

	return &project, nil
}

func (p *ProjectRepo) GetProjectsByUserID(userID string) ([]database.Project, error) {
	// First parse the userID
	RealUserID, err := parseID(userID)
	if err != nil {
		return nil, err
	}

	projects, err := p.db.GetProjectsByUserID(p.ctx, RealUserID)
	if err != nil {
		return nil, err
	}

	return projects, nil
}

func (p *ProjectRepo) GetProjectByID(projectID string) (*database.Project, error) {
	// First parse the projectID
	RealProjectID, err := parseID(projectID)
	if err != nil {
		return nil, err
	}

	project, err := p.db.GetProjectByID(p.ctx, RealProjectID)
	if err != nil {
		return nil, err
	}

	return &project, nil
}

func (p *ProjectRepo) GetProjectCountByUserID(userID string) (int, error) {
	RealUserID, err := parseID(userID)
	if err != nil {
		return 0, err
	}
	count, err := p.db.CountProjectsByUserID(p.ctx, RealUserID)
	if err != nil {
		return 0, err
	}
	return int(count), nil
}
