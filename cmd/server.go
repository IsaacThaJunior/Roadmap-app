package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	pkgerr "github.com/pkg/errors"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/roadmap/internal/ai"
	"github.com/roadmap/internal/auth"
	"github.com/roadmap/internal/conversation"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/guest"
	midware "github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/project"
	"github.com/roadmap/internal/roadmaperr"
	"github.com/roadmap/pkg"
)

func newServer(cfg *pkg.Config, logger *slog.Logger, authHandler *auth.AuthHandler, projectHandler *project.ProjectHandler, conversationHandler *conversation.ConversationHandler, guestHandler *guest.GuestHandler) http.Handler {
	r := chi.NewRouter()

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://localhost:5173"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(midware.RequestLogger(logger))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hi there. Everything is a-ok"))
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", authHandler.Register)
		r.Post("/auth/login", authHandler.Login)

		// Guest routes — no JWT required, IP rate limited + per-session DB limit.
		r.Group(func(r chi.Router) {
			r.Use(guest.AllowAnon)
			r.With(guest.GuestIPRateLimiter()).Post("/guest/roadmap", guestHandler.GenerateRoadmap)
		})

		// Claim requires a JWT (user just registered) but is outside the main auth group
		// so the guest cookie is still readable when the handler clears it.
		r.With(auth.RequireAuth(cfg.JWTSecret)).Post("/guest/claim", guestHandler.ClaimRoadmap)

		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAuth(cfg.JWTSecret))
			r.Post("/projects", projectHandler.SubmitProject)
			r.Get("/projects", projectHandler.GetUserProjects)
			r.Get("/projects/{projectID}/roadmap", projectHandler.GetRoadmap)
			r.Get("/roadmaps/{roadmapID}/messages", conversationHandler.GetConversationHistory)
			r.Post("/roadmaps/{roadmapID}/messages", conversationHandler.AskQuestion)
			r.Post("/roadmaps/{roadmapID}/stream", conversationHandler.AskQuestionStream)
		})
	})

	return r
}

func run() error {
	cfg := pkg.LoadConfig()

	logger, closeLogger, err := initializeLogger()
	if err != nil {
		log.Fatalf("failed to initialize logger: %v\n", err)
	}
	defer func() {
		if err := closeLogger(); err != nil {
			fmt.Fprintf(os.Stderr, "error closing log file: %v\n", err)
		}
	}()

	pool, err := database.NewPool(cfg.DBURL)
	if err != nil {
		log.Fatalf("failed to connect to db: %v", err)
	}
	defer pool.Close()

	queries := database.New(pool)
	authRepo := auth.NewAuthRepo(queries)
	projectRepo := project.NewProject(queries)
	roadmapRepo := project.NewRoadmapRepo(queries)
	messageRepo := conversation.NewMessageRepo(queries)
	guestRepo := guest.NewGuestRepo(queries)

	svcHandler := auth.NewHandler(cfg.JWTSecret)
	projectService := project.NewProjectService(projectRepo, authRepo)
	aiService := ai.NewAIService(cfg.AIAPIKey)
	roadmapService := project.NewRoadmapService(roadmapRepo, projectRepo, aiService)
	conversationService := conversation.NewConversationService(messageRepo, roadmapRepo, projectRepo, authRepo, aiService)
	guestService := guest.NewGuestService(guestRepo, aiService, projectRepo, roadmapRepo)

	authHandler := auth.NewAuthHandler(authRepo, svcHandler)
	projectHandler := project.NewProjectHandler(projectService, projectRepo, roadmapService)
	conversationHandler := conversation.NewConversationHandler(conversationService)
	guestHandler := guest.NewGuestHandler(guestService)

	// Run expired guest session/roadmap cleanup once per day in the background.
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			if err := guestRepo.CleanupExpired(); err != nil {
				logger.Error("guest cleanup failed", "error", err)
			}
		}
	}()

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      newServer(cfg, logger, authHandler, projectHandler, conversationHandler, guestHandler),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	logger.Debug("server started", "port", cfg.Port)
	return srv.ListenAndServe()
}

type closeFunc func() error

type maxLevelHandler struct {
	max slog.Level
	slog.Handler
}

func (h maxLevelHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level <= h.max && h.Handler.Enabled(ctx, level)
}

func initializeLogger() (*slog.Logger, closeFunc, error) {
	isTTY := isatty.IsTerminal(os.Stderr.Fd()) || isatty.IsCygwinTerminal(os.Stderr.Fd())
	logFile := "logs/roadmap.log"

	debugHandler := tint.NewHandler(os.Stderr, &tint.Options{
		Level:       slog.LevelDebug,
		NoColor:     !isTTY,
		ReplaceAttr: replaceAttr,
	})

	gatedDebugHandler := maxLevelHandler{max: slog.LevelDebug, Handler: debugHandler}

	logger := &lumberjack.Logger{
		Filename:   logFile,
		MaxSize:    3,
		MaxAge:     28,
		MaxBackups: 10,
		LocalTime:  true,
		Compress:   true,
	}

	infoHandler := slog.NewJSONHandler(logger, &slog.HandlerOptions{
		Level:       slog.LevelInfo,
		ReplaceAttr: replaceAttr,
	})

	slogLogger := slog.New(slog.NewMultiHandler(
		gatedDebugHandler,
		infoHandler,
	))

	return slogLogger, logger.Close, nil
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if a.Key == "error" {
		err, ok := a.Value.Any().(error)
		if !ok {
			return a
		}

		var multiErr multiError
		if errors.As(err, &multiErr) {
			unwrapped := multiErr.Unwrap()
			groupAttrs := make([]slog.Attr, 0, len(unwrapped))
			for i, subErr := range unwrapped {
				subAttrs := errorAttrs(subErr)
				errorGroup := slog.GroupAttrs(fmt.Sprintf("error_%d", i+1), subAttrs...)
				groupAttrs = append(groupAttrs, errorGroup)
			}
			return slog.GroupAttrs("errors", groupAttrs...)
		}

		return slog.GroupAttrs("error", errorAttrs(err)...)
	}
	return a
}

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

type multiError interface {
	error
	Unwrap() []error
}

func errorAttrs(err error) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("message", err.Error()),
	}
	attrs = append(attrs, roadmaperr.Attrs(err)...)

	var stackErr stackTracer
	if errors.As(err, &stackErr) {
		if filtered := filterStack(fmt.Sprintf("%+v", stackErr.StackTrace())); filtered != "" {
			attrs = append(attrs, slog.String("stack_trace", filtered))
		}
	}
	return attrs
}

// filterStack keeps only frames that belong to this module, dropping stdlib,
// chi, pgx, and other dependency frames that add noise without adding context.
func filterStack(full string) string {
	var kept []string
	lines := strings.Split(full, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "github.com/roadmap/") || strings.HasPrefix(trimmed, "main.") {
			kept = append(kept, line)
			if i+1 < len(lines) {
				i++
				kept = append(kept, lines[i])
			}
		}
	}
	return strings.Join(kept, "\n")
}
