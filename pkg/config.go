package pkg

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port        string
	DBURL       string
	JWTSecret   string
	AIAPIKey    string
	Environment string
}

func LoadConfig() *Config {
	// Load .env file (ignore error if running in production
	// where env vars may already exist)
	err := godotenv.Load()
	if err != nil {
		log.Println(".env file not found, using system environment variables")
	}

	cfg := &Config{
		Port:        getEnv("PORT"),
		DBURL:       getEnv("DB_URL"),
		JWTSecret:   getEnv("JWT_SECRET"),
		AIAPIKey:    getEnv("AI_API_KEY"),
		Environment: getEnv("APP_ENV"),
	}

	return cfg
}

func getEnv(key string) string {
	value := os.Getenv(key)

	if value == "" {
		log.Fatalf("Missing required environment variable: %s", key)
	}

	return value
}
