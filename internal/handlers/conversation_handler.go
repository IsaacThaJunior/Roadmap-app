package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/roadmap/internal/logctx"
	"github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/sender"
	"github.com/roadmap/internal/service"
)

type ConversationHandler struct {
	conversationService *service.ConversationService
}

func NewConversationHandler(conversationService *service.ConversationService) *ConversationHandler {
	return &ConversationHandler{conversationService: conversationService}
}

type askQuestionRequest struct {
	RoadmapID string `json:"roadmap_id"`
	Question  string `json:"question"`
}

type askQuestionResponse struct {
	Answer string `json:"answer"`
}

func (h *ConversationHandler) AskQuestion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := middleware.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	var req askQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}

	if req.RoadmapID == "" || req.Question == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("roadmap_id and question are required"))
		return
	}

	answer, err := h.conversationService.AskFollowUp(ctx, userID, req.RoadmapID, req.Question)
	if err != nil {
		if errors.Is(err, service.ErrFollowUpLimitExceeded) {
			sender.RespondWithError(ctx, w, http.StatusPaymentRequired, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusOK, askQuestionResponse{Answer: answer})
}
