package server

import (
	"context"
	"fmt"
	"log"
	"net"

	authzv1 "authz/gen/authz/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

type permissionChecker interface {
	CheckPermission(ctx context.Context, subject, resource, action string, inputContext map[string]string) (bool, string, error)
}

type permissionService struct {
	authzv1.UnimplementedPermissionServiceServer
	logger  *log.Logger
	checker permissionChecker
}

func (s permissionService) CheckPermission(ctx context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
	if req.GetSubject() == "" || req.GetResource() == "" || req.GetAction() == "" {
		return nil, status.Error(codes.InvalidArgument, "subject, resource and action are required")
	}

	allowed, reason, err := s.checker.CheckPermission(
		ctx,
		req.GetSubject(),
		req.GetResource(),
		req.GetAction(),
		req.GetContext(),
	)
	if err != nil {
		s.logger.Printf("policy evaluation failed: %v", err)
		return nil, status.Error(codes.Internal, "policy evaluation failed")
	}

	s.logger.Printf("permission check subject=%s resource=%s action=%s allowed=%t", req.GetSubject(), req.GetResource(), req.GetAction(), allowed)

	return &authzv1.CheckPermissionResponse{
		Allowed: allowed,
		Reason:  reason,
	}, nil
}

func NewGRPC(addr string, logger *log.Logger, checker permissionChecker) (*grpc.Server, net.Listener, error) {
	if checker == nil {
		return nil, nil, fmt.Errorf("permission checker is required")
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen grpc on %s: %w", addr, err)
	}

	grpcServer := grpc.NewServer()
	authzv1.RegisterPermissionServiceServer(grpcServer, permissionService{
		logger:  logger,
		checker: checker,
	})
	reflection.Register(grpcServer)

	return grpcServer, listener, nil
}
