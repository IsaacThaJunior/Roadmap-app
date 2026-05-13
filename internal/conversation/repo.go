package conversation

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

func parseID(id string) (uuid.UUID, error) {
	realID, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	return realID, nil
}
