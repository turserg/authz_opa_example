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
	ID         int64
	Domain     string
	EntityType string
	EntityID   string
	Attributes map[string]any
	UpdatedAt  time.Time
	DeletedAt  *time.Time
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
			AND e.deleted_at IS NULL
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

func (r *Repository) ListActiveEntities(ctx context.Context) ([]EntityRecord, error) {
	const query = `
		SELECT
			e.id,
			e.domain,
			e.entity_type,
			e.entity_id,
			e.attributes,
			e.updated_at,
			e.deleted_at
		FROM authz_entities e
		WHERE e.deleted_at IS NULL
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query entities: %w", err)
	}
	defer rows.Close()

	entities := make([]EntityRecord, 0)
	for rows.Next() {
		var (
			id            int64
			domain        string
			entityType    string
			entityID      string
			attributesRaw []byte
			updatedAt     time.Time
			deletedAt     *time.Time
		)

		if err := rows.Scan(&id, &domain, &entityType, &entityID, &attributesRaw, &updatedAt, &deletedAt); err != nil {
			return nil, fmt.Errorf("scan entity row: %w", err)
		}

		attributes := map[string]any{}
		if len(attributesRaw) > 0 {
			if err := json.Unmarshal(attributesRaw, &attributes); err != nil {
				return nil, fmt.Errorf("decode entity attributes: %w", err)
			}
		}

		entities = append(entities, EntityRecord{
			ID:         id,
			Domain:     domain,
			EntityType: entityType,
			EntityID:   entityID,
			Attributes: attributes,
			UpdatedAt:  updatedAt,
			DeletedAt:  deletedAt,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate entity rows: %w", err)
	}

	return entities, nil
}

func (r *Repository) LatestCursor(ctx context.Context) (time.Time, int64, error) {
	const query = `
		SELECT e.updated_at, e.id
		FROM authz_entities e
		ORDER BY e.updated_at DESC, e.id DESC
		LIMIT 1
	`

	var (
		updatedAt time.Time
		id        int64
	)

	err := r.pool.QueryRow(ctx, query).Scan(&updatedAt, &id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, 0, nil
		}
		return time.Time{}, 0, fmt.Errorf("read latest cursor: %w", err)
	}

	return updatedAt, id, nil
}

func (r *Repository) ListEntityChanges(ctx context.Context, since time.Time, lastID int64, limit int) ([]EntityRecord, error) {
	if limit <= 0 {
		limit = 1000
	}

	const query = `
		SELECT
			e.id,
			e.domain,
			e.entity_type,
			e.entity_id,
			e.attributes,
			e.updated_at,
			e.deleted_at
		FROM authz_entities e
		WHERE (e.updated_at > $1)
			OR (e.updated_at = $1 AND e.id > $2)
		ORDER BY e.updated_at ASC, e.id ASC
		LIMIT $3
	`

	rows, err := r.pool.Query(ctx, query, since, lastID, limit)
	if err != nil {
		return nil, fmt.Errorf("query entity changes: %w", err)
	}
	defer rows.Close()

	entities := make([]EntityRecord, 0)
	for rows.Next() {
		var (
			id            int64
			domain        string
			entityType    string
			entityID      string
			attributesRaw []byte
			updatedAt     time.Time
			deletedAt     *time.Time
		)

		if err := rows.Scan(&id, &domain, &entityType, &entityID, &attributesRaw, &updatedAt, &deletedAt); err != nil {
			return nil, fmt.Errorf("scan entity change row: %w", err)
		}

		attributes := map[string]any{}
		if len(attributesRaw) > 0 {
			if err := json.Unmarshal(attributesRaw, &attributes); err != nil {
				return nil, fmt.Errorf("decode entity change attributes: %w", err)
			}
		}

		entities = append(entities, EntityRecord{
			ID:         id,
			Domain:     domain,
			EntityType: entityType,
			EntityID:   entityID,
			Attributes: attributes,
			UpdatedAt:  updatedAt,
			DeletedAt:  deletedAt,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate entity change rows: %w", err)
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
			deleted_at = NULL,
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
		UPDATE authz_entities
		SET
			deleted_at = now(),
			updated_at = now()
		WHERE domain = $1
			AND entity_type = $2
			AND entity_id = $3
			AND deleted_at IS NULL
	`

	result, err := r.pool.Exec(ctx, query, domain, entityType, entityID)
	if err != nil {
		return false, fmt.Errorf("delete entity: %w", err)
	}

	return result.RowsAffected() > 0, nil
}
