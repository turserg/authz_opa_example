package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrEntityNotFound = errors.New("entity not found")

type EntityAccess struct {
	Attributes map[string]any
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) GetEntity(ctx context.Context, domain, entityType, entityID string) (EntityAccess, error) {
	const query = `
		SELECT e.attributes
		FROM authz_entities e
		WHERE e.domain = $1
			AND e.entity_type = $2
			AND e.entity_id = $3
	`

	var attributesRaw []byte

	err := r.pool.QueryRow(ctx, query, domain, entityType, entityID).Scan(&attributesRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EntityAccess{}, ErrEntityNotFound
		}
		return EntityAccess{}, fmt.Errorf("query entity access: %w", err)
	}

	attributes := map[string]any{}
	if len(attributesRaw) > 0 {
		if err := json.Unmarshal(attributesRaw, &attributes); err != nil {
			return EntityAccess{}, fmt.Errorf("decode entity attributes: %w", err)
		}
	}

	return EntityAccess{
		Attributes: attributes,
	}, nil
}
