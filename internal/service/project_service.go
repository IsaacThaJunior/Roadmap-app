package service

import (
	"fmt"
	"strings"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/repo"
)

// interfaces consumed by ProjectService
type projectCreatorRepo interface {
	CreateProject(userID string, formData repo.FormData) (*database.Project, error)
	GetProjectCountByUserID(userID string) (int, error)
}

type userPlanProvider interface {
	GetUserPlan(userID string) (string, error)
}

type ProjectService struct {
	projectRepo projectCreatorRepo
	userRepo    userPlanProvider
}

const FreePlanMaxProjects = 3

func NewProjectService(projectRepo projectCreatorRepo, userRepo userPlanProvider) *ProjectService {
	return &ProjectService{projectRepo: projectRepo, userRepo: userRepo}
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (s *ProjectService) ValidateFormData(formData repo.FormData) []ValidationError {
	var errs []ValidationError

	if strings.TrimSpace(formData.AppType) == "" {
		errs = append(errs, ValidationError{Field: "app_type", Message: "App type is required"})
	} else {
		valid := map[string]bool{"mobile": true, "web": true, "desktop": true}
		if !valid[strings.ToLower(formData.AppType)] {
			errs = append(errs, ValidationError{Field: "app_type", Message: "App type must be one of: mobile, web, desktop"})
		}
	}

	if strings.TrimSpace(formData.ExperienceLevel) == "" {
		errs = append(errs, ValidationError{Field: "experience_level", Message: "Experience level is required"})
	} else {
		valid := map[string]bool{"beginner": true, "intermediate": true, "advanced": true}
		if !valid[strings.ToLower(formData.ExperienceLevel)] {
			errs = append(errs, ValidationError{Field: "experience_level", Message: "Experience level must be: beginner, intermediate, or advanced"})
		}
	}

	desc := strings.TrimSpace(formData.Description)
	if desc == "" {
		errs = append(errs, ValidationError{Field: "description", Message: "Project description is required"})
	} else if len(desc) < 10 {
		errs = append(errs, ValidationError{Field: "description", Message: "Description must be at least 10 characters"})
	}

	return errs
}

func (s *ProjectService) CheckUserLimit(userID string) error {
	count, err := s.projectRepo.GetProjectCountByUserID(userID)
	if err != nil {
		return fmt.Errorf("failed to check project count: %w", err)
	}
	plan, err := s.userRepo.GetUserPlan(userID)
	if err != nil {
		return fmt.Errorf("failed to check user plan: %w", err)
	}
	if plan == "free" && count >= FreePlanMaxProjects {
		return fmt.Errorf(
			"free plan limited to %d projects. You have %d. Upgrade for unlimited projects",
			FreePlanMaxProjects, count,
		)
	}
	return nil
}

// GetUserPlan exposes the plan lookup so handlers can pass it downstream
// (e.g. to select the right AI prompt tier).
func (s *ProjectService) GetUserPlan(userID string) (string, error) {
	return s.userRepo.GetUserPlan(userID)
}

func (s *ProjectService) CreateProject(userID string, formData repo.FormData) (*database.Project, error) {
	if validationErrors := s.ValidateFormData(formData); len(validationErrors) > 0 {
		return nil, fmt.Errorf("validation failed: %s", FormatValidationErrors(validationErrors))
	}
	if err := s.CheckUserLimit(userID); err != nil {
		return nil, err
	}
	project, err := s.projectRepo.CreateProject(userID, formData)
	if err != nil {
		return nil, fmt.Errorf("failed to create project: %w", err)
	}
	return project, nil
}

func FormatValidationErrors(errs []ValidationError) string {
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Message
	}
	return strings.Join(msgs, "; ")
}
