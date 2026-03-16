package policy

import (
	"context"
	"errors"
	"sync"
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

	allowed, reason, err := engine.Evaluate(context.Background(), "authz", map[string]any{
		"schema":  "authz",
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

	allowed, reason, err := engine.Evaluate(context.Background(), "authz", map[string]any{
		"schema":  "authz",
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

func TestEvaluateAllowsServiceAccountViaBuiltin(t *testing.T) {
	store := opastore.NewStore()
	engine, err := NewEngine(store.OPAStore())
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	allowed, reason, err := engine.Evaluate(context.Background(), "authz", map[string]any{
		"schema":  "authz",
		"subject": "svc:sync",
		"action":  "update",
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
	if !allowed {
		t.Fatalf("expected allowed=true, got false with reason=%q", reason)
	}
	if reason != "subject is service account" {
		t.Fatalf("unexpected reason: got %q", reason)
	}
}

func TestNewEngineConcurrentBuiltinInitialization(t *testing.T) {
	const workers = 16

	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			store := opastore.NewStore()
			engine, err := NewEngine(store.OPAStore())
			if err != nil {
				errCh <- err
				return
			}

			allowed, _, err := engine.Evaluate(context.Background(), "authz", map[string]any{
				"schema":  "authz",
				"subject": "svc:sync",
				"action":  "read",
				"domain":  "checks",
				"resource": map[string]any{
					"type": "checklist",
					"id":   "1",
				},
				"context": map[string]any{},
			})
			if err != nil {
				errCh <- err
				return
			}
			if !allowed {
				errCh <- errors.New("expected allowed=true")
			}
		}()
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent NewEngine/Evaluate failed: %v", err)
		}
	}
}

func TestEvaluateUsesRequestedSchema(t *testing.T) {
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

	input := map[string]any{
		"subject": "member1",
		"action":  "read",
		"domain":  "checks",
		"resource": map[string]any{
			"type": "checklist",
			"id":   "1",
		},
		"context": map[string]any{},
	}

	allowed, reason, err := engine.Evaluate(context.Background(), "authz", input)
	if err != nil {
		t.Fatalf("Evaluate(authz) error = %v", err)
	}
	if !allowed || reason != "subject is checklist member" {
		t.Fatalf("unexpected authz decision: allowed=%v reason=%q", allowed, reason)
	}

	allowed, reason, err = engine.Evaluate(context.Background(), "author_only", input)
	if err != nil {
		t.Fatalf("Evaluate(author_only) error = %v", err)
	}
	if allowed || reason != "permission denied" {
		t.Fatalf("unexpected author_only decision: allowed=%v reason=%q", allowed, reason)
	}
}

func TestEvaluateUnknownSchema(t *testing.T) {
	store := opastore.NewStore()
	engine, err := NewEngine(store.OPAStore())
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}

	allowed, reason, err := engine.Evaluate(context.Background(), "missing_schema", map[string]any{
		"subject": "u1",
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
	if allowed {
		t.Fatal("expected allowed=false")
	}
	if reason != "policy schema not found" {
		t.Fatalf("unexpected reason: got %q", reason)
	}
}
