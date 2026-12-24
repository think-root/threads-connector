package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"
	"github.com/think-root/threads-connector/internal/config"
	"github.com/think-root/threads-connector/internal/server"
	"github.com/think-root/threads-connector/internal/threads"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found or error loading it")
	}

	cfg := config.Load()
	if cfg.ThreadsUserID == "" || cfg.ThreadsAccessToken == "" || cfg.APIKey == "" {
		log.Fatal("THREADS_USER_ID, THREADS_ACCESS_TOKEN, and API_KEY must be set")
	}

	client := threads.NewClient(cfg.ThreadsUserID, cfg.ThreadsAccessToken)

	if err := client.UseTokenFile(cfg.ThreadsTokenFile); err != nil {
		log.Printf("Error: using THREADS_ACCESS_TOKEN instead of the refreshed token: %v", err)
	}

	// Check the access token at startup and then once a day, refresh it when needed
	go client.WatchToken()

	// Docker sends SIGTERM to stop the container
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := server.New(cfg, client)
	if err := srv.Start(ctx); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
