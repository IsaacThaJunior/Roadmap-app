package service

import (
	"fmt"
	"strings"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/repo"
)

type ProjectService struct {
	projectRepo *repo.ProjectRepo
	userRepo    *repo.AuthRepo
}

const (
	FreePlanMaxProjects = 3
)

func NewProjectService(projectRepo *repo.ProjectRepo, userRepo *repo.AuthRepo) *ProjectService {
	return &ProjectService{
		projectRepo: projectRepo,
		userRepo:    userRepo,
	}
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (s *ProjectService) ValidateFormData(formData repo.FormData) []ValidationError {
	var errors []ValidationError

	// Validate App Type
	if strings.TrimSpace(formData.AppType) == "" {
		errors = append(errors, ValidationError{
			Field:   "app_type",
			Message: "App type is required",
		})
	} else {
		validAppTypes := map[string]bool{
			"mobile": true, "web": true, "desktop": true,
		}
		if !validAppTypes[strings.ToLower(formData.AppType)] {
			errors = append(errors, ValidationError{
				Field:   "app_type",
				Message: "App type must be one of: mobile, web, desktop",
			})
		}
	}

	// Validate Experience Level
	if strings.TrimSpace(formData.ExperienceLevel) == "" {
		errors = append(errors, ValidationError{
			Field:   "experience_level",
			Message: "Experience level is required",
		})
	} else {
		validLevels := map[string]bool{
			"beginner": true, "intermediate": true, "advanced": true,
		}
		if !validLevels[strings.ToLower(formData.ExperienceLevel)] {
			errors = append(errors, ValidationError{
				Field:   "experience_level",
				Message: "Experience level must be: beginner, intermediate, or advanced",
			})
		}
	}

	// Validate Description
	description := strings.TrimSpace(formData.Description)
	if description == "" {
		errors = append(errors, ValidationError{
			Field:   "description",
			Message: "Project description is required",
		})
	} else if len(description) < 10 {
		errors = append(errors, ValidationError{
			Field:   "description",
			Message: "Description must be at least 10 characters",
		})
	}

	return errors
}

// CheckUserLimit enforces freemium limits
func (s *ProjectService) CheckUserLimit(userID string) error {
	// Get user's project count
	projectCount, err := s.projectRepo.GetProjectCountByUserID(userID)
	if err != nil {
		return fmt.Errorf("failed to check project count: %w", err)
	}

	// Get user's plan
	userPlan, err := s.userRepo.GetUserPlan(userID)
	if err != nil {
		return fmt.Errorf("failed to check user plan: %w", err)
	}

	// Enforce free tier limits
	if userPlan == "free" && projectCount >= FreePlanMaxProjects {
		return fmt.Errorf(
			"free plan limited to %d projects. You have created %d projects. Please upgrade to paid plan for unlimited projects",
			FreePlanMaxProjects,
			projectCount,
		)
	}

	return nil
}

// CreateProject handles the complete project creation flow
func (s *ProjectService) CreateProject(userID string, formData repo.FormData) (*database.Project, error) {

	// Validate form data
	if validationErrors := s.ValidateFormData(formData); len(validationErrors) > 0 {
		return nil, fmt.Errorf("validation failed: %s", FormatValidationErrors(validationErrors))
	}

	// Check user limits (freemium enforcement)
	if err := s.CheckUserLimit(userID); err != nil {
		return nil, err
	}

	// Create project in database
	project, err := s.projectRepo.CreateProject(userID, formData)
	if err != nil {
		return nil, fmt.Errorf("failed to create project: %w", err)
	}

	return project, nil
}

func FormatValidationErrors(errors []ValidationError) string {
	if len(errors) == 0 {
		return ""
	}

	messages := make([]string, len(errors))
	for i, err := range errors {
		messages[i] = err.Message
	}
	return strings.Join(messages, "; ")
}
