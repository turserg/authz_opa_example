package entitysvc

import (
	"context"
	"fmt"
)

type dbRepository interface {
	UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error
	DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error)
}

type memoryStore interface {
	Upsert(domain, entityType, entityID string, attributes map[string]any) error
	Delete(domain, entityType, entityID string) (bool, error)
}

type Service struct {
	db    dbRepository
	store memoryStore
}

func New(db dbRepository, store memoryStore) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("db repository is required")
	}
	if store == nil {
		return nil, fmt.Errorf("memory store is required")
	}

	return &Service{db: db, store: store}, nil
}

func (s *Service) UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	if err := s.db.UpsertEntity(ctx, domain, entityType, entityID, attributes); err != nil {
		return err
	}

	if err := s.store.Upsert(domain, entityType, entityID, attributes); err != nil {
		return fmt.Errorf("upsert entity in memory store: %w", err)
	}
	return nil
}

func (s *Service) DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error) {
	deleted, err := s.db.DeleteEntity(ctx, domain, entityType, entityID)
	if err != nil {
		return false, err
	}
	if deleted {
		if _, err := s.store.Delete(domain, entityType, entityID); err != nil {
			return false, fmt.Errorf("delete entity in memory store: %w", err)
		}
	}

	return deleted, nil
}
