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
	"authz/internal/storage/manager"
	"authz/internal/storage/opastore"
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

	repo := postgres.NewRepository(dbPool)

	opaStore := opastore.NewStore()
	entities, err := repo.ListEntities(context.Background())
	if err != nil {
		logger.Fatalf("failed to preload entities from postgres: %v", err)
	}
	records := make([]opastore.EntityRecord, 0, len(entities))
	for _, entity := range entities {
		records = append(records, opastore.EntityRecord{
			Domain:     entity.Domain,
			EntityType: entity.EntityType,
			EntityID:   entity.EntityID,
			Attributes: entity.Attributes,
		})
	}
	if err := opaStore.ReplaceAll(context.Background(), records); err != nil {
		logger.Fatalf("failed to preload opa in-memory store: %v", err)
	}
	logger.Printf("preloaded %d entities into opa in-memory store", len(entities))
	lastSyncedAt := maxUpdatedAt(entities)

	engine, err := policy.NewEngine(opaStore.OPAStore())
	if err != nil {
		logger.Fatalf("failed to initialize opa policy engine: %v", err)
	}

	checker, err := authz.NewChecker(engine)
	if err != nil {
		logger.Fatalf("failed to initialize permission checker: %v", err)
	}

	entityManager, err := manager.NewManager(repo, opaStore)
	if err != nil {
		logger.Fatalf("failed to initialize entity manager: %v", err)
	}

	grpcServer, grpcListener, err := server.NewGRPC(cfg.GRPCPort, logger, checker, entityManager)
	if err != nil {
		logger.Fatalf("failed to initialize grpc server: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				updatedEntities, err := repo.ListEntitiesUpdatedSince(ctx, lastSyncedAt)
				if err != nil {
					logger.Printf("entity sync failed: %v", err)
					continue
				}

				if len(updatedEntities) == 0 {
					continue
				}

				for _, entity := range updatedEntities {
					if err := opaStore.Upsert(entity.Domain, entity.EntityType, entity.EntityID, entity.Attributes); err != nil {
						logger.Printf("entity sync upsert failed domain=%s entity_type=%s entity_id=%s: %v", entity.Domain, entity.EntityType, entity.EntityID, err)
						continue
					}
					if entity.UpdatedAt.After(lastSyncedAt) {
						lastSyncedAt = entity.UpdatedAt
					}
				}
			}
		}
	}()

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

func maxUpdatedAt(entities []postgres.EntityRecord) time.Time {
	var max time.Time
	for _, entity := range entities {
		if entity.UpdatedAt.After(max) {
			max = entity.UpdatedAt
		}
	}

	return max
}
