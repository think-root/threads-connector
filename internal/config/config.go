package config

import (
	"os"
)

// Version is set at build time
var Version = "dev"

type Config struct {
	ThreadsUserID      string
	ThreadsAccessToken string
	ThreadsTokenFile   string
	Port               string
	APIKey             string
}

func Load() *Config {
	return &Config{
		ThreadsUserID:      getEnv("THREADS_USER_ID", ""),
		ThreadsAccessToken: getEnv("THREADS_ACCESS_TOKEN", ""),
		ThreadsTokenFile:   getEnv("THREADS_TOKEN_FILE", "data/token.json"),
		Port:               getEnv("PORT", "8080"),
		APIKey:             getEnv("API_KEY", ""),
	}
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}
