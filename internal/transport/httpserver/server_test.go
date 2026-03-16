package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authzv1 "authz/gen/authz/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protojson"
)

type checkerStub struct {
	allowed bool
	reason  string
	err     error
	calls   int

	subject    string
	entityType string
	entityID   string
	domain     string
	action     string
	schema     string
}

func (c *checkerStub) CheckPermission(_ context.Context, subject, entityType, entityID, domain, action, schema string, _ map[string]string) (bool, string, error) {
	c.calls++
	c.subject = subject
	c.entityType = entityType
	c.entityID = entityID
	c.domain = domain
	c.action = action
	c.schema = schema
	return c.allowed, c.reason, c.err
}

type managerStub struct {
	upsertErr   error
	deleteErr   error
	deleteValue bool

	domain     string
	entityType string
	entityID   string
	attributes map[string]any
}

func (m *managerStub) UpsertEntity(_ context.Context, domain, entityType, entityID string, attributes map[string]any) error {
	m.domain = domain
	m.entityType = entityType
	m.entityID = entityID
	m.attributes = attributes
	return m.upsertErr
}

func (m *managerStub) DeleteEntity(_ context.Context, domain, entityType, entityID string) (bool, error) {
	m.domain = domain
	m.entityType = entityType
	m.entityID = entityID
	return m.deleteValue, m.deleteErr
}

type blockingChecker struct {
	started chan struct{}
	release chan struct{}
}

func (c *blockingChecker) CheckPermission(_ context.Context, _, _, _, _, _, _ string, _ map[string]string) (bool, string, error) {
	c.started <- struct{}{}
	<-c.release
	return true, "ok", nil
}

func newTestServer(t *testing.T, checker permissionChecker, manager *managerStub) *http.Server {
	t.Helper()
	if checker == nil {
		checker = &checkerStub{}
	}
	if manager == nil {
		manager = &managerStub{}
	}
	srv, err := New(":0", log.New(io.Discard, "", 0), checker, manager)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return srv
}

func decodeError(t *testing.T, body string) errorResponse {
	t.Helper()
	var resp errorResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode error response: %v, body=%s", err, body)
	}
	return resp
}

type gatewayErrorResponse struct {
	Code    int32  `json:"code"`
	Message string `json:"message"`
}

func decodeGatewayError(t *testing.T, body string) gatewayErrorResponse {
	t.Helper()
	var resp gatewayErrorResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode gateway error response: %v, body=%s", err, body)
	}
	return resp
}

func TestHealthz(t *testing.T) {
	srv := newTestServer(t, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.Handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("unexpected content-type: %s", ct)
	}
	if !strings.Contains(w.Body.String(), "\"status\":\"ok\"") {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestCheckPermissionHTTP(t *testing.T) {
	checker := &checkerStub{allowed: true, reason: "ok"}
	srv := newTestServer(t, checker, nil)

	req := httptest.NewRequest(http.MethodPost, "/v1/permissions/check", strings.NewReader(`{
		"subject":"u1",
		"resource":{"type":"checklist","id":"1"},
		"domain":"checks",
		"action":"read",
		"schema":"author_only"
	}`))
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d body=%s", w.Code, w.Body.String())
	}

	var resp authzv1.CheckPermissionResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v body=%s", err, w.Body.String())
	}
	if !resp.GetAllowed() || resp.GetReason() != "ok" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if checker.calls != 1 {
		t.Fatalf("expected checker call count 1, got %d", checker.calls)
	}
	if checker.schema != "author_only" {
		t.Fatalf("expected schema author_only, got %q", checker.schema)
	}
}

func TestCheckPermissionHTTPInvalidAndInternal(t *testing.T) {
	srv := newTestServer(t, &checkerStub{}, nil)

	req := httptest.NewRequest(http.MethodPost, "/v1/permissions/check", strings.NewReader(`{"subject":"u1"}`))
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", w.Code, w.Body.String())
	}
	gwInvalidResp := decodeGatewayError(t, w.Body.String())
	if gwInvalidResp.Code != int32(codes.InvalidArgument) || gwInvalidResp.Message != invalidCheckMessage {
		t.Fatalf("unexpected error body: %s", w.Body.String())
	}

	srv = newTestServer(t, &checkerStub{err: errors.New("boom")}, nil)
	req = httptest.NewRequest(http.MethodPost, "/v1/permissions/check", strings.NewReader(`{
		"subject":"u1",
		"resource":{"type":"checklist","id":"1"},
		"action":"read"
	}`))
	w = httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d body=%s", w.Code, w.Body.String())
	}
	gwInternalResp := decodeGatewayError(t, w.Body.String())
	if gwInternalResp.Code != int32(codes.Internal) || gwInternalResp.Message != internalPolicyErrorMessage {
		t.Fatalf("unexpected error body: %s", w.Body.String())
	}
}

func TestBatchCheckPermissionHTTP(t *testing.T) {
	checker := &checkerStub{allowed: true, reason: "ok"}
	srv := newTestServer(t, checker, nil)

	req := httptest.NewRequest(http.MethodPost, "/v1/permissions/check-batch", strings.NewReader(`{
		"items":[
			{"key":"1","request":{"subject":"u1","resource":{"type":"checklist","id":"1"},"action":"read"}},
			{"key":"2","request":{"subject":"u2","resource":{"type":"checklist","id":""},"action":"read"}}
		]
	}`))
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d body=%s", w.Code, w.Body.String())
	}

	var resp authzv1.BatchCheckPermissionResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v body=%s", err, w.Body.String())
	}
	if len(resp.GetPairs()) != 2 {
		t.Fatalf("unexpected pairs count: %d", len(resp.GetPairs()))
	}
	if resp.GetPairs()[0].GetResponse() == nil || !resp.GetPairs()[0].GetResponse().GetAllowed() {
		t.Fatalf("unexpected first pair: %+v", resp.GetPairs()[0])
	}
	if resp.GetPairs()[1].GetError() == nil {
		t.Fatalf("unexpected second pair: %+v", resp.GetPairs()[1])
	}
	if checker.calls != 1 {
		t.Fatalf("expected checker called once for valid item, got %d", checker.calls)
	}
}

func TestBatchCheckPermissionHTTPParallel(t *testing.T) {
	checker := &blockingChecker{
		started: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	srv := newTestServer(t, checker, nil)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/v1/permissions/check-batch", strings.NewReader(`{
			"items":[
				{"key":"1","request":{"subject":"u1","resource":{"type":"checklist","id":"1"},"action":"read"}},
				{"key":"2","request":{"subject":"u2","resource":{"type":"checklist","id":"2"},"action":"read"}}
			]
		}`))
		w := httptest.NewRecorder()
		srv.Handler.ServeHTTP(w, req)
		done <- w
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-checker.started:
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("expected parallel checker execution, only %d request(s) started", i)
		}
	}

	close(checker.release)
	select {
	case w := <-done:
		if w.Code != http.StatusOK {
			t.Fatalf("unexpected status: %d body=%s", w.Code, w.Body.String())
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("http batch check did not finish after releasing checker")
	}
}

func TestEntityHTTPHandlers(t *testing.T) {
	manager := &managerStub{deleteValue: true}
	srv := newTestServer(t, nil, manager)

	upsertReq := httptest.NewRequest(http.MethodPost, "/v1/entities/upsert", strings.NewReader(`{
		"resource":{"type":"checklist","id":"1"},
		"attributes":{"author":"u1"}
	}`))
	upsertW := httptest.NewRecorder()
	srv.Handler.ServeHTTP(upsertW, upsertReq)
	if upsertW.Code != http.StatusOK {
		t.Fatalf("upsert unexpected status: %d body=%s", upsertW.Code, upsertW.Body.String())
	}
	if manager.domain != defaultDomain {
		t.Fatalf("expected default domain, got %s", manager.domain)
	}

	deleteReq := httptest.NewRequest(http.MethodPost, "/v1/entities/delete", strings.NewReader(`{
		"resource":{"type":"checklist","id":"1"}
	}`))
	deleteW := httptest.NewRecorder()
	srv.Handler.ServeHTTP(deleteW, deleteReq)
	if deleteW.Code != http.StatusOK {
		t.Fatalf("delete unexpected status: %d body=%s", deleteW.Code, deleteW.Body.String())
	}

	var deleteResp authzv1.DeleteEntityResponse
	if err := protojson.Unmarshal(deleteW.Body.Bytes(), &deleteResp); err != nil {
		t.Fatalf("decode delete response: %v body=%s", err, deleteW.Body.String())
	}
	if !deleteResp.GetDeleted() {
		t.Fatalf("expected deleted=true, got %+v", deleteResp)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	srv := newTestServer(t, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/permissions/check", nil)
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501, got %d body=%s", w.Code, w.Body.String())
	}
	resp := decodeGatewayError(t, w.Body.String())
	if resp.Code != int32(codes.Unimplemented) || resp.Message != "Method Not Allowed" {
		t.Fatalf("unexpected gateway error body: %s", w.Body.String())
	}
}
