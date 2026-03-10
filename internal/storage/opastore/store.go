package opastore

import (
	"context"
	"fmt"

	"github.com/open-policy-agent/opa/storage"
	"github.com/open-policy-agent/opa/storage/inmem"
)

type EntityRecord struct {
	Domain     string
	EntityType string
	EntityID   string
	Attributes map[string]any
}

type ChangeRecord struct {
	Domain     string
	EntityType string
	EntityID   string
	Attributes map[string]any
	Deleted    bool
}

type Store struct {
	store storage.Store
}

func NewStore() *Store {
	return &Store{store: inmem.NewFromObject(map[string]any{"entity": map[string]any{}})}
}

func (s *Store) OPAStore() storage.Store {
	return s.store
}

func (s *Store) ReplaceAll(ctx context.Context, entities []EntityRecord) error {
	entityRoot := map[string]any{}

	for _, entity := range entities {
		domainMap, ok := entityRoot[entity.Domain]
		if !ok {
			domainMap = map[string]any{}
			entityRoot[entity.Domain] = domainMap
		}

		typeMap, ok := domainMap.(map[string]any)[entity.EntityType]
		if !ok {
			typeMap = map[string]any{}
			domainMap.(map[string]any)[entity.EntityType] = typeMap
		}

		typeMap.(map[string]any)[entity.EntityID] = entity.Attributes
	}

	root := map[string]any{"entity": entityRoot}

	txn, err := s.store.NewTransaction(ctx, storage.WriteParams)
	if err != nil {
		return fmt.Errorf("open write transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			s.store.Abort(ctx, txn)
		}
	}()

	if err := s.store.Write(ctx, txn, storage.ReplaceOp, storage.Path{}, root); err != nil {
		return fmt.Errorf("replace opa store root: %w", err)
	}
	if err := s.store.Commit(ctx, txn); err != nil {
		return fmt.Errorf("commit replace opa store: %w", err)
	}
	committed = true

	return nil
}

func (s *Store) ApplyChanges(ctx context.Context, changes []ChangeRecord) error {
	if len(changes) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	txn, err := s.store.NewTransaction(ctx, storage.WriteParams)
	if err != nil {
		return fmt.Errorf("open write transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			s.store.Abort(ctx, txn)
		}
	}()

	for _, change := range changes {
		if change.Deleted {
			if _, err := s.deleteInTransaction(ctx, txn, change.Domain, change.EntityType, change.EntityID); err != nil {
				return err
			}
			continue
		}

		if err := s.upsertInTransaction(ctx, txn, change.Domain, change.EntityType, change.EntityID, change.Attributes); err != nil {
			return err
		}
	}

	if err := s.store.Commit(ctx, txn); err != nil {
		return fmt.Errorf("commit apply changes in opa store: %w", err)
	}
	committed = true

	return nil
}

func (s *Store) Upsert(domain, entityType, entityID string, attributes map[string]any) error {
	ctx := context.Background()
	txn, err := s.store.NewTransaction(ctx, storage.WriteParams)
	if err != nil {
		return fmt.Errorf("open write transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			s.store.Abort(ctx, txn)
		}
	}()

	if err := s.upsertInTransaction(ctx, txn, domain, entityType, entityID, attributes); err != nil {
		return err
	}

	if err := s.store.Commit(ctx, txn); err != nil {
		return fmt.Errorf("commit upsert in opa store: %w", err)
	}
	committed = true

	return nil
}

func (s *Store) Delete(domain, entityType, entityID string) (bool, error) {
	ctx := context.Background()
	txn, err := s.store.NewTransaction(ctx, storage.WriteParams)
	if err != nil {
		return false, fmt.Errorf("open write transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			s.store.Abort(ctx, txn)
		}
	}()

	deleted, err := s.deleteInTransaction(ctx, txn, domain, entityType, entityID)
	if err != nil {
		return false, err
	}

	if err := s.store.Commit(ctx, txn); err != nil {
		return false, fmt.Errorf("commit delete in opa store: %w", err)
	}
	committed = true

	return deleted, nil
}

func (s *Store) upsertInTransaction(ctx context.Context, txn storage.Transaction, domain, entityType, entityID string, attributes map[string]any) error {
	domainPath := storage.Path{"entity", domain}
	exists, err := pathExists(ctx, s.store, txn, domainPath)
	if err != nil {
		return fmt.Errorf("check domain path existence: %w", err)
	}
	if !exists {
		if err := s.store.Write(ctx, txn, storage.AddOp, domainPath, map[string]any{}); err != nil {
			return fmt.Errorf("create domain path in opa store: %w", err)
		}
	}

	typePath := storage.Path{"entity", domain, entityType}
	exists, err = pathExists(ctx, s.store, txn, typePath)
	if err != nil {
		return fmt.Errorf("check type path existence: %w", err)
	}
	if !exists {
		if err := s.store.Write(ctx, txn, storage.AddOp, typePath, map[string]any{}); err != nil {
			return fmt.Errorf("create type path in opa store: %w", err)
		}
	}

	entityPath := storage.Path{"entity", domain, entityType, entityID}
	exists, err = pathExists(ctx, s.store, txn, entityPath)
	if err != nil {
		return fmt.Errorf("check entity path existence: %w", err)
	}

	writeOp := storage.AddOp
	if exists {
		writeOp = storage.ReplaceOp
	}
	if err := s.store.Write(ctx, txn, writeOp, entityPath, attributes); err != nil {
		return fmt.Errorf("upsert entity in opa store: %w", err)
	}

	return nil
}

func (s *Store) deleteInTransaction(ctx context.Context, txn storage.Transaction, domain, entityType, entityID string) (bool, error) {
	path := storage.Path{"entity", domain, entityType, entityID}
	if err := s.store.Write(ctx, txn, storage.RemoveOp, path, nil); err != nil {
		if storage.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("delete entity from opa store: %w", err)
	}

	return true, nil
}

func pathExists(ctx context.Context, store storage.Store, txn storage.Transaction, path storage.Path) (bool, error) {
	_, err := store.Read(ctx, txn, path)
	if err == nil {
		return true, nil
	}
	if storage.IsNotFound(err) {
		return false, nil
	}

	return false, err
}
