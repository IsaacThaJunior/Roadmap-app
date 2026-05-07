package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
)

// ---- mocks ----

type mockMessageStorer struct {
	messages   []database.Message
	messagesErr error
	savedRoles []string
	saveErr    error
}

func (m *mockMessageStorer) SaveMessage(_ string, role, _ string) (*database.Message, error) {
	if m.saveErr != nil {
		return nil, m.saveErr
	}
	m.savedRoles = append(m.savedRoles, role)
	return &database.Message{Role: role}, nil
}

func (m *mockMessageStorer) GetMessagesByRoadmapID(_ string) ([]database.Message, error) {
	return m.messages, m.messagesErr
}

type mockRoadmapFetcher struct {
	roadmap    *database.Roadmap
	roadmapErr error
}

func (m *mockRoadmapFetcher) GetRoadmapByID(_ string) (*database.Roadmap, error) {
	return m.roadmap, m.roadmapErr
}

type mockProjectFetcher struct {
	project    *database.Project
	projectErr error
}

func (m *mockProjectFetcher) GetProjectByID(_ string) (*database.Project, error) {
	return m.project, m.projectErr
}

type mockPlanProvider struct {
	plan string
	err  error
}

func (m *mockPlanProvider) GetUserPlan(_ string) (string, error) {
	return m.plan, m.err
}

type mockFollowUpAI struct {
	answer      string
	err         error
	streamChunks []string
	streamErr   error
}

func (m *mockFollowUpAI) SendFollowUp(_ context.Context, _ *Roadmap, _ []ConversationMessage, _ string) (string, error) {
	return m.answer, m.err
}

func (m *mockFollowUpAI) StreamFollowUp(_ context.Context, _ *Roadmap, _ []ConversationMessage, _ string, onChunk func(string)) (string, error) {
	if m.streamErr != nil {
		return "", m.streamErr
	}
	for _, c := range m.streamChunks {
		onChunk(c)
	}
	full := ""
	for _, c := range m.streamChunks {
		full += c
	}
	return full, nil
}

// helpers

func validRoadmapBytes() []byte {
	b, _ := json.Marshal(Roadmap{Title: "T", Overview: "O"})
	return b
}

func newConvSvc(msgs *mockMessageStorer, rm *mockRoadmapFetcher, proj *mockProjectFetcher, plan *mockPlanProvider, ai *mockFollowUpAI) *ConversationService {
	return NewConversationService(msgs, rm, proj, plan, ai)
}

// ---- AskFollowUp ----

func TestAskFollowUp_RoadmapNotFound(t *testing.T) {
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmapErr: errors.New("not found")},
		&mockProjectFetcher{},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{answer: "ok"},
	)
	_, err := svc.AskFollowUp(context.Background(), uuid.New(), "rm-id", "q")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestAskFollowUp_Forbidden(t *testing.T) {
	ownerID := uuid.New()
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{answer: "ok"},
	)
	_, err := svc.AskFollowUp(context.Background(), uuid.New(), "rm-id", "q") // different user
	if !errors.Is(err, ErrRoadmapForbidden) {
		t.Errorf("expected ErrRoadmapForbidden, got %v", err)
	}
}

func TestAskFollowUp_LimitExceeded(t *testing.T) {
	ownerID := uuid.New()
	// 5 existing user messages — at the limit
	msgs := make([]database.Message, FreeFollowUpLimit)
	for i := range msgs {
		msgs[i] = database.Message{Role: "user"}
	}
	svc := newConvSvc(
		&mockMessageStorer{messages: msgs},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{answer: "ok"},
	)
	_, err := svc.AskFollowUp(context.Background(), ownerID, "rm-id", "q")
	if !errors.Is(err, ErrFollowUpLimitExceeded) {
		t.Errorf("expected ErrFollowUpLimitExceeded, got %v", err)
	}
}

func TestAskFollowUp_PaidPlanNoLimit(t *testing.T) {
	ownerID := uuid.New()
	// 100 messages — would fail on free plan
	msgs := make([]database.Message, 100)
	for i := range msgs {
		msgs[i] = database.Message{Role: "user"}
	}
	msgStore := &mockMessageStorer{messages: msgs}
	svc := newConvSvc(
		msgStore,
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "pro"},
		&mockFollowUpAI{answer: "great answer"},
	)
	answer, err := svc.AskFollowUp(context.Background(), ownerID, "rm-id", "q")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer != "great answer" {
		t.Errorf("got %q, want %q", answer, "great answer")
	}
}

func TestAskFollowUp_AIError(t *testing.T) {
	ownerID := uuid.New()
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{err: errors.New("AI down")},
	)
	_, err := svc.AskFollowUp(context.Background(), ownerID, "rm-id", "q")
	if err == nil {
		t.Fatal("expected AI error, got nil")
	}
}

func TestAskFollowUp_Success_SavesBothMessages(t *testing.T) {
	ownerID := uuid.New()
	msgStore := &mockMessageStorer{}
	svc := newConvSvc(
		msgStore,
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{answer: "the answer"},
	)
	answer, err := svc.AskFollowUp(context.Background(), ownerID, "rm-id", "my question")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer != "the answer" {
		t.Errorf("got %q, want %q", answer, "the answer")
	}
	if len(msgStore.savedRoles) != 2 || msgStore.savedRoles[0] != "user" || msgStore.savedRoles[1] != "assistant" {
		t.Errorf("expected [user, assistant] saved, got %v", msgStore.savedRoles)
	}
}

// ---- StreamFollowUp ----

func TestStreamFollowUp_Forbidden(t *testing.T) {
	ownerID := uuid.New()
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{},
	)
	err := svc.StreamFollowUp(context.Background(), uuid.New(), "rm-id", "q", func(string) {})
	if !errors.Is(err, ErrRoadmapForbidden) {
		t.Errorf("expected ErrRoadmapForbidden, got %v", err)
	}
}

func TestStreamFollowUp_FreePlanRejected(t *testing.T) {
	ownerID := uuid.New()
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{},
	)
	err := svc.StreamFollowUp(context.Background(), ownerID, "rm-id", "q", func(string) {})
	if !errors.Is(err, ErrProFeatureRequired) {
		t.Errorf("expected ErrProFeatureRequired, got %v", err)
	}
}

func TestStreamFollowUp_Success_DeliversChunks(t *testing.T) {
	ownerID := uuid.New()
	msgStore := &mockMessageStorer{}
	svc := newConvSvc(
		msgStore,
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New(), Structure: validRoadmapBytes()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "pro"},
		&mockFollowUpAI{streamChunks: []string{"chunk1", "chunk2"}},
	)

	var received []string
	err := svc.StreamFollowUp(context.Background(), ownerID, "rm-id", "q", func(c string) {
		received = append(received, c)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(received) != 2 {
		t.Errorf("got %d chunks, want 2", len(received))
	}
	if len(msgStore.savedRoles) != 2 {
		t.Errorf("expected 2 saved messages, got %d", len(msgStore.savedRoles))
	}
}

// ---- GetHistory ----

func TestGetHistory_RoadmapNotFound(t *testing.T) {
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmapErr: errors.New("not found")},
		&mockProjectFetcher{},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{},
	)
	_, err := svc.GetHistory(context.Background(), uuid.New(), "rm-id")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestGetHistory_Forbidden(t *testing.T) {
	ownerID := uuid.New()
	svc := newConvSvc(
		&mockMessageStorer{},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{},
	)
	_, err := svc.GetHistory(context.Background(), uuid.New(), "rm-id")
	if !errors.Is(err, ErrRoadmapForbidden) {
		t.Errorf("expected ErrRoadmapForbidden, got %v", err)
	}
}

func TestGetHistory_Success(t *testing.T) {
	ownerID := uuid.New()
	want := []database.Message{
		{Role: "user", Content: "q1"},
		{Role: "assistant", Content: "a1"},
	}
	svc := newConvSvc(
		&mockMessageStorer{messages: want},
		&mockRoadmapFetcher{roadmap: &database.Roadmap{ProjectID: uuid.New()}},
		&mockProjectFetcher{project: &database.Project{UserID: ownerID}},
		&mockPlanProvider{plan: "free"},
		&mockFollowUpAI{},
	)
	msgs, err := svc.GetHistory(context.Background(), ownerID, "rm-id")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != 2 {
		t.Errorf("got %d messages, want 2", len(msgs))
	}
}
