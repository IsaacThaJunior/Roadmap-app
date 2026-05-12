package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/logctx"
)

const FreeFollowUpLimit = 5

var ErrFollowUpLimitExceeded = errors.New("follow-up limit reached")
var ErrProFeatureRequired = errors.New("streaming responses require a Pro plan")

// interfaces consumed by ConversationService
type messageStorer interface {
	SaveMessage(roadmapID, role, content string) (*database.Message, error)
	GetMessagesByRoadmapID(roadmapID string) ([]database.Message, error)
}

type roadmapByIDFetcher interface {
	GetRoadmapByID(roadmapID string) (*database.Roadmap, error)
}

type projectByIDFetcher interface {
	GetProjectByID(projectID string) (*database.Project, error)
}

type planProvider interface {
	GetUserPlan(userID string) (string, error)
}

type followUpAIProvider interface {
	SendFollowUp(ctx context.Context, roadmap *Roadmap, history []ConversationMessage, question string) (string, error)
	StreamFollowUp(ctx context.Context, roadmap *Roadmap, history []ConversationMessage, question string, onChunk func(string)) (string, error)
}

type ConversationService struct {
	messageRepo messageStorer
	roadmapRepo roadmapByIDFetcher
	projectRepo projectByIDFetcher
	authRepo    planProvider
	aiService   followUpAIProvider
}

func NewConversationService(
	messageRepo messageStorer,
	roadmapRepo roadmapByIDFetcher,
	projectRepo projectByIDFetcher,
	authRepo planProvider,
	aiService followUpAIProvider,
) *ConversationService {
	return &ConversationService{
		messageRepo: messageRepo,
		roadmapRepo: roadmapRepo,
		projectRepo: projectRepo,
		authRepo:    authRepo,
		aiService:   aiService,
	}
}

// preparedFollowUp holds the validated, parsed data shared by AskFollowUp and StreamFollowUp.
type preparedFollowUp struct {
	roadmap *Roadmap
	history []ConversationMessage
	plan    string
}

// prepare owns every step that is common to both AskFollowUp and StreamFollowUp:
// ownership check, single message fetch, limit check, roadmap unmarshal.
func (s *ConversationService) prepare(userID uuid.UUID, roadmapID string) (*preparedFollowUp, error) {
	dbRoadmap, err := s.roadmapRepo.GetRoadmapByID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("roadmap not found: %w", err)
	}

	project, err := s.projectRepo.GetProjectByID(dbRoadmap.ProjectID.String())
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	if project.UserID != userID {
		return nil, ErrRoadmapForbidden
	}

	// Fetch messages ONCE — used for both the limit check and conversation history.
	dbMessages, err := s.messageRepo.GetMessagesByRoadmapID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("failed to load conversation history: %w", err)
	}

	plan, err := s.authRepo.GetUserPlan(userID.String())
	if err != nil {
		return nil, fmt.Errorf("failed to check user plan: %w", err)
	}
	if err := s.checkFollowUpLimit(plan, dbMessages); err != nil {
		return nil, err
	}

	var roadmap Roadmap
	if err := json.Unmarshal(dbRoadmap.Structure, &roadmap); err != nil {
		return nil, fmt.Errorf("failed to parse roadmap structure: %w", err)
	}

	history := make([]ConversationMessage, len(dbMessages))
	for i, msg := range dbMessages {
		history[i] = ConversationMessage{Role: msg.Role, Content: msg.Content}
	}

	return &preparedFollowUp{roadmap: &roadmap, history: history, plan: plan}, nil
}

// checkFollowUpLimit counts user-role messages against the free tier ceiling.
// It is private — callers pass the already-fetched slice to avoid a second DB round-trip.
func (s *ConversationService) checkFollowUpLimit(plan string, messages []database.Message) error {
	if plan != "free" {
		return nil
	}
	count := 0
	for _, msg := range messages {
		if msg.Role == "user" {
			count++
		}
	}
	if count >= FreeFollowUpLimit {
		return fmt.Errorf("%w: free plan allows %d follow-up questions per roadmap. Upgrade to continue",
			ErrFollowUpLimitExceeded, FreeFollowUpLimit)
	}
	return nil
}

// AskFollowUp verifies ownership, enforces the limit, calls the AI, and
// persists both the user question and AI answer.
func (s *ConversationService) AskFollowUp(ctx context.Context, userID uuid.UUID, roadmapID, question string) (string, error) {
	p, err := s.prepare(userID, roadmapID)
	if err != nil {
		return "", err
	}
	logctx.Get(ctx).SetPlan(p.plan)

	answer, err := s.aiService.SendFollowUp(ctx, p.roadmap, p.history, question)
	if err != nil {
		return "", fmt.Errorf("AI follow-up failed: %w", err)
	}

	if _, err := s.messageRepo.SaveMessage(roadmapID, "user", question); err != nil {
		return "", fmt.Errorf("failed to save user message: %w", err)
	}
	if _, err := s.messageRepo.SaveMessage(roadmapID, "assistant", answer); err != nil {
		return "", fmt.Errorf("failed to save AI response: %w", err)
	}

	return answer, nil
}

// StreamFollowUp is identical to AskFollowUp but streams chunks via onChunk as
// they arrive from the AI. Streaming is a Pro-only feature.
func (s *ConversationService) StreamFollowUp(ctx context.Context, userID uuid.UUID, roadmapID, question string, onChunk func(string)) error {
	p, err := s.prepare(userID, roadmapID)
	if err != nil {
		return err
	}
	logctx.Get(ctx).SetPlan(p.plan)
	if p.plan != "pro" {
		return ErrProFeatureRequired
	}

	answer, err := s.aiService.StreamFollowUp(ctx, p.roadmap, p.history, question, onChunk)
	if err != nil {
		return fmt.Errorf("AI streaming failed: %w", err)
	}

	if _, err := s.messageRepo.SaveMessage(roadmapID, "user", question); err != nil {
		return fmt.Errorf("failed to save user message: %w", err)
	}
	if _, err := s.messageRepo.SaveMessage(roadmapID, "assistant", answer); err != nil {
		return fmt.Errorf("failed to save AI response: %w", err)
	}

	return nil
}

// GetHistory verifies ownership then returns all messages for a roadmap, oldest
// first, ready to display in the chat UI on revisit.
func (s *ConversationService) GetHistory(ctx context.Context, userID uuid.UUID, roadmapID string) ([]database.Message, error) {
	dbRoadmap, err := s.roadmapRepo.GetRoadmapByID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("roadmap not found: %w", err)
	}

	project, err := s.projectRepo.GetProjectByID(dbRoadmap.ProjectID.String())
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	if project.UserID != userID {
		return nil, ErrRoadmapForbidden
	}

	messages, err := s.messageRepo.GetMessagesByRoadmapID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch messages: %w", err)
	}

	return messages, nil
}
