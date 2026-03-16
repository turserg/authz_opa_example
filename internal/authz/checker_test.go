package authz

import (
	"context"
	"errors"
	"testing"
)

type engineStub struct {
	allow  bool
	reason string
	err    error
	schema string
	input  map[string]any
}

func (e *engineStub) Evaluate(_ context.Context, schema string, input map[string]any) (bool, string, error) {
	e.schema = schema
	e.input = input
	return e.allow, e.reason, e.err
}

func TestNewCheckerValidation(t *testing.T) {
	if _, err := NewChecker(nil); err == nil {
		t.Fatal("expected error for nil engine")
	}

	if _, err := NewChecker(&engineStub{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckPermissionValidation(t *testing.T) {
	c, _ := NewChecker(&engineStub{})
	allowed, reason, err := c.CheckPermission(context.Background(), "u1", " ", "1", "", "read", "", map[string]string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allowed {
		t.Fatal("expected denied")
	}
	if reason != "entity_type and entity_id are required" {
		t.Fatalf("unexpected reason: %s", reason)
	}
}

func TestCheckPermissionDefaultsAndInput(t *testing.T) {
	eng := &engineStub{allow: true}
	c, _ := NewChecker(eng)

	allowed, reason, err := c.CheckPermission(
		context.Background(),
		"u1",
		"checklist",
		"1",
		"",
		"read",
		"",
		map[string]string{"domain": "checks", "k": "v"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !allowed || reason != "allowed by policy" {
		t.Fatalf("unexpected decision: allowed=%v reason=%q", allowed, reason)
	}

	if eng.input["domain"] != "checks" {
		t.Fatalf("unexpected domain: %v", eng.input["domain"])
	}
	if eng.schema != "authz" {
		t.Fatalf("unexpected schema: %v", eng.schema)
	}
	resource, ok := eng.input["resource"].(map[string]any)
	if !ok {
		t.Fatal("resource must be map")
	}
	if resource["type"] != "checklist" || resource["id"] != "1" {
		t.Fatalf("unexpected resource: %v", resource)
	}
}

func TestCheckPermissionDefaultDomainFallback(t *testing.T) {
	eng := &engineStub{allow: false}
	c, _ := NewChecker(eng)

	allowed, reason, err := c.CheckPermission(
		context.Background(),
		"u1",
		"checklist",
		"1",
		" ",
		"read",
		"",
		map[string]string{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if allowed || reason != "permission denied" {
		t.Fatalf("unexpected decision: allowed=%v reason=%q", allowed, reason)
	}
	if eng.input["domain"] != "default" {
		t.Fatalf("unexpected domain: %v", eng.input["domain"])
	}
}

func TestCheckPermissionExplicitSchema(t *testing.T) {
	eng := &engineStub{allow: true}
	c, _ := NewChecker(eng)

	_, _, err := c.CheckPermission(
		context.Background(),
		"u1",
		"checklist",
		"1",
		"checks",
		"read",
		"author_only",
		map[string]string{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if eng.schema != "author_only" {
		t.Fatalf("unexpected schema: %v", eng.schema)
	}
	if eng.input["schema"] != "author_only" {
		t.Fatalf("unexpected input schema: %v", eng.input["schema"])
	}
}

func TestCheckPermissionEngineError(t *testing.T) {
	want := errors.New("engine failed")
	c, _ := NewChecker(&engineStub{err: want})

	_, _, err := c.CheckPermission(context.Background(), "u1", "checklist", "1", "checks", "read", "", map[string]string{})
	if !errors.Is(err, want) {
		t.Fatalf("expected wrapped engine error, got %v", err)
	}
}
