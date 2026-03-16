package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	authzv1 "authz/gen/authz/v1"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	defaultDomain                    = "default"
	maxRequestBodySize         int64 = 1 << 20
	internalPolicyErrorMessage       = "policy evaluation failed"
	internalUpsertErrorMessage       = "failed to upsert entity"
	internalDeleteErrorMessage       = "failed to delete entity"
	invalidCheckMessage              = "subject, resource.type, resource.id and action are required"
	invalidBatchCheckMessage         = "items are required"
	invalidEntityMessage             = "resource.type and resource.id are required"
	batchCheckWorkers                = 16
)

type permissionChecker interface {
	CheckPermission(ctx context.Context, subject, entityType, entityID, domain, action, schema string, inputContext map[string]string) (bool, string, error)
}

type entityManager interface {
	UpsertEntity(ctx context.Context, domain, entityType, entityID string, attributes map[string]any) error
	DeleteEntity(ctx context.Context, domain, entityType, entityID string) (bool, error)
}

type healthResponse struct {
	Status string `json:"status"`
}

type errorResponse struct {
	Error string `json:"error"`
}

type permissionGatewayService struct {
	authzv1.UnimplementedPermissionServiceServer
	logger  *log.Logger
	checker permissionChecker
}

type handlers struct {
	logger  *log.Logger
	manager entityManager
}

func New(addr string, logger *log.Logger, checker permissionChecker, manager entityManager) (*http.Server, error) {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	if checker == nil {
		return nil, fmt.Errorf("permission checker is required")
	}
	if manager == nil {
		return nil, fmt.Errorf("entity manager is required")
	}

	gatewayMux := runtime.NewServeMux()
	if err := authzv1.RegisterPermissionServiceHandlerServer(
		context.Background(),
		gatewayMux,
		permissionGatewayService{logger: logger, checker: checker},
	); err != nil {
		return nil, fmt.Errorf("register permission gateway handlers: %w", err)
	}

	h := handlers{logger: logger, manager: manager}
	mux := http.NewServeMux()
	mux.Handle("/v1/permissions/", gatewayMux)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		if err := json.NewEncoder(w).Encode(healthResponse{Status: "ok"}); err != nil {
			logger.Printf("failed to write /healthz response: %v", err)
		}
	})
	mux.HandleFunc("/v1/entities/upsert", h.handleUpsertEntity)
	mux.HandleFunc("/v1/entities/delete", h.handleDeleteEntity)

	return &http.Server{Addr: addr, Handler: mux}, nil
}

func (s permissionGatewayService) CheckPermission(ctx context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
	return s.evaluatePermission(ctx, req)
}

func (s permissionGatewayService) BatchCheckPermission(ctx context.Context, req *authzv1.BatchCheckPermissionRequest) (*authzv1.BatchCheckPermissionResponse, error) {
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

			s.logger.Printf("http batch policy evaluation failed at index=%d key=%s: %v", idx, item.GetKey(), err)
			return status.Error(codes.Internal, internalPolicyErrorMessage)
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	return &authzv1.BatchCheckPermissionResponse{Pairs: pairs}, nil
}

func (s permissionGatewayService) evaluatePermission(ctx context.Context, req *authzv1.CheckPermissionRequest) (*authzv1.CheckPermissionResponse, error) {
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
		s.logger.Printf("http policy evaluation failed: %v", err)
		return nil, status.Error(codes.Internal, internalPolicyErrorMessage)
	}

	return &authzv1.CheckPermissionResponse{Allowed: allowed, Reason: reason}, nil
}

func validateCheckPermissionRequest(req *authzv1.CheckPermissionRequest) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, invalidCheckMessage)
	}
	if err := req.ValidateAll(); err != nil {
		return status.Error(codes.InvalidArgument, invalidCheckMessage)
	}
	return nil
}

func validateBatchCheckPermissionRequest(req *authzv1.BatchCheckPermissionRequest) error {
	if req == nil {
		return status.Error(codes.InvalidArgument, invalidBatchCheckMessage)
	}
	if err := req.ValidateAll(); err != nil {
		return status.Error(codes.InvalidArgument, invalidBatchCheckMessage)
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

func (h handlers) handleUpsertEntity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}

	req := &authzv1.UpsertEntityRequest{}
	if err := decodeProtoJSON(r, req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, fmt.Sprintf("decode request: %v", err))
		return
	}

	resource := req.GetResource()
	if resource == nil || strings.TrimSpace(resource.GetType()) == "" || strings.TrimSpace(resource.GetId()) == "" {
		writeErrorJSON(w, http.StatusBadRequest, invalidEntityMessage)
		return
	}

	domain := strings.TrimSpace(req.GetDomain())
	if domain == "" {
		domain = defaultDomain
	}

	attributes := map[string]any{}
	if req.GetAttributes() != nil {
		attributes = req.GetAttributes().AsMap()
	}

	if err := h.manager.UpsertEntity(r.Context(), domain, resource.GetType(), resource.GetId(), attributes); err != nil {
		h.logger.Printf("http upsert entity failed: %v", err)
		writeErrorJSON(w, http.StatusInternalServerError, internalUpsertErrorMessage)
		return
	}

	writeProtoJSON(w, http.StatusOK, &authzv1.UpsertEntityResponse{Ok: true, Message: "entity upserted"})
}

func (h handlers) handleDeleteEntity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}

	req := &authzv1.DeleteEntityRequest{}
	if err := decodeProtoJSON(r, req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, fmt.Sprintf("decode request: %v", err))
		return
	}

	resource := req.GetResource()
	if resource == nil || strings.TrimSpace(resource.GetType()) == "" || strings.TrimSpace(resource.GetId()) == "" {
		writeErrorJSON(w, http.StatusBadRequest, invalidEntityMessage)
		return
	}

	domain := strings.TrimSpace(req.GetDomain())
	if domain == "" {
		domain = defaultDomain
	}

	deleted, err := h.manager.DeleteEntity(r.Context(), domain, resource.GetType(), resource.GetId())
	if err != nil {
		h.logger.Printf("http delete entity failed: %v", err)
		writeErrorJSON(w, http.StatusInternalServerError, internalDeleteErrorMessage)
		return
	}

	message := "entity deleted"
	if !deleted {
		message = "entity not found"
	}
	writeProtoJSON(w, http.StatusOK, &authzv1.DeleteEntityResponse{Deleted: deleted, Message: message})
}

func decodeProtoJSON(r *http.Request, msg proto.Message) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodySize+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > maxRequestBodySize {
		return fmt.Errorf("request body is too large")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return fmt.Errorf("request body is empty")
	}
	if err := protojson.Unmarshal(body, msg); err != nil {
		return err
	}
	return nil
}

func writeProtoJSON(w http.ResponseWriter, statusCode int, msg proto.Message) {
	payload, err := protojson.Marshal(msg)
	if err != nil {
		writeErrorJSON(w, http.StatusInternalServerError, "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_, _ = w.Write(payload)
}

func writeErrorJSON(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: message})
}

func writeMethodNotAllowed(w http.ResponseWriter) {
	writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
}
