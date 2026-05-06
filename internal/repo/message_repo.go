package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
)

type MessageRepo struct {
	db  *database.Queries
	ctx context.Context
}

func NewMessageRepo(db *database.Queries) *MessageRepo {
	return &MessageRepo{
		db:  db,
		ctx: context.Background(),
	}
}

// SaveMessage inserts a single message into the messages table.
// role must be "user" or "assistant".
func (m *MessageRepo) SaveMessage(roadmapID, role, content string) (*database.Message, error) {
	realRoadmapID, err := parseID(roadmapID)
	if err != nil {
		return nil, err
	}

	msg, err := m.db.CreateMessage(m.ctx, database.CreateMessageParams{
		ID:        uuid.New(),
		RoadmapID: realRoadmapID,
		Role:      role,
		Content:   content,
	})
	if err != nil {
		return nil, err
	}

	return &msg, nil
}

// GetMessagesByRoadmapID fetches all messages for a roadmap ordered oldest
// first, matching the order the AI expects for conversation context.
func (m *MessageRepo) GetMessagesByRoadmapID(roadmapID string) ([]database.Message, error) {
	realRoadmapID, err := parseID(roadmapID)
	if err != nil {
		return nil, err
	}

	messages, err := m.db.GetMessagesByRoadmapID(m.ctx, realRoadmapID)
	if err != nil {
		return nil, err
	}

	return messages, nil
}
