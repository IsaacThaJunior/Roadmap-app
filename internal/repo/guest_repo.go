package repo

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

// CreateSession creates a new guest session for the given IP and returns the session token.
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

// GetSession returns a valid (non-expired) session by token.
func (g *GuestRepo) GetSession(token string) (*database.GuestSession, error) {
	session, err := g.db.GetGuestSession(g.ctx, token)
	if err != nil {
		return nil, ErrGuestSessionNotFound
	}
	return &session, nil
}

// CheckAndReserve verifies the session has not already generated a roadmap today.
// It returns ErrGuestRoadmapAlreadyGenerated if the limit is hit.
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

// MarkGenerated flips roadmap_generated to TRUE so the session cannot generate again today.
func (g *GuestRepo) MarkGenerated(token string) error {
	return g.db.MarkGuestRoadmapGenerated(g.ctx, token)
}

// SaveRoadmap persists the generated roadmap against the session token.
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

// GetRoadmap returns the unclaimed, non-expired guest roadmap for a session.
func (g *GuestRepo) GetRoadmap(token string) (*database.GuestRoadmap, error) {
	rm, err := g.db.GetGuestRoadmapBySessionToken(g.ctx, token)
	if err != nil {
		return nil, ErrGuestRoadmapNotFound
	}
	return &rm, nil
}

// ClaimRoadmap links the guest roadmap to a real user account.
func (g *GuestRepo) ClaimRoadmap(token string, userID uuid.UUID) error {
	return g.db.ClaimGuestRoadmap(g.ctx, database.ClaimGuestRoadmapParams{
		SessionToken:    token,
		ClaimedByUserID: pgtype.UUID{Bytes: userID, Valid: true},
	})
}

// CleanupExpired deletes all expired guest sessions and roadmaps.
func (g *GuestRepo) CleanupExpired() error {
	if err := g.db.DeleteExpiredGuestRoadmaps(g.ctx); err != nil {
		return err
	}
	return g.db.DeleteExpiredGuestSessions(g.ctx)
}
