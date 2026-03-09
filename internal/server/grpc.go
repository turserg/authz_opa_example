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

type permissionService struct {
	authzv1.UnimplementedPermissionServiceServer
	logger *log.Logger
}

func (s permissionService) CheckPermission(_ context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
	if req.GetSubject() == "" || req.GetResource() == "" || req.GetAction() == "" {
		return nil, status.Error(codes.InvalidArgument, "subject, resource and action are required")
	}

	allowed := req.GetSubject() == "admin"
	reason := "permission denied"
	if allowed {
		reason = "subject has administrator access"
	}

	s.logger.Printf("permission check subject=%s resource=%s action=%s allowed=%t", req.GetSubject(), req.GetResource(), req.GetAction(), allowed)

	return &authzv1.CheckPermissionResponse{
		Allowed: allowed,
		Reason:  reason,
	}, nil
}

func NewGRPC(addr string, logger *log.Logger) (*grpc.Server, net.Listener, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen grpc on %s: %w", addr, err)
	}

	grpcServer := grpc.NewServer()
	authzv1.RegisterPermissionServiceServer(grpcServer, permissionService{logger: logger})
	reflection.Register(grpcServer)

	return grpcServer, listener, nil
}
