package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

func TestLoopValidatesRequiredCollaborators(t *testing.T) {
	loader := func() (*config.Config, error) { return nil, nil }
	deps := RefreshDeps{ReloadDeps: ReloadDeps{
		Discover:  func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		NewClient: func(config.Server) (core.Upstream, error) { return nil, nil },
		Now:       time.Now,
	}}
	cases := []struct {
		name string
		rt   *Runtime
		opts LoopOptions
	}{
		{"nil runtime", nil, LoopOptions{Load: loader, Deps: deps}},
		{"missing loader", NewRuntime(), LoopOptions{Deps: deps}},
		{"missing discovery", NewRuntime(), LoopOptions{Load: loader, Deps: RefreshDeps{ReloadDeps: ReloadDeps{NewClient: deps.NewClient, Now: time.Now}}}},
		{"missing client", NewRuntime(), LoopOptions{Load: loader, Deps: RefreshDeps{ReloadDeps: ReloadDeps{Discover: deps.Discover, Now: time.Now}}}},
		{"missing clock", NewRuntime(), LoopOptions{Load: loader, Deps: RefreshDeps{ReloadDeps: ReloadDeps{Discover: deps.Discover, NewClient: deps.NewClient}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if loop, err := NewLoop(tc.rt, tc.opts); err == nil || loop != nil {
				t.Fatalf("NewLoop() = (%v, %v), want validation error", loop, err)
			}
		})
	}
	loop, err := NewLoop(NewRuntime(), LoopOptions{Load: loader, Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	if got := loop.Reloads(); got != 0 {
		t.Fatalf("initial Reloads() = %d", got)
	}
}

func TestNormalizedRefreshReasonUsesFiniteFallback(t *testing.T) {
	for name, classify := range map[string]func(config.Server, error) string{
		"missing classifier":   nil,
		"empty classification": func(config.Server, error) string { return "" },
	} {
		t.Run(name, func(t *testing.T) {
			if got := normalizedReason(classify)(config.Server{}, errors.New("discovery failed")); got != RefreshReasonDiscoveryFailed {
				t.Fatalf("normalized reason = %q", got)
			}
		})
	}
	if got := normalizedReason(func(config.Server, error) string { return RefreshReasonUnavailable })(config.Server{}, nil); got != RefreshReasonUnavailable {
		t.Fatalf("non-empty classification = %q", got)
	}
}

// TestInboundTerminalObservesFirstStatusAndImplicitOK replaces the obsolete
// direct statusWriter implementation test with a consumer-behavior matrix: the
// terminal record must observe the first named status and the implicit 200 of
// a first write, while the response carries no second superfluous header.
func TestInboundTerminalObservesFirstStatusAndImplicitOK(t *testing.T) {
	cases := []struct {
		name       string
		next       http.HandlerFunc
		wantStatus any // nil means the record's http_status key must be absent
		wantWire   int // the status actually forwarded to the writer
	}{
		{
			name: "FirstStatusWins",
			next: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusTeapot)
				w.WriteHeader(http.StatusCreated)
			},
			wantStatus: float64(http.StatusTeapot),
			wantWire:   http.StatusTeapot,
		},
		{
			name: "ImplicitOKOnFirstWrite",
			next: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("stream"))
			},
			wantStatus: float64(http.StatusOK),
			wantWire:   http.StatusOK,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			captured := &bytes.Buffer{}
			hash := sha256.Sum256([]byte("token"))
			h := NewInboundHandler(tc.next, [][32]byte{hash}, InboundOptions{Logger: observe.NewLogger(captured, captured)})
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"x"}`))
			r.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != tc.wantWire {
				t.Fatalf("forwarded status = %d; want %d", rec.Code, tc.wantWire)
			}
			var terminal map[string]any
			for _, line := range strings.Split(strings.TrimSpace(captured.String()), "\n") {
				var record map[string]any
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatalf("decode terminal line: %v", err)
				}
				if record["event"] == "http_complete" {
					if terminal != nil {
						t.Fatal("more than one terminal record for one request")
					}
					terminal = record
				}
			}
			if terminal == nil {
				t.Fatal("no terminal record emitted")
			}
			got, ok := terminal["http_status"]
			if tc.wantStatus == nil {
				if ok && got != nil {
					t.Fatalf("http_status = %v; want absent", got)
				}
				return
			}
			if got != tc.wantStatus {
				t.Fatalf("observed http_status = %v; want %v", got, tc.wantStatus)
			}
		})
	}
}

func TestInboundAdmissionRejectsHostSizeAndSessionCap(t *testing.T) {
	hash := sha256.Sum256([]byte("token"))
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(sessionIDHeader, "issued")
		w.WriteHeader(http.StatusOK)
	})
	h := NewInboundHandler(accepted, [][32]byte{hash}, InboundOptions{MaxRequestBytes: 2, MaxSessions: 1, AllowedHosts: []string{"allowed.test"}})
	request := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Host = "allowed.test"
		r.Header.Set("Authorization", "Bearer token")
		return r
	}
	tooLarge := httptest.NewRecorder()
	h.ServeHTTP(tooLarge, request("long"))
	if tooLarge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d", tooLarge.Code)
	}

	wrongHostReq := request("")
	wrongHostReq.Host = "other.test"
	wrongHost := httptest.NewRecorder()
	h.ServeHTTP(wrongHost, wrongHostReq)
	if wrongHost.Code != http.StatusForbidden {
		t.Fatalf("host rejection status = %d", wrongHost.Code)
	}

	first := httptest.NewRecorder()
	h.ServeHTTP(first, request(""))
	if first.Code != http.StatusOK || h.liveSessions() != 1 {
		t.Fatalf("first response = %d, live sessions = %d", first.Code, h.liveSessions())
	}
	second := httptest.NewRecorder()
	h.ServeHTTP(second, request(""))
	if second.Code != http.StatusServiceUnavailable {
		t.Fatalf("session cap status = %d", second.Code)
	}
}

func TestReadinessLevelTransitionsAndOperationsRoutes(t *testing.T) {
	state := NewReadinessState(true, true, true, true)
	if got := state.Level(); got != 0 {
		t.Fatalf("empty readiness level = %d", got)
	}
	state.SetServer("alpha", true, true, "")
	if got := state.Level(); got != 2 {
		t.Fatalf("ready level = %d", got)
	}
	state.SetServer("beta", false, false, "offline")
	if got := state.Level(); got != 1 {
		t.Fatalf("degraded level = %d", got)
	}
	state.SetLocal(false, true, true, true)
	if got := state.Level(); got != 0 {
		t.Fatalf("invalid local readiness level = %d", got)
	}

	handler := NewOperationsHandler(state, nil)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/livez", http.StatusOK},
		{http.MethodPost, "/livez", http.StatusMethodNotAllowed},
		{http.MethodPost, "/readyz", http.StatusMethodNotAllowed},
		{http.MethodGet, "/metrics", http.StatusNotFound},
		{http.MethodGet, "/missing", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s status = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	ready := httptest.NewRecorder()
	handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), "unavailable") {
		t.Fatalf("unready response = %d %q", ready.Code, ready.Body.String())
	}
}

func TestOperationsRateLimitRejectsExcessRequests(t *testing.T) {
	called := 0
	handler := RateLimit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusNoContent)
	}), 0.0001, 1)
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/livez", nil))
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/livez", nil))
	if first.Code != http.StatusNoContent || second.Code != http.StatusTooManyRequests || called != 1 {
		t.Fatalf("responses = %d/%d, downstream calls = %d", first.Code, second.Code, called)
	}
}

func TestRefresherDisabledIntervalWaitsForTrigger(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	refresher := NewRefresher(NewRuntime(), func() *config.Config { return nil }, RefreshDeps{}, RefresherOptions{Interval: -time.Second})
	if refresher.ticks() != nil {
		t.Fatal("disabled polling exposed a tick channel")
	}
	done := make(chan struct{})
	go func() { refresher.Run(ctx); close(done) }()
	refresher.Trigger()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}
func TestInboundUnknownSessionAndDeleteReleaseTracking(t *testing.T) {
	hash := sha256.Sum256([]byte("token"))
	issued := "session-1"
	h := NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Mcp-Bridge-Rehydration") {
		case "initialize":
			w.Header().Set(sessionIDHeader, issued)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"rehydrate","result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"test","version":"1"}}}`))
			return
		case "initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if r.Method != http.MethodDelete && r.Header.Get(sessionIDHeader) == "" {
			w.Header().Set(sessionIDHeader, issued)
		}
	}), [][32]byte{hash}, InboundOptions{Bound: func() InboundBounds { return InboundBounds{} }, Tokens: func() [][32]byte { return [][32]byte{hash} }})
	request := func(method, session string) *http.Request {
		r := httptest.NewRequest(method, "/mcp", nil)
		r.Header.Set("Authorization", "Bearer token")
		if session != "" {
			r.Header.Set(sessionIDHeader, session)
		}
		return r
	}
	unknown := httptest.NewRecorder()
	h.ServeHTTP(unknown, request(http.MethodPost, "not-issued"))
	if unknown.Code != http.StatusOK || h.liveSessions() != 1 {
		t.Fatalf("unknown session status=%d tracked=%d, want 200 and one rehydrated session", unknown.Code, h.liveSessions())
	}
	created := httptest.NewRecorder()
	h.ServeHTTP(created, request(http.MethodPost, ""))
	if h.liveSessions() != 2 {
		t.Fatalf("tracked sessions after issue = %d, want 2", h.liveSessions())
	}
	closed := httptest.NewRecorder()
	h.ServeHTTP(closed, request(http.MethodDelete, issued))
	if h.liveSessions() != 1 {
		t.Fatalf("tracked sessions after deleting issued session = %d, want 1", h.liveSessions())
	}
	closed = httptest.NewRecorder()
	h.ServeHTTP(closed, request(http.MethodDelete, "not-issued"))
	if h.liveSessions() != 0 {
		t.Fatalf("tracked sessions after deleting rehydrated session = %d, want 0", h.liveSessions())
	}
	missingReq := httptest.NewRequest(http.MethodGet, "/missing", nil)
	missing := httptest.NewRecorder()
	h.ServeHTTP(missing, missingReq)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("wrong route status = %d", missing.Code)
	}
}

func TestRefreshRejectsMissingCandidateAndDependencies(t *testing.T) {
	runtime := NewRuntime()
	if _, err := runtime.Refresh(nil, RefreshDeps{}); err == nil {
		t.Fatal("Refresh accepted a nil candidate")
	}
	if _, err := runtime.Refresh(&config.Config{}, RefreshDeps{}); err == nil {
		t.Fatal("Refresh accepted missing discovery/clock")
	}
}

func TestOperationsRateLimitRejectsUnconfiguredBucket(t *testing.T) {
	for _, tc := range []struct {
		rate  float64
		burst int
	}{{0, 1}, {1, 0}} {
		h := RateLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unconfigured limiter called downstream") }), tc.rate, tc.burst)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("limiter (%v,%d) status = %d", tc.rate, tc.burst, w.Code)
		}
	}
}

func TestRefreshReportDoesNotEmitWithoutPublishedAssembly(t *testing.T) {
	var reported int
	r := NewRefresher(NewRuntime(), nil, RefreshDeps{}, RefresherOptions{Metrics: func(string, string, string) { reported++ }})
	r.report(nil, errors.New("refresh rejected"))
	if reported != 0 {
		t.Fatalf("metrics emitted without a published assembly: %d", reported)
	}
}

func TestRefreshReportsFreshAndRetainedStaleCatalog(t *testing.T) {
	t.Setenv("EDGE_ALPHA_SECRET", "alpha-secret")
	t.Setenv("EDGE_CLIENT_TOKEN", "client-token")
	input := strings.Join([]string{
		"schema_version: 1", "servers:", "  - id: alpha", "    endpoint: https://alpha.invalid/mcp",
		"    credentials:", "      bearer: {env: EDGE_ALPHA_SECRET}", "client_auth:",
		"  bearer_tokens:", "    - {env: EDGE_CLIENT_TOKEN}", "pins: []",
	}, "\n")
	cfg, err := config.Parse([]byte(input), ".")
	if err != nil {
		t.Fatal(err)
	}
	runtime := NewRuntime()
	definitions := []core.ToolDefinition{{RawName: "read", Description: "read one row", InputSchema: []byte("{\"type\":\"object\"}")}}
	deps := RefreshDeps{ReloadDeps: ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return definitions, nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: strings.Repeat("a", 64),
	}, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }}
	first, err := runtime.Reload(cfg, deps.ReloadDeps)
	if err != nil {
		t.Fatal(err)
	}
	var metrics [][3]string
	r := NewRefresher(runtime, func() *config.Config { return cfg }, deps, RefresherOptions{Metrics: func(id, status, reason string) { metrics = append(metrics, [3]string{id, status, reason}) }})
	r.report(first, nil)
	if len(metrics) != 1 || metrics[0] != [3]string{"alpha", "fresh", ""} {
		t.Fatalf("fresh metrics = %v", metrics)
	}
	definitions = append(definitions, core.ToolDefinition{RawName: "read2", Description: "another read", InputSchema: []byte("{\"type\":\"object\"}")})
	second, err := runtime.Refresh(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	if second.CatalogRevision() == first.CatalogRevision() || len(second.Catalog().Bindings()) != 2 {
		t.Fatalf("successful refresh revision/catalog = %q/%d", second.CatalogRevision(), len(second.Catalog().Bindings()))
	}
	metrics = nil
	deps.Discover = func(config.Server) ([]core.ToolDefinition, error) { return nil, errors.New("offline") }
	third, err := runtime.Refresh(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Catalog().Bindings()) != 2 {
		t.Fatalf("failed discovery lost retained bindings: %d", len(third.Catalog().Bindings()))
	}
	health, ok := third.Health("alpha")
	if !ok || health.Status != "stale" || health.Reason != RefreshReasonUnavailable {
		t.Fatalf("stale health = %+v, exists=%v", health, ok)
	}
	r.report(nil, errors.New("rejected refresh"))
	if len(metrics) != 1 || metrics[0] != [3]string{"alpha", "stale", RefreshReasonUnavailable} {
		t.Fatalf("stale metrics = %v", metrics)
	}
}

type toolEdgeClient struct {
	calls     int
	outcome   *core.UpstreamOutcome
	rawResult json.RawMessage
}

func (c *toolEdgeClient) CallTool(_ context.Context, _, _, _ string, _ json.RawMessage) (json.RawMessage, *core.UpstreamOutcome) {
	c.calls++
	if len(c.rawResult) > 0 {
		return c.rawResult, c.outcome
	}
	return json.RawMessage(`{"content":[]}`), c.outcome
}

func newToolEdgeSurface(t *testing.T, client *toolEdgeClient, extraDefinitions ...core.ToolDefinition) (*ToolSurface, *Assembly) {
	t.Helper()
	t.Setenv("EDGE_ALPHA_SECRET", "alpha-secret")
	t.Setenv("EDGE_CLIENT_TOKEN", "client-token")
	input := strings.Join([]string{
		"schema_version: 1", "servers:", "  - id: alpha", "    endpoint: https://alpha.invalid/mcp",
		"    credentials:", "      bearer: {env: EDGE_ALPHA_SECRET}", "client_auth:",
		"  bearer_tokens:", "    - {env: EDGE_CLIENT_TOKEN}", "pins:",
		"  - {server: alpha, tool: read}",
	}, "\n")
	cfg, err := config.Parse([]byte(input), ".")
	if err != nil {
		t.Fatal(err)
	}
	runtime := NewRuntime()
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: []byte("{\"type\":\"object\",\"properties\":{\"limit\":{\"type\":\"integer\",\"minimum\":1}},\"required\":[\"limit\"],\"additionalProperties\":false}"), OutputSchema: []byte("{\"type\":\"object\"}")},
		{RawName: "broken", Description: "unsupported", InputSchema: []byte("{\"type\":\"object\",\"properties\":{\"x\":{\"$ref\":\"#/$defs/missing\"}}}")},
	}
	defs = append(defs, extraDefinitions...)
	assembly, err := runtime.Reload(cfg, ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return defs, nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return client, nil },
		Now:                 time.Now,
		ModelIdentityDigest: strings.Repeat("a", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	surface, err := NewToolSurface(runtime, ToolSurfaceConfig{Model: search.ModelIdentity{Provider: "test", Model: "embed", Dimensions: 4, FormatVersion: "v1"}})
	if err != nil {
		t.Fatal(err)
	}
	return surface, assembly
}

func TestToolSurfaceReturnsSafeAdmissionAndDispatchErrors(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	request := func(arguments string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(arguments)}}
	}
	call := func(args string) map[string]any {
		result, err := surface.callTool(context.Background(), request(args))
		if err != nil {
			t.Fatal(err)
		}
		payload, ok := result.StructuredContent.(map[string]any)
		if !ok {
			t.Fatalf("structured error payload has type %T", result.StructuredContent)
		}
		return payload
	}
	readName := core.PublicName("alpha", "read")
	brokenName := core.PublicName("alpha", "broken")
	valid := `{"tool_name":"` + readName + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":"secret-value"}}`
	badArgs := call(valid)
	if badArgs["code"] != "invalid_arguments" || badArgs["execution_state"] != core.ExecutionNotStarted || strings.Contains(badArgs["message"].(string), "secret-value") || client.calls != 0 {
		t.Fatalf("invalid argument response/calls = %v/%d", badArgs, client.calls)
	}
	unknown := call(`{"tool_name":"unknown","catalog_revision":"` + assembly.CatalogRevision() + `"}`)
	if unknown["code"] != codeUnknownTool {
		t.Fatalf("unknown tool response = %v", unknown)
	}
	stale := call(`{"tool_name":"` + readName + `","catalog_revision":"` + strings.Repeat("b", 64) + `","arguments":{"limit":1}}`)
	if stale["code"] != codeCatalogChanged {
		t.Fatalf("stale revision response = %v", stale)
	}
	unsupported := call(`{"tool_name":"` + brokenName + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{}}`)
	if unsupported["code"] != codeUnsupportedSchema {
		t.Fatalf("unsupported schema response = %v", unsupported)
	}
	client.outcome = &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "backend_busy", ExecutionState: core.ExecutionUnknown}}
	busy := call(`{"tool_name":"` + readName + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":1}}`)
	if busy["code"] != "backend_busy" || client.calls != 1 {
		t.Fatalf("dispatch failure/calls = %v/%d", busy, client.calls)
	}
}

func TestLoopStartRejectsLoadAndStartupAdmissionFailures(t *testing.T) {
	deps := RefreshDeps{ReloadDeps: ReloadDeps{
		Discover:  func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		NewClient: func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:       time.Now,
	}}
	loadFailure := errors.New("configuration unreadable")
	for _, tc := range []struct {
		name   string
		load   func() (*config.Config, error)
		reason string
	}{
		{"loader error", func() (*config.Config, error) { return nil, loadFailure }, "invalid_configuration"},
		{"nil startup candidate", func() (*config.Config, error) { return nil, nil }, "admission_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reported [][2]string
			loop, err := NewLoop(NewRuntime(), LoopOptions{Load: tc.load, Deps: deps, ReloadMetrics: func(outcome, reason string) { reported = append(reported, [2]string{outcome, reason}) }})
			if err != nil {
				t.Fatal(err)
			}
			if err := loop.Start(context.Background()); err == nil {
				t.Fatal("Start accepted a rejected startup")
			}
			if len(reported) != 1 || reported[0] != [2]string{"rejected", tc.reason} {
				t.Fatalf("reported outcomes = %v", reported)
			}
		})
	}
}

func TestStartupAdmissionAndDrainHandleEmptyRuntime(t *testing.T) {
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(nil, ReloadDeps{}, nil); err == nil {
		t.Fatal("AdmitStartup accepted nil candidate")
	}
	if _, err := runtime.AdmitStartup(&config.Config{}, ReloadDeps{}, nil); err == nil {
		t.Fatal("AdmitStartup accepted missing client/clock")
	}
	runtime.Drain(ReloadDeps{})
	if runtime.Current() != nil {
		t.Fatal("draining an empty runtime published an assembly")
	}
}

func TestRefreshRunPassSkipsMissingCurrentConfiguration(t *testing.T) {
	r := NewRefresher(NewRuntime(), func() *config.Config { return nil }, RefreshDeps{}, RefresherOptions{})
	r.runPass()
	if r.Passes() != 0 {
		t.Fatalf("passes without current configuration = %d", r.Passes())
	}
}

func TestBuildModeStringNamesAdmissionModes(t *testing.T) {
	for mode, want := range map[buildMode]string{buildReload: "reload", buildRefresh: "refresh", buildStartup: "startup"} {
		if got := mode.String(); got != want {
			t.Errorf("mode %d string = %q, want %q", mode, got, want)
		}
	}
}

func TestToolSurfaceValidationAndSafeErrorVocabulary(t *testing.T) {
	if _, err := NewToolSurface(nil, ToolSurfaceConfig{Model: search.ModelIdentity{Dimensions: 4}}); err == nil {
		t.Fatal("tool surface accepted nil runtime")
	}
	if _, err := NewToolSurface(NewRuntime(), ToolSurfaceConfig{}); err == nil {
		t.Fatal("tool surface accepted zero embedding dimensions")
	}
	surface := &ToolSurface{runtime: NewRuntime()}
	if err := surface.Register(nil); err == nil {
		t.Fatal("tool surface registered on nil MCP server")
	}
	request := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte("{\"query\":\"read\"}")}}
	result, err := surface.searchTools(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.StructuredContent.(map[string]any)["code"]; got != "backend_unavailable" {
		t.Fatalf("search without catalog code = %v", got)
	}
	bad, err := surface.describeTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte("{")}})
	if err != nil {
		t.Fatal(err)
	}
	if got := bad.StructuredContent.(map[string]any)["code"]; got != "invalid_arguments" {
		t.Fatalf("invalid describe code = %v", got)
	}
}

func TestDispatchMessagesRemainFiniteAndPayloadFree(t *testing.T) {
	for code, want := range map[string]string{
		codeCatalogChanged:       "the catalog revision changed",
		codeUnknownTool:          "no such tool in the published catalog",
		"unsupported_capability": "the upstream requested an unsupported interaction",
		"backend_auth_failed":    "the upstream call did not complete",
		"unrecognized":           "the upstream call did not complete",
	} {
		if got := dispatchMessage(code); got != want {
			t.Errorf("message for %q = %q, want %q", code, got, want)
		}
	}
	result := failureResult(errors.New("private upstream detail"))
	payload := result.StructuredContent.(map[string]any)
	if payload["code"] != codeInternalError || strings.Contains(payload["message"].(string), "private upstream detail") {
		t.Fatalf("untyped failure leaked detail: %v", payload)
	}
}

func TestPinnedNamesSkipsUnresolvedPinBindings(t *testing.T) {
	assembly := &Assembly{pins: []core.ResolvedPin{{}}}
	if got := assembly.PinnedNames(); len(got) != 0 {
		t.Fatalf("unresolved pins became public names: %v", got)
	}
}

func TestLoopWatchExitsWithoutSignalSource(t *testing.T) {
	loop := &Loop{}
	done := make(chan struct{})
	go func() {
		loop.watch(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch did not exit when signal source is absent")
	}
}

func TestToolSurfaceRejectsCallsWithoutPublishedGeneration(t *testing.T) {
	surface, err := NewToolSurface(NewRuntime(), ToolSurfaceConfig{Model: search.ModelIdentity{Dimensions: 4}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(arguments string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(arguments)}}
	}
	checks := []struct {
		name string
		call func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error)
		args string
	}{
		{name: "describe", call: surface.describeTool, args: "{\"tool_name\":\"alpha.read\",\"catalog_revision\":\"rev\"}"},
		{name: "call", call: surface.callTool, args: "{\"tool_name\":\"alpha.read\",\"catalog_revision\":\"rev\",\"arguments\":{}}"},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			result, err := check.call(context.Background(), request(check.args))
			if err != nil {
				t.Fatal(err)
			}
			payload, ok := result.StructuredContent.(map[string]any)
			if !ok || payload["code"] != codeBackendUnavailable {
				t.Fatalf("unpublished call response = %#v", result.StructuredContent)
			}
		})
	}
}
func TestToolPayloadDecodingBoundaries(t *testing.T) {
	if got := rawArguments(nil); got != nil {
		t.Fatalf("nil request arguments = %q", got)
	}
	if got := rawArguments(&mcp.CallToolRequest{}); got != nil {
		t.Fatalf("nil params arguments = %q", got)
	}
	if err := decodeStrict(nil, &struct{}{}); err == nil {
		t.Fatal("empty strict input was accepted")
	}
	var target struct{}
	if err := decodeStrict([]byte("{\"unknown\":true}"), &target); err == nil {
		t.Fatal("unknown strict field was accepted")
	}
	if got := rawValue(nil); got != nil {
		t.Fatalf("empty raw value = %#v", got)
	}
	if got := rawValue([]byte("not-json")); got != nil {
		t.Fatalf("malformed raw value = %#v", got)
	}
	if got := decodeUpstreamResult(nil); len(got.Content) != 0 || got.IsError {
		t.Fatalf("empty upstream result = %#v", got)
	}
	if got := decodeUpstreamResult([]byte("not-json")); len(got.Content) != 0 || got.IsError {
		t.Fatalf("malformed upstream result = %#v", got)
	}
	if got := timestamp(time.Time{}); got != nil {
		t.Fatalf("zero timestamp = %#v", got)
	}
	if got := timestamp(time.Date(2025, 3, 4, 5, 6, 7, 0, time.FixedZone("east", 2*60*60))); got != "2025-03-04T03:06:07Z" {
		t.Fatalf("UTC timestamp = %#v", got)
	}
}
func TestSearchToolsRejectsInvalidAndUnpublishedRequests(t *testing.T) {
	request := func(arguments string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(arguments)}}
	}
	empty, err := NewToolSurface(NewRuntime(), ToolSurfaceConfig{Model: search.ModelIdentity{Dimensions: 4}, Search: search.Config{MaxQueryLength: 20}})
	if err != nil {
		t.Fatal(err)
	}
	invalid, err := empty.searchTools(context.Background(), request("not-json"))
	if err != nil {
		t.Fatal(err)
	}
	if invalid.StructuredContent.(map[string]any)["code"] != search.CodeInvalidArguments {
		t.Fatalf("invalid search request = %#v", invalid.StructuredContent)
	}
	wrongType, err := empty.searchTools(context.Background(), request(`{"query":"term","include_servers":"true"}`))
	if err != nil {
		t.Fatal(err)
	}
	if wrongType.StructuredContent.(map[string]any)["code"] != search.CodeInvalidArguments {
		t.Fatalf("wrong-type include_servers = %#v; want invalid_arguments", wrongType.StructuredContent)
	}
	unpublished, err := empty.searchTools(context.Background(), request("{\"query\":\"term\"}"))
	if err != nil {
		t.Fatal(err)
	}
	if unpublished.StructuredContent.(map[string]any)["code"] != codeBackendUnavailable {
		t.Fatalf("unpublished search response = %#v", unpublished.StructuredContent)
	}

	client := &toolEdgeClient{}
	surface, _ := newToolEdgeSurface(t, client)
	surface.cfg.Search = search.Config{MaxQueryLength: 20, TopKMax: -1}
	failedIndex, err := surface.searchTools(context.Background(), request("{\"query\":\"term\"}"))
	if err != nil {
		t.Fatal(err)
	}
	if failedIndex.StructuredContent.(map[string]any)["code"] == "" {
		t.Fatalf("searcher failure was not represented: %#v", failedIndex.StructuredContent)
	}
}
func TestInboundUnauthorizedLogClassifiesAuthFailure(t *testing.T) {
	var logs bytes.Buffer
	handler := NewInboundHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unauthorized request reached handler") }), [][32]byte{sha256.Sum256([]byte("token"))}, InboundOptions{Logger: observe.NewLogger(&logs, &logs)})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(logs.String(), `"stage":"client_auth"`) {
		t.Fatalf("unauthorized audit event missing client_auth stage: %s", logs.String())
	}
	if strings.Contains(logs.String(), "backend_auth_failed") {
		t.Fatalf("unauthorized audit event falsely contained backend_auth_failed: %s", logs.String())
	}
}

func TestInboundSessionReaperThrottlesSmallSweeps(t *testing.T) {
	base := time.Date(2025, 4, 5, 6, 7, 8, 0, time.UTC)
	handler := NewInboundHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil, InboundOptions{SessionIdle: time.Second})
	handler.sessions["expired"] = sessionRecord{lastSeen: base.Add(-2 * time.Second)}
	handler.lastSweep = base.Add(-time.Millisecond)
	handler.mu.Lock()
	handler.reapExpiredLocked(base)
	_, stillTracked := handler.sessions["expired"]
	handler.mu.Unlock()
	if !stillTracked {
		t.Fatal("recent small sweep unexpectedly reaped session")
	}
	handler.mu.Lock()
	handler.reapExpiredLocked(base.Add(time.Second))
	_, stillTracked = handler.sessions["expired"]
	handler.mu.Unlock()
	if stillTracked {
		t.Fatal("expired session survived next sweep")
	}
}

func TestDescribeToolReturnsStoredOutputSchemaAndUnknownTool(t *testing.T) {
	upstream := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, upstream)
	server := NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	const token = "client-token"
	inbound := NewInboundHandler(
		NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	session := connectProgressiveDiscoveryClient(t, httpServer, token)
	request := func(name string) *mcp.CallToolParams {
		return &mcp.CallToolParams{
			Name:      "describe_tool",
			Arguments: json.RawMessage(fmt.Sprintf("{\"tool_name\":%q,\"catalog_revision\":%q}", name, assembly.CatalogRevision())),
		}
	}
	read := core.PublicName("alpha", "read")
	described, err := session.CallTool(context.Background(), request(read))
	if err != nil {
		t.Fatal(err)
	}
	payload := described.StructuredContent.(map[string]any)
	if schema, ok := payload["output_schema"].(map[string]any); !ok || schema["type"] != "object" {
		t.Fatalf("output schema = %#v", payload["output_schema"])
	}
	unknown, err := session.CallTool(context.Background(), request("missing"))
	if err != nil {
		t.Fatal(err)
	}
	if got := unknown.StructuredContent.(map[string]any)["code"]; got != codeUnknownTool {
		t.Fatalf("unknown describe code = %#v", got)
	}
	if upstream.calls != 0 {
		t.Fatalf("upstream calls = %d, want 0", upstream.calls)
	}
}

func TestServerDefinitionsWithoutPreviousCatalogReturnsEmpty(t *testing.T) {
	if got := serverDefinitions(nil, "alpha"); len(got) != 0 {
		t.Fatalf("definitions without previous generation = %#v", got)
	}
}

func TestErrorPayloadNamesTargetTool(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	call := func(body string) *mcp.CallToolResult {
		t.Helper()
		result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	describe := func(body string) *mcp.CallToolResult {
		t.Helper()
		result, err := surface.describeTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	name := core.PublicName("alpha", "read")
	unknown := call(`{"tool_name":"missing","catalog_revision":"` + assembly.CatalogRevision() + `"}`)
	unknownPayload := unknown.StructuredContent.(map[string]any)
	if unknownPayload["tool_name"] != "missing" || unknownPayload["server"] != nil {
		t.Fatalf("unknown-tool attribution = %#v", unknownPayload)
	}
	malformed := call(`{"tool_name":"` + name + `","unexpected":true}`)
	malformedPayload := malformed.StructuredContent.(map[string]any)
	if malformedPayload["tool_name"] != name {
		t.Fatalf("shape-invalid attribution = %#v", malformedPayload)
	}
	missing := call(`{"arguments":{"limit":1}}`)
	if payload := missing.StructuredContent.(map[string]any); len(payload) != 5 || payload["lookup_miss"] != "unparseable_name" || payload["tool_name"] != nil {
		t.Fatalf("missing-name payload = %#v, want five keys with unparseable_name and no tool_name", payload)
	}
	describeUnknown := describe(`{"tool_name":"missing","catalog_revision":"` + assembly.CatalogRevision() + `"}`)
	if payload := describeUnknown.StructuredContent.(map[string]any); payload["tool_name"] != "missing" || payload["server"] != nil {
		t.Fatalf("unknown describe attribution = %#v", payload)
	}
	describeMalformed := describe(`{"tool_name":"` + name + `","unexpected":true}`)
	if payload := describeMalformed.StructuredContent.(map[string]any); payload["tool_name"] != name || payload["server"] != nil {
		t.Fatalf("shape-invalid describe attribution = %#v", payload)
	}
	noGenerationSurface, err := NewToolSurface(NewRuntime(), ToolSurfaceConfig{Model: search.ModelIdentity{Provider: "test", Model: "embed", Dimensions: 4, FormatVersion: "v1"}})
	if err != nil {
		t.Fatal(err)
	}
	var noGenerationLogs bytes.Buffer
	noGenerationSurface.logger = observe.NewLogger(&noGenerationLogs, &noGenerationLogs)
	noGenerationBody := `{"tool_name":"requested-before-generation","arguments":{}}`
	noGenerationCall, err := noGenerationSurface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(noGenerationBody)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := noGenerationCall.StructuredContent.(map[string]any); payload["tool_name"] != "requested-before-generation" || payload["server"] != nil {
		t.Fatalf("no-generation call attribution = %#v", payload)
	}
	if !strings.Contains(noGenerationLogs.String(), `"event":"mcp_complete"`) || !strings.Contains(noGenerationLogs.String(), `"tool":"requested-before-generation"`) {
		t.Fatalf("no-generation admission log omitted the decoded tool: %s", noGenerationLogs.String())
	}
	noGenerationLogs.Reset()
	noGenerationDescribe, err := noGenerationSurface.describeTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(`{"tool_name":"requested-before-generation"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := noGenerationDescribe.StructuredContent.(map[string]any); payload["tool_name"] != "requested-before-generation" || payload["server"] != nil {
		t.Fatalf("no-generation describe attribution = %#v", payload)
	}
	if strings.Contains(noGenerationLogs.String(), `"event":"mcp_complete"`) {
		t.Fatalf("payload-only no-generation describe emitted mcp_complete: %s", noGenerationLogs.String())
	}
	searchInvalid, err := surface.searchTools(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(`{"query":"q","top_k":0}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := searchInvalid.StructuredContent.(map[string]any); len(payload) != 4 {
		t.Fatalf("unattributed search failure keys = %#v", payload)
	}
	exposeMalformed, err := surface.exposeTools(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(`{"tool_names":[],"unexpected":true}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := exposeMalformed.StructuredContent.(map[string]any); len(payload) != 4 {
		t.Fatalf("unattributed expose shape failure keys = %#v", payload)
	}
	t.Run("projection-result rejection", func(t *testing.T) {
		previousAllowlist := projectionAllowlist
		projectionAllowlist = append(append([]projectionEntry(nil), projectionAllowlist...), projectionEntry{Server: "alpha", Tool: "EndpointList", DefaultFields: []string{"Id", "Name", "Type"}})
		t.Cleanup(func() { projectionAllowlist = previousAllowlist })
		projectionClient := &toolEdgeClient{rawResult: json.RawMessage(`{"content":[{"type":"text","text":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"}],"structuredContent":{"result":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"},"isError":false}`)}
		projectionSurface, projectionAssembly := newToolEdgeSurface(t, projectionClient, core.ToolDefinition{RawName: "EndpointList", InputSchema: []byte(`{"type":"object"}`)})
		var projectionLogs bytes.Buffer
		projectionSurface.logger = observe.NewLogger(&projectionLogs, &projectionLogs)
		projectionName := core.PublicName("alpha", "EndpointList")
		body := `{"tool_name":"` + projectionName + `","catalog_revision":"` + projectionAssembly.CatalogRevision() + `","arguments":{},"projection":{"fields":["missing"]}}`
		result, err := projectionSurface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		payload := result.StructuredContent.(map[string]any)
		if !result.IsError || payload["tool_name"] != projectionName || payload["server"] != "alpha" || payload["execution_state"] != "executed" {
			t.Fatalf("projection-result rejection attribution = %#v", payload)
		}
		if _, exists := payload["property_path"]; exists {
			t.Fatalf("projection-result rejection has property_path: %#v", payload)
		}
		if projectionClient.calls != 1 {
			t.Fatalf("projection-result rejection upstream calls = %d, want one", projectionClient.calls)
		}
		if strings.Contains(projectionLogs.String(), `"event":"mcp_complete"`) {
			t.Fatalf("payload-only projection rejection emitted mcp_complete: %s", projectionLogs.String())
		}
	})
	server := NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	const token = "client-token"
	inbound := NewInboundHandler(NewStreamableHandler(server), [][32]byte{sha256.Sum256([]byte(token))}, InboundOptions{ToolSurface: surface})
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	session := connectProgressiveDiscoveryClient(t, httpServer, token)
	expose, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "expose_tools",
		Arguments: json.RawMessage(fmt.Sprintf(`{"tool_names":[%q,%q],"catalog_revision":%q}`, name, "missing", assembly.CatalogRevision())),
	})
	if err != nil {
		t.Fatal(err)
	}
	exposePayload := expose.StructuredContent.(map[string]any)
	if !expose.IsError || exposePayload["tool_name"] != "missing" || exposePayload["server"] != nil || len(exposePayload) != 5 {
		t.Fatalf("unknown exposed-tool attribution = %#v", exposePayload)
	}
	emptyExpose, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "expose_tools",
		Arguments: json.RawMessage(fmt.Sprintf(`{"tool_names":[],"catalog_revision":%q}`, assembly.CatalogRevision())),
	})
	if err != nil {
		t.Fatal(err)
	}
	if payload := emptyExpose.StructuredContent.(map[string]any); !emptyExpose.IsError || len(payload) != 4 {
		t.Fatalf("unattributed empty expose payload = %#v", payload)
	}
}

func TestLookupMissClassification(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	call := func(body string) *mcp.CallToolResult {
		t.Helper()
		result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	callNamed := func(name string) *mcp.CallToolResult {
		t.Helper()
		return call(fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":{}}`, name, assembly.CatalogRevision()))
	}

	server := NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	const token = "client-token"
	inbound := NewInboundHandler(NewStreamableHandler(server), [][32]byte{sha256.Sum256([]byte(token))}, InboundOptions{ToolSurface: surface})
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	session := connectProgressiveDiscoveryClient(t, httpServer, token)
	expose := func(name string) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "expose_tools",
			Arguments: json.RawMessage(fmt.Sprintf(`{"tool_names":[%q],"catalog_revision":%q}`, name, assembly.CatalogRevision())),
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	describeBody := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q}`, "alpa__read", assembly.CatalogRevision())
	described, err := surface.describeTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(describeBody)}})
	if err != nil {
		t.Fatal(err)
	}
	const segmentBudget = 128
	longAtBudget := strings.Repeat("x", segmentBudget) + "__read"
	longOverBudget := strings.Repeat("x", segmentBudget+1) + "__read"
	cases := []struct {
		name, lookupMiss, missSegment, toolName string
		result                                  *mcp.CallToolResult
		keys                                    []string
	}{
		{name: "call unknown server", lookupMiss: "unknown_server", missSegment: "alpa", toolName: "alpa__read", result: callNamed("alpa__read"), keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss", "miss_segment"}},
		{name: "call unknown tool", lookupMiss: "unknown_tool", toolName: "alpha__not_registered", result: callNamed("alpha__not_registered"), keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss"}},
		{name: "public hash is unparseable", lookupMiss: "unparseable_name", toolName: core.PublicName("alpha", "missing"), result: callNamed(core.PublicName("alpha", "missing")), keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss"}},
		{name: "empty name is unparseable", lookupMiss: "unparseable_name", result: call(`{"arguments":{"limit":1}}`), keys: []string{"code", "message", "retryable", "execution_state", "lookup_miss"}},
		{name: "describe unknown server", lookupMiss: "unknown_server", missSegment: "alpa", toolName: "alpa__read", result: described, keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss", "miss_segment"}},
		{name: "expose unknown server", lookupMiss: "unknown_server", missSegment: "alpa", toolName: "alpa__read", result: expose("alpa__read"), keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss", "miss_segment"}},
		{name: "expose unknown tool", lookupMiss: "unknown_tool", toolName: "alpha__not_registered", result: expose("alpha__not_registered"), keys: []string{"code", "message", "retryable", "execution_state", "tool_name", "lookup_miss"}},
		{name: "miss segment at byte budget", lookupMiss: "unknown_server", missSegment: strings.Repeat("x", segmentBudget), result: callNamed(longAtBudget), keys: []string{"code", "message", "retryable", "execution_state", "lookup_miss", "miss_segment"}},
		{name: "miss segment over byte budget", lookupMiss: "unknown_server", result: callNamed(longOverBudget), keys: []string{"code", "message", "retryable", "execution_state", "lookup_miss"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := assertFailureTextMatchesStructured(t, tc.result)
			if !tc.result.IsError || payload["code"] != codeUnknownTool || payload["message"] != "no such tool in the published catalog" || payload["retryable"] != false || payload["execution_state"] != core.ExecutionNotStarted {
				t.Fatalf("lookup miss compatibility fields = isError:%v payload:%#v", tc.result.IsError, payload)
			}
			if len(payload) != len(tc.keys) {
				t.Fatalf("lookup miss payload keys = %#v, want %v", payload, tc.keys)
			}
			for _, key := range tc.keys {
				if _, exists := payload[key]; !exists {
					t.Fatalf("lookup miss payload omitted %q: %#v", key, payload)
				}
			}
			if payload["lookup_miss"] != tc.lookupMiss {
				t.Fatalf("lookup_miss = %#v, want %q", payload["lookup_miss"], tc.lookupMiss)
			}
			if tc.missSegment == "" {
				if _, exists := payload["miss_segment"]; exists {
					t.Fatalf("unexpected miss_segment: %#v", payload)
				}
			} else if payload["miss_segment"] != tc.missSegment {
				t.Fatalf("miss_segment = %#v, want %q", payload["miss_segment"], tc.missSegment)
			}
			if tc.toolName == "" {
				if _, exists := payload["tool_name"]; exists {
					t.Fatalf("unexpected tool_name: %#v", payload)
				}
			} else if payload["tool_name"] != tc.toolName {
				t.Fatalf("tool_name = %#v, want %q", payload["tool_name"], tc.toolName)
			}
			if _, exists := payload["server"]; exists {
				t.Fatalf("lookup miss claimed an owning server: %#v", payload)
			}
		})
	}

	// Configured-server awareness (D-B): a configured server with zero
	// published tools whose catalog status is not none is absent-configured.
	classifyCases := []struct {
		name, status, toolName, wantKind, wantSegment string
		configured, withBinding                       bool
	}{
		{name: "configured stale zero tools", status: storage.StatusStale, toolName: "gamma__read", wantKind: "upstream_unavailable", wantSegment: "gamma", configured: true},
		{name: "configured fresh zero tools", status: storage.StatusFresh, toolName: "gamma__read", wantKind: "upstream_unavailable", wantSegment: "gamma", configured: true},
		{name: "configured none zero tools", status: storage.StatusNone, toolName: "gamma__read", wantKind: "unknown_server", wantSegment: "gamma", configured: true},
		{name: "unconfigured zero tools", toolName: "gamma__read", wantKind: "unknown_server", wantSegment: "gamma"},
		{name: "configured with bindings", status: storage.StatusStale, toolName: "gamma__missing", wantKind: "unknown_tool", configured: true, withBinding: true},
	}
	for _, tc := range classifyCases {
		t.Run(tc.name, func(t *testing.T) {
			bridge := core.NewBridge()
			if tc.withBinding {
				if err := bridge.Register("gamma", "https://gamma.invalid/mcp", []core.ToolDefinition{{RawName: "read", InputSchema: json.RawMessage(`{"type":"object"}`)}}); err != nil {
					t.Fatalf("Register: %v", err)
				}
			}
			fabricated := &Assembly{catalog: bridge}
			if tc.configured {
				fabricated.servers = map[string]ServerRuntime{"gamma": {ID: "gamma"}}
				fabricated.snapshot = &storage.Snapshot{Servers: []storage.Server{{ServerID: "gamma", CatalogStatus: tc.status}}}
			}
			kind, segment := classifyLookupMiss(fabricated, tc.toolName)
			if kind != tc.wantKind || segment != tc.wantSegment {
				t.Fatalf("classifyLookupMiss(%q) = %q/%q, want %q/%q", tc.toolName, kind, segment, tc.wantKind, tc.wantSegment)
			}
			if tc.wantKind == "upstream_unavailable" && len(kind) != 20 {
				t.Fatalf("upstream_unavailable kind = %q (%d bytes), want 20 bytes", kind, len(kind))
			}
		})
	}

	shapeRejected := expose("missing")
	payload := assertFailureTextMatchesStructured(t, shapeRejected)
	if !shapeRejected.IsError || payload["code"] != search.CodeInvalidArguments || payload["message"] != "tool_names must contain between 1 and 8 unique public tool names" || payload["tool_name"] != "missing" || payload["retryable"] != false || payload["execution_state"] != core.ExecutionNotStarted || len(payload) != 5 {
		t.Fatalf("expose shape rejection = isError:%v payload:%#v", shapeRejected.IsError, payload)
	}
	if _, exists := payload["lookup_miss"]; exists {
		t.Fatalf("expose shape rejection was classified as a lookup miss: %#v", payload)
	}
	if client.calls != 0 {
		t.Fatalf("lookup misses made %d upstream calls, want 0", client.calls)
	}
}

func TestAttributionBaselinePreserved(t *testing.T) {
	cases := []struct {
		name, schema, arguments, propertyPath string
	}{
		{name: "multiple offenders", schema: `{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}`, arguments: `{"a":"bad","b":"bad"}`},
		{name: "root reference pointer", schema: `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`, arguments: `{"x":{},"z":1}`, propertyPath: "/x/z"},
		{name: "one required property", schema: `{"type":"object","required":["needed"]}`, arguments: `{}`, propertyPath: "/needed"},
		{name: "multiple required properties", schema: `{"type":"object","required":["a","z"]}`, arguments: `{}`},
		{name: "2020 reference sibling multiple offenders", schema: `{"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, arguments: `{"a":"bad","z":"bad"}`},
	}
	client := &toolEdgeClient{}
	definitions := make([]core.ToolDefinition, 0, len(cases))
	for i, tc := range cases {
		definitions = append(definitions, core.ToolDefinition{RawName: fmt.Sprintf("baseline_%d", i), InputSchema: []byte(tc.schema)})
	}
	surface, assembly := newToolEdgeSurface(t, client, definitions...)
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name := core.PublicName("alpha", fmt.Sprintf("baseline_%d", i))
			body := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":%s}`, name, assembly.CatalogRevision(), tc.arguments)
			result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
			if err != nil {
				t.Fatal(err)
			}
			payload := assertFailureTextMatchesStructured(t, result)
			if !result.IsError || payload["code"] != search.CodeInvalidArguments || payload["message"] != "arguments do not satisfy the tool's stored input schema" || payload["tool_name"] != name || payload["server"] != "alpha" || payload["retryable"] != false || payload["execution_state"] != core.ExecutionNotStarted {
				t.Fatalf("baseline argument rejection = isError:%v payload:%#v", result.IsError, payload)
			}
			if tc.propertyPath == "" {
				if _, exists := payload["property_path"]; exists {
					t.Fatalf("unowned rejection has property_path: %#v", payload)
				}
			} else if payload["property_path"] != tc.propertyPath {
				t.Fatalf("property_path = %#v, want %q", payload["property_path"], tc.propertyPath)
			}
			if _, exists := payload["lookup_miss"]; exists {
				t.Fatalf("ordinary argument rejection has lookup_miss: %#v", payload)
			}
		})
	}
	if client.calls != 0 {
		t.Fatalf("argument rejections made %d upstream calls, want 0", client.calls)
	}

	t.Run("four key retrieval failure", func(t *testing.T) {
		store, _, _, _ := newDeliveryOracle(t)
		result := retrieveForOracle(t, &ToolSurface{results: store}, `{"handle":"`+strings.Repeat("A", 43)+`"}`)
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": "invalid_handle", "message": "result handle is invalid", "retryable": false, "execution_state": core.ExecutionUnknown}
		if !result.IsError || !reflect.DeepEqual(payload, want) {
			t.Fatalf("invalid-handle failure = isError:%v payload:%#v, want %#v", result.IsError, payload, want)
		}
	})
	t.Run("four key delivery failure", func(t *testing.T) {
		store, owner, resolve, bounds := newDeliveryOracle(t)
		bounds.PreviewCeilingBytes = 0
		store.bounds = bounds
		attribution := errorAttribution{toolName: "alpha__read", server: "alpha"}
		input := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 2048)}}}
		result := deliverBoundedResultWithIdentity(store, input, owner, resolve, "", nil, attribution, emptyContract())
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": codeInternalError, "message": "the bridge could not render the bounded tool result", "retryable": false, "execution_state": core.ExecutionUnknown, "tool_name": attribution.toolName, "server": attribution.server}
		if !result.IsError || !reflect.DeepEqual(payload, want) {
			t.Fatalf("delivery guard = isError:%v payload:%#v, want %#v", result.IsError, payload, want)
		}
	})

	var logs bytes.Buffer
	surface.logger = observe.NewLogger(&logs, &logs)
	server := NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	const token = "client-token"
	inbound := NewInboundHandler(NewStreamableHandler(server), [][32]byte{sha256.Sum256([]byte(token))}, InboundOptions{ToolSurface: surface})
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	session := connectProgressiveDiscoveryClient(t, httpServer, token)
	logs.Reset()
	missBody := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":{}}`, "alpa__read", assembly.CatalogRevision())
	if _, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(missBody)}}); err != nil {
		t.Fatal(err)
	}
	records := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(records) != 1 || !strings.Contains(records[0], `"event":"mcp_complete"`) || !strings.Contains(records[0], `"level":"warn"`) || strings.Contains(records[0], "lookup_miss") || strings.Contains(records[0], "miss_segment") {
		t.Fatalf("lookup-miss log records = %q, want one mcp_complete warn without classification fields", logs.String())
	}
	logs.Reset()
	describeBody := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q}`, "alpa__read", assembly.CatalogRevision())
	if _, err := surface.describeTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(describeBody)}}); err != nil {
		t.Fatal(err)
	}
	if logs.Len() != 0 {
		t.Fatalf("describe miss emitted records: %s", logs.String())
	}

	expose := func(names []string) *mcp.CallToolResult {
		t.Helper()
		args, err := json.Marshal(map[string]any{"tool_names": names, "catalog_revision": assembly.CatalogRevision()})
		if err != nil {
			t.Fatal(err)
		}
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "expose_tools", Arguments: json.RawMessage(args)})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	t.Run("expose miss log stays unclassified", func(t *testing.T) {
		result := expose([]string{"alpa__read"})
		if !result.IsError {
			t.Fatalf("expose miss result = %#v, want error", result)
		}
		records := strings.Split(strings.TrimSpace(logs.String()), "\n")
		if len(records) != 1 || !strings.Contains(records[0], `"event":"mcp_complete"`) || !strings.Contains(records[0], `"level":"warn"`) || strings.Contains(records[0], "lookup_miss") || strings.Contains(records[0], "miss_segment") {
			t.Fatalf("expose miss log records = %q, want one mcp_complete warn without classification fields", logs.String())
		}
		logs.Reset()
	})
	t.Run("empty expose keeps four keys", func(t *testing.T) {
		result := expose([]string{})
		if !result.IsError {
			t.Fatalf("empty expose result = %#v, want error", result)
		}
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": search.CodeInvalidArguments, "message": "tool_names must contain between 1 and 8 unique public tool names", "retryable": false, "execution_state": core.ExecutionNotStarted}
		if !reflect.DeepEqual(payload, want) {
			t.Fatalf("empty expose payload = %#v, want %#v", payload, want)
		}
	})
	t.Run("expose shape rejection stays unclassified", func(t *testing.T) {
		result := expose([]string{"missing"})
		if !result.IsError {
			t.Fatalf("shape rejection result = %#v, want error", result)
		}
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": search.CodeInvalidArguments, "message": "tool_names must contain between 1 and 8 unique public tool names", "retryable": false, "execution_state": core.ExecutionNotStarted, "tool_name": "missing"}
		if !reflect.DeepEqual(payload, want) {
			t.Fatalf("expose shape-rejection payload = %#v, want %#v", payload, want)
		}
	})
}

func TestArgumentFailureNamesOffendingPropertyPath(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	name := core.PublicName("alpha", "read")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":0}}`
	result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.StructuredContent.(map[string]any)
	if payload["property_path"] != "/limit" || payload["tool_name"] != name || payload["server"] != "alpha" {
		t.Fatalf("argument failure attribution = %#v", payload)
	}
}

func TestFailuresCarryOwningServer(t *testing.T) {
	client := &toolEdgeClient{outcome: &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "backend_busy", ExecutionState: core.ExecutionUnknown}}}
	surface, assembly := newToolEdgeSurface(t, client)
	name := core.PublicName("alpha", "read")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":1}}`
	result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.StructuredContent.(map[string]any)
	if payload["tool_name"] != name || payload["server"] != "alpha" {
		t.Fatalf("dispatch failure attribution = %#v", payload)
	}
	serverRuntime := assembly.servers["alpha"]
	serverRuntime.available = false
	assembly.servers["alpha"] = serverRuntime
	callsBefore := client.calls
	unavailable, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := unavailable.StructuredContent.(map[string]any); payload["tool_name"] != name || payload["server"] != "alpha" || client.calls != callsBefore {
		t.Fatalf("unavailable server attribution/calls = %#v/%d", payload, client.calls-callsBefore)
	}
	serverRuntime.available = true
	assembly.servers["alpha"] = serverRuntime

	brokenName := core.PublicName("alpha", "broken")
	unsupported, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(`{"tool_name":"` + brokenName + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{}}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if payload := unsupported.StructuredContent.(map[string]any); payload["tool_name"] != brokenName || payload["server"] != "alpha" {
		t.Fatalf("unsupported schema attribution = %#v", payload)
	}
}

func assertFailureTextMatchesStructured(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	if result == nil {
		t.Fatal("failure result is nil")
	}
	if len(result.Content) != 1 {
		t.Fatalf("failure result content blocks = %d, want one", len(result.Content))
	}
	content, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("failure result content type = %T, want *mcp.TextContent", result.Content[0])
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("failure structured content type = %T, want object", result.StructuredContent)
	}
	var textPayload map[string]any
	if err := json.Unmarshal([]byte(content.Text), &textPayload); err != nil {
		t.Fatalf("failure text is not a JSON object: %q: %v", content.Text, err)
	}
	if !reflect.DeepEqual(textPayload, payload) {
		t.Fatalf("failure text object = %#v, want structured content %#v", textPayload, payload)
	}
	return payload
}

func TestFailureTextCarriesTheAttributionObject(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	call := func(name, arguments string) *mcp.CallToolResult {
		t.Helper()
		body := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":%s}`, name, assembly.CatalogRevision(), arguments)
		result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	unknownName := core.PublicName("alpha", "not_registered")
	server := NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}
	const token = "client-token"
	inbound := NewInboundHandler(NewStreamableHandler(server), [][32]byte{sha256.Sum256([]byte(token))}, InboundOptions{ToolSurface: surface})
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	session := connectProgressiveDiscoveryClient(t, httpServer, token)
	describeRequest := &mcp.CallToolParams{Name: "describe_tool", Arguments: json.RawMessage(fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q}`, unknownName, assembly.CatalogRevision()))}
	described, err := session.CallTool(context.Background(), describeRequest)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, code, message, executionState, propertyPath string
		result                                            *mcp.CallToolResult
	}{
		{name: "call_tool unknown tool", code: codeUnknownTool, message: dispatchMessage(codeUnknownTool), executionState: core.ExecutionNotStarted, result: call(unknownName, `{}`)},
		{name: "invalid arguments", code: search.CodeInvalidArguments, message: "arguments do not satisfy the tool's stored input schema", executionState: core.ExecutionNotStarted, propertyPath: "/limit", result: call(core.PublicName("alpha", "read"), `{"limit":0}`)},
		{name: "describe_tool unknown tool", code: codeUnknownTool, message: dispatchMessage(codeUnknownTool), executionState: core.ExecutionNotStarted, result: described},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := assertFailureTextMatchesStructured(t, tc.result)
			if !tc.result.IsError || payload["code"] != tc.code || payload["message"] != tc.message || payload["execution_state"] != tc.executionState {
				t.Fatalf("failure compatibility fields = isError:%v payload:%#v", tc.result.IsError, payload)
			}
			if tc.propertyPath != "" && payload["property_path"] != tc.propertyPath {
				t.Fatalf("property_path = %#v, want %q", payload["property_path"], tc.propertyPath)
			}
		})
	}
}

func TestFourKeyFailuresKeepFourKeysWithObjectText(t *testing.T) {
	t.Run("retrieve_result invalid handle", func(t *testing.T) {
		store, _, _, _ := newDeliveryOracle(t)
		result := retrieveForOracle(t, &ToolSurface{results: store}, `{"handle":"`+strings.Repeat("A", 43)+`"}`)
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": "invalid_handle", "message": "result handle is invalid", "retryable": false, "execution_state": core.ExecutionUnknown}
		if !result.IsError || !reflect.DeepEqual(payload, want) {
			t.Fatalf("invalid-handle failure = isError:%v payload:%#v, want %#v", result.IsError, payload, want)
		}
	})
	t.Run("search_tools decode failure", func(t *testing.T) {
		surface, _ := newToolEdgeSurface(t, &toolEdgeClient{})
		result, err := surface.searchTools(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte("{")}})
		if err != nil {
			t.Fatal(err)
		}
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": search.CodeInvalidArguments, "message": "arguments are not a valid search request", "retryable": false, "execution_state": core.ExecutionNotStarted}
		if !result.IsError || !reflect.DeepEqual(payload, want) {
			t.Fatalf("search decode failure = isError:%v payload:%#v, want %#v", result.IsError, payload, want)
		}
	})
	t.Run("attributed delivery guard", func(t *testing.T) {
		store, owner, resolve, bounds := newDeliveryOracle(t)
		bounds.PreviewCeilingBytes = 0
		store.bounds = bounds
		attribution := errorAttribution{toolName: "alpha__read", server: "alpha"}
		input := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 2048)}}}
		result := deliverBoundedResultWithIdentity(store, input, owner, resolve, "", nil, attribution, emptyContract())
		payload := assertFailureTextMatchesStructured(t, result)
		want := map[string]any{"code": codeInternalError, "message": "the bridge could not render the bounded tool result", "retryable": false, "execution_state": core.ExecutionUnknown, "tool_name": attribution.toolName, "server": attribution.server}
		if !result.IsError || !reflect.DeepEqual(payload, want) {
			t.Fatalf("attributed delivery guard = isError:%v payload:%#v, want %#v", result.IsError, payload, want)
		}
	})
}

func TestSuccessResultTextRenderingUnchanged(t *testing.T) {
	const upstreamText = "upstream result remains verbatim"
	client := &toolEdgeClient{rawResult: json.RawMessage(`{"content":[{"type":"text","text":"upstream result remains verbatim"}],"structuredContent":{"source":"upstream"}}`)}
	surface, assembly := newToolEdgeSurface(t, client)
	name := core.PublicName("alpha", "read")
	body := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":{"limit":1}}`, name, assembly.CatalogRevision())
	result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || client.calls != 1 || len(result.Content) != 1 {
		t.Fatalf("success result = %#v, upstream calls = %d", result, client.calls)
	}
	content, ok := result.Content[0].(*mcp.TextContent)
	if !ok || content.Text != upstreamText {
		t.Fatalf("success text = %#v, want verbatim %q", result.Content[0], upstreamText)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("success structured content has type %T, want object", result.StructuredContent)
	}
	wantUpstream := map[string]any{"content": []any{map[string]any{"type": "text", "text": upstreamText}}, "structuredContent": map[string]any{"source": "upstream"}}
	if structured["server"] != "alpha" || structured["tool_name"] != name || !reflect.DeepEqual(structured["upstream_result"], wantUpstream) {
		t.Fatalf("success structured content = %#v, want upstream result %#v with alpha attribution", structured, wantUpstream)
	}
}

func TestInertAnnotationSchemaYieldsPropertyPathOnWire(t *testing.T) {
	const githubSchema = `{"type":"object","properties":{"method":{"enum":["get","patch"],"x-mcp-header":"method"},"owner":{"type":"string","x-mcp-header":"owner"},"repo":{"type":"string","x-mcp-header":"repo"},"issue_number":{"type":"integer","x-mcp-header":"issue_number"}},"required":["method","owner","repo","issue_number"]}`
	const rawName = "github_issue_read"
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client, core.ToolDefinition{RawName: rawName, InputSchema: []byte(githubSchema)})
	name := core.PublicName("alpha", rawName)
	body := fmt.Sprintf(`{"tool_name":%q,"catalog_revision":%q,"arguments":{"method":"get","owner":"octocat","repo":"hello-world","issue_number":"abc"}}`, name, assembly.CatalogRevision())
	result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload := assertFailureTextMatchesStructured(t, result)
	if !result.IsError || client.calls != 0 || len(payload) != 7 || payload["code"] != search.CodeInvalidArguments || payload["message"] != "arguments do not satisfy the tool's stored input schema" || payload["execution_state"] != core.ExecutionNotStarted || payload["retryable"] != false || payload["tool_name"] != name || payload["server"] != "alpha" || payload["property_path"] != "/issue_number" {
		t.Fatalf("inert-annotation wire failure = isError:%v calls:%d payload:%#v", result.IsError, client.calls, payload)
	}
}

func TestFailurePayloadCompatibilityUnchanged(t *testing.T) {
	client := &toolEdgeClient{}
	surface, assembly := newToolEdgeSurface(t, client)
	name := core.PublicName("alpha", "read")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":0}}`
	result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.StructuredContent.(map[string]any)
	if !result.IsError || len(result.Content) != 1 {
		t.Fatalf("error result semantics = isError:%v content:%#v", result.IsError, result.Content)
	}
	if len(payload) != 7 || payload["tool_name"] != name || payload["server"] != "alpha" || payload["property_path"] != "/limit" {
		t.Fatalf("failure attribution fields = %#v", payload)
	}
	assertFailureTextMatchesStructured(t, result)
	if payload["code"] != search.CodeInvalidArguments || payload["message"] != "arguments do not satisfy the tool's stored input schema" || payload["retryable"] != false || payload["execution_state"] != core.ExecutionNotStarted {
		t.Fatalf("failure compatibility fields = %#v", payload)
	}
}

func TestServiceArgumentFailurePropertyPathMatrix(t *testing.T) {
	const draft7 = `"$schema":"http://json-schema.org/draft-07/schema#",`
	type pathCase struct {
		name, schema, arguments, path, secret string
		success                               bool
	}
	invalid := func(name, schema, arguments, path string) pathCase {
		return pathCase{name: name, schema: schema, arguments: arguments, path: path}
	}
	valid := func(name, schema, arguments string) pathCase {
		return pathCase{name: name, schema: schema, arguments: arguments, success: true}
	}
	cases := []pathCase{
		invalid("minimum", `{"type":"object","properties":{"limit":{"type":"integer","minimum":1}},"required":["limit"],"additionalProperties":false}`, `{"limit":0}`, "/limit"),
		invalid("required", `{"type":"object","properties":{"limit":{"type":"integer"}},"required":["limit"]}`, `{}`, "/limit"),
		invalid("additional-property", `{"type":"object","properties":{"limit":{"type":"integer"}},"additionalProperties":false}`, `{"limit":1,"extra":2}`, "/extra"),
		invalid("nested-enum", `{"type":"object","properties":{"config":{"type":"object","properties":{"mode":{"enum":["read","write"]}}}}}`, `{"config":{"mode":"x"}}`, "/config/mode"),
		invalid("root-mismatch", `{"type":"object"}`, `[]`, ""),
		invalid("anyof-pattern", `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","pattern":"^Q$"}]}},"required":["x"]}`, `{"x":0}`, "/x"),
		invalid("conjunctive-pattern", `{"type":"object","properties":{"x":{}},"patternProperties":{"^x$":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}}}`, `{"x":"bad"}`, "/x"),
		invalid("shared-reference-dedup", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"},"z":{}},"patternProperties":{"^x$":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"}}}`, `{"x":"bad","z":1}`, "/x"),
		invalid("two-offenders", `{"properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}`, `{"a":"bad","b":"bad"}`, ""),
		invalid("first-owner", `{"properties":{"a":{"type":"integer"},"b":{}}}`, `{"a":"bad","b":1}`, "/a"),
		invalid("second-owner", `{"properties":{"a":{},"b":{"type":"integer"}}}`, `{"a":1,"b":"bad"}`, "/b"),
		invalid("2020-ref-sibling", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{}}}`, `{"x":0}`, "/x"),
		valid("draft7-ref-sibling", `{`+draft7+`"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{}}}`, `{"x":0}`),
		invalid("2020-ref-sibling-s2", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{"type":"integer"}}}`, `{"x":1}`, "/x"),
		valid("draft7-ref-sibling-s2", `{`+draft7+`"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{"type":"integer"}}}`, `{"x":1}`),
		invalid("draft7-sibling-matrix", `{`+draft7+`"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"ok","z":"bad"}`, "/z"),
		invalid("2020-sibling-multiple", `{"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"bad","z":"bad"}`, ""),
		invalid("2020-sibling-singleton", `{"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"bad","z":1}`, "/a"),
		invalid("draft7-array-index", `{`+draft7+`"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a",5]}`, "/x/1"),
		invalid("2020-array-multiple", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a",5]}`, ""),
		invalid("2020-array-singleton", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a","ok"]}`, "/x/0"),
		invalid("root-self-reference", `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`, `{"x":{},"z":1}`, "/x/z"),
		valid("root-self-reference-valid", `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`, `{"x":{"z":1},"z":1}`),
		invalid("nested-ownership", `{"type":"object","properties":{"x":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}},"required":["a","b"]}}}`, `{"x":{"a":"bad","b":"bad"}}`, ""),
		invalid("root-property-names", `{"type":"object","propertyNames":{"pattern":"^a$"},"properties":{"a":{"type":"integer"}}}`, `{"a":"bad","b":1}`, ""),
		invalid("child-property-names", `{"type":"object","properties":{"x":{"type":"object","propertyNames":{"pattern":"^a$"}}}}`, `{"x":{"b":0}}`, "/x"),
		invalid("dependent-required", `{"type":"object","dependentRequired":{"a":["b"]},"properties":{"a":{"type":"integer"}}}`, `{"a":"bad"}`, ""),
		invalid("root-oneof", `{"type":"object","oneOf":[{"properties":{"a":{"type":"integer"}}},{"properties":{"b":{"type":"integer"}}}]}`, `{"a":"bad","b":"bad"}`, ""),
		invalid("dynamic-reference", `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"urn:root","$defs":{"outer":{"$dynamicAnchor":"node","type":"integer"}},"properties":{"x":{"$id":"urn:sub","$defs":{"inner":{"$dynamicAnchor":"node","type":"string"}},"$dynamicRef":"#node"},"z":{}}}`, `{"x":"ok","z":1}`, ""),
		invalid("cross-resource-reference", `{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$ref":"https://example.test/root#/$defs/n"}}}`, `{"x":"bad"}`, ""),
		invalid("unevaluated-properties", `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"x":{}},"unevaluatedProperties":false}`, `{"x":1,"extra":2}`, ""),
		invalid("unevaluated-items", `{"$schema":"https://json-schema.org/draft/2020-12/schema","prefixItems":[],"unevaluatedItems":false}`, `[1]`, ""),
		invalid("inline-reference-twin", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}}}`, `{"x":{"a":"bad","b":"bad"}}`, ""),
		invalid("sibling-required-dedup", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","required":["a"]}},"$defs":{"n":{"type":"object","required":["a"]}}}`, `{"x":{}}`, "/x/a"),
		invalid("percent-key", `{"type":"object","properties":{"%":{"type":"integer"},"a%2Fb":{"type":"integer"}}}`, `{"%":"bad","a%2Fb":1}`, "/%"),
		invalid("percent-encoded-looking-key", `{"type":"object","properties":{"%":{"type":"integer"},"a%2Fb":{"type":"integer"}}}`, `{"%":1,"a%2Fb":"bad"}`, "/a%2Fb"),
		invalid("huge-bound", `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","minLength":1000000000}]}},"required":["x"]}`, `{"x":0}`, "/x"),
		invalid("unit-bound", `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","minLength":1}]}},"required":["x"]}`, `{"x":0}`, "/x"),
		pathCase{name: "value-not-echoed", schema: `{"type":"object","properties":{"password":{"type":"integer"}}}`, arguments: `{"password":"secret-value"}`, path: "/password", secret: "secret-value"},
	}
	longKey := strings.Repeat("k", maxAttributedPropertyPathBytes+1)
	longSchema, err := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{longKey: map[string]any{"type": "integer"}}})
	if err != nil {
		t.Fatal(err)
	}
	longArguments, err := json.Marshal(map[string]any{longKey: "bad"})
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, invalid("oversized-key", string(longSchema), string(longArguments), ""))
	controlKey := "bad\x01key"
	controlSchema, err := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{controlKey: map[string]any{"type": "integer"}}})
	if err != nil {
		t.Fatal(err)
	}
	controlArguments, err := json.Marshal(map[string]any{controlKey: "bad"})
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, invalid("control-key", string(controlSchema), string(controlArguments), ""))

	client := &toolEdgeClient{}
	definitions := make([]core.ToolDefinition, 0, len(cases))
	for index, tc := range cases {
		definitions = append(definitions, core.ToolDefinition{RawName: fmt.Sprintf("ac2_%02d", index), InputSchema: []byte(tc.schema)})
	}
	surface, assembly := newToolEdgeSurface(t, client, definitions...)
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name := core.PublicName("alpha", fmt.Sprintf("ac2_%02d", index))
			body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":` + tc.arguments + `}`
			callsBefore := client.calls
			result, err := surface.callTool(context.Background(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.success {
				if result.IsError || client.calls != callsBefore+1 {
					t.Fatalf("success control result/calls = %#v/%d, want one dispatch", result, client.calls-callsBefore)
				}
				return
			}
			if !result.IsError || client.calls != callsBefore {
				t.Fatalf("argument rejection result/calls = %#v/%d, want error without dispatch", result, client.calls-callsBefore)
			}
			payload, ok := result.StructuredContent.(map[string]any)
			if !ok || payload["code"] != search.CodeInvalidArguments || payload["tool_name"] != name || payload["server"] != "alpha" {
				t.Fatalf("argument rejection attribution = %#v", result.StructuredContent)
			}
			if tc.path == "" {
				if _, exists := payload["property_path"]; exists {
					t.Fatalf("unowned rejection has property_path: %#v", payload)
				}
			} else if payload["property_path"] != tc.path {
				t.Fatalf("property_path = %#v, want %q", payload["property_path"], tc.path)
			}
			wantFieldCount := 6
			if tc.path != "" {
				wantFieldCount++
			}
			const message = "arguments do not satisfy the tool's stored input schema"
			if len(payload) != wantFieldCount || payload["message"] != message || payload["retryable"] != false || payload["execution_state"] != core.ExecutionNotStarted {
				t.Fatalf("argument failure compatibility fields = %#v", payload)
			}
			assertFailureTextMatchesStructured(t, result)
			for field, maxBytes := range map[string]int{"tool_name": maxAttributedToolNameBytes, "server": maxAttributedServerBytes, "property_path": maxAttributedPropertyPathBytes} {
				value, exists := payload[field].(string)
				if !exists {
					continue
				}
				if len(value) > maxBytes || strings.IndexFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
					t.Fatalf("attribution field %q is not bounded and control-free: %q", field, value)
				}
			}
			if tc.secret != "" {
				serialized, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(serialized), tc.secret) {
					t.Fatalf("failure payload echoed submitted value %q", tc.secret)
				}
			}
		})
	}
}
