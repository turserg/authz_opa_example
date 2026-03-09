-- +goose Up
-- +goose StatementBegin
ALTER TABLE authz_entities
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_authz_entities_sync_cursor
    ON authz_entities(updated_at, id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_authz_entities_sync_cursor;

ALTER TABLE authz_entities
    DROP COLUMN IF EXISTS deleted_at;
-- +goose StatementEnd
