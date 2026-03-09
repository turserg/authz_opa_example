package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrEntityNotFound = errors.New("entity not found")

type EntityAccess struct {
	Attributes map[string]any
}

type EntityRecord struct {
	Domain     string
	EntityType string
	EntityID   string
	Attributes map[string]any
	UpdatedAt  time.Time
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

	return EntityAccess{Attributes: attributes}, nil
}

func (r *Repository) ListEntities(ctx context.Context) ([]EntityRecord, error) {
	const query = `
		SELECT
			e.domain,
			e.entity_type,
			e.entity_id,
			e.attributes,
			e.updated_at
		FROM authz_entities e
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query entities: %w", err)
	}
	defer rows.Close()

	entities := make([]EntityRecord, 0)
	for rows.Next() {
		var (
			domain        string
			entityType    string
			entityID      string
			attributesRaw []byte
			updatedAt     time.Time
		)

		if err := rows.Scan(&domain, &entityType, &entityID, &attributesRaw, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan entity row: %w", err)
		}

		attributes := map[string]any{}
		if len(attributesRaw) > 0 {
			if err := json.Unmarshal(attributesRaw, &attributes); err != nil {
				return nil, fmt.Errorf("decode entity attributes: %w", err)
			}
		}

		entities = append(entities, EntityRecord{
			Domain:     domain,
			EntityType: entityType,
			EntityID:   entityID,
			Attributes: attributes,
			UpdatedAt:  updatedAt,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate entity rows: %w", err)
	}

	return entities, nil
}

func (r *Repository) ListEntitiesUpdatedSince(ctx context.Context, since time.Time) ([]EntityRecord, error) {
	const query = `
		SELECT
			e.domain,
			e.entity_type,
			e.entity_id,
			e.attributes,
			e.updated_at
		FROM authz_entities e
		WHERE e.updated_at >= $1
		ORDER BY e.updated_at ASC
	`

	rows, err := r.pool.Query(ctx, query, since)
	if err != nil {
		return nil, fmt.Errorf("query updated entities: %w", err)
	}
	defer rows.Close()

	entities := make([]EntityRecord, 0)
	for rows.Next() {
		var (
			domain        string
			entityType    string
			entityID      string
			attributesRaw []byte
			updatedAt     time.Time
		)

		if err := rows.Scan(&domain, &entityType, &entityID, &attributesRaw, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan updated entity row: %w", err)
		}

		attributes := map[string]any{}
		if len(attributesRaw) > 0 {
			if err := json.Unmarshal(attributesRaw, &attributes); err != nil {
				return nil, fmt.Errorf("decode updated entity attributes: %w", err)
			}
		}

		entities = append(entities, EntityRecord{
			Domain:     domain,
			EntityType: entityType,
			EntityID:   entityID,
			Attributes: attributes,
			UpdatedAt:  updatedAt,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate updated entity rows: %w", err)
	}

	return entities, nil
}

func (r *Repository) UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	const query = `
		INSERT INTO authz_entities (domain, entity_type, entity_id, attributes)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (domain, entity_type, entity_id)
		DO UPDATE SET
			attributes = EXCLUDED.attributes,
			updated_at = now()
	`

	attributesRaw, err := json.Marshal(attributes)
	if err != nil {
		return fmt.Errorf("marshal attributes: %w", err)
	}

	if _, err := r.pool.Exec(ctx, query, domain, entityType, entityID, attributesRaw); err != nil {
		return fmt.Errorf("upsert entity: %w", err)
	}

	return nil
}

func (r *Repository) DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error) {
	const query = `
		DELETE FROM authz_entities
		WHERE domain = $1
			AND entity_type = $2
			AND entity_id = $3
	`

	result, err := r.pool.Exec(ctx, query, domain, entityType, entityID)
	if err != nil {
		return false, fmt.Errorf("delete entity: %w", err)
	}

	return result.RowsAffected() > 0, nil
}
