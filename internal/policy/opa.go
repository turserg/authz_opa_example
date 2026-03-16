package policy

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"

	"github.com/open-policy-agent/opa/rego"
	"github.com/open-policy-agent/opa/storage"
)

const (
	allowQuery  = "data.authz.allow"
	reasonQuery = "data.authz.reason"
)

type Engine struct {
	allowQuery  rego.PreparedEvalQuery
	reasonQuery rego.PreparedEvalQuery
	store       storage.Store
}

func NewEngine(store storage.Store) (*Engine, error) {
	if store == nil {
		return nil, fmt.Errorf("opa store is required")
	}

	modules, err := loadEmbeddedModules()
	if err != nil {
		return nil, err
	}

	allowOptions := append([]func(*rego.Rego){rego.Query(allowQuery), rego.Store(store)}, modules...)
	allowOptions = append(allowOptions, builtinOptions()...)
	allow, err := rego.New(allowOptions...).PrepareForEval(context.Background())
	if err != nil {
		return nil, fmt.Errorf("prepare opa allow query: %w", err)
	}

	reasonOptions := append([]func(*rego.Rego){rego.Query(reasonQuery), rego.Store(store)}, modules...)
	reasonOptions = append(reasonOptions, builtinOptions()...)
	reason, err := rego.New(reasonOptions...).PrepareForEval(context.Background())
	if err != nil {
		return nil, fmt.Errorf("prepare opa reason query: %w", err)
	}

	return &Engine{
		allowQuery:  allow,
		reasonQuery: reason,
		store:       store,
	}, nil
}

func loadEmbeddedModules() ([]func(*rego.Rego), error) {
	var paths []string

	if err := fs.WalkDir(schemasFS, "schemas", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".rego" {
			return nil
		}

		paths = append(paths, path)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("walk embedded schemas: %w", err)
	}

	if len(paths) == 0 {
		return nil, fmt.Errorf("no embedded rego schemas found")
	}

	sort.Strings(paths)

	modules := make([]func(*rego.Rego), 0, len(paths))
	for _, path := range paths {
		content, err := fs.ReadFile(schemasFS, path)
		if err != nil {
			return nil, fmt.Errorf("read embedded schema %s: %w", path, err)
		}

		modules = append(modules, rego.Module(path, string(content)))
	}

	return modules, nil
}

func (e *Engine) Evaluate(
	ctx context.Context,
	input map[string]any,
) (bool, string, error) {
	txn, err := e.store.NewTransaction(ctx)
	if err != nil {
		return false, "", fmt.Errorf("open read transaction: %w", err)
	}
	defer e.store.Abort(ctx, txn)

	allow, err := evalBool(ctx, e.allowQuery, input, txn)
	if err != nil {
		return false, "", err
	}

	reason, err := evalString(ctx, e.reasonQuery, input, txn)
	if err != nil {
		return false, "", err
	}

	return allow, reason, nil
}

func evalBool(ctx context.Context, query rego.PreparedEvalQuery, input map[string]any, txn storage.Transaction) (bool, error) {
	rs, err := query.Eval(ctx, rego.EvalInput(input), rego.EvalTransaction(txn))
	if err != nil {
		return false, fmt.Errorf("evaluate opa bool query: %w", err)
	}
	if len(rs) == 0 || len(rs[0].Expressions) == 0 {
		return false, fmt.Errorf("opa bool decision is empty")
	}

	value, ok := rs[0].Expressions[0].Value.(bool)
	if !ok {
		return false, fmt.Errorf("opa bool decision has unexpected type")
	}

	return value, nil
}

func evalString(ctx context.Context, query rego.PreparedEvalQuery, input map[string]any, txn storage.Transaction) (string, error) {
	rs, err := query.Eval(ctx, rego.EvalInput(input), rego.EvalTransaction(txn))
	if err != nil {
		return "", fmt.Errorf("evaluate opa string query: %w", err)
	}
	if len(rs) == 0 || len(rs[0].Expressions) == 0 {
		return "", fmt.Errorf("opa string decision is empty")
	}

	value, ok := rs[0].Expressions[0].Value.(string)
	if !ok {
		return "", fmt.Errorf("opa string decision has unexpected type")
	}

	return value, nil
}
