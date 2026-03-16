package entitysvc

import (
	"context"
	"errors"
	"testing"
)

type dbStub struct {
	upsertCalls int
	deleteCalls int

	upsertCtx        context.Context
	upsertDomain     string
	upsertEntityType string
	upsertEntityID   string
	upsertAttributes map[string]any
	upsertErr        error

	deleteCtx        context.Context
	deleteDomain     string
	deleteEntityType string
	deleteEntityID   string
	deleteResult     bool
	deleteErr        error
}

func (d *dbStub) UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	d.upsertCalls++
	d.upsertCtx = ctx
	d.upsertDomain = domain
	d.upsertEntityType = entityType
	d.upsertEntityID = entityID
	d.upsertAttributes = attributes
	return d.upsertErr
}

func (d *dbStub) DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error) {
	d.deleteCalls++
	d.deleteCtx = ctx
	d.deleteDomain = domain
	d.deleteEntityType = entityType
	d.deleteEntityID = entityID
	return d.deleteResult, d.deleteErr
}

func TestNewValidation(t *testing.T) {
	db := &dbStub{}

	if _, err := New(nil); err == nil {
		t.Fatal("expected error when db is nil")
	}
	if _, err := New(db); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestUpsertEntity_Success(t *testing.T) {
	ctx := context.WithValue(context.Background(), "key", "value")
	db := &dbStub{}
	m, err := New(db)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	attrs := map[string]any{"members": []string{"u1", "u2"}}
	err = m.UpsertEntity(ctx, "checks", "checklist", "1", attrs)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	if db.upsertCalls != 1 {
		t.Fatalf("expected db upsert to be called once, got %d", db.upsertCalls)
	}
	if db.upsertCtx != ctx {
		t.Fatal("expected same context passed to db")
	}
	if db.upsertDomain != "checks" || db.upsertEntityType != "checklist" || db.upsertEntityID != "1" {
		t.Fatal("unexpected db args")
	}
	if db.upsertAttributes["members"] == nil {
		t.Fatal("expected attributes passed to db")
	}
}

func TestUpsertEntity_DBError(t *testing.T) {
	dbErr := errors.New("db failed")
	db := &dbStub{upsertErr: dbErr}
	m, err := New(db)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	err = m.UpsertEntity(context.Background(), "checks", "checklist", "1", map[string]any{})
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected db error, got %v", err)
	}
}

func TestDeleteEntity_DBError(t *testing.T) {
	dbErr := errors.New("db failed")
	db := &dbStub{deleteErr: dbErr}
	m, err := New(db)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	deleted, err := m.DeleteEntity(context.Background(), "checks", "checklist", "1")
	if deleted {
		t.Fatal("expected deleted=false")
	}
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected db error, got %v", err)
	}
}

func TestDeleteEntity_NotDeletedInDB(t *testing.T) {
	db := &dbStub{deleteResult: false}
	m, err := New(db)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	deleted, err := m.DeleteEntity(context.Background(), "checks", "checklist", "1")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted {
		t.Fatal("expected deleted=false")
	}
}

func TestDeleteEntity_Success(t *testing.T) {
	db := &dbStub{deleteResult: true}
	m, err := New(db)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	deleted, err := m.DeleteEntity(context.Background(), "checks", "checklist", "1")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !deleted {
		t.Fatal("expected deleted=true")
	}
}
