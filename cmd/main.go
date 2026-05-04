package main

import (
	"log"

	"github.com/roadmap/internal/database"
	"github.com/roadmap/pkg"
)

func main() {
	cfg := pkg.LoadConfig()
	pool, err := database.NewPool(cfg.DBURL)
	if err != nil {
		log.Fatalf("Failed to connect to the db: %v", err)
	}
	defer pool.Close()
	// queries := database.New(pool)

	// mw := middleware.NewHandler(cfg.JWTSecret)
	// authRepo := repo.NewAuthRepo(queries)
	// authHandler := handlers.NewAuthHandler(authRepo, mw)

	if err := run(newServer(), cfg.Port); err != nil {
		log.Fatal(err)
	}
}
