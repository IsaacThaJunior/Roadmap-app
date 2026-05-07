package service

import (
	"errors"
	"testing"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/repo"
)

// ---- mocks ----

type mockProjectRepo struct {
	projects []database.Project
	count    int
	countErr error
	createFn func(userID string, fd repo.FormData) (*database.Project, error)
}

func (m *mockProjectRepo) CreateProject(userID string, fd repo.FormData) (*database.Project, error) {
	if m.createFn != nil {
		return m.createFn(userID, fd)
	}
	p := &database.Project{}
	return p, nil
}

func (m *mockProjectRepo) GetProjectCountByUserID(_ string) (int, error) {
	return m.count, m.countErr
}

type mockUserPlan struct {
	plan string
	err  error
}

func (m *mockUserPlan) GetUserPlan(_ string) (string, error) {
	return m.plan, m.err
}

// ---- ValidateFormData ----

func TestValidateFormData(t *testing.T) {
	svc := &ProjectService{}

	cases := []struct {
		name      string
		input     repo.FormData
		wantField string // empty means no error expected
	}{
		{"valid", repo.FormData{AppType: "web", ExperienceLevel: "beginner", Description: "a detailed description"}, ""},
		{"missing app type", repo.FormData{ExperienceLevel: "beginner", Description: "long enough"}, "app_type"},
		{"invalid app type", repo.FormData{AppType: "console", ExperienceLevel: "beginner", Description: "long enough"}, "app_type"},
		{"missing level", repo.FormData{AppType: "web", Description: "long enough"}, "experience_level"},
		{"invalid level", repo.FormData{AppType: "web", ExperienceLevel: "expert", Description: "long enough"}, "experience_level"},
		{"missing description", repo.FormData{AppType: "web", ExperienceLevel: "beginner"}, "description"},
		{"short description", repo.FormData{AppType: "web", ExperienceLevel: "beginner", Description: "short"}, "description"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := svc.ValidateFormData(tc.input)
			if tc.wantField == "" {
				if len(errs) != 0 {
					t.Errorf("expected no errors, got %v", errs)
				}
				return
			}
			found := false
			for _, e := range errs {
				if e.Field == tc.wantField {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected error on field %q, got %v", tc.wantField, errs)
			}
		})
	}
}

// ---- CheckUserLimit ----

func TestCheckUserLimit_FreePlanUnderLimit(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{count: 2},
		&mockUserPlan{plan: "free"},
	)
	if err := svc.CheckUserLimit("uid"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCheckUserLimit_FreePlanAtLimit(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{count: FreePlanMaxProjects},
		&mockUserPlan{plan: "free"},
	)
	if err := svc.CheckUserLimit("uid"); err == nil {
		t.Error("expected limit error, got nil")
	}
}

func TestCheckUserLimit_PaidPlanNoLimit(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{count: 100},
		&mockUserPlan{plan: "pro"},
	)
	if err := svc.CheckUserLimit("uid"); err != nil {
		t.Errorf("unexpected error for paid user: %v", err)
	}
}

func TestCheckUserLimit_CountError(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{countErr: errors.New("db down")},
		&mockUserPlan{plan: "free"},
	)
	if err := svc.CheckUserLimit("uid"); err == nil {
		t.Error("expected error from count failure, got nil")
	}
}

// ---- CreateProject ----

func TestCreateProject_ValidationFails(t *testing.T) {
	svc := NewProjectService(&mockProjectRepo{}, &mockUserPlan{plan: "free"})
	_, err := svc.CreateProject("uid", repo.FormData{}) // all fields empty
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}
}

func TestCreateProject_LimitExceeded(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{count: FreePlanMaxProjects},
		&mockUserPlan{plan: "free"},
	)
	_, err := svc.CreateProject("uid", repo.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "a long enough description",
	})
	if err == nil {
		t.Fatal("expected limit error, got nil")
	}
}

func TestCreateProject_Success(t *testing.T) {
	svc := NewProjectService(
		&mockProjectRepo{count: 0},
		&mockUserPlan{plan: "free"},
	)
	project, err := svc.CreateProject("uid", repo.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "a long enough description",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if project == nil {
		t.Fatal("expected project, got nil")
	}
}
