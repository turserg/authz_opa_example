package policy

import (
	"context"
	"testing"

	"authz/internal/storage/opastore"
)

func TestEvaluateAllowsChecklistMemberRead(t *testing.T) {
	store := opastore.NewStore()
	if err := store.Upsert("checks", "checklist", "1", map[string]any{
		"author":  "author1",
		"members": []any{"member1", "member2"},
	}); err != nil {
		t.Fatalf("store.Upsert() error = %v", err)
	}

	engine, err := NewEngine(store.OPAStore())
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	allowed, reason, err := engine.Evaluate(context.Background(), map[string]any{
		"subject": "member1",
		"action":  "read",
		"domain":  "checks",
		"resource": map[string]any{
			"type": "checklist",
			"id":   "1",
		},
		"context": map[string]any{},
	})
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !allowed {
		t.Fatalf("expected allowed=true, got false with reason=%q", reason)
	}
	if reason != "subject is checklist member" {
		t.Fatalf("unexpected reason: got %q", reason)
	}
}

func TestEvaluateReturnsEntityNotFound(t *testing.T) {
	store := opastore.NewStore()
	engine, err := NewEngine(store.OPAStore())
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	allowed, reason, err := engine.Evaluate(context.Background(), map[string]any{
		"subject": "member1",
		"action":  "read",
		"domain":  "checks",
		"resource": map[string]any{
			"type": "checklist",
			"id":   "missing",
		},
		"context": map[string]any{},
	})
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if allowed {
		t.Fatalf("expected allowed=false, got true")
	}
	if reason != "entity not found" {
		t.Fatalf("unexpected reason: got %q", reason)
	}
}
