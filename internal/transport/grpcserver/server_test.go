package grpcserver

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	authzv1 "authz/gen/authz/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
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

type blockingChecker struct {
	started chan struct{}
	release chan struct{}
}

func (c *blockingChecker) CheckPermission(_ context.Context, _, _, _, _, _, _ string, _ map[string]string) (bool, string, error) {
	c.started <- struct{}{}
	<-c.release
	return true, "ok", nil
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

func testLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func TestPermissionServiceCheckPermission(t *testing.T) {
	s := permissionService{logger: testLogger(), checker: &checkerStub{}}
	_, err := s.CheckPermission(context.Background(), &authzv1.CheckPermissionRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("expected invalid argument, got %v", st.Code())
	}

	ch := &checkerStub{allowed: true, reason: "ok"}
	s = permissionService{logger: testLogger(), checker: ch}
	resp, err := s.CheckPermission(context.Background(), &authzv1.CheckPermissionRequest{
		Subject:  "u1",
		Domain:   "checks",
		Action:   "read",
		Schema:   "author_only",
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.GetAllowed() || resp.GetReason() != "ok" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if ch.subject != "u1" || ch.entityType != "checklist" || ch.entityID != "1" || ch.domain != "checks" || ch.action != "read" || ch.schema != "author_only" {
		t.Fatalf("unexpected checker args: %+v", ch)
	}

	s = permissionService{logger: testLogger(), checker: &checkerStub{err: errors.New("boom")}}
	_, err = s.CheckPermission(context.Background(), &authzv1.CheckPermissionRequest{
		Subject:  "u1",
		Action:   "read",
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	st, _ = status.FromError(err)
	if st.Code() != codes.Internal {
		t.Fatalf("expected internal, got %v", st.Code())
	}
}

func TestPermissionServiceBatchCheckPermission(t *testing.T) {
	s := permissionService{logger: testLogger(), checker: &checkerStub{}}
	_, err := s.BatchCheckPermission(context.Background(), nil)
	st, _ := status.FromError(err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("expected invalid argument, got %v", st.Code())
	}

	ch := &checkerStub{allowed: true, reason: "ok"}
	s = permissionService{logger: testLogger(), checker: ch}
	resp, err := s.BatchCheckPermission(context.Background(), &authzv1.BatchCheckPermissionRequest{
		Items: []*authzv1.BatchCheckPermissionItem{
			{
				Key: "1",
				Request: &authzv1.CheckPermissionRequest{
					Subject:  "u1",
					Domain:   "checks",
					Action:   "read",
					Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
				},
			},
			{
				Key: "2",
				Request: &authzv1.CheckPermissionRequest{
					Subject:  "u2",
					Domain:   "checks",
					Action:   "",
					Resource: &authzv1.Resource{Type: "checklist", Id: "2"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.GetPairs()) != 2 {
		t.Fatalf("unexpected pairs len: %d", len(resp.GetPairs()))
	}
	if resp.GetPairs()[0].GetKey() != "1" {
		t.Fatalf("unexpected first key: %q", resp.GetPairs()[0].GetKey())
	}
	if resp.GetPairs()[0].GetResponse() == nil || !resp.GetPairs()[0].GetResponse().GetAllowed() || resp.GetPairs()[0].GetResponse().GetReason() != "ok" {
		t.Fatalf("unexpected first response: %+v", resp.GetPairs()[0])
	}
	if resp.GetPairs()[1].GetKey() != "2" {
		t.Fatalf("unexpected second key: %q", resp.GetPairs()[1].GetKey())
	}
	if resp.GetPairs()[1].GetError() == nil {
		t.Fatalf("second pair should have error: %+v", resp.GetPairs()[1])
	}
	if resp.GetPairs()[1].GetError().GetMessage() != invalidCheckPermissionMessage {
		t.Fatalf("unexpected second error message: %q", resp.GetPairs()[1].GetError().GetMessage())
	}
	if ch.calls != 1 {
		t.Fatalf("checker should be called once for valid item, got %d", ch.calls)
	}

	s = permissionService{logger: testLogger(), checker: &checkerStub{err: errors.New("boom")}}
	_, err = s.BatchCheckPermission(context.Background(), &authzv1.BatchCheckPermissionRequest{
		Items: []*authzv1.BatchCheckPermissionItem{
			{
				Key: "x",
				Request: &authzv1.CheckPermissionRequest{
					Subject:  "u1",
					Action:   "read",
					Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
				},
			},
		},
	})
	st, _ = status.FromError(err)
	if st.Code() != codes.Internal {
		t.Fatalf("expected internal, got %v", st.Code())
	}
}

func TestPermissionServiceBatchCheckPermissionParallel(t *testing.T) {
	checker := &blockingChecker{
		started: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	s := permissionService{logger: testLogger(), checker: checker}

	req := &authzv1.BatchCheckPermissionRequest{
		Items: []*authzv1.BatchCheckPermissionItem{
			{
				Key: "1",
				Request: &authzv1.CheckPermissionRequest{
					Subject:  "u1",
					Action:   "read",
					Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
				},
			},
			{
				Key: "2",
				Request: &authzv1.CheckPermissionRequest{
					Subject:  "u2",
					Action:   "read",
					Resource: &authzv1.Resource{Type: "checklist", Id: "2"},
				},
			},
		},
	}

	done := make(chan error, 1)
	go func() {
		_, err := s.BatchCheckPermission(context.Background(), req)
		done <- err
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
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("batch check did not finish after releasing checker")
	}
}

func TestEntityServiceUpsertEntity(t *testing.T) {
	mgr := &managerStub{}
	s := entityService{logger: testLogger(), manager: mgr}

	_, err := s.UpsertEntity(context.Background(), &authzv1.UpsertEntityRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("expected invalid argument, got %v", st.Code())
	}

	attrs, _ := structpb.NewStruct(map[string]any{"k": "v"})
	resp, err := s.UpsertEntity(context.Background(), &authzv1.UpsertEntityRequest{
		Resource:   &authzv1.Resource{Type: "checklist", Id: "1"},
		Attributes: attrs,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.GetOk() {
		t.Fatal("expected ok=true")
	}
	if mgr.domain != defaultDomain {
		t.Fatalf("expected default domain, got %s", mgr.domain)
	}
	if mgr.attributes["k"] != "v" {
		t.Fatalf("unexpected attributes: %v", mgr.attributes)
	}

	mgr.upsertErr = errors.New("boom")
	_, err = s.UpsertEntity(context.Background(), &authzv1.UpsertEntityRequest{
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	st, _ = status.FromError(err)
	if st.Code() != codes.Internal {
		t.Fatalf("expected internal, got %v", st.Code())
	}
}

func TestEntityServiceDeleteEntity(t *testing.T) {
	mgr := &managerStub{deleteValue: false}
	s := entityService{logger: testLogger(), manager: mgr}

	_, err := s.DeleteEntity(context.Background(), &authzv1.DeleteEntityRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("expected invalid argument, got %v", st.Code())
	}

	resp, err := s.DeleteEntity(context.Background(), &authzv1.DeleteEntityRequest{
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.GetDeleted() || resp.GetMessage() != "entity not found" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if mgr.domain != defaultDomain {
		t.Fatalf("expected default domain, got %s", mgr.domain)
	}

	mgr.deleteValue = true
	resp, err = s.DeleteEntity(context.Background(), &authzv1.DeleteEntityRequest{
		Domain:   "checks",
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.GetDeleted() || resp.GetMessage() != "entity deleted" {
		t.Fatalf("unexpected response: %+v", resp)
	}

	mgr.deleteErr = errors.New("boom")
	_, err = s.DeleteEntity(context.Background(), &authzv1.DeleteEntityRequest{
		Resource: &authzv1.Resource{Type: "checklist", Id: "1"},
	})
	st, _ = status.FromError(err)
	if st.Code() != codes.Internal {
		t.Fatalf("expected internal, got %v", st.Code())
	}
}

func TestNewGRPC(t *testing.T) {
	logger := testLogger()
	checker := &checkerStub{}
	manager := &managerStub{}

	if _, _, err := NewGRPC("127.0.0.1:0", logger, nil, manager); err == nil {
		t.Fatal("expected error for nil checker")
	}
	if _, _, err := NewGRPC("127.0.0.1:0", logger, checker, nil); err == nil {
		t.Fatal("expected error for nil manager")
	}

	srv, lis, err := NewGRPC("127.0.0.1:0", logger, checker, manager)
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skip("sandbox does not allow opening listeners")
		}
		t.Fatalf("unexpected error: %v", err)
	}
	srv.Stop()
	_ = lis.Close()
}
