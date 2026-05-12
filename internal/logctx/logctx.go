package logctx

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

type key struct{}

type LogContext struct {
	mu           sync.Mutex
	UserID       *uuid.UUID
	ProjectID    *uuid.UUID
	RoadmapID    *uuid.UUID
	Error        error
	Plan         string
	AIDurationMs int64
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

func (l *LogContext) SetPlan(plan string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Plan = plan
}

// SetAIDuration records how long the AI HTTP call took so the request logger
// can emit it as a separate field alongside total request duration.
func (l *LogContext) SetAIDuration(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.AIDurationMs = d.Milliseconds()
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
