package logctx

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

type key struct{}

type LogContext struct {
	mu        sync.Mutex
	UserID    *uuid.UUID
	ProjectID *uuid.UUID
	RoadmapID *uuid.UUID
	Error     error
}

func (l *LogContext) SetUserID(id uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.UserID = &id
}

func (l *LogContext) SetProjectID(id uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ProjectID = &id
}

func (l *LogContext) SetRoadmapID(id uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.RoadmapID = &id
}

func (l *LogContext) SetError(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Error = err
}

func New(ctx context.Context) (context.Context, *LogContext) {
	lc := &LogContext{}
	return context.WithValue(ctx, key{}, lc), lc
}

func Get(ctx context.Context) *LogContext {
	lc, ok := ctx.Value(key{}).(*LogContext)
	if !ok {
		return &LogContext{}
	}
	return lc
}
