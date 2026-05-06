package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/roadmap/internal/logctx"
	"github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/repo"
	"github.com/roadmap/internal/sender"
	"github.com/roadmap/internal/service"
)

type ProjectHandler struct {
	projectService *service.ProjectService
	projectRepo    *repo.ProjectRepo
	roadmapService *service.RoadmapService
}

func NewProjectHandler(
	projectService *service.ProjectService,
	projectRepo *repo.ProjectRepo,
	roadmapService *service.RoadmapService,
) *ProjectHandler {
	return &ProjectHandler{
		projectService: projectService,
		projectRepo:    projectRepo,
		roadmapService: roadmapService,
	}
}

type roadmapResponse struct {
	ID        uuid.UUID       `json:"id"`
	ProjectID uuid.UUID       `json:"project_id"`
	Structure json.RawMessage `json:"structure"`
	CreatedAt pgtype.Timestamp `json:"created_at"`
}

func (h *ProjectHandler) SubmitProject(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := middleware.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	var formData repo.FormData
	if err := json.NewDecoder(r.Body).Decode(&formData); err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}

	project, err := h.projectService.CreateProject(userID.String(), formData)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, err)
		return
	}
	lc.SetProjectID(project.ID)

	savedRoadmap, err := h.roadmapService.GenerateAndSaveRoadmap(ctx, project.ID.String(), formData)
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}
	lc.SetRoadmapID(savedRoadmap.ID)

	sender.RespondWithJSON(w, http.StatusCreated, roadmapResponse{
		ID:        savedRoadmap.ID,
		ProjectID: savedRoadmap.ProjectID,
		Structure: json.RawMessage(savedRoadmap.Structure),
		CreatedAt: savedRoadmap.CreatedAt,
	})
}

func (h *ProjectHandler) GetRoadmap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := middleware.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	projectID := chi.URLParam(r, "projectID")
	if projectID == "" {
		sender.RespondWithError(ctx, w, http.StatusBadRequest, errors.New("missing projectID"))
		return
	}

	roadmap, err := h.roadmapService.GetRoadmap(ctx, projectID, userID)
	if err != nil {
		if errors.Is(err, service.ErrRoadmapForbidden) {
			sender.RespondWithError(ctx, w, http.StatusForbidden, err)
			return
		}
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}
	lc.SetProjectID(roadmap.ProjectID)
	lc.SetRoadmapID(roadmap.ID)

	sender.RespondWithJSON(w, http.StatusOK, roadmapResponse{
		ID:        roadmap.ID,
		ProjectID: roadmap.ProjectID,
		Structure: json.RawMessage(roadmap.Structure),
		CreatedAt: roadmap.CreatedAt,
	})
}

func (h *ProjectHandler) GetUserProjects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lc := logctx.Get(ctx)

	userID, ok := middleware.UserIDFromContext(ctx)
	if !ok {
		sender.RespondWithError(ctx, w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	lc.SetUserID(userID)

	projects, err := h.projectRepo.GetProjectsByUserID(userID.String())
	if err != nil {
		sender.RespondWithError(ctx, w, http.StatusInternalServerError, err)
		return
	}

	sender.RespondWithJSON(w, http.StatusOK, projects)
}
