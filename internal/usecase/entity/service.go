package entitysvc

import (
	"context"
	"fmt"
)

type dbRepository interface {
	UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error
	DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error)
}

type Service struct {
	db dbRepository
}

func New(db dbRepository) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("db repository is required")
	}

	return &Service{db: db}, nil
}

func (s *Service) UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	return s.db.UpsertEntity(ctx, domain, entityType, entityID, attributes)
}

func (s *Service) DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error) {
	return s.db.DeleteEntity(ctx, domain, entityType, entityID)
}
