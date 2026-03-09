package entitiesync

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"
)

type fakeRepo struct {
	changes []EntityRecord
	err     error
}

func (r fakeRepo) ListEntityChanges(_ context.Context, since time.Time, lastID int64, limit int) ([]EntityRecord, error) {
	if r.err != nil {
		return nil, r.err
	}

	result := make([]EntityRecord, 0)
	for _, change := range r.changes {
		if change.UpdatedAt.After(since) || (change.UpdatedAt.Equal(since) && change.ID > lastID) {
			result = append(result, change)
		}
		if limit > 0 && len(result) >= limit {
			break
		}
	}

	return result, nil
}

type fakeStore struct {
	items map[string]map[string]map[string]map[string]any
}

func newFakeStore() *fakeStore {
	return &fakeStore{items: map[string]map[string]map[string]map[string]any{}}
}

func (s *fakeStore) Upsert(domain, entityType, entityID string, attributes map[string]any) error {
	if _, ok := s.items[domain]; !ok {
		s.items[domain] = map[string]map[string]map[string]any{}
	}
	if _, ok := s.items[domain][entityType]; !ok {
		s.items[domain][entityType] = map[string]map[string]any{}
	}
	s.items[domain][entityType][entityID] = attributes
	return nil
}

func (s *fakeStore) Delete(domain, entityType, entityID string) (bool, error) {
	typesByDomain, ok := s.items[domain]
	if !ok {
		return false, nil
	}
	idsByType, ok := typesByDomain[entityType]
	if !ok {
		return false, nil
	}
	if _, ok := idsByType[entityID]; !ok {
		return false, nil
	}
	delete(idsByType, entityID)
	return true, nil
}

func TestSyncOnceAppliesUpsertsDeletesAndAdvancesCursor(t *testing.T) {
	t1 := time.Date(2026, 3, 9, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(1 * time.Second)
	t3 := t2.Add(1 * time.Second)
	deletedAt := t3

	repo := fakeRepo{changes: []EntityRecord{
		{ID: 1, Domain: "checks", EntityType: "checklist", EntityID: "1", Attributes: map[string]any{"members": []any{"member1"}}, UpdatedAt: t1},
		{ID: 2, Domain: "checks", EntityType: "checklist", EntityID: "2", Attributes: map[string]any{"author": "author2"}, UpdatedAt: t2},
		{ID: 3, Domain: "checks", EntityType: "checklist", EntityID: "1", UpdatedAt: t3, DeletedAt: &deletedAt},
	}}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)

	svc, err := NewService(repo, store, logger, Cursor{}, 5*time.Second, 2)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	if err := svc.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}

	state := svc.State()
	if !state.Cursor.UpdatedAt.Equal(t3) || state.Cursor.ID != 3 {
		t.Fatalf("unexpected cursor: got (%v,%d), want (%v,%d)", state.Cursor.UpdatedAt, state.Cursor.ID, t3, 3)
	}
	if state.LastBatchSize != 1 {
		t.Fatalf("unexpected LastBatchSize: got %d, want 1", state.LastBatchSize)
	}
	if state.LastSyncAt.IsZero() {
		t.Fatalf("expected LastSyncAt to be set")
	}
	if state.LastError != "" || state.ConsecutiveFailures != 0 {
		t.Fatalf("unexpected error state: %+v", state)
	}

	if _, ok := store.items["checks"]["checklist"]["1"]; ok {
		t.Fatalf("entity checks/checklist/1 should be deleted from store")
	}
	if _, ok := store.items["checks"]["checklist"]["2"]; !ok {
		t.Fatalf("entity checks/checklist/2 should remain in store")
	}
}

func TestSyncOnceReturnsErrorOnRepoFailure(t *testing.T) {
	expectedErr := errors.New("db down")
	repo := fakeRepo{err: expectedErr}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)

	svc, err := NewService(repo, store, logger, Cursor{}, 5*time.Second, 2)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	err = svc.SyncOnce(context.Background())
	if err == nil {
		t.Fatalf("expected SyncOnce() error")
	}
	if !strings.Contains(err.Error(), "list entity changes") {
		t.Fatalf("unexpected SyncOnce() error: %v", err)
	}
}
