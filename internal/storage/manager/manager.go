package manager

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

type Manager struct {
	db    dbRepository
	store memoryStore
}

func NewManager(db dbRepository, store memoryStore) (*Manager, error) {
	if db == nil {
		return nil, fmt.Errorf("db repository is required")
	}
	if store == nil {
		return nil, fmt.Errorf("memory store is required")
	}

	return &Manager{db: db, store: store}, nil
}

func (m *Manager) UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	if err := m.db.UpsertEntity(ctx, domain, entityType, entityID, attributes); err != nil {
		return err
	}

	if err := m.store.Upsert(domain, entityType, entityID, attributes); err != nil {
		return fmt.Errorf("upsert entity in memory store: %w", err)
	}
	return nil
}

func (m *Manager) DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error) {
	deleted, err := m.db.DeleteEntity(ctx, domain, entityType, entityID)
	if err != nil {
		return false, err
	}
	if deleted {
		if _, err := m.store.Delete(domain, entityType, entityID); err != nil {
			return false, fmt.Errorf("delete entity in memory store: %w", err)
		}
	}

	return deleted, nil
}
