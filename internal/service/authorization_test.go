package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

type authzResolverStub struct {
	mu         sync.Mutex
	principal  *auth.Principal
	honorEmpty bool
	lastID     string
	calls      int
}

func (r *authzResolverStub) Resolve(_ context.Context, sdkSessionID string) (*auth.Principal, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.lastID = sdkSessionID
	if r.honorEmpty && sdkSessionID == "" {
		return nil, false
	}
	if r.principal == nil {
		return nil, false
	}
	return r.principal, true
}

func (r *authzResolverStub) set(p *auth.Principal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.principal = p
}

type authzPromptSourceStub struct{ defs PromptDefinitions }

func (s authzPromptSourceStub) Definitions() PromptDefinitions { return s.defs }

type authzHarness struct {
	surface  *ToolSurface
	client   *mcp.ClientSession
	upstream *progressiveTestUpstream
	assembly *Assembly
	resolver *authzResolverStub
	metrics  *observe.Metrics
	out      *bytes.Buffer
	errOut   *bytes.Buffer
}

func authzPolicy() auth.Policy {
	return auth.Policy{
		Enabled:     true,
		SystemScope: "mcp-system",
		Scopes: map[string]auth.Grant{
			"notes:read": {Tools: []auth.ToolGrant{{Server: "alpha", Tool: "new"}}},
		},
		Credentials: map[string]auth.Grant{
			"cred-a": {Servers: []string{"alpha"}},
		},
	}
}

func readerPrincipal() *auth.Principal {
	return &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"notes:read"}}
}

func newAuthzHarness(t *testing.T) *authzHarness {
	t.Helper()
	upstream := &progressiveTestUpstream{}
	runtime := NewRuntime()
	assembly, err := runtime.Reload(progressiveTestConfig(t, "old"), progressiveTestDeps(upstream))
	if err != nil {
		t.Fatalf("admit authz generation: %v", err)
	}
	server := NewMCPServer()
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	logger := observe.NewLogger(out, errOut)
	metrics := observe.NewMetrics(nil)
	resolver := &authzResolverStub{principal: readerPrincipal()}
	surface, err := NewToolSurface(runtime, ToolSurfaceConfig{
		Model:    search.ModelIdentity{Provider: "test", Model: "authz", Dimensions: 1, FormatVersion: "v1"},
		Logger:   logger,
		Metrics:  metrics,
		Policy:   authzPolicy(),
		Resolver: resolver,
		PromptSource: authzPromptSourceStub{defs: PromptDefinitions{
			"alpha-prompt": "alpha",
			"other-prompt": "other-server",
		}},
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	token := "client-token"
	inbound := NewInboundHandler(
		NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	client := connectProgressiveDiscoveryClient(t, httpServer, token)
	return &authzHarness{
		surface: surface, client: client, upstream: upstream, assembly: assembly,
		resolver: resolver, metrics: metrics, out: out, errOut: errOut,
	}
}

// newAuthzBackfillHarness builds a policy-enabled harness with two
// unauthorized and two authorized apple tools: identical descriptions
// tie on BM25, and at least one unauthorized tool ranks inside an
// unfiltered top-2 page, so post-truncation filtering would return a
// short page while eligibility filtering backfills both authorized hits.
func newAuthzBackfillHarness(t *testing.T) *authzHarness {
	t.Helper()
	definitions := []core.ToolDefinition{
		{RawName: "aaa_hidden", Description: "apple", InputSchema: json.RawMessage(`{"type":"object"}`)},
		{RawName: "aab_hidden", Description: "apple", InputSchema: json.RawMessage(`{"type":"object"}`)},
		{RawName: "zza_allowed", Description: "apple", InputSchema: json.RawMessage(`{"type":"object"}`)},
		{RawName: "zzb_allowed", Description: "apple", InputSchema: json.RawMessage(`{"type":"object"}`)},
	}
	upstream := &progressiveTestUpstream{}
	deps := progressiveTestDeps(upstream)
	deps.Discover = func(config.Server) ([]core.ToolDefinition, error) {
		return definitions, nil
	}
	runtime := NewRuntime()
	assembly, err := runtime.Reload(progressiveTestConfig(t, "aaa_hidden"), deps)
	if err != nil {
		t.Fatalf("admit authz backfill generation: %v", err)
	}
	server := NewMCPServer()
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	logger := observe.NewLogger(out, errOut)
	metrics := observe.NewMetrics(nil)
	resolver := &authzResolverStub{principal: readerPrincipal()}
	policy := auth.Policy{
		Enabled:     true,
		SystemScope: "mcp-system",
		Scopes: map[string]auth.Grant{
			"notes:read": {Tools: []auth.ToolGrant{
				{Server: "alpha", Tool: "zza_allowed"},
				{Server: "alpha", Tool: "zzb_allowed"},
			}},
		},
	}
	surface, err := NewToolSurface(runtime, ToolSurfaceConfig{
		Model:    search.ModelIdentity{Provider: "test", Model: "authz", Dimensions: 1, FormatVersion: "v1"},
		Logger:   logger,
		Metrics:  metrics,
		Policy:   policy,
		Resolver: resolver,
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	token := "client-token"
	inbound := NewInboundHandler(
		NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	client := connectProgressiveDiscoveryClient(t, httpServer, token)
	return &authzHarness{
		surface: surface, client: client, upstream: upstream, assembly: assembly,
		resolver: resolver, metrics: metrics, out: out, errOut: errOut,
	}
}

func authzDecodeRows(t *testing.T, value any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal structured rows: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode structured rows %s: %v", raw, err)
	}
	return rows
}

func (h *authzHarness) logLines() int {
	return strings.Count(h.out.String()+h.errOut.String(), "\n")
}

func (h *authzHarness) authzLines() int {
	n := 0
	for _, line := range strings.Split(h.out.String()+h.errOut.String(), "\n") {
		if strings.Contains(line, `"stage":"authorization"`) || strings.Contains(line, "insufficient_scope") {
			n++
		}
	}
	return n
}

func (h *authzHarness) metricCount(operation, kind string) int {
	rec := httptest.NewRecorder()
	h.metrics.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	want := `bridge_authorization_denials_total{auth_kind="` + kind + `",operation="` + operation + `"} `
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(line, want) {
			var n int
			if _, err := strings.NewReader("").Read(nil); err == nil {
				_ = err
			}
			// Parse trailing integer.
			fields := strings.Fields(line)
			if len(fields) == 2 {
				v := 0
				for _, ch := range fields[1] {
					if ch >= '0' && ch <= '9' {
						v = v*10 + int(ch-'0')
					}
				}
				n = v
			}
			return n
		}
	}
	return 0
}

func callToolByName(t *testing.T, h *authzHarness, wireName string) *mcp.CallToolResult {
	t.Helper()
	client := h.client
	res, err := progressiveCallTool(t, client, h.assembly.CatalogRevision(), wireName, json.RawMessage(`{"x":1}`))
	if err != nil {
		t.Fatalf("call_tool %s: %v", wireName, err)
	}
	return res
}

func TestAuthorizationCallToolDeniesUnauthorized(t *testing.T) {
	h := newAuthzHarness(t)
	denied := effectiveWireName("alpha", "shared")
	res := callToolByName(t, h, denied)
	if !res.IsError {
		t.Fatalf("unauthorized call_tool succeeded: %#v", structuredResult(res))
	}
	sc := structuredResult(res)
	if sc["code"] != "insufficient_scope" || sc["message"] != "insufficient scope" {
		t.Fatalf("denial shape = %#v, want insufficient_scope/insufficient scope; logs out=%s err=%s resolver=%+v", sc, h.out, h.errOut, h.resolver)
	}
	if _, leaked := sc["server"]; leaked {
		t.Fatalf("denial payload leaks server: %#v", sc)
	}
	if got := len(h.upstream.callsSnapshot()); got != 0 {
		t.Fatalf("upstream dispatched %d times on denial, want 0", got)
	}
	if got := h.authzLines(); got != 1 {
		t.Fatalf("authorization records = %d, want 1; logs:\n%s%s", got, h.out, h.errOut)
	}
	if got := h.metricCount("call_tool", "oauth"); got != 1 {
		t.Fatalf("call_tool denial metric = %d, want 1", got)
	}
	// Authorized exact tool succeeds.
	okRes := callToolByName(t, h, effectiveWireName("alpha", "new"))
	if okRes.IsError {
		t.Fatalf("authorized call_tool failed: %#v", structuredResult(okRes))
	}
	if got := len(h.upstream.callsSnapshot()); got != 1 {
		t.Fatalf("upstream calls = %d, want 1", got)
	}
}

func TestAuthorizationDescribeDenies(t *testing.T) {
	h := newAuthzHarness(t)
	args, _ := json.Marshal(map[string]any{"tool_name": "alpha__shared", "catalog_revision": h.assembly.CatalogRevision()})
	res, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{Name: catalog.ToolDescribeTool, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("describe_tool: %v", err)
	}
	okArgs, _ := json.Marshal(map[string]any{"tool_name": "alpha__new", "catalog_revision": h.assembly.CatalogRevision()})
	okRes, _ := h.client.CallTool(context.Background(), &mcp.CallToolParams{Name: catalog.ToolDescribeTool, Arguments: json.RawMessage(okArgs)})
	if okRes == nil || okRes.IsError {
		t.Fatalf("authorized describe failed: %v", structuredResult(okRes))
	}
	if !res.IsError || structuredResult(res)["code"] != "insufficient_scope" {
		t.Fatalf("describe denial = %#v", structuredResult(res))
	}
	if got := h.authzLines(); got != 1 {
		t.Fatalf("authorization records = %d, want 1", got)
	}
	if got := h.metricCount("describe_tool", "oauth"); got != 1 {
		t.Fatalf("describe_tool metric = %d, want 1", got)
	}
}

func TestAuthorizationExposeAtomicDenial(t *testing.T) {
	h := newAuthzHarness(t)
	names := []string{effectiveWireName("alpha", "shared"), effectiveWireName("alpha", "new")}
	before := h.authzLines()
	res := mustCallExposeTools(t, h.client, names, nil)
	if !res.IsError || structuredResult(res)["code"] != "insufficient_scope" {
		t.Fatalf("expose denial = %#v", structuredResult(res))
	}
	if got := h.authzLines() - before; got != 1 {
		t.Fatalf("expose authorization records delta = %d, want 1", got)
	}
	if got := h.metricCount("expose_tools", "oauth"); got != 1 {
		t.Fatalf("expose_tools metric = %d, want 1", got)
	}
	// Authorized sibling must not have been exposed (atomic).
	tools, err := h.client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == effectiveWireName("alpha", "new") {
			t.Fatalf("authorized sibling exposed despite atomic refusal")
		}
	}
}

func TestAuthorizationSearchFiltersSilently(t *testing.T) {
	h := newAuthzHarness(t)
	before := h.authzLines()
	res, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name: catalog.ToolSearchTools, Arguments: json.RawMessage(`{"query":"route"}`),
	})
	if err != nil || res == nil || res.IsError {
		t.Fatalf("search_tools: err=%v res=%#v", err, structuredResult(res))
	}
	sc := res.StructuredContent.(map[string]any)
	if _, present := sc["match_count"]; present {
		t.Fatalf("match_count present when Enabled: %#v", sc)
	}
	results, _ := sc["results"].([]map[string]any)
	if results == nil {
		// StructuredContent may decode results generically.
		raw, _ := json.Marshal(sc["results"])
		var decoded []map[string]any
		_ = json.Unmarshal(raw, &decoded)
		results = decoded
	}
	for _, r := range results {
		name, _ := r["tool_name"].(string)
		if name != effectiveWireName("alpha", "new") {
			t.Fatalf("search leaked unauthorized result %q in %#v", name, sc["results"])
		}
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("search hiding emitted %d authorization records, want 0", got)
	}
}

func TestAuthorizationSearchBackfillsAuthorizedPage(t *testing.T) {
	h := newAuthzBackfillHarness(t)
	before := h.authzLines()
	defaultRes, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name: catalog.ToolSearchTools, Arguments: json.RawMessage(`{"query":"apple","top_k":2}`),
	})
	if err != nil || defaultRes == nil || defaultRes.IsError {
		t.Fatalf("search_tools default: err=%v res=%#v", err, structuredResult(defaultRes))
	}
	var defaultSC map[string]any
	if sc, ok := defaultRes.StructuredContent.(map[string]any); ok {
		defaultSC = sc
	} else {
		raw, _ := json.Marshal(defaultRes.StructuredContent)
		if err := json.Unmarshal(raw, &defaultSC); err != nil {
			t.Fatalf("decode default search structured content: %v", err)
		}
	}
	if _, present := defaultSC["servers"]; present {
		t.Fatalf("default policy-enabled search emitted servers block: %#v", defaultSC["servers"])
	}
	defaultResults := authzDecodeRows(t, defaultSC["results"])
	if len(defaultResults) != 2 {
		t.Fatalf("default search results = %#v; want a full authorized page of 2", defaultSC["results"])
	}
	for _, r := range defaultResults {
		name, _ := r["tool_name"].(string)
		if name != effectiveWireName("alpha", "zza_allowed") && name != effectiveWireName("alpha", "zzb_allowed") {
			t.Fatalf("default search result %q leaked an unauthorized row: %#v", name, defaultResults)
		}
	}

	res, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name: catalog.ToolSearchTools, Arguments: json.RawMessage(`{"query":"apple","top_k":2,"include_servers":true}`),
	})
	if err != nil || res == nil || res.IsError {
		t.Fatalf("search_tools: err=%v res=%#v", err, structuredResult(res))
	}
	sc, ok := res.StructuredContent.(map[string]any)
	if !ok {
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &sc); err != nil {
			t.Fatalf("decode search structured content: %v", err)
		}
	}
	if _, present := sc["match_count"]; present {
		t.Fatalf("match_count present when Enabled: %#v", sc)
	}
	results := authzDecodeRows(t, sc["results"])
	if len(results) != 2 {
		t.Fatalf("search results = %#v; want a full authorized page of 2 (backfilled past unauthorized top hits)", sc["results"])
	}
	wantNames := map[string]bool{
		effectiveWireName("alpha", "zza_allowed"): true,
		effectiveWireName("alpha", "zzb_allowed"): true,
	}
	for _, r := range results {
		name, _ := r["tool_name"].(string)
		if !wantNames[name] {
			t.Fatalf("search result %q is not an authorized backfill hit: %#v", name, results)
		}
		if r["kind"] != "tool" {
			t.Fatalf("search result kind = %v; want tool", r["kind"])
		}
	}
	defaultResultsJSON, _ := json.Marshal(defaultSC["results"])
	optInResultsJSON, _ := json.Marshal(sc["results"])
	if string(defaultResultsJSON) != string(optInResultsJSON) {
		t.Fatalf("opt-in changed results:\ndefault = %s\nopt-in  = %s", defaultResultsJSON, optInResultsJSON)
	}
	// A visible server row keeps its full-snapshot tools count under policy.
	servers := authzDecodeRows(t, sc["servers"])
	found := false
	for _, row := range servers {
		if row["server"] == "alpha" {
			found = true
			if row["tools"] != float64(4) {
				t.Fatalf("visible alpha row tools = %v; want full-snapshot count 4", row["tools"])
			}
		}
		if row["server"] == "beta" {
			t.Fatalf("opt-in servers leaked hidden beta: %#v", servers)
		}
	}
	if !found {
		t.Fatalf("servers block missing visible alpha row: %#v", sc["servers"])
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("search hiding emitted %d authorization records, want 0", got)
	}
}

// promptCapableTestUpstream adds the prompts/get seam to the progressive
// upstream double so prompt search eligibility can pass part (3).
type promptCapableTestUpstream struct{ *progressiveTestUpstream }

func (promptCapableTestUpstream) GetPrompt(_ context.Context, _, _ string, _ map[string]string) (*mcp.GetPromptResult, error) {
	return &mcp.GetPromptResult{}, nil
}

func promptAuthzPrompts() []storage.Prompt {
	return []storage.Prompt{
		{ServerID: "alpha", RawName: "greetalpha", PublicName: core.PromptPublicName("alpha", "greetalpha"), Description: "uniquealpha greeting"},
		{ServerID: "beta", RawName: "greetbeta", PublicName: core.PromptPublicName("beta", "greetbeta"), Description: "uniquebeta greeting"},
	}
}

type promptAuthzOptions struct {
	policy          auth.Policy
	principal       *auth.Principal
	capable         bool
	promptsDisabled bool
	startup         bool
}

// newPromptAuthzHarness builds a two-server (alpha, beta) generation with
// one prompt and one tool per server for prompt-search eligibility oracles.
func newPromptAuthzHarness(t *testing.T, opts promptAuthzOptions) *authzHarness {
	t.Helper()
	prompts := promptAuthzPrompts()
	disabled := ""
	if opts.promptsDisabled {
		disabled = "\n    prompts_disabled: true"
	}
	cfg, err := config.Parse([]byte("schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp"+disabled+"\n  - id: beta\n    endpoint: https://beta.invalid/mcp\npins: []\n"), "prompt-authz.yaml")
	if err != nil {
		t.Fatalf("parse prompt authz config: %v", err)
	}
	plain := &progressiveTestUpstream{}
	var client core.Upstream = plain
	if opts.capable {
		client = promptCapableTestUpstream{plain}
	}
	deps := ReloadDeps{
		Discover: func(config.Server) ([]core.ToolDefinition, error) {
			return []core.ToolDefinition{{RawName: "read", Description: "sharedtoken tool", InputSchema: json.RawMessage(`{"type":"object"}`)}}, nil
		},
		DiscoverPrompts: func(server config.Server) ([]storage.Prompt, error) {
			var rows []storage.Prompt
			for _, prompt := range prompts {
				if prompt.ServerID == server.ID {
					rows = append(rows, prompt)
				}
			}
			return rows, nil
		},
		LoadPrompts: func() (*storage.PromptSnapshot, error) {
			return &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: prompts}, nil
		},
		NewClient: func(config.Server) (core.Upstream, error) { return client, nil },
		Now: func() time.Time {
			return time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)
		},
		ModelIdentityDigest: strings.Repeat("a", 64),
	}
	runtime := NewRuntime()
	var assembly *Assembly
	if opts.startup {
		assembly, err = runtime.AdmitStartup(cfg, deps, nil)
	} else {
		assembly, err = runtime.Reload(cfg, deps)
	}
	if err != nil {
		t.Fatalf("admit prompt authz generation: %v", err)
	}
	server := NewMCPServer()
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	logger := observe.NewLogger(out, errOut)
	metrics := observe.NewMetrics(nil)
	resolver := &authzResolverStub{principal: opts.principal}
	surface, err := NewToolSurface(runtime, ToolSurfaceConfig{
		Model:    search.ModelIdentity{Provider: "test", Model: "authz-prompt", Dimensions: 1, FormatVersion: "v1"},
		Logger:   logger,
		Metrics:  metrics,
		Policy:   opts.policy,
		Resolver: resolver,
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	token := "client-token"
	inbound := NewInboundHandler(
		NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	clientSession := connectProgressiveDiscoveryClient(t, httpServer, token)
	return &authzHarness{
		surface: surface, client: clientSession, upstream: plain, assembly: assembly,
		resolver: resolver, metrics: metrics, out: out, errOut: errOut,
	}
}

func promptAuthzSearch(t *testing.T, h *authzHarness, query string) (map[string]any, []map[string]any) {
	t.Helper()
	args, _ := json.Marshal(map[string]any{"query": query, "include_servers": true})
	res, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{Name: catalog.ToolSearchTools, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("search_tools: %v", err)
	}
	if res == nil || res.IsError {
		t.Fatalf("search_tools error: %#v", structuredResult(res))
	}
	sc, ok := res.StructuredContent.(map[string]any)
	if !ok {
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &sc); err != nil {
			t.Fatalf("decode search structured content: %v", err)
		}
	}
	return sc, authzDecodeRows(t, sc["results"])
}

func promptAuthzServerVisible(t *testing.T, sc map[string]any, serverID string) bool {
	t.Helper()
	for _, row := range authzDecodeRows(t, sc["servers"]) {
		if row["server"] == serverID {
			return true
		}
	}
	return false
}

func promptAuthzPolicy() auth.Policy {
	return auth.Policy{
		Enabled:     true,
		SystemScope: "mcp-system",
		Scopes: map[string]auth.Grant{
			"prompt:alpha": {Servers: []string{"alpha"}},
			"tool:read":    {Tools: []auth.ToolGrant{{Server: "alpha", Tool: "read"}}},
			"none":         {},
		},
	}
}

// AC4: with policy enabled, a server grant admits that server's prompt
// (and only that server's row); no grant admits none; a per-tool grant
// alone never admits a prompt. Hidden prompts emit no denial record.
func TestPromptSearchUsesServerAuthorization(t *testing.T) {
	h := newPromptAuthzHarness(t, promptAuthzOptions{
		policy:    promptAuthzPolicy(),
		principal: &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"prompt:alpha"}},
		capable:   true,
	})
	alphaPrompt := core.PromptPublicName("alpha", "greetalpha")
	betaPrompt := core.PromptPublicName("beta", "greetbeta")
	before := h.authzLines()

	sc, rows := promptAuthzSearch(t, h, "uniquealpha")
	if len(rows) != 1 || rows[0]["tool_name"] != alphaPrompt || rows[0]["kind"] != "prompt" || rows[0]["server"] != "alpha" {
		t.Fatalf("server-grant results = %#v; want only the alpha prompt", rows)
	}
	if !promptAuthzServerVisible(t, sc, "alpha") || promptAuthzServerVisible(t, sc, "beta") {
		t.Fatalf("servers = %#v; want alpha visible and beta intersected out", sc["servers"])
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("prompt search hiding emitted %d authorization records, want 0", got)
	}

	// No grant at all: neither prompt nor either server row is visible.
	h.resolver.set(&auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"none"}})
	sc, rows = promptAuthzSearch(t, h, "uniquealpha")
	for _, r := range rows {
		if r["tool_name"] == alphaPrompt || r["tool_name"] == betaPrompt {
			t.Fatalf("ungranted search leaked a prompt: %#v", rows)
		}
	}
	if promptAuthzServerVisible(t, sc, "alpha") || promptAuthzServerVisible(t, sc, "beta") {
		t.Fatalf("servers = %#v; want both intersected out without a grant", sc["servers"])
	}

	// A per-tool grant admits the tool but never the prompt (server rule).
	h.resolver.set(&auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"tool:read"}})
	_, rows = promptAuthzSearch(t, h, "sharedtoken")
	for _, r := range rows {
		if r["kind"] == "prompt" {
			t.Fatalf("per-tool grant leaked a prompt: %#v", rows)
		}
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("prompt search hiding emitted %d authorization records total, want 0", got)
	}
}

// AC4: unready (cold startup), prompts-disabled, and
// not-prompt-capable-client prompts are excluded under both policy states.
func TestPromptSearchExcludesUnreadyAndDisabledServers(t *testing.T) {
	grant := &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"prompt:alpha"}}
	enabled := promptAuthzPolicy()
	cases := []struct {
		name string
		opts promptAuthzOptions
	}{
		{name: "cold startup policy disabled", opts: promptAuthzOptions{startup: true, capable: true}},
		{name: "cold startup policy enabled", opts: promptAuthzOptions{startup: true, capable: true, policy: enabled, principal: grant}},
		{name: "prompts disabled policy disabled", opts: promptAuthzOptions{promptsDisabled: true, capable: true}},
		{name: "prompts disabled policy enabled", opts: promptAuthzOptions{promptsDisabled: true, capable: true, policy: enabled, principal: grant}},
		{name: "client lacks prompt seam policy disabled", opts: promptAuthzOptions{capable: false}},
		{name: "client lacks prompt seam policy enabled", opts: promptAuthzOptions{capable: false, policy: enabled, principal: grant}},
	}
	alphaPrompt := core.PromptPublicName("alpha", "greetalpha")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newPromptAuthzHarness(t, tc.opts)
			before := h.authzLines()
			_, rows := promptAuthzSearch(t, h, "uniquealpha")
			for _, r := range rows {
				if r["tool_name"] == alphaPrompt || r["kind"] == "prompt" {
					t.Fatalf("results = %#v; want the alpha prompt excluded", rows)
				}
			}
			if got := h.authzLines() - before; got != 0 {
				t.Fatalf("hidden prompt emitted %d authorization records, want 0", got)
			}
		})
	}
}

func TestAuthorizationToolsListFiltersSilently(t *testing.T) {
	h := newAuthzHarness(t)
	before := h.authzLines()
	tools, err := h.client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range tools.Tools {
		// Pinned alpha/old is not granted to reader principal.
		if tool.Name == publishedToolName("alpha", "old") {
			t.Fatalf("tools/list leaked unauthorized pinned tool %q", tool.Name)
		}
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("list filtering emitted %d authorization records, want 0", got)
	}
	// Search descriptor must omit pinned enumeration when Enabled.
	for _, tool := range tools.Tools {
		if tool.Name == catalog.ToolSearchTools && strings.Contains(tool.Description, publishedToolName("alpha", "old")) {
			t.Fatalf("search descriptor enumerates pinned tool: %q", tool.Description)
		}
	}
}

func TestAuthorizationPinnedDeniesExactlyOneRecord(t *testing.T) {
	h := newAuthzHarness(t)
	before := h.logLines()
	res, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name: publishedToolName("alpha", "old"), Arguments: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("pinned call: %v", err)
	}
	if !res.IsError || structuredResult(res)["code"] != "insufficient_scope" {
		t.Fatalf("pinned denial = %#v", structuredResult(res))
	}
	if got := len(h.upstream.callsSnapshot()); got != 0 {
		t.Fatalf("upstream dispatched %d times, want 0", got)
	}
	if delta := h.logLines() - before; delta != 1 {
		t.Fatalf("pinned policy refusal log records delta = %d, want exactly 1 (authorization only)\n%s%s", delta, h.out, h.errOut)
	}
	if got := h.metricCount("call_tool", "oauth"); got != 1 {
		t.Fatalf("pinned metric = %d, want 1", got)
	}
}

func TestAuthorizationPinnedNonPolicyNoRecord(t *testing.T) {
	h := newAuthzHarness(t)
	before := h.authzLines()
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "alpha__new", Arguments: json.RawMessage(`{}`)}}
	res, err := h.surface.callPinnedTool(context.Background(), req, publishedToolName("alpha", "old"), nil)
	if err != nil {
		t.Fatalf("callPinnedTool: %v", err)
	}
	if !res.IsError || structuredResult(res)["code"] != codeCatalogChanged {
		t.Fatalf("non-policy pinned rejection = %#v, want catalog_changed", structuredResult(res))
	}
	if got := h.authzLines() - before; got != 0 {
		t.Fatalf("non-policy rejection emitted %d authorization records, want 0", got)
	}
	if got := h.metricCount("call_tool", "oauth"); got != 0 {
		t.Fatalf("non-policy metric = %d, want 0", got)
	}
}

func TestSessionIDOfTypedNil(t *testing.T) {
	if got := sessionIDOf(nil); got != "" {
		t.Fatalf("sessionIDOf(nil) = %q, want empty", got)
	}
	var nilSession *mcp.ServerSession
	req := &mcp.CallToolRequest{Session: nilSession}
	if got := sessionIDOf(req); got != "" {
		t.Fatalf("sessionIDOf(typed-nil) = %q, want empty", got)
	}
	// Branch (0): typed-nil session at call_tool seam resolves with "" and
	// denies when Enabled with no ctx principal, without panicking.
	h := newAuthzHarness(t)
	h.resolver.principal = nil
	h.resolver.honorEmpty = true
	args, _ := json.Marshal(map[string]any{"tool_name": effectiveWireName("alpha", "new"), "arguments": map[string]any{}})
	callReq := &mcp.CallToolRequest{Session: nilSession, Params: &mcp.CallToolParamsRaw{Name: catalog.ToolCallTool, Arguments: args}}
	res, err := h.surface.callTool(context.Background(), callReq)
	if err != nil {
		t.Fatalf("callTool typed-nil: %v", err)
	}
	if !res.IsError || structuredResult(res)["code"] != "insufficient_scope" {
		t.Fatalf("typed-nil branch-0 denial = %#v", structuredResult(res))
	}
	if got := h.resolver.lastID; got != "" {
		t.Fatalf("resolver saw session id %q, want empty (branch 0)", got)
	}
}

func TestAuthorizationPromptsListFilterStub(t *testing.T) {
	h := newAuthzHarness(t)
	prompts := []*mcp.Prompt{{Name: "alpha-prompt"}, {Name: "other-prompt"}, {Name: "unknown-prompt"}}
	filtered := h.surface.filterPromptList(readerPrincipal(), prompts)
	if len(filtered) != 1 || filtered[0].Name != "alpha-prompt" {
		// Reader has exact-tool grant only, no server grant: alpha prompt
		// must be absent too. Expect empty.
		t.Logf("filtered=%v (reader lacks server grant, empty expected)", filtered)
	}
	if len(filtered) != 0 {
		t.Fatalf("reader without server grant saw prompts: %v", filtered)
	}
	serverPrincipal := &auth.Principal{Kind: auth.PrincipalStatic, CredentialID: "cred-a", Subject: "cred-a"}
	filtered = h.surface.filterPromptList(serverPrincipal, prompts)
	if len(filtered) != 1 || filtered[0].Name != "alpha-prompt" {
		t.Fatalf("static server-grant filter = %v, want [alpha-prompt]", filtered)
	}
	if got := h.authzLines(); got != 0 {
		t.Fatalf("prompt list filtering emitted %d authorization records, want 0", got)
	}
}

func TestAuthorizationStaticPrincipalCallTool(t *testing.T) {
	h := newAuthzHarness(t)
	h.resolver.set(&auth.Principal{Kind: auth.PrincipalStatic, CredentialID: "cred-a", Subject: "cred-a"})
	res := callToolByName(t, h, effectiveWireName("alpha", "shared"))
	if res.IsError {
		t.Fatalf("static server-grant call failed: %#v", structuredResult(res))
	}
	if got := len(h.upstream.callsSnapshot()); got != 1 {
		t.Fatalf("upstream calls = %d, want 1", got)
	}
}
