package opastore

import (
	"context"
	"strings"
	"testing"

	"github.com/open-policy-agent/opa/v1/storage"
)

func readAt(t *testing.T, s *Store, path storage.Path) any {
	t.Helper()
	ctx := context.Background()
	txn, err := s.OPAStore().NewTransaction(ctx)
	if err != nil {
		t.Fatalf("new read txn: %v", err)
	}
	defer s.OPAStore().Abort(ctx, txn)

	v, err := s.OPAStore().Read(ctx, txn, path)
	if err != nil {
		t.Fatalf("read path %v: %v", path, err)
	}
	return v
}

func TestReplaceAll(t *testing.T) {
	s := NewStore()
	err := s.ReplaceAll(context.Background(), []EntityRecord{
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "1",
			Attributes: map[string]any{"author": "u1"},
		},
	})
	if err != nil {
		t.Fatalf("replace all: %v", err)
	}

	v := readAt(t, s, storage.Path{"entity", "checks", "checklist", "1"})
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected map, got %T", v)
	}
	if m["author"] != "u1" {
		t.Fatalf("unexpected attributes: %v", m)
	}
}

func TestUpsertInsertAndReplace(t *testing.T) {
	s := NewStore()
	if err := s.Upsert("checks", "checklist", "1", map[string]any{"v": "a"}); err != nil {
		t.Fatalf("upsert insert: %v", err)
	}
	if err := s.Upsert("checks", "checklist", "1", map[string]any{"v": "b"}); err != nil {
		t.Fatalf("upsert replace: %v", err)
	}

	v := readAt(t, s, storage.Path{"entity", "checks", "checklist", "1"})
	m := v.(map[string]any)
	if m["v"] != "b" {
		t.Fatalf("expected replaced value, got: %v", m["v"])
	}
}

func TestUpsertInTransactionCreatesMissingPaths(t *testing.T) {
	s := NewStore()
	ctx := context.Background()

	txn, err := s.OPAStore().NewTransaction(ctx, storage.WriteParams)
	if err != nil {
		t.Fatalf("new write txn: %v", err)
	}
	committed := false
	defer func() {
		if !committed {
			s.OPAStore().Abort(ctx, txn)
		}
	}()

	err = s.upsertInTransaction(ctx, txn, "checks", "checklist", "1", map[string]any{"author": "u1"})
	if err != nil {
		if strings.Contains(err.Error(), "path not found") {
			t.Fatalf("upsert should create missing paths, got path not found: %v", err)
		}
		t.Fatalf("upsert in transaction: %v", err)
	}

	if err := s.OPAStore().Commit(ctx, txn); err != nil {
		t.Fatalf("commit write txn: %v", err)
	}
	committed = true

	v := readAt(t, s, storage.Path{"entity", "checks", "checklist", "1"})
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected map, got %T", v)
	}
	if m["author"] != "u1" {
		t.Fatalf("unexpected attributes: %v", m)
	}
}

func TestDelete(t *testing.T) {
	s := NewStore()
	if err := s.Upsert("checks", "checklist", "1", map[string]any{"v": "a"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	deleted, err := s.Delete("checks", "checklist", "1")
	if err != nil {
		t.Fatalf("delete existing: %v", err)
	}
	if !deleted {
		t.Fatal("expected deleted=true")
	}

	deleted, err = s.Delete("checks", "checklist", "1")
	if err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if deleted {
		t.Fatal("expected deleted=false for missing entity")
	}
}

func TestApplyChanges(t *testing.T) {
	s := NewStore()
	err := s.ApplyChanges(context.Background(), []ChangeRecord{
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "1",
			Attributes: map[string]any{"author": "u1"},
		},
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "2",
			Attributes: map[string]any{"author": "u2"},
		},
	})
	if err != nil {
		t.Fatalf("apply upsert changes: %v", err)
	}

	v := readAt(t, s, storage.Path{"entity", "checks", "checklist", "1"})
	if v.(map[string]any)["author"] != "u1" {
		t.Fatalf("unexpected attributes for entity 1: %v", v)
	}
	v = readAt(t, s, storage.Path{"entity", "checks", "checklist", "2"})
	if v.(map[string]any)["author"] != "u2" {
		t.Fatalf("unexpected attributes for entity 2: %v", v)
	}

	err = s.ApplyChanges(context.Background(), []ChangeRecord{
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "1",
			Deleted:    true,
		},
		{
			Domain:     "checks",
			EntityType: "checklist",
			EntityID:   "3",
			Deleted:    true,
		},
	})
	if err != nil {
		t.Fatalf("apply delete changes: %v", err)
	}

	ctx := context.Background()
	txn, err := s.OPAStore().NewTransaction(ctx)
	if err != nil {
		t.Fatalf("new read txn: %v", err)
	}
	defer s.OPAStore().Abort(ctx, txn)

	_, err = s.OPAStore().Read(ctx, txn, storage.Path{"entity", "checks", "checklist", "1"})
	if !storage.IsNotFound(err) {
		t.Fatalf("expected entity 1 to be deleted, got err=%v", err)
	}
}
