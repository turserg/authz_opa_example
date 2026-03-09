package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"authz/internal/authz"
	"authz/internal/config"
	"authz/internal/policy"
	"authz/internal/server"
	"authz/internal/storage/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg := config.Load()
	logger := log.New(log.Writer(), "", log.LstdFlags)

	httpServer := server.New(cfg.Port, logger)

	dbPool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Fatalf("failed to connect to postgres: %v", err)
	}
	defer dbPool.Close()

	if err := dbPool.Ping(context.Background()); err != nil {
		logger.Fatalf("failed to ping postgres: %v", err)
	}

	engine, err := policy.NewEngine(cfg.PolicyPath)
	if err != nil {
		logger.Fatalf("failed to initialize opa policy engine: %v", err)
	}

	repo := postgres.NewRepository(dbPool)
	checker, err := authz.NewChecker(engine, repo)
	if err != nil {
		logger.Fatalf("failed to initialize permission checker: %v", err)
	}

	grpcServer, grpcListener, err := server.NewGRPC(cfg.GRPCPort, logger, checker, repo)
	if err != nil {
		logger.Fatalf("failed to initialize grpc server: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)

	go func() {
		logger.Printf("http server is listening on %s", cfg.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server failed: %w", err)
		}
	}()

	go func() {
		logger.Printf("grpc server is listening on %s", cfg.GRPCPort)
		if err := grpcServer.Serve(grpcListener); err != nil {
			errCh <- fmt.Errorf("grpc server failed: %w", err)
		}
	}()

	var serveErr error
	select {
	case <-ctx.Done():
		logger.Println("shutdown signal received")
	case err := <-errCh:
		serveErr = err
		logger.Printf("server error received: %v", err)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Fatalf("graceful shutdown failed: %v", err)
	}

	grpcStopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(grpcStopped)
	}()

	select {
	case <-grpcStopped:
	case <-time.After(cfg.ShutdownTimeout):
		logger.Println("grpc graceful shutdown timeout reached, forcing stop")
		grpcServer.Stop()
	}

	if serveErr != nil {
		logger.Fatalf("server stopped due to error: %v", serveErr)
	}

	logger.Println("server stopped")
}
