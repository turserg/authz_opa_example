package policy

import (
	"context"
	"fmt"

	"github.com/open-policy-agent/opa/rego"
)

const (
	allowQuery  = "data.authz.allow"
	reasonQuery = "data.authz.reason"
)

type Engine struct {
	allowQuery  rego.PreparedEvalQuery
	reasonQuery rego.PreparedEvalQuery
}

func NewEngine(policyPath string) (*Engine, error) {
	allow, err := rego.New(
		rego.Query(allowQuery),
		rego.Load([]string{policyPath}, nil),
	).PrepareForEval(context.Background())
	if err != nil {
		return nil, fmt.Errorf("prepare opa allow query: %w", err)
	}

	reason, err := rego.New(
		rego.Query(reasonQuery),
		rego.Load([]string{policyPath}, nil),
	).PrepareForEval(context.Background())
	if err != nil {
		return nil, fmt.Errorf("prepare opa reason query: %w", err)
	}

	return &Engine{
		allowQuery:  allow,
		reasonQuery: reason,
	}, nil
}

func (e *Engine) CheckPermission(
	ctx context.Context,
	subject string,
	resource string,
	action string,
	inputContext map[string]string,
) (bool, string, error) {
	input := map[string]any{
		"subject":  subject,
		"resource": resource,
		"action":   action,
		"context":  inputContext,
	}

	allow, err := evalBool(ctx, e.allowQuery, input)
	if err != nil {
		return false, "", err
	}

	reason, err := evalString(ctx, e.reasonQuery, input)
	if err != nil {
		return false, "", err
	}

	return allow, reason, nil
}

func evalBool(ctx context.Context, query rego.PreparedEvalQuery, input map[string]any) (bool, error) {
	rs, err := query.Eval(ctx, rego.EvalInput(input))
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

func evalString(ctx context.Context, query rego.PreparedEvalQuery, input map[string]any) (string, error) {
	rs, err := query.Eval(ctx, rego.EvalInput(input))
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
