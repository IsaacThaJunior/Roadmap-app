package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/roadmap/internal/repo"
)

const FreeFollowUpLimit = 5

var ErrFollowUpLimitExceeded = errors.New("follow-up limit reached")

type ConversationService struct {
	messageRepo *repo.MessageRepo
	roadmapRepo *repo.RoadmapRepo
	authRepo    *repo.AuthRepo
	aiService   *AIService
}

func NewConversationService(
	messageRepo *repo.MessageRepo,
	roadmapRepo *repo.RoadmapRepo,
	authRepo *repo.AuthRepo,
	aiService *AIService,
) *ConversationService {
	return &ConversationService{
		messageRepo: messageRepo,
		roadmapRepo: roadmapRepo,
		authRepo:    authRepo,
		aiService:   aiService,
	}
}

// CheckFollowUpLimit counts how many questions the user has already asked on
// this roadmap and enforces the free tier ceiling. Returns ErrFollowUpLimitExceeded
// if they've hit the limit, with an upgrade prompt embedded in the message.
func (s *ConversationService) CheckFollowUpLimit(userID uuid.UUID, roadmapID string) error {
	plan, err := s.authRepo.GetUserPlan(userID.String())
	if err != nil {
		return fmt.Errorf("failed to check user plan: %w", err)
	}

	if plan != "free" {
		return nil
	}

	messages, err := s.messageRepo.GetMessagesByRoadmapID(roadmapID)
	if err != nil {
		return fmt.Errorf("failed to count follow-ups: %w", err)
	}

	count := 0
	for _, msg := range messages {
		if msg.Role == "user" {
			count++
		}
	}

	if count >= FreeFollowUpLimit {
		return fmt.Errorf("%w: free plan allows %d follow-up questions per roadmap. Upgrade to continue the conversation",
			ErrFollowUpLimitExceeded, FreeFollowUpLimit)
	}

	return nil
}

// AskFollowUp enforces the limit, loads conversation history, calls the AI,
// then persists both the user's question and the AI's answer.
func (s *ConversationService) AskFollowUp(ctx context.Context, userID uuid.UUID, roadmapID, question string) (string, error) {
	if err := s.CheckFollowUpLimit(userID, roadmapID); err != nil {
		return "", err
	}

	dbMessages, err := s.messageRepo.GetMessagesByRoadmapID(roadmapID)
	if err != nil {
		return "", fmt.Errorf("failed to load conversation history: %w", err)
	}

	dbRoadmap, err := s.roadmapRepo.GetRoadmapByID(roadmapID)
	if err != nil {
		return "", fmt.Errorf("failed to load roadmap: %w", err)
	}

	var roadmap Roadmap
	if err := json.Unmarshal(dbRoadmap.Structure, &roadmap); err != nil {
		return "", fmt.Errorf("failed to parse roadmap structure: %w", err)
	}

	history := make([]ConversationMessage, len(dbMessages))
	for i, msg := range dbMessages {
		history[i] = ConversationMessage{Role: msg.Role, Content: msg.Content}
	}

	answer, err := s.aiService.SendFollowUp(ctx, &roadmap, history, question)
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
