package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/roadmap/internal/auth"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/logctx"
	"github.com/roadmap/internal/project"
	"github.com/roadmap/internal/sender"
)

type conversationSvc interface {
	AskFollowUp(ctx context.Context, userID uuid.UUID, roadmapID, question string) (string, error)
	StreamFollowUp(ctx context.Context, userID uuid.UUID, roadmapID, question string, onChunk func(string)) error
	GetHistory(ctx context.Context, userID uuid.UUID, roadmapID string) ([]database.Message, error)
}

type ConversationHandler struct {
	conversationSvc conversationSvc
}

func NewConversationHandler(svc conversationSvc) *ConversationHandler {
	return &ConversationHandler{conversationSvc: svc}
}

type askQuestionRequest struct {
	Question string `json:"question"`
}

type askQuestionResponse struct {
	Answer string `json:"answer"`
}

func (h *ConversationHandler) AskQuestion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	roadmapID := chi.URLParam(r, "roadmapID")
	if roadmapID == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("missing roadmapID"))
		return
	}

	var req askQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}
	if req.Question == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("question is required"))
		return
	}

	answer, err := h.conversationSvc.AskFollowUp(ctx, userID, roadmapID, req.Question)
	if err != nil {
		if errors.Is(err, ErrFollowUpLimitExceeded) {
			sender.RespondWithError(ctx, w, http.StatusPaymentRequired, err)
			return
		}
		if errors.Is(err, project.ErrRoadmapForbidden) {
			sender.RespondWithError(ctx, w, http.StatusForbidden, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusOK, askQuestionResponse{Answer: answer})
}

func (h *ConversationHandler) AskQuestionStream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	roadmapID := chi.URLParam(r, "roadmapID")
	if roadmapID == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("missing roadmapID"))
		return
	}

	var req askQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}
	if req.Question == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("question is required"))
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, errors.New("streaming not supported"))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	err := h.conversationSvc.StreamFollowUp(ctx, userID, roadmapID, req.Question, func(chunk string) {
		fmt.Fprintf(w, "data: %s\n\n", chunk)
		flusher.Flush()
	})
	if err != nil {
		if errors.Is(err, ErrFollowUpLimitExceeded) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", http.StatusText(http.StatusPaymentRequired))
		} else if errors.Is(err, ErrProFeatureRequired) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", http.StatusText(http.StatusPaymentRequired))
		} else if errors.Is(err, project.ErrRoadmapForbidden) {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", http.StatusText(http.StatusForbidden))
		} else {
			fmt.Fprintf(w, "event: error\ndata: internal server error\n\n")
		}
		flusher.Flush()
		return
	}

	fmt.Fprintf(w, "event: done\ndata: [DONE]\n\n")
	flusher.Flush()
}

func (h *ConversationHandler) GetConversationHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	roadmapID := chi.URLParam(r, "roadmapID")
	if roadmapID == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("missing roadmapID"))
		return
	}

	messages, err := h.conversationSvc.GetHistory(ctx, userID, roadmapID)
	if err != nil {
		if errors.Is(err, project.ErrRoadmapForbidden) {
			sender.RespondWithError(ctx, w, http.StatusForbidden, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusOK, messages)
}
