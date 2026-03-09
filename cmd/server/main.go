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
	"authz/internal/entitiesync"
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
	initialCursorUpdatedAt, initialCursorID, err := repo.LatestCursor(context.Background())
	if err != nil {
		logger.Fatalf("failed to read latest sync cursor: %v", err)
	}

	entities, err := repo.ListActiveEntities(context.Background())
	if err != nil {
		logger.Fatalf("failed to preload active entities from postgres: %v", err)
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
	logger.Printf("preloaded %d active entities into opa in-memory store", len(entities))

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

	syncService, err := entitiesync.NewService(
		entitySyncRepositoryAdapter{repo: repo},
		opaStore,
		logger,
		entitiesync.Cursor{
			UpdatedAt: initialCursorUpdatedAt,
			ID:        initialCursorID,
		},
		cfg.SyncInterval,
		cfg.SyncBatchSize,
	)
	if err != nil {
		logger.Fatalf("failed to initialize entity sync service: %v", err)
	}

	if err := syncService.SyncOnce(context.Background()); err != nil {
		logger.Fatalf("failed initial entity sync: %v", err)
	}

	grpcServer, grpcListener, err := server.NewGRPC(cfg.GRPCPort, logger, checker, entityManager)
	if err != nil {
		logger.Fatalf("failed to initialize grpc server: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)
	go syncService.Start(ctx)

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

type entitySyncRepositoryAdapter struct {
	repo *postgres.Repository
}

func (a entitySyncRepositoryAdapter) ListEntityChanges(ctx context.Context, since time.Time, lastID int64, limit int) ([]entitiesync.EntityRecord, error) {
	changes, err := a.repo.ListEntityChanges(ctx, since, lastID, limit)
	if err != nil {
		return nil, err
	}

	result := make([]entitiesync.EntityRecord, 0, len(changes))
	for _, change := range changes {
		result = append(result, entitiesync.EntityRecord{
			ID:         change.ID,
			Domain:     change.Domain,
			EntityType: change.EntityType,
			EntityID:   change.EntityID,
			Attributes: change.Attributes,
			UpdatedAt:  change.UpdatedAt,
			DeletedAt:  change.DeletedAt,
		})
	}

	return result, nil
}
