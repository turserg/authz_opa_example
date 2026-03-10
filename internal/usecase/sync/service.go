package entitiesync

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"
)

type repository interface {
	ListEntityChanges(ctx context.Context, since time.Time, lastID int64, limit int) ([]EntityRecord, error)
}

type store interface {
	Upsert(domain, entityType, entityID string, attributes map[string]any) error
	Delete(domain, entityType, entityID string) (bool, error)
}

type EntityRecord struct {
	ID         int64
	Domain     string
	EntityType string
	EntityID   string
	Attributes map[string]any
	UpdatedAt  time.Time
	DeletedAt  *time.Time
}

type Cursor struct {
	UpdatedAt time.Time
	ID        int64
}

type State struct {
	Cursor              Cursor
	LastBatchSize       int
	LastSyncAt          time.Time
	LastError           string
	ConsecutiveFailures int
}

type Service struct {
	repo       repository
	store      store
	logger     *log.Logger
	interval   time.Duration
	maxBackoff time.Duration
	batchSize  int

	mu    sync.RWMutex
	state State
}

func NewService(repo repository, store store, logger *log.Logger, initialCursor Cursor, interval time.Duration, batchSize int) (*Service, error) {
	if repo == nil {
		return nil, fmt.Errorf("repository is required")
	}
	if store == nil {
		return nil, fmt.Errorf("store is required")
	}
	if logger == nil {
		return nil, fmt.Errorf("logger is required")
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if batchSize <= 0 {
		batchSize = 1000
	}

	return &Service{
		repo:       repo,
		store:      store,
		logger:     logger,
		interval:   interval,
		maxBackoff: 30 * time.Second,
		batchSize:  batchSize,
		state: State{
			Cursor: initialCursor,
		},
	}, nil
}

func (s *Service) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Service) Start(ctx context.Context) {
	delay := s.interval
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			err := s.SyncOnce(ctx)
			if err != nil {
				s.logger.Printf("entity sync tick failed: %v", err)
				s.onError(err)
				delay = s.nextDelay()
			} else {
				delay = s.interval
			}
			timer.Reset(delay)
		}
	}
}

func (s *Service) SyncOnce(ctx context.Context) error {
	for {
		cursor := s.State().Cursor
		changes, err := s.repo.ListEntityChanges(ctx, cursor.UpdatedAt, cursor.ID, s.batchSize)
		if err != nil {
			return fmt.Errorf("list entity changes: %w", err)
		}
		if len(changes) == 0 {
			s.onSuccess(0)
			return nil
		}

		for _, change := range changes {
			if change.DeletedAt != nil {
				if _, err := s.store.Delete(change.Domain, change.EntityType, change.EntityID); err != nil {
					return fmt.Errorf("delete entity in store domain=%s type=%s id=%s: %w", change.Domain, change.EntityType, change.EntityID, err)
				}
			} else {
				if err := s.store.Upsert(change.Domain, change.EntityType, change.EntityID, change.Attributes); err != nil {
					return fmt.Errorf("upsert entity in store domain=%s type=%s id=%s: %w", change.Domain, change.EntityType, change.EntityID, err)
				}
			}

			s.advanceCursor(Cursor{UpdatedAt: change.UpdatedAt, ID: change.ID})
		}

		s.onSuccess(len(changes))

		if len(changes) < s.batchSize {
			return nil
		}
	}
}

func (s *Service) onSuccess(batchSize int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.LastBatchSize = batchSize
	s.state.LastSyncAt = time.Now().UTC()
	s.state.LastError = ""
	s.state.ConsecutiveFailures = 0
}

func (s *Service) onError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.LastError = err.Error()
	s.state.ConsecutiveFailures++
}

func (s *Service) nextDelay() time.Duration {
	s.mu.RLock()
	failures := s.state.ConsecutiveFailures
	s.mu.RUnlock()

	delay := s.interval
	for i := 0; i < failures; i++ {
		delay *= 2
		if delay >= s.maxBackoff {
			return s.maxBackoff
		}
	}

	return delay
}

func (s *Service) advanceCursor(cursor Cursor) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.Cursor = cursor
}
