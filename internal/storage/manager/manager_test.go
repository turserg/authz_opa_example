package manager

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

type storeStub struct {
	upsertCalls int
	deleteCalls int

	upsertDomain     string
	upsertEntityType string
	upsertEntityID   string
	upsertAttributes map[string]any
	upsertErr        error

	deleteDomain     string
	deleteEntityType string
	deleteEntityID   string
	deleteResult     bool
	deleteErr        error
}

func (s *storeStub) Upsert(domain, entityType, entityID string, attributes map[string]any) error {
	s.upsertCalls++
	s.upsertDomain = domain
	s.upsertEntityType = entityType
	s.upsertEntityID = entityID
	s.upsertAttributes = attributes
	return s.upsertErr
}

func (s *storeStub) Delete(domain, entityType, entityID string) (bool, error) {
	s.deleteCalls++
	s.deleteDomain = domain
	s.deleteEntityType = entityType
	s.deleteEntityID = entityID
	return s.deleteResult, s.deleteErr
}

func TestNewManager_Validation(t *testing.T) {
	store := &storeStub{}
	db := &dbStub{}

	if _, err := NewManager(nil, store); err == nil {
		t.Fatal("expected error when db is nil")
	}
	if _, err := NewManager(db, nil); err == nil {
		t.Fatal("expected error when store is nil")
	}
	if _, err := NewManager(db, store); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestUpsertEntity_Success(t *testing.T) {
	ctx := context.WithValue(context.Background(), "key", "value")
	db := &dbStub{}
	store := &storeStub{}
	m, err := NewManager(db, store)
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

	if store.upsertCalls != 1 {
		t.Fatalf("expected store upsert to be called once, got %d", store.upsertCalls)
	}
	if store.upsertDomain != "checks" || store.upsertEntityType != "checklist" || store.upsertEntityID != "1" {
		t.Fatal("unexpected store args")
	}
}

func TestUpsertEntity_DBError(t *testing.T) {
	dbErr := errors.New("db failed")
	db := &dbStub{upsertErr: dbErr}
	store := &storeStub{}
	m, err := NewManager(db, store)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	err = m.UpsertEntity(context.Background(), "checks", "checklist", "1", map[string]any{})
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected db error, got %v", err)
	}
	if store.upsertCalls != 0 {
		t.Fatalf("expected store upsert not called, got %d", store.upsertCalls)
	}
}

func TestUpsertEntity_StoreErrorWrapped(t *testing.T) {
	storeErr := errors.New("store failed")
	db := &dbStub{}
	store := &storeStub{upsertErr: storeErr}
	m, err := NewManager(db, store)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	err = m.UpsertEntity(context.Background(), "checks", "checklist", "1", map[string]any{})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected wrapped store error, got %v", err)
	}
}

func TestDeleteEntity_DBError(t *testing.T) {
	dbErr := errors.New("db failed")
	db := &dbStub{deleteErr: dbErr}
	store := &storeStub{}
	m, err := NewManager(db, store)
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
	if store.deleteCalls != 0 {
		t.Fatalf("expected store delete not called, got %d", store.deleteCalls)
	}
}

func TestDeleteEntity_NotDeletedInDB(t *testing.T) {
	db := &dbStub{deleteResult: false}
	store := &storeStub{}
	m, err := NewManager(db, store)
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
	if store.deleteCalls != 0 {
		t.Fatalf("expected store delete not called, got %d", store.deleteCalls)
	}
}

func TestDeleteEntity_Success(t *testing.T) {
	db := &dbStub{deleteResult: true}
	store := &storeStub{deleteResult: true}
	m, err := NewManager(db, store)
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
	if store.deleteCalls != 1 {
		t.Fatalf("expected store delete called once, got %d", store.deleteCalls)
	}
}

func TestDeleteEntity_StoreErrorWrapped(t *testing.T) {
	storeErr := errors.New("store failed")
	db := &dbStub{deleteResult: true}
	store := &storeStub{deleteErr: storeErr}
	m, err := NewManager(db, store)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	deleted, err := m.DeleteEntity(context.Background(), "checks", "checklist", "1")
	if deleted {
		t.Fatal("expected deleted=false on error")
	}
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected wrapped store error, got %v", err)
	}
}
