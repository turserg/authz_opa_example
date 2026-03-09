package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"authz/internal/app"
	"authz/internal/config"
)

func main() {
	cfg := config.Load()
	logger := log.New(log.Writer(), "", log.LstdFlags)

	application, err := app.New(cfg, logger)
	if err != nil {
		logger.Fatalf("failed to initialize application: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := application.Run(ctx); err != nil {
		logger.Fatalf("application stopped with error: %v", err)
	}
}
