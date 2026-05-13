package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/roadmap/internal/auth"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/domain"
)

type mockProjectCreatorSvc struct {
	project *database.Project
	err     error
	plan    string
	planErr error
}

func (m *mockProjectCreatorSvc) CreateProject(_ string, _ domain.FormData) (*database.Project, error) {
	return m.project, m.err
}

func (m *mockProjectCreatorSvc) GetUserPlan(_ string) (string, error) {
	return m.plan, m.planErr
}

type mockProjectQuerierRepo struct {
	projects []database.Project
	err      error
}

func (m *mockProjectQuerierRepo) GetProjectsByUserID(_ string) ([]database.Project, error) {
	return m.projects, m.err
}

type mockRoadmapSvc struct {
	roadmap     *database.Roadmap
	generateErr error
	getErr      error
}

func (m *mockRoadmapSvc) GenerateAndSaveRoadmap(_ context.Context, _ string, _ domain.FormData, _ string) (*database.Roadmap, error) {
	return m.roadmap, m.generateErr
}

func (m *mockRoadmapSvc) GetRoadmap(_ context.Context, _ string, _ uuid.UUID) (*database.Roadmap, error) {
	return m.roadmap, m.getErr
}

func newRequest(method, path string, body any) *http.Request {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func record(handler http.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

func newAuthRequest(method, path string, body any, userID uuid.UUID) *http.Request {
	r := newRequest(method, path, body)
	ctx := auth.ContextWithUserID(r.Context(), userID)
	return r.WithContext(ctx)
}

func withChiParam(r *http.Request, key, val string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func newProjectHandler(pSvc projectCreatorSvc, pRepo projectQuerierRepo, rSvc roadmapSvc) *ProjectHandler {
	return NewProjectHandler(pSvc, pRepo, rSvc)
}

func TestSubmitProject_MissingAuth(t *testing.T) {
	h := newProjectHandler(&mockProjectCreatorSvc{}, &mockProjectQuerierRepo{}, &mockRoadmapSvc{})
	w := record(h.SubmitProject, newRequest(http.MethodPost, "/projects", map[string]string{}))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestSubmitProject_CreateProjectError(t *testing.T) {
	uid := uuid.New()
	h := newProjectHandler(
		&mockProjectCreatorSvc{err: errors.New("validation failed")},
		&mockProjectQuerierRepo{},
		&mockRoadmapSvc{},
	)
	w := record(h.SubmitProject, newAuthRequest(http.MethodPost, "/projects", map[string]string{
		"app_type": "web",
	}, uid))
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestSubmitProject_GenerateRoadmapError(t *testing.T) {
	uid := uuid.New()
	project := &database.Project{ID: uuid.New(), UserID: uid}
	h := newProjectHandler(
		&mockProjectCreatorSvc{project: project},
		&mockProjectQuerierRepo{},
		&mockRoadmapSvc{generateErr: errors.New("AI unavailable")},
	)
	w := record(h.SubmitProject, newAuthRequest(http.MethodPost, "/projects", domain.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "a todo app",
	}, uid))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("got %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestSubmitProject_Success(t *testing.T) {
	uid := uuid.New()
	project := &database.Project{ID: uuid.New(), UserID: uid}
	roadmap := &database.Roadmap{ID: uuid.New(), ProjectID: project.ID, Structure: []byte(`{}`)}
	h := newProjectHandler(
		&mockProjectCreatorSvc{project: project},
		&mockProjectQuerierRepo{},
		&mockRoadmapSvc{roadmap: roadmap},
	)
	w := record(h.SubmitProject, newAuthRequest(http.MethodPost, "/projects", domain.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "a todo app",
	}, uid))
	if w.Code != http.StatusCreated {
		t.Errorf("got %d, want %d — body: %s", w.Code, http.StatusCreated, w.Body.String())
	}
}

func TestGetRoadmap_MissingAuth(t *testing.T) {
	h := newProjectHandler(&mockProjectCreatorSvc{}, &mockProjectQuerierRepo{}, &mockRoadmapSvc{})
	r := withChiParam(newRequest(http.MethodGet, "/projects/proj-123/roadmap", nil), "projectID", "proj-123")
	w := record(h.GetRoadmap, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestHandlerGetRoadmap_Forbidden(t *testing.T) {
	uid := uuid.New()
	h := newProjectHandler(
		&mockProjectCreatorSvc{},
		&mockProjectQuerierRepo{},
		&mockRoadmapSvc{getErr: ErrRoadmapForbidden},
	)
	r := withChiParam(
		newAuthRequest(http.MethodGet, "/projects/proj-123/roadmap", nil, uid),
		"projectID", "proj-123",
	)
	w := record(h.GetRoadmap, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("got %d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestHandlerGetRoadmap_Success(t *testing.T) {
	uid := uuid.New()
	roadmap := &database.Roadmap{ID: uuid.New(), ProjectID: uuid.New(), Structure: []byte(`{}`)}
	h := newProjectHandler(
		&mockProjectCreatorSvc{},
		&mockProjectQuerierRepo{},
		&mockRoadmapSvc{roadmap: roadmap},
	)
	r := withChiParam(
		newAuthRequest(http.MethodGet, "/projects/proj-123/roadmap", nil, uid),
		"projectID", "proj-123",
	)
	w := record(h.GetRoadmap, r)
	if w.Code != http.StatusOK {
		t.Errorf("got %d, want %d — body: %s", w.Code, http.StatusOK, w.Body.String())
	}
}

func TestGetUserProjects_MissingAuth(t *testing.T) {
	h := newProjectHandler(&mockProjectCreatorSvc{}, &mockProjectQuerierRepo{}, &mockRoadmapSvc{})
	w := record(h.GetUserProjects, newRequest(http.MethodGet, "/projects", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestGetUserProjects_RepoError(t *testing.T) {
	uid := uuid.New()
	h := newProjectHandler(
		&mockProjectCreatorSvc{},
		&mockProjectQuerierRepo{err: errors.New("db down")},
		&mockRoadmapSvc{},
	)
	w := record(h.GetUserProjects, newAuthRequest(http.MethodGet, "/projects", nil, uid))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("got %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestGetUserProjects_Success(t *testing.T) {
	uid := uuid.New()
	projects := []database.Project{{ID: uuid.New(), UserID: uid}, {ID: uuid.New(), UserID: uid}}
	h := newProjectHandler(
		&mockProjectCreatorSvc{},
		&mockProjectQuerierRepo{projects: projects},
		&mockRoadmapSvc{},
	)
	w := record(h.GetUserProjects, newAuthRequest(http.MethodGet, "/projects", nil, uid))
	if w.Code != http.StatusOK {
		t.Errorf("got %d, want %d", w.Code, http.StatusOK)
	}
}
