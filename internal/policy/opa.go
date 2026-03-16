package policy

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/storage"
)

type Engine struct {
	queries map[string]preparedQueries
	store   storage.Store
}

type preparedQueries struct {
	allow  rego.PreparedEvalQuery
	reason rego.PreparedEvalQuery
}

func NewEngine(store storage.Store) (*Engine, error) {
	if store == nil {
		return nil, fmt.Errorf("opa store is required")
	}

	modules, schemaNames, err := loadEmbeddedModules()
	if err != nil {
		return nil, err
	}

	queries := make(map[string]preparedQueries, len(schemaNames))
	for _, schemaName := range schemaNames {
		allowQuery := fmt.Sprintf("data.%s.allow", schemaName)
		allowOptions := append([]func(*rego.Rego){rego.Query(allowQuery), rego.Store(store)}, modules...)
		allowOptions = append(allowOptions, builtinOptions()...)
		allow, err := rego.New(allowOptions...).PrepareForEval(context.Background())
		if err != nil {
			return nil, fmt.Errorf("prepare opa allow query for schema %s: %w", schemaName, err)
		}

		reasonQuery := fmt.Sprintf("data.%s.reason", schemaName)
		reasonOptions := append([]func(*rego.Rego){rego.Query(reasonQuery), rego.Store(store)}, modules...)
		reasonOptions = append(reasonOptions, builtinOptions()...)
		reason, err := rego.New(reasonOptions...).PrepareForEval(context.Background())
		if err != nil {
			return nil, fmt.Errorf("prepare opa reason query for schema %s: %w", schemaName, err)
		}

		queries[schemaName] = preparedQueries{
			allow:  allow,
			reason: reason,
		}
	}

	return &Engine{
		queries: queries,
		store:   store,
	}, nil
}

func loadEmbeddedModules() ([]func(*rego.Rego), []string, error) {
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
		return nil, nil, fmt.Errorf("walk embedded schemas: %w", err)
	}

	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no embedded rego schemas found")
	}

	sort.Strings(paths)

	modules := make([]func(*rego.Rego), 0, len(paths))
	schemaSet := map[string]struct{}{}
	for _, path := range paths {
		content, err := fs.ReadFile(schemasFS, path)
		if err != nil {
			return nil, nil, fmt.Errorf("read embedded schema %s: %w", path, err)
		}

		module, err := ast.ParseModule(path, string(content))
		if err != nil {
			return nil, nil, fmt.Errorf("parse embedded schema %s: %w", path, err)
		}

		schemaName := strings.TrimPrefix(module.Package.Path.String(), "data.")
		if schemaName == "" {
			return nil, nil, fmt.Errorf("schema package is empty in %s", path)
		}
		schemaSet[schemaName] = struct{}{}

		modules = append(modules, rego.Module(path, string(content)))
	}

	schemaNames := make([]string, 0, len(schemaSet))
	for schemaName := range schemaSet {
		schemaNames = append(schemaNames, schemaName)
	}
	sort.Strings(schemaNames)

	return modules, schemaNames, nil
}

func (e *Engine) Evaluate(
	ctx context.Context,
	schema string,
	input map[string]any,
) (bool, string, error) {
	queries, ok := e.queries[schema]
	if !ok {
		return false, "policy schema not found", nil
	}

	txn, err := e.store.NewTransaction(ctx)
	if err != nil {
		return false, "", fmt.Errorf("open read transaction: %w", err)
	}
	defer e.store.Abort(ctx, txn)

	allow, err := evalBool(ctx, queries.allow, input, txn)
	if err != nil {
		return false, "", err
	}

	reason, err := evalString(ctx, queries.reason, input, txn)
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
