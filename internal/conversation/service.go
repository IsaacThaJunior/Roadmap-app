package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/domain"
	"github.com/roadmap/internal/logctx"
	"github.com/roadmap/internal/project"
)

const FreeFollowUpLimit = 5

var ErrFollowUpLimitExceeded = errors.New("follow-up limit reached")
var ErrProFeatureRequired = errors.New("streaming responses require a Pro plan")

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
	SendFollowUp(ctx context.Context, roadmap *domain.Roadmap, history []domain.ConversationMessage, question string) (string, error)
	StreamFollowUp(ctx context.Context, roadmap *domain.Roadmap, history []domain.ConversationMessage, question string, onChunk func(string)) (string, error)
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

type preparedFollowUp struct {
	roadmap *domain.Roadmap
	history []domain.ConversationMessage
	plan    string
}

func (s *ConversationService) prepare(userID uuid.UUID, roadmapID string) (*preparedFollowUp, error) {
	dbRoadmap, err := s.roadmapRepo.GetRoadmapByID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("roadmap not found: %w", err)
	}

	proj, err := s.projectRepo.GetProjectByID(dbRoadmap.ProjectID.String())
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	if proj.UserID != userID {
		return nil, project.ErrRoadmapForbidden
	}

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

	var roadmap domain.Roadmap
	if err := json.Unmarshal(dbRoadmap.Structure, &roadmap); err != nil {
		return nil, fmt.Errorf("failed to parse roadmap structure: %w", err)
	}

	history := make([]domain.ConversationMessage, len(dbMessages))
	for i, msg := range dbMessages {
		history[i] = domain.ConversationMessage{Role: msg.Role, Content: msg.Content}
	}

	return &preparedFollowUp{roadmap: &roadmap, history: history, plan: plan}, nil
}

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

func (s *ConversationService) GetHistory(ctx context.Context, userID uuid.UUID, roadmapID string) ([]database.Message, error) {
	dbRoadmap, err := s.roadmapRepo.GetRoadmapByID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("roadmap not found: %w", err)
	}

	proj, err := s.projectRepo.GetProjectByID(dbRoadmap.ProjectID.String())
	if err != nil {
		return nil, fmt.Errorf("project not found: %w", err)
	}
	if proj.UserID != userID {
		return nil, project.ErrRoadmapForbidden
	}

	messages, err := s.messageRepo.GetMessagesByRoadmapID(roadmapID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch messages: %w", err)
	}

	return messages, nil
}
