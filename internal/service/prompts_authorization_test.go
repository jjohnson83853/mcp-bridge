package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var _ PromptDefinitionSource = (*PromptSurface)(nil)

func promptAuthPolicy() auth.Policy {
	return auth.Policy{
		Enabled:     true,
		SystemScope: "mcp-system",
		Scopes: map[string]auth.Grant{
			"notes:read": {Servers: []string{"alpha"}},
		},
	}
}

func newPromptAuthSurface(t *testing.T, resolver *authzResolverStub, upstream *promptTestUpstream, out, errOut *bytes.Buffer) (*PromptSurface, storage.Prompt) {
	t.Helper()
	runtime := NewRuntime()
	runtime.current.Store(&Assembly{servers: map[string]ServerRuntime{"alpha": {ID: "alpha", Client: upstream}}})
	server := NewMCPServer()
	logger := observe.NewLogger(out, errOut)
	surface := NewPromptSurface(runtime)
	surface.Register(server)
	surface.SetAuthorization(promptAuthPolicy(), resolver, observe.NewAuthorizationDenialRecorder(logger, observe.NewMetrics(nil)))
	definition := storage.Prompt{ServerID: "alpha", RawName: "raw-a", PublicName: "p_alpha"}
	surface.Published(&Assembly{prompts: []storage.Prompt{definition}})
	return surface, definition
}

func TestPromptGetAuthorizationDeniesPreDispatch(t *testing.T) {
	var out, errOut bytes.Buffer
	upstream := &promptTestUpstream{}
	resolver := &authzResolverStub{principal: &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"other"}}}
	surface, definition := newPromptAuthSurface(t, resolver, upstream, &out, &errOut)

	_, err := surface.get(context.Background(), &mcp.GetPromptRequest{Params: &mcp.GetPromptParams{Name: "p_alpha"}}, definition)
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) {
		t.Fatalf("unauthorized get error = %v, want *jsonrpc.Error", err)
	}
	if rpcErr.Code != jsonrpc.CodeInvalidRequest || rpcErr.Message != codeInsufficientScope {
		t.Fatalf("unauthorized get = {%d %q}, want {%d %q}", rpcErr.Code, rpcErr.Message, jsonrpc.CodeInvalidRequest, codeInsufficientScope)
	}
	if upstream.calls != 0 {
		t.Fatalf("upstream prompts/get calls = %d, want 0 (pre-dispatch deny)", upstream.calls)
	}
	if resolver.calls == 0 {
		t.Fatal("resolver was not consulted")
	}
	joined := out.String() + errOut.String()
	if !strings.Contains(joined, "prompts_get") || !strings.Contains(joined, `"alpha"`) || !strings.Contains(joined, "user-1") {
		t.Fatalf("denial record missing prompts_get/server/subject: %s", joined)
	}
	if strings.Contains(joined, `"tool":`) {
		t.Fatalf("prompts_get record must carry no tool field: %s", joined)
	}
}

func TestPromptGetAuthorizationAllowsAuthorized(t *testing.T) {
	var out, errOut bytes.Buffer
	upstream := &promptTestUpstream{}
	resolver := &authzResolverStub{principal: &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"notes:read"}}}
	surface, definition := newPromptAuthSurface(t, resolver, upstream, &out, &errOut)

	req := &mcp.GetPromptRequest{Params: &mcp.GetPromptParams{Name: "p_alpha"}}
	result, err := surface.get(context.Background(), req, definition)
	if err != nil {
		t.Fatalf("authorized get: %v", err)
	}
	if len(result.Messages) != 1 || upstream.calls != 1 {
		t.Fatalf("authorized get result=%#v upstream calls=%d, want 1/1", result, upstream.calls)
	}
}

func TestPromptDefinitionsSnapshotIsolation(t *testing.T) {
	var out, errOut bytes.Buffer
	resolver := &authzResolverStub{principal: readerPrincipal()}
	surface, _ := newPromptAuthSurface(t, resolver, &promptTestUpstream{}, &out, &errOut)

	defs := surface.Definitions()
	if defs["p_alpha"] != "alpha" {
		t.Fatalf("Definitions()[p_alpha] = %q, want alpha (defs=%v)", defs["p_alpha"], defs)
	}
	defs["p_alpha"] = "mutated"
	defs["injected"] = "evil"
	again := surface.Definitions()
	if again["p_alpha"] != "alpha" {
		t.Fatalf("snapshot isolation broken: p_alpha = %q after mutating returned map", again["p_alpha"])
	}
	if _, ok := again["injected"]; ok {
		t.Fatalf("snapshot isolation broken: injected key present in %v", again)
	}
	// JSON-level check that the source type is exactly the T4 map shape.
	raw, err := json.Marshal(again)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"p_alpha":"alpha"`) {
		t.Fatalf("definitions JSON = %s", raw)
	}
}
