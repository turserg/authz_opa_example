package authz

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"authz/internal/storage/postgres"
)

const defaultDomain = "default"

type decisionEngine interface {
	Evaluate(ctx context.Context, input map[string]any) (bool, string, error)
}

type entityRepository interface {
	GetEntity(ctx context.Context, domain, entityType, entityID string) (postgres.EntityAccess, error)
}

type Checker struct {
	engine decisionEngine
	repo   entityRepository
}

func NewChecker(engine decisionEngine, repo entityRepository) (*Checker, error) {
	if engine == nil {
		return nil, fmt.Errorf("decision engine is required")
	}
	if repo == nil {
		return nil, fmt.Errorf("entity repository is required")
	}

	return &Checker{engine: engine, repo: repo}, nil
}

func (c *Checker) CheckPermission(ctx context.Context, subject, entityType, entityID, domain, action string, inputContext map[string]string) (bool, string, error) {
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

	entity, err := c.repo.GetEntity(ctx, domain, entityType, entityID)
	if err != nil {
		if errors.Is(err, postgres.ErrEntityNotFound) {
			return false, "entity not found", nil
		}
		return false, "", fmt.Errorf("load entity access data: %w", err)
	}

	input := map[string]any{
		"subject": subject,
		"action":  action,
		"domain":  domain,
		"entity": map[string]any{
			"type":       entityType,
			"id":         entityID,
			"attributes": entity.Attributes,
		},
		"context": inputContext,
	}

	allow, reason, err := c.engine.Evaluate(ctx, input)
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
