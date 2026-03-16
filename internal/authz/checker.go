package authz

import (
	"context"
	"fmt"
	"strings"
)

const defaultDomain = "default"
const defaultSchema = "authz"

type decisionEngine interface {
	Evaluate(ctx context.Context, schema string, input map[string]any) (bool, string, error)
}

type Checker struct {
	engine decisionEngine
}

func NewChecker(engine decisionEngine) (*Checker, error) {
	if engine == nil {
		return nil, fmt.Errorf("decision engine is required")
	}

	return &Checker{engine: engine}, nil
}

func (c *Checker) CheckPermission(ctx context.Context, subject, entityType, entityID, domain, action, schema string, inputContext map[string]string) (bool, string, error) {
	entityType = strings.TrimSpace(entityType)
	entityID = strings.TrimSpace(entityID)
	if entityType == "" || entityID == "" {
		return false, "entity_type and entity_id are required", nil
	}

	domain = strings.TrimSpace(domain)
	if domain == "" {
		domain = inputContext["domain"]
	}
	if domain == "" {
		domain = defaultDomain
	}

	schema = strings.TrimSpace(schema)
	if schema == "" {
		schema = defaultSchema
	}

	input := map[string]any{
		"subject": subject,
		"action":  action,
		"domain":  domain,
		"schema":  schema,
		"resource": map[string]any{
			"type": entityType,
			"id":   entityID,
		},
		"context": inputContext,
	}

	allow, reason, err := c.engine.Evaluate(ctx, schema, input)
	if err != nil {
		return false, "", fmt.Errorf("evaluate decision policy: %w", err)
	}

	if reason == "" {
		if allow {
			reason = "allowed by policy"
		} else {
			reason = "permission denied"
		}
	}

	return allow, reason, nil
}
