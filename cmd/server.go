package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
	pkgerr "github.com/pkg/errors"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/handlers"
	midware "github.com/roadmap/internal/middleware"
	"github.com/roadmap/internal/repo"
	"github.com/roadmap/internal/roadmaperr"
	"github.com/roadmap/internal/service"
	"github.com/roadmap/pkg"
)

func newServer(cfg *pkg.Config, authHandler *handlers.AuthHandler) http.Handler {
	r := chi.NewRouter()

	r.Use(midware.RequireAuth(cfg.JWTSecret))

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hi there. Everything is a-ok"))
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", authHandler.Register)
		r.Post("/auth/login", authHandler.Login)

		r.Group(func(r chi.Router) {
			r.Use(midware.RequireAuth(cfg.JWTSecret))
			// protected routes go here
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
	authRepo := repo.NewAuthRepo(queries)
	svcHandler := service.NewHandler(cfg.JWTSecret)
	authHandler := handlers.NewAuthHandler(authRepo, svcHandler)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      newServer(cfg, authHandler),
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
		attrs = append(attrs, slog.String("stack_trace", fmt.Sprintf("%+v", stackErr.StackTrace())))
	}
	return attrs
}
