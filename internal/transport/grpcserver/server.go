package grpcserver

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"

	authzv1 "authz/gen/authz/v1"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

const defaultDomain = "default"
const invalidCheckPermissionMessage = "subject, resource.type, resource.id and action are required"
const invalidBatchCheckPermissionMessage = "items are required"
const batchCheckWorkers = 16

type permissionChecker interface {
	CheckPermission(ctx context.Context, subject, entityType, entityID, domain, action, schema string, inputContext map[string]string) (bool, string, error)
}

type entityManager interface {
	UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error
	DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error)
}

type permissionService struct {
	authzv1.UnimplementedPermissionServiceServer
	logger  *log.Logger
	checker permissionChecker
}

type entityService struct {
	authzv1.UnimplementedEntityServiceServer
	logger  *log.Logger
	manager entityManager
}

func (s permissionService) CheckPermission(ctx context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
	return s.evaluatePermission(ctx, req)
}

func (s permissionService) BatchCheckPermission(ctx context.Context, req *authzv1.BatchCheckPermissionRequest) (*authzv1.BatchCheckPermissionResponse, error) {
	if err := validateBatchCheckPermissionRequest(req); err != nil {
		return nil, err
	}

	items := req.GetItems()
	pairs := make([]*authzv1.BatchCheckPermissionPair, len(items))
	for idx, item := range items {
		pairs[idx] = &authzv1.BatchCheckPermissionPair{Key: item.GetKey()}
	}

	g, groupCtx := errgroup.WithContext(ctx)
	g.SetLimit(batchCheckWorkers)
	for idx, item := range items {
		idx := idx
		item := item
		g.Go(func() error {
			pair := pairs[idx]
			if err := validateBatchCheckPermissionItem(item); err != nil {
				st, _ := status.FromError(err)
				pair.Result = &authzv1.BatchCheckPermissionPair_Error{
					Error: &authzv1.BatchCheckPermissionError{Message: st.Message()},
				}
				return nil
			}

			resp, err := s.evaluatePermission(groupCtx, item.GetRequest())
			if err == nil {
				pair.Result = &authzv1.BatchCheckPermissionPair_Response{Response: resp}
				return nil
			}

			st, ok := status.FromError(err)
			if ok && st.Code() == codes.InvalidArgument {
				pair.Result = &authzv1.BatchCheckPermissionPair_Error{
					Error: &authzv1.BatchCheckPermissionError{Message: st.Message()},
				}
				return nil
			}

			s.logger.Printf("batch policy evaluation failed at index=%d key=%s: %v", idx, item.GetKey(), err)
			return status.Error(codes.Internal, "policy evaluation failed")
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	return &authzv1.BatchCheckPermissionResponse{Pairs: pairs}, nil
}

func (s permissionService) evaluatePermission(ctx context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
	if err := validateCheckPermissionRequest(req); err != nil {
		return nil, err
	}

	resource := req.GetResource()
	allowed, reason, err := s.checker.CheckPermission(
		ctx,
		req.GetSubject(),
		resource.GetType(),
		resource.GetId(),
		req.GetDomain(),
		req.GetAction(),
		req.GetSchema(),
		req.GetContext(),
	)
	if err != nil {
		s.logger.Printf("policy evaluation failed: %v", err)
		return nil, status.Error(codes.Internal, "policy evaluation failed")
	}

	s.logger.Printf(
		"permission check subject=%s entity_type=%s entity_id=%s domain=%s action=%s allowed=%t",
		req.GetSubject(),
		resource.GetType(),
		resource.GetId(),
		req.GetDomain(),
		req.GetAction(),
		allowed,
	)

	return &authzv1.CheckPermissionResponse{Allowed: allowed, Reason: reason}, nil
}

func validateCheckPermissionRequest(req *authzv1.CheckPermissionRequest) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, invalidCheckPermissionMessage)
	}
	if err := req.ValidateAll(); err != nil {
		return status.Error(codes.InvalidArgument, invalidCheckPermissionMessage)
	}
	return nil
}

func validateBatchCheckPermissionRequest(req *authzv1.BatchCheckPermissionRequest) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, invalidBatchCheckPermissionMessage)
	}
	if err := req.ValidateAll(); err != nil {
		return status.Error(codes.InvalidArgument, invalidBatchCheckPermissionMessage)
	}
	return nil
}

func validateBatchCheckPermissionItem(item *authzv1.BatchCheckPermissionItem) error {
	if item == nil {
		return status.Error(codes.InvalidArgument, "item is required")
	}
	if err := item.ValidateAll(); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	return nil
}

func (s entityService) UpsertEntity(ctx context.Context, req *authzv1.UpsertEntityRequest) (*authzv1.UpsertEntityResponse, error) {
	resource := req.GetResource()
	if resource == nil || strings.TrimSpace(resource.GetType()) == "" || strings.TrimSpace(resource.GetId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "resource.type and resource.id are required")
	}

	domain := strings.TrimSpace(req.GetDomain())
	if domain == "" {
		domain = defaultDomain
	}

	attributes := map[string]any{}
	if req.GetAttributes() != nil {
		attributes = req.GetAttributes().AsMap()
	}

	if err := s.manager.UpsertEntity(ctx, domain, resource.GetType(), resource.GetId(), attributes); err != nil {
		s.logger.Printf("upsert entity failed: %v", err)
		return nil, status.Error(codes.Internal, "failed to upsert entity")
	}

	s.logger.Printf("entity upserted domain=%s entity_type=%s entity_id=%s", domain, resource.GetType(), resource.GetId())
	return &authzv1.UpsertEntityResponse{Ok: true, Message: "entity upserted"}, nil
}

func (s entityService) DeleteEntity(ctx context.Context, req *authzv1.DeleteEntityRequest) (*authzv1.DeleteEntityResponse, error) {
	resource := req.GetResource()
	if resource == nil || strings.TrimSpace(resource.GetType()) == "" || strings.TrimSpace(resource.GetId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "resource.type and resource.id are required")
	}

	domain := strings.TrimSpace(req.GetDomain())
	if domain == "" {
		domain = defaultDomain
	}

	deleted, err := s.manager.DeleteEntity(ctx, domain, resource.GetType(), resource.GetId())
	if err != nil {
		s.logger.Printf("delete entity failed: %v", err)
		return nil, status.Error(codes.Internal, "failed to delete entity")
	}

	message := "entity deleted"
	if !deleted {
		message = "entity not found"
	}

	s.logger.Printf("entity delete domain=%s entity_type=%s entity_id=%s deleted=%t", domain, resource.GetType(), resource.GetId(), deleted)
	return &authzv1.DeleteEntityResponse{Deleted: deleted, Message: message}, nil
}

func NewGRPC(addr string, logger *log.Logger, checker permissionChecker, manager entityManager) (*grpc.Server, net.Listener, error) {
	if checker == nil {
		return nil, nil, fmt.Errorf("permission checker is required")
	}
	if manager == nil {
		return nil, nil, fmt.Errorf("entity manager is required")
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen grpc on %s: %w", addr, err)
	}

	grpcServer := grpc.NewServer()
	authzv1.RegisterPermissionServiceServer(grpcServer, permissionService{logger: logger, checker: checker})
	authzv1.RegisterEntityServiceServer(grpcServer, entityService{logger: logger, manager: manager})
	reflection.Register(grpcServer)

	return grpcServer, listener, nil
}
