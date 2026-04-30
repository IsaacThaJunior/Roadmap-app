package main

import (
	"log"

	"github.com/roadmap/pkg"
)

func main() {
	cfg := pkg.LoadConfig()

	if err := run(newServer(), cfg.Port); err != nil {
		log.Fatal(err)
	}
}
