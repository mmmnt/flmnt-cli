package apiclient

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The refusal is FLMNT-SPEC-SRV-005's own scenario ("an invite to a workspace that is not live is refused
// WORKSPACE_NOT_FOUND, passed through unchanged"): HTTP 200, data null, one errors[] entry whose extensions carry
// code, detail, remedy, status, context and details (FLMNT-ADR-003 §1).
const workspaceNotFound = `{"data":null,"errors":[{"message":"WORKSPACE_NOT_FOUND","extensions":{"code":"WORKSPACE_NOT_FOUND","detail":"no live workspace a3bb189e-8bf9-4888-9912-ace4e6543002","remedy":"name a live workspace","status":404,"context":"Workspaces","details":{"workspace":"a3bb189e-8bf9-4888-9912-ace4e6543002"}}}]}`

func TestQueryReturnsTheRefusalWithItsExtensionsIntact(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, workspaceNotFound)
	}))
	defer srv.Close()

	err := New(srv.URL, "").Query(`mutation { createInvite(workspace: "a3bb189e-8bf9-4888-9912-ace4e6543002") { status } }`, nil, nil)
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("expected a *Refusal, got %T: %v", err, err)
	}
	if refusal.Code != "WORKSPACE_NOT_FOUND" || refusal.Status != 404 || refusal.Context != "Workspaces" {
		t.Fatalf("code, status, context: %+v", refusal)
	}
	if refusal.Detail == "" || refusal.Remedy == "" {
		t.Fatalf("detail and remedy must pass through: %+v", refusal)
	}
	if refusal.Details["workspace"] != "a3bb189e-8bf9-4888-9912-ace4e6543002" {
		t.Fatalf("details: %+v", refusal.Details)
	}
	// Existing callers match on the message; the error text keeps its shape.
	if !strings.HasPrefix(err.Error(), "graphql error: WORKSPACE_NOT_FOUND") {
		t.Fatalf("error text: %q", err.Error())
	}
}

func TestQueryWithoutAnExtensionsCodeIsNotARefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"errors":[{"message":"Access denied"}]}`)
	}))
	defer srv.Close()

	err := New(srv.URL, "").Query("query { me { id } }", nil, nil)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		t.Fatalf("a message with no extensions code is not a refusal: %+v", refusal)
	}
	if err == nil || err.Error() != "graphql error: Access denied" {
		t.Fatalf("error text: %v", err)
	}
}
