package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/repo"
)

// ---- mocks ----

type mockRoadmapPersister struct {
	saved    *database.Roadmap
	saveErr  error
	fetched  *database.Roadmap
	fetchErr error
}

func (m *mockRoadmapPersister) CreateRoadmap(_ string, structure []byte) (*database.Roadmap, error) {
	if m.saveErr != nil {
		return nil, m.saveErr
	}
	r := &database.Roadmap{Structure: structure}
	return r, nil
}
func (m *mockRoadmapPersister) GetRoadmapByProjectID(_ string) (*database.Roadmap, error) {
	return m.fetched, m.fetchErr
}

type mockProjectGetter struct {
	project    *database.Project
	projectErr error
}

func (m *mockProjectGetter) GetProjectByID(_ string) (*database.Project, error) {
	return m.project, m.projectErr
}

type mockRoadmapAI struct {
	roadmap *Roadmap
	err     error
}

func (m *mockRoadmapAI) GenerateRoadmap(_ context.Context, _ repo.FormData) (*Roadmap, error) {
	return m.roadmap, m.err
}

func (m *mockRoadmapAI) GenerateProRoadmap(_ context.Context, _ repo.FormData) (*Roadmap, error) {
	return m.roadmap, m.err
}

// ---- GetRoadmap ----

func TestGetRoadmap_ProjectNotFound(t *testing.T) {
	svc := NewRoadmapService(
		&mockRoadmapPersister{},
		&mockProjectGetter{projectErr: errors.New("not found")},
		&mockRoadmapAI{},
	)
	_, err := svc.GetRoadmap(context.Background(), "proj-id", uuid.New())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestGetRoadmap_Forbidden(t *testing.T) {
	ownerID := uuid.New()
	project := &database.Project{ID: uuid.New(), UserID: ownerID}
	svc := NewRoadmapService(
		&mockRoadmapPersister{fetched: &database.Roadmap{}},
		&mockProjectGetter{project: project},
		&mockRoadmapAI{},
	)
	requester := uuid.New() // different user
	_, err := svc.GetRoadmap(context.Background(), "proj-id", requester)
	if !errors.Is(err, ErrRoadmapForbidden) {
		t.Errorf("expected ErrRoadmapForbidden, got %v", err)
	}
}

func TestGetRoadmap_Success(t *testing.T) {
	ownerID := uuid.New()
	project := &database.Project{ID: uuid.New(), UserID: ownerID}
	roadmap := &database.Roadmap{ID: uuid.New()}
	svc := NewRoadmapService(
		&mockRoadmapPersister{fetched: roadmap},
		&mockProjectGetter{project: project},
		&mockRoadmapAI{},
	)
	got, err := svc.GetRoadmap(context.Background(), "proj-id", ownerID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != roadmap.ID {
		t.Errorf("returned wrong roadmap")
	}
}

// ---- GenerateAndSaveRoadmap ----

func TestGenerateAndSaveRoadmap_AIError(t *testing.T) {
	svc := NewRoadmapService(
		&mockRoadmapPersister{},
		&mockProjectGetter{},
		&mockRoadmapAI{err: errors.New("AI unavailable")},
	)
	_, err := svc.GenerateAndSaveRoadmap(context.Background(), "proj-id", repo.FormData{}, "free")
	if err == nil {
		t.Fatal("expected AI error, got nil")
	}
}

func TestGenerateAndSaveRoadmap_SaveError(t *testing.T) {
	svc := NewRoadmapService(
		&mockRoadmapPersister{saveErr: errors.New("db down")},
		&mockProjectGetter{},
		&mockRoadmapAI{roadmap: &Roadmap{Title: "T"}},
	)
	_, err := svc.GenerateAndSaveRoadmap(context.Background(), "proj-id", repo.FormData{}, "free")
	if err == nil {
		t.Fatal("expected save error, got nil")
	}
}

func TestGenerateAndSaveRoadmap_Success(t *testing.T) {
	generated := &Roadmap{Title: "My Roadmap", Overview: "overview", Phases: []RoadmapPhase{}}
	svc := NewRoadmapService(
		&mockRoadmapPersister{},
		&mockProjectGetter{},
		&mockRoadmapAI{roadmap: generated},
	)
	saved, err := svc.GenerateAndSaveRoadmap(context.Background(), "proj-id", repo.FormData{}, "free")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got Roadmap
	if err := json.Unmarshal(saved.Structure, &got); err != nil {
		t.Fatalf("structure is not valid JSON: %v", err)
	}
	if got.Title != "My Roadmap" {
		t.Errorf("got title %q, want %q", got.Title, "My Roadmap")
	}
}
