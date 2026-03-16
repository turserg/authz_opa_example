package app

import (
	"context"
	"testing"
	"time"

	"authz/internal/storage/opastore"
	"authz/internal/usecase/entitiesync"
	"github.com/open-policy-agent/opa/v1/storage"
)

func TestEntitySyncStoreAdapterApplyChanges(t *testing.T) {
	store := opastore.NewStore()
	adapter := entitySyncStoreAdapter{store: store}

	if err := adapter.ApplyChanges(nil, []entitiesync.EntityRecord{
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "1",
			Attributes: map[string]any{"author": "u1"},
		},
	}); err != nil {
		t.Fatalf("apply upsert changes: %v", err)
	}

	ctx := context.Background()
	txn, err := store.OPAStore().NewTransaction(ctx)
	if err != nil {
		t.Fatalf("new read txn: %v", err)
	}
	value, err := store.OPAStore().Read(ctx, txn, storage.Path{"entity", "checks", "checklist", "1"})
	store.OPAStore().Abort(ctx, txn)
	if err != nil {
		t.Fatalf("read upserted entity: %v", err)
	}
	if value.(map[string]any)["author"] != "u1" {
		t.Fatalf("unexpected entity value: %v", value)
	}

	deletedAt := time.Now().UTC()
	if err := adapter.ApplyChanges(ctx, []entitiesync.EntityRecord{
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "1",
			DeletedAt:  &deletedAt,
		},
	}); err != nil {
		t.Fatalf("apply delete changes: %v", err)
	}

	txn, err = store.OPAStore().NewTransaction(ctx)
	if err != nil {
		t.Fatalf("new read txn: %v", err)
	}
	_, err = store.OPAStore().Read(ctx, txn, storage.Path{"entity", "checks", "checklist", "1"})
	store.OPAStore().Abort(ctx, txn)
	if !storage.IsNotFound(err) {
		t.Fatalf("expected deleted entity to be absent, got err=%v", err)
	}
}
