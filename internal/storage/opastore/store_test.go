package opastore

import (
	"context"
	"testing"

	"github.com/open-policy-agent/opa/storage"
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

