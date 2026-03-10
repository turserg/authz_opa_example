package entitiesync

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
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

type countingRepo struct {
	mu      sync.Mutex
	calls   int
	since   time.Time
	lastID  int64
	limit   int
	changes []EntityRecord
	err     error
}

func (r *countingRepo) ListEntityChanges(_ context.Context, since time.Time, lastID int64, limit int) ([]EntityRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.calls++
	r.since = since
	r.lastID = lastID
	r.limit = limit
	if r.err != nil {
		return nil, r.err
	}
	return r.changes, nil
}

func (r *countingRepo) Calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

type fakeStore struct {
	items        map[string]map[string]map[string]map[string]any
	applyCalls   int
	applyBatches []int
}

func newFakeStore() *fakeStore {
	return &fakeStore{items: map[string]map[string]map[string]map[string]any{}}
}

func (s *fakeStore) ApplyChanges(_ context.Context, changes []EntityRecord) error {
	s.applyCalls++
	s.applyBatches = append(s.applyBatches, len(changes))

	for _, change := range changes {
		if change.DeletedAt != nil {
			typesByDomain, ok := s.items[change.Domain]
			if !ok {
				continue
			}
			idsByType, ok := typesByDomain[change.EntityType]
			if !ok {
				continue
			}
			delete(idsByType, change.EntityID)
			continue
		}

		if _, ok := s.items[change.Domain]; !ok {
			s.items[change.Domain] = map[string]map[string]map[string]any{}
		}
		if _, ok := s.items[change.Domain][change.EntityType]; !ok {
			s.items[change.Domain][change.EntityType] = map[string]map[string]any{}
		}
		s.items[change.Domain][change.EntityType][change.EntityID] = change.Attributes
	}

	return nil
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
	if store.applyCalls != 2 {
		t.Fatalf("expected 2 batch apply calls, got %d", store.applyCalls)
	}
	if len(store.applyBatches) != 2 || store.applyBatches[0] != 2 || store.applyBatches[1] != 1 {
		t.Fatalf("unexpected batch sizes: %v", store.applyBatches)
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

func TestSyncOnceCallsRepository(t *testing.T) {
	initial := Cursor{
		UpdatedAt: time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC),
		ID:        42,
	}
	repo := &countingRepo{changes: nil}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)

	svc, err := NewService(repo, store, logger, initial, 5*time.Second, 123)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	if err := svc.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce() error = %v", err)
	}

	if repo.calls != 1 {
		t.Fatalf("expected one repository call, got %d", repo.calls)
	}
	if !repo.since.Equal(initial.UpdatedAt) {
		t.Fatalf("unexpected since arg: got %v, want %v", repo.since, initial.UpdatedAt)
	}
	if repo.lastID != initial.ID {
		t.Fatalf("unexpected lastID arg: got %d, want %d", repo.lastID, initial.ID)
	}
	if repo.limit != 123 {
		t.Fatalf("unexpected limit arg: got %d, want 123", repo.limit)
	}
}

func TestNewServiceValidationAndDefaults(t *testing.T) {
	logger := log.New(&strings.Builder{}, "", 0)
	store := newFakeStore()
	repo := fakeRepo{}

	if _, err := NewService(nil, store, logger, Cursor{}, time.Second, 1); err == nil {
		t.Fatal("expected error for nil repo")
	}
	if _, err := NewService(repo, nil, logger, Cursor{}, time.Second, 1); err == nil {
		t.Fatal("expected error for nil store")
	}
	if _, err := NewService(repo, store, nil, Cursor{}, time.Second, 1); err == nil {
		t.Fatal("expected error for nil logger")
	}

	svc, err := NewService(repo, store, logger, Cursor{}, 0, 0)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if svc.interval != 5*time.Second {
		t.Fatalf("expected default interval 5s, got %s", svc.interval)
	}
	if svc.batchSize != 1000 {
		t.Fatalf("expected default batch size 1000, got %d", svc.batchSize)
	}
}

func TestStartRunsSyncLoopAndStopsOnContextCancel(t *testing.T) {
	repo := &countingRepo{changes: nil}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)
	svc, err := NewService(repo, store, logger, Cursor{}, 5*time.Millisecond, 10)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.Start(ctx)
		close(done)
	}()

	deadline := time.After(200 * time.Millisecond)
	for repo.Calls() == 0 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("sync loop did not call repository")
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("sync loop did not stop after context cancel")
	}
}

func TestOnErrorAndBackoff(t *testing.T) {
	repo := fakeRepo{}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)
	svc, err := NewService(repo, store, logger, Cursor{}, 2*time.Second, 10)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	svc.onError(errors.New("first"))
	state := svc.State()
	if state.ConsecutiveFailures != 1 || state.LastError != "first" {
		t.Fatalf("unexpected state after first error: %+v", state)
	}
	if got := svc.nextDelay(); got != 4*time.Second {
		t.Fatalf("unexpected backoff after first error: %s", got)
	}

	svc.onError(errors.New("second"))
	state = svc.State()
	if state.ConsecutiveFailures != 2 || state.LastError != "second" {
		t.Fatalf("unexpected state after second error: %+v", state)
	}
	if got := svc.nextDelay(); got != 8*time.Second {
		t.Fatalf("unexpected backoff after second error: %s", got)
	}

	for i := 0; i < 10; i++ {
		svc.onError(errors.New("more"))
	}
	if got := svc.nextDelay(); got != 30*time.Second {
		t.Fatalf("expected max backoff 30s, got %s", got)
	}

	svc.onSuccess(0)
	if got := svc.nextDelay(); got != 2*time.Second {
		t.Fatalf("expected reset backoff to base interval, got %s", got)
	}
}

func TestStartOnRepoErrorUpdatesFailureState(t *testing.T) {
	repo := &countingRepo{err: errors.New("db unavailable")}
	store := newFakeStore()
	logger := log.New(&strings.Builder{}, "", 0)
	svc, err := NewService(repo, store, logger, Cursor{}, 5*time.Millisecond, 10)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.Start(ctx)
		close(done)
	}()

	deadline := time.After(200 * time.Millisecond)
	for repo.Calls() == 0 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("sync loop did not call repository")
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("sync loop did not stop after context cancel")
	}

	state := svc.State()
	if state.ConsecutiveFailures == 0 {
		t.Fatalf("expected failures to be incremented, state=%+v", state)
	}
	if !strings.Contains(state.LastError, "list entity changes") {
		t.Fatalf("expected wrapped repo error, got %q", state.LastError)
	}
}
