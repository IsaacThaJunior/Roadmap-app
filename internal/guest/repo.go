package guest

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/roadmap/internal/database"
)

var ErrGuestSessionNotFound = errors.New("guest session not found or expired")
var ErrGuestRoadmapAlreadyGenerated = errors.New("this session has already generated a roadmap today")
var ErrGuestRoadmapNotFound = errors.New("no claimable guest roadmap found for this session")

type GuestRepo struct {
	db  *database.Queries
	ctx context.Context
}

func NewGuestRepo(db *database.Queries) *GuestRepo {
	return &GuestRepo{db: db, ctx: context.Background()}
}

func (g *GuestRepo) CreateSession(ip string) (*database.GuestSession, error) {
	token := uuid.New().String()
	session, err := g.db.CreateGuestSession(g.ctx, database.CreateGuestSessionParams{
		ID:           uuid.New(),
		SessionToken: token,
		IpAddress:    ip,
	})
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (g *GuestRepo) GetSession(token string) (*database.GuestSession, error) {
	session, err := g.db.GetGuestSession(g.ctx, token)
	if err != nil {
		return nil, ErrGuestSessionNotFound
	}
	return &session, nil
}

func (g *GuestRepo) CheckAndReserve(token string) error {
	session, err := g.GetSession(token)
	if err != nil {
		return err
	}
	if session.RoadmapGenerated {
		return ErrGuestRoadmapAlreadyGenerated
	}
	return nil
}

func (g *GuestRepo) MarkGenerated(token string) error {
	return g.db.MarkGuestRoadmapGenerated(g.ctx, token)
}

func (g *GuestRepo) SaveRoadmap(token string, formDataBytes, structureBytes []byte) (*database.GuestRoadmap, error) {
	rm, err := g.db.CreateGuestRoadmap(g.ctx, database.CreateGuestRoadmapParams{
		ID:           uuid.New(),
		SessionToken: token,
		FormData:     formDataBytes,
		Structure:    structureBytes,
	})
	if err != nil {
		return nil, err
	}
	return &rm, nil
}

func (g *GuestRepo) GetRoadmap(token string) (*database.GuestRoadmap, error) {
	rm, err := g.db.GetGuestRoadmapBySessionToken(g.ctx, token)
	if err != nil {
		return nil, ErrGuestRoadmapNotFound
	}
	return &rm, nil
}

func (g *GuestRepo) ClaimRoadmap(token string, userID uuid.UUID) error {
	return g.db.ClaimGuestRoadmap(g.ctx, database.ClaimGuestRoadmapParams{
		SessionToken:    token,
		ClaimedByUserID: pgtype.UUID{Bytes: userID, Valid: true},
	})
}

func (g *GuestRepo) CleanupExpired() error {
	if err := g.db.DeleteExpiredGuestRoadmaps(g.ctx); err != nil {
		return err
	}
	return g.db.DeleteExpiredGuestSessions(g.ctx)
}
