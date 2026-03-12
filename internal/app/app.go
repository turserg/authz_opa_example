package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"authz/internal/authz"
	"authz/internal/config"
	"authz/internal/policy"
	"authz/internal/storage/opastore"
	"authz/internal/storage/postgres"
	grpcserver "authz/internal/transport/grpcserver"
	httpserver "authz/internal/transport/httpserver"
	"authz/internal/usecase/entitiesync"
	"authz/internal/usecase/entity"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
)

type App struct {
	cfg          config.Config
	logger       *log.Logger
	dbPool       *pgxpool.Pool
	httpServer   *http.Server
	grpcServer   *grpc.Server
	grpcListener net.Listener
	syncService  *entitiesync.Service
}

func New(cfg config.Config, logger *log.Logger) (*App, error) {
	if logger == nil {
		return nil, fmt.Errorf("logger is required")
	}

	var (
		dbPool       *pgxpool.Pool
		httpServer   *http.Server
		grpcServer   *grpc.Server
		grpcListener net.Listener
		err          error
	)

	cleanup := true
	defer func() {
		if !cleanup {
			return
		}
		if grpcServer != nil {
			grpcServer.Stop()
		}
		if grpcListener != nil {
			_ = grpcListener.Close()
		}
		if httpServer != nil {
			_ = httpServer.Close()
		}
		if dbPool != nil {
			dbPool.Close()
		}
	}()

	dbPool, err = pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}

	if err := dbPool.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	repo := postgres.NewRepository(dbPool)
	opaStore := opastore.NewStore()

	initialCursorUpdatedAt, initialCursorID, err := repo.LatestCursor(context.Background())
	if err != nil {
		return nil, fmt.Errorf("read latest sync cursor: %w", err)
	}

	entities, err := repo.ListActiveEntities(context.Background())
	if err != nil {
		return nil, fmt.Errorf("preload active entities: %w", err)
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
		return nil, fmt.Errorf("preload opa in-memory store: %w", err)
	}
	logger.Printf("preloaded %d active entities into opa in-memory store", len(entities))

	engine, err := policy.NewEngine(opaStore.OPAStore())
	if err != nil {
		return nil, fmt.Errorf("initialize opa policy engine: %w", err)
	}

	checker, err := authz.NewChecker(engine)
	if err != nil {
		return nil, fmt.Errorf("initialize permission checker: %w", err)
	}

	entityManager, err := entitysvc.New(repo, opaStore)
	if err != nil {
		return nil, fmt.Errorf("initialize entity manager: %w", err)
	}

	syncService, err := entitiesync.NewService(
		entitySyncRepositoryAdapter{repo: repo},
		entitySyncStoreAdapter{store: opaStore},
		logger,
		entitiesync.Cursor{UpdatedAt: initialCursorUpdatedAt, ID: initialCursorID},
		cfg.SyncInterval,
		cfg.SyncBatchSize,
	)
	if err != nil {
		return nil, fmt.Errorf("initialize entity sync service: %w", err)
	}

	if err := syncService.SyncOnce(context.Background()); err != nil {
		return nil, fmt.Errorf("initial entity sync: %w", err)
	}

	httpServer, err = httpserver.New(cfg.Port, logger, checker, entityManager)
	if err != nil {
		return nil, fmt.Errorf("initialize http server: %w", err)
	}
	grpcServer, grpcListener, err = grpcserver.NewGRPC(cfg.GRPCPort, logger, checker, entityManager)
	if err != nil {
		return nil, fmt.Errorf("initialize grpc server: %w", err)
	}

	app := &App{
		cfg:          cfg,
		logger:       logger,
		dbPool:       dbPool,
		httpServer:   httpServer,
		grpcServer:   grpcServer,
		grpcListener: grpcListener,
		syncService:  syncService,
	}
	cleanup = false

	return app, nil
}

func (a *App) Run(ctx context.Context) error {
	defer a.dbPool.Close()

	errCh := make(chan error, 2)
	go a.syncService.Start(ctx)

	go func() {
		a.logger.Printf("http server is listening on %s", a.cfg.Port)
		if err := a.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server failed: %w", err)
		}
	}()

	go func() {
		a.logger.Printf("grpc server is listening on %s", a.cfg.GRPCPort)
		if err := a.grpcServer.Serve(a.grpcListener); err != nil {
			errCh <- fmt.Errorf("grpc server failed: %w", err)
		}
	}()

	var serveErr error
	select {
	case <-ctx.Done():
		a.logger.Println("shutdown signal received")
	case err := <-errCh:
		serveErr = err
		a.logger.Printf("server error received: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.cfg.ShutdownTimeout)
	defer cancel()

	var shutdownErr error
	if err := a.httpServer.Shutdown(shutdownCtx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("graceful http shutdown failed: %w", err))
	}

	grpcStopped := make(chan struct{})
	go func() {
		a.grpcServer.GracefulStop()
		close(grpcStopped)
	}()

	select {
	case <-grpcStopped:
	case <-time.After(a.cfg.ShutdownTimeout):
		a.logger.Println("grpc graceful shutdown timeout reached, forcing stop")
		a.grpcServer.Stop()
	}
	if err := a.grpcListener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("close grpc listener: %w", err))
	}
	if shutdownErr != nil {
		return shutdownErr
	}

	if serveErr != nil {
		return serveErr
	}

	a.logger.Println("server stopped")
	return nil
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

type entitySyncStoreAdapter struct {
	store *opastore.Store
}

func (a entitySyncStoreAdapter) ApplyChanges(ctx context.Context, changes []entitiesync.EntityRecord) error {
	converted := make([]opastore.ChangeRecord, 0, len(changes))
	for _, change := range changes {
		converted = append(converted, opastore.ChangeRecord{
			Domain:     change.Domain,
			EntityType: change.EntityType,
			EntityID:   change.EntityID,
			Attributes: change.Attributes,
			Deleted:    change.DeletedAt != nil,
		})
	}

	return a.store.ApplyChanges(ctx, converted)
}
