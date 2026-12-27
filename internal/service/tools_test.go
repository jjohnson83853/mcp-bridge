package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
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
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// toolSurfaceConfig pins the tool surface's own advertised tools and their
// pins (plan §4.4, T-05b RED).
const toolSurfaceConfig = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: TOOLS_ALPHA_SECRET}
client_auth:
  bearer_tokens:
    - {env: TOOLS_CLIENT_TOKEN}
pins:
  - {server: alpha, tool: read}
`

const (
	toolReadSchema = `{"type":"object","properties":{"limit":{"type":"integer","minimum":1}},"required":["limit"],"additionalProperties":false}`
	// A reference the standalone schema document cannot resolve: the bridge
	// must report it as unsupported rather than rewrite or guess it.
	toolUnsupportedSchema = `{"type":"object","properties":{"x":{"$ref":"#/$defs/missing"}}}`
)

// recordingClient is one upstream that records the exact forwarded bytes and
// answers with a complete upstream CallToolResult.
type recordingClient struct {
	mu     sync.Mutex
	calls  []recordedCall
	result json.RawMessage
}

type recordedCall struct {
	serverID string
	rawName  string
	args     string
}

func (c *recordingClient) CallTool(_ context.Context, _, serverID, rawName string, args json.RawMessage) (json.RawMessage, *core.UpstreamOutcome) {
	c.mu.Lock()
	c.calls = append(c.calls, recordedCall{serverID: serverID, rawName: rawName, args: string(args)})
	c.mu.Unlock()
	if len(c.result) > 0 {
		return append(json.RawMessage(nil), c.result...), nil
	}
	return json.RawMessage(`{"content":[{"type":"text","text":"upstream body"}],"structuredContent":{"rows":1},"isError":false}`), nil
}

// GetPrompt makes recordingClient prompt-capable (the promptFetcher seam
// the search eligibility predicate asserts), so prompt-search harnesses
// built on it can serve prompts/get-able prompts.
func (c *recordingClient) GetPrompt(_ context.Context, _, _ string, _ map[string]string) (*mcp.GetPromptResult, error) {
	return &mcp.GetPromptResult{}, nil
}

func (c *recordingClient) recorded() []recordedCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]recordedCall(nil), c.calls...)
}

// toolHarness is the live runtime plus the recorded upstream for a two-tool
// catalog: alpha/read (supported schema) and alpha/write (unsupported schema).
type toolHarness struct {
	runtime    *service.Runtime
	assembly   *service.Assembly
	upstream   *recordingClient
	readName   string
	writeName  string
	surface    *service.ToolSurface
	server     *mcp.Server
	session    *mcp.ClientSession
	serverInit *mcp.Implementation
}

func newToolHarnessWithDefinitions(t *testing.T, cfg *config.Config, surfaceCfg service.ToolSurfaceConfig, defs []core.ToolDefinition) *toolHarness {
	t.Helper()
	upstream := &recordingClient{}
	runtime := service.NewRuntime()
	assembly, err := runtime.Reload(cfg, service.ReloadDeps{
		Discover: func(config.Server) ([]core.ToolDefinition, error) { return defs, nil },
		NewClient: func(config.Server) (core.Upstream, error) {
			return upstream, nil
		},
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             func(*storage.Snapshot) error { return nil },
	})
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}

	return startToolHarness(t, runtime, assembly, upstream, surfaceCfg)
}

func newToolHarness(t *testing.T, cfg *config.Config, surfaceCfg service.ToolSurfaceConfig) *toolHarness {
	t.Helper()
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(toolUnsupportedSchema)},
	}
	return newToolHarnessWithDefinitions(t, cfg, surfaceCfg, defs)
}

// newAdmittedToolHarness is the cold-start sibling of newToolHarness: the
// runtime admits the given durable snapshot instead of discovering upstreams,
// so the surface's own tools answer from the restored catalog and vectors.
func newAdmittedToolHarness(t *testing.T, cfg *config.Config, surfaceCfg service.ToolSurfaceConfig, durable *storage.Snapshot, modelDigest string) *toolHarness {
	t.Helper()
	upstream := &recordingClient{}
	runtime := service.NewRuntime()
	assembly, err := runtime.AdmitStartup(cfg, service.ReloadDeps{
		Discover: func(config.Server) ([]core.ToolDefinition, error) {
			return nil, errors.New("a startup admission must not discover")
		},
		NewClient: func(config.Server) (core.Upstream, error) {
			return upstream, nil
		},
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: modelDigest,
		Persist:             func(*storage.Snapshot) error { return nil },
	}, durable)
	if err != nil {
		t.Fatalf("AdmitStartup: %v", err)
	}
	return startToolHarness(t, runtime, assembly, upstream, surfaceCfg)
}

// startToolHarness registers the surface on an authenticated inbound server and
// connects a client session to it.
func startToolHarness(t *testing.T, runtime *service.Runtime, assembly *service.Assembly, upstream *recordingClient, surfaceCfg service.ToolSurfaceConfig) *toolHarness {
	t.Helper()
	harness := &toolHarness{
		runtime:    runtime,
		assembly:   assembly,
		upstream:   upstream,
		readName:   core.PublicName("alpha", "read"),
		writeName:  core.PublicName("alpha", "write"),
		serverInit: &mcp.Implementation{Name: "mcp-bridge", Version: "test"},
	}
	surface, err := service.NewToolSurface(runtime, surfaceCfg)
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	harness.surface = surface

	server := mcp.NewServer(harness.serverInit, nil)
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	harness.server = server
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("Published: %v", err)
	}

	const token = "tool-harness-test-token"
	inbound := service.NewInboundHandler(
		service.NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		service.InboundOptions{Logger: surfaceCfg.Logger, ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint:   httpServer.URL + "/mcp",
		HTTPClient: &http.Client{Transport: toolHarnessAuthTransport{base: http.DefaultTransport, token: token}},
		MaxRetries: -1,
	}
	session, err := client.Connect(context.Background(), transport, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	harness.session = session
	t.Cleanup(func() { _ = session.Close() })
	return harness
}

type toolHarnessAuthTransport struct {
	base  http.RoundTripper
	token string
}

func (transport toolHarnessAuthTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	authorized := request.Clone(request.Context())
	authorized.Header = request.Header.Clone()
	authorized.Header.Set("Authorization", "Bearer "+transport.token)
	return transport.base.RoundTrip(authorized)

}

func (h *toolHarness) call(t *testing.T, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := h.callErr(name, args)
	if err != nil {
		t.Fatalf("tools/call %s: %v", name, err)
	}
	return result
}

// callErr is the concurrency-safe variant of call: it reports failures as a
// returned error so worker goroutines never invoke t.Fatal (which must only
// run on the test goroutine).
func (h *toolHarness) callErr(name string, args map[string]any) (*mcp.CallToolResult, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("marshal args: %w", err)
	}
	result, err := h.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(raw)})
	if err != nil {
		return nil, fmt.Errorf("tools/call %s: %w", name, err)
	}
	return result, nil
}

func structured(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent = %T (%v); want an object", result.StructuredContent, result.StructuredContent)
	}
	return payload
}

func canonical(t *testing.T, value any) string {
	t.Helper()
	if raw, ok := value.(json.RawMessage); ok {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("decode raw JSON: %v", err)
		}
		value = decoded
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buffer.Reset()
}

func decodeToolLogRecords(t *testing.T, output string) []map[string]any {
	t.Helper()
	if strings.TrimSpace(output) == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode tool log record: %v", err)
		}
		records = append(records, record)
	}
	return records
}

func assertToolOperationLogs(t *testing.T, logs *syncBuffer, operation, outcome, reason, upstreamState string, admission bool) {
	t.Helper()
	var rawLogs string
	waitFor(t, "request-correlated http_complete", func() bool {
		rawLogs = logs.String()
		requestID := ""
		for _, record := range decodeToolLogRecords(t, rawLogs) {
			if record["event"] == "mcp_complete" {
				requestID, _ = record["request_id"].(string)
			}
			if record["event"] == "http_complete" && requestID != "" && record["request_id"] == requestID {
				return true
			}
		}
		return false
	})
	var completions, httpCompletions, backendCompletions []map[string]any
	for _, record := range decodeToolLogRecords(t, rawLogs) {
		switch record["event"] {
		case "mcp_complete":
			completions = append(completions, record)
		case "http_complete":
			httpCompletions = append(httpCompletions, record)
		case "backend_complete":
			backendCompletions = append(backendCompletions, record)
		}
	}
	if len(completions) != 1 {
		t.Fatalf("mcp_complete records = %d; want exactly one: %s", len(completions), rawLogs)
	}
	completion := completions[0]
	for key, want := range map[string]any{
		"schema_version": float64(1), "service": "mcp-bridge",
		"event": "mcp_complete", "operation": operation, "outcome": outcome,
	} {
		if completion[key] != want {
			t.Errorf("mcp_complete %s = %v; want %v", key, completion[key], want)
		}
	}
	if level, ok := completion["level"].(string); !ok || (level != "info" && level != "warn") {
		t.Errorf("mcp_complete level = %v; want info or warn", completion["level"])
	}
	if message, ok := completion["message"].(string); !ok || message == "" {
		t.Errorf("mcp_complete message = %v; want non-empty", completion["message"])
	}
	if reason == "none" {
		if _, exists := completion["error"]; exists {
			t.Errorf("successful completion carries an error: %v", completion["error"])
		}
	} else if err, ok := completion["error"].(map[string]any); !ok || err["code"] != reason || len(err) != 4 {
		t.Errorf("mcp_complete error = %#v; want nested code %q and four-field shape", completion["error"], reason)
	}
	if _, exists := completion["reason"]; exists {
		t.Error("flat reason must not be emitted")
	}
	if admission && completion["stage"] != "tool_admission" {
		t.Errorf("mcp_complete stage = %v; want tool_admission", completion["stage"])
	}
	requestID, ok := completion["request_id"].(string)
	if !ok || len(requestID) != 32 {
		t.Fatalf("mcp_complete request_id = %v; want the 32-character server-owned request ID", completion["request_id"])
	}
	matchingHTTP := 0
	for _, record := range httpCompletions {
		if record["request_id"] != requestID {
			continue
		}
		matchingHTTP++
		if record["upstream_state"] != upstreamState {
			t.Errorf("http_complete upstream_state = %v; want %q", record["upstream_state"], upstreamState)
		}
	}
	if matchingHTTP != 1 {
		t.Errorf("http_complete records joined to request %q = %d; want exactly one: %s", requestID, matchingHTTP, rawLogs)
	}
	wantBackend := operation == "call_tool" && upstreamState != "not_attempted"
	matchingBackend := 0
	for _, record := range backendCompletions {
		if record["request_id"] != requestID {
			continue
		}
		matchingBackend++
		if record["operation"] != "call_tool" || record["schema_version"] != float64(1) ||
			record["service"] != "mcp-bridge" || record["event"] != "backend_complete" {
			t.Errorf("invalid backend completion envelope: %#v", record)
		}
		if message, ok := record["message"].(string); !ok || message == "" {
			t.Errorf("backend_complete message = %v; want non-empty", record["message"])
		}
	}
	wantBackendCount := 0
	if wantBackend {
		wantBackendCount = 1
	}
	if matchingBackend != wantBackendCount {
		t.Errorf("backend_complete records joined to request %q = %d; want %d: %s", requestID, matchingBackend, wantBackendCount, rawLogs)
	}
}

func TestToolSurfaceDescribeCatalogRevisionAdmission(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	var logs syncBuffer
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Logger: observe.NewLogger(&logs, &logs),
	})
	currentRevision := h.assembly.CatalogRevision()
	cases := []struct {
		name            string
		revision        string
		includeRevision bool
		wantCode        string
		wantReason      string
	}{
		{name: "omitted", wantReason: "none"},
		{name: "empty", includeRevision: true, revision: "", wantReason: "none"},
		{name: "matching", includeRevision: true, revision: currentRevision, wantReason: "none"},
		{name: "stale", includeRevision: true, revision: strings.Repeat("b", 64), wantCode: "catalog_changed", wantReason: "catalog_changed"},
		{name: "malformed", includeRevision: true, revision: "not-hex", wantCode: "invalid_arguments", wantReason: "invalid_arguments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{"tool_name": h.readName}
			if tc.includeRevision {
				args["catalog_revision"] = tc.revision
			}
			logs.Reset()
			result := h.call(t, catalog.ToolDescribeTool, args)
			if tc.wantCode == "" {
				if result.IsError {
					t.Fatalf("describe_tool rejected %s revision: %s", tc.name, canonical(t, structured(t, result)))
				}
				if got := structured(t, result)["catalog_revision"]; got != currentRevision {
					t.Fatalf("describe revision = %v; want current revision %s", got, currentRevision)
				}
				assertToolOperationLogs(t, &logs, "describe_tool", "success", "none", "not_attempted", false)
				return
			}
			if !result.IsError {
				t.Fatalf("describe_tool accepted %s revision", tc.name)
			}
			if got := structured(t, result)["code"]; got != tc.wantCode {
				t.Fatalf("describe code = %v; want %q", got, tc.wantCode)
			}
			assertToolOperationLogs(t, &logs, "describe_tool", "error", tc.wantReason, "not_attempted", true)
		})
	}
	if calls := h.upstream.recorded(); len(calls) != 0 {
		t.Fatalf("describe_tool dispatched upstream calls: %+v", calls)
	}
}

func TestToolSurfaceCallCatalogRevisionAdmission(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	var logs syncBuffer
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Logger: observe.NewLogger(&logs, &logs),
	})
	currentRevision := h.assembly.CatalogRevision()
	cases := []struct {
		name            string
		revision        string
		includeRevision bool
		wantCode        string
		wantReason      string
	}{
		{name: "omitted", wantReason: "none"},
		{name: "empty", includeRevision: true, revision: "", wantReason: "none"},
		{name: "matching", includeRevision: true, revision: currentRevision, wantReason: "none"},
		{name: "stale", includeRevision: true, revision: strings.Repeat("b", 64), wantCode: "catalog_changed", wantReason: "catalog_changed"},
		{name: "malformed", includeRevision: true, revision: "not-hex", wantCode: "invalid_arguments", wantReason: "invalid_arguments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{
				"tool_name": h.readName,
				"arguments": map[string]any{"limit": 1},
			}
			if tc.includeRevision {
				args["catalog_revision"] = tc.revision
			}
			before := len(h.upstream.recorded())
			logs.Reset()
			result := h.call(t, catalog.ToolCallTool, args)
			if tc.wantCode == "" {
				if result.IsError {
					t.Fatalf("call_tool rejected %s revision: %s", tc.name, canonical(t, structured(t, result)))
				}
				for _, key := range []string{"catalog_revision", "catalog_status", "availability"} {
					if _, ok := structured(t, result)[key]; ok {
						t.Fatalf("call_tool payload unexpectedly contains pruned field %q: %v", key, structured(t, result))
					}
				}
				if calls := len(h.upstream.recorded()); calls != before+1 {
					t.Fatalf("upstream calls = %d; want %d", calls, before+1)
				}
				assertToolOperationLogs(t, &logs, "call_tool", "success", "none", "succeeded", false)
				return
			}
			if !result.IsError {
				t.Fatalf("call_tool accepted %s revision", tc.name)
			}
			if got := structured(t, result)["code"]; got != tc.wantCode {
				t.Fatalf("call code = %v; want %q", got, tc.wantCode)
			}
			if calls := len(h.upstream.recorded()); calls != before {
				t.Fatalf("rejected call dispatched upstream: got %d calls, want %d", calls, before)
			}
			assertToolOperationLogs(t, &logs, "call_tool", "error", tc.wantReason, "not_attempted", true)
		})
	}
}

// The bridge advertises its six built-ins with the exact schemas, plus its configured
// pin (PR-R7/PR-AC1).
func assertAdvertisedBuiltinsAndPin(t *testing.T, tools []*mcp.Tool, pinName string, topKDefault, topKMax int) {
	t.Helper()

	wantBuiltins := map[string]map[string]any{
		catalog.ToolSearchTools:  catalog.SearchToolsInputSchema(topKDefault, topKMax),
		catalog.ToolDescribeTool: catalog.DescribeToolInputSchema(),
		catalog.ToolCallTool:     catalog.CallToolInputSchema(),
		catalog.ToolRetrieveResult: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"handle": map[string]any{"type": "string", "pattern": "^[A-Za-z0-9_-]{43}$"},
				"page":   map[string]any{"type": "integer", "minimum": 1, "default": 1},
			},
			"required":             []string{"handle"},
			"additionalProperties": false,
		},
		catalog.ToolExposeTools: catalog.ExposeToolsInputSchema(),
		catalog.ToolListCatalog: catalog.ListCatalogInputSchema(),
	}
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Fatalf("advertised tool %q more than once", tool.Name)
		}
		seen[tool.Name] = true

		schema, builtin := wantBuiltins[tool.Name]
		if !builtin && tool.Name != pinName {
			t.Fatalf("unexpected advertised tool %q", tool.Name)
		}
		if builtin {
			if got := canonical(t, tool.InputSchema); got != canonical(t, schema) {
				t.Fatalf("%s inputSchema = %s; want %s", tool.Name, got, canonical(t, schema))
			}
		}
	}
	for name := range wantBuiltins {
		if !seen[name] {
			t.Errorf("missing advertised built-in %q", name)
		}
	}
	if !seen[pinName] {
		t.Errorf("missing advertised pinned tool %q", pinName)
	}
}

func TestToolSurfaceAdvertisesExactlyItsFiveTools(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	listed, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	assertAdvertisedBuiltinsAndPin(t, listed.Tools, config.WireToolName("alpha", "read"), 3, 4)
}

// call_tool wraps exactly one upstream execution in the provenance envelope and
// forwards the client's exact argument bytes (T-05b, plan §4.4/§4.5).
func TestToolSurfaceCallToolReturnsProvenanceEnvelope(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	result := h.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
		"arguments":        map[string]any{"limit": 1},
	})
	if result.IsError {
		t.Fatalf("call_tool reported an error: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)

	for _, key := range []string{"server", "tool_name", "request_id", "upstream_result"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("envelope is missing required field %q: %v", key, payload)
		}
	}
	for _, key := range []string{"catalog_revision", "catalog_status", "availability"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("envelope unexpectedly contains pruned field %q: %v", key, payload)
		}
	}
	if payload["server"] != "alpha" {
		t.Fatalf("envelope server = %v; want alpha", payload["server"])
	}
	if payload["tool_name"] != h.readName {
		t.Fatalf("envelope tool_name = %v; want %q", payload["tool_name"], h.readName)
	}
	requestID, _ := payload["request_id"].(string)
	if requestID == "" {
		t.Fatalf("envelope request_id = %v; want a non-empty id", payload["request_id"])
	}

	upstream, ok := payload["upstream_result"].(map[string]any)
	if !ok {
		t.Fatalf("envelope upstream_result = %T; want the original CallToolResult", payload["upstream_result"])
	}
	if upstream["isError"] != false {
		t.Fatalf("upstream_result.isError = %v; want false", upstream["isError"])
	}
	if rows, ok := upstream["structuredContent"].(map[string]any); !ok || rows["rows"] != float64(1) {
		t.Fatalf("upstream_result.structuredContent = %v; want {rows:1}", upstream["structuredContent"])
	}
	if len(result.Content) == 0 {
		t.Fatal("the outer result dropped the upstream content blocks")
	}

	calls := h.upstream.recorded()
	if len(calls) != 1 {
		t.Fatalf("upstream executions = %d; want exactly 1", len(calls))
	}
	if calls[0].serverID != "alpha" || calls[0].rawName != "read" || calls[0].args != `{"limit":1}` {
		t.Fatalf("forwarded call = %+v; want alpha/read with the exact client bytes", calls[0])
	}

	// The same request re-issued is a new request id, never a cached result.
	second := structured(t, h.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
		"arguments":        map[string]any{"limit": 1},
	}))
	if second["request_id"] == payload["request_id"] {
		t.Fatal("two executions reused one request id")
	}
	if len(h.upstream.recorded()) != 2 {
		t.Fatalf("upstream executions = %d after two calls; want 2", len(h.upstream.recorded()))
	}
}

// Admission failures never reach upstream: a stale revision, an unknown tool,
// and schema-invalid arguments each answer with the structured code.
func TestToolSurfaceCallToolRejectsBeforeAnyExecution(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	cases := []struct {
		name string
		args map[string]any
		code string
	}{
		{
			name: "stale revision",
			args: map[string]any{"tool_name": h.readName, "catalog_revision": strings.Repeat("b", 64), "arguments": map[string]any{"limit": 1}},
			code: "catalog_changed",
		},
		{
			// Revision admission precedes validation: a stale expected
			// revision is never answered with a schema verdict.
			name: "stale revision with invalid arguments",
			args: map[string]any{"tool_name": h.readName, "catalog_revision": strings.Repeat("b", 64), "arguments": map[string]any{"extra": true}},
			code: "catalog_changed",
		},
		{
			name: "unknown tool",
			args: map[string]any{"tool_name": "t_" + strings.Repeat("a", 52), "catalog_revision": h.assembly.CatalogRevision(), "arguments": map[string]any{}},
			code: "unknown_tool",
		},
		{
			name: "missing required argument",
			args: map[string]any{"tool_name": h.readName, "catalog_revision": h.assembly.CatalogRevision(), "arguments": map[string]any{}},
			code: "invalid_arguments",
		},
		{
			name: "unknown argument field",
			args: map[string]any{"tool_name": h.readName, "catalog_revision": h.assembly.CatalogRevision(), "arguments": map[string]any{"limit": 1, "extra": true}},
			code: "invalid_arguments",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := h.call(t, catalog.ToolCallTool, tc.args)
			if !result.IsError {
				t.Fatalf("admission failure %q answered successfully: %s", tc.name, canonical(t, structured(t, result)))
			}
			payload := structured(t, result)
			if payload["code"] != tc.code {
				t.Fatalf("code = %v; want %q (%s)", payload["code"], tc.code, canonical(t, payload))
			}
			if payload["execution_state"] != core.ExecutionNotStarted {
				t.Fatalf("execution_state = %v; want %q", payload["execution_state"], core.ExecutionNotStarted)
			}
			if calls := h.upstream.recorded(); len(calls) != 0 {
				t.Fatalf("rejected %q still executed upstream: %+v", tc.name, calls)
			}
		})
	}
}

// describe_tool serves the stored exact schemas with validation_status, and an
// unresolvable stored schema is reported unsupported without rewriting it.
func TestUnrepairableOutputSchemaNotAdvertisedAtDescribe(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	unrepairable := json.RawMessage(`{"type":"object","properties":{"detail":{"type":"string"}},"required":["detail"]}`)
	definitions := []core.ToolDefinition{
		{RawName: "read", InputSchema: json.RawMessage(`{"type":"object"}`), OutputSchema: unrepairable},
		{RawName: "write", InputSchema: json.RawMessage(`{"type":"object"}`), OutputSchema: unrepairable},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)
	for _, toolName := range []string{h.readName, h.writeName} {
		payload := structured(t, h.call(t, catalog.ToolDescribeTool, map[string]any{
			"tool_name":        toolName,
			"catalog_revision": h.assembly.CatalogRevision(),
		}))
		if _, present := payload["output_schema"]; present {
			t.Fatalf("describe_tool advertised unrepairable output_schema for %q: %#v", toolName, payload["output_schema"])
		}
	}
}

func TestToolSurfaceDescribeToolServesExactStoredSchema(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	const outputSchema = `{"type":"object","properties":{"rows":{"type":"integer"}}}`
	definitions := []core.ToolDefinition{
		{
			RawName:      "read",
			Description:  "read one row",
			InputSchema:  json.RawMessage(toolReadSchema),
			OutputSchema: json.RawMessage(outputSchema),
			Metadata: core.ToolMetadata{
				Title:       "read one row",
				Annotations: json.RawMessage(`{"readOnlyHint":true}`),
				Meta:        json.RawMessage(`{"source":"test"}`),
			},
		},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(toolUnsupportedSchema)},
	}
	metadataConfig := strings.Replace(toolSurfaceConfig, "    endpoint: https://alpha.invalid/mcp\n",
		"    endpoint: https://alpha.invalid/mcp\n    tool_metadata:\n      defaults:\n        title: effective read\n", 1)
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, metadataConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)

	result := h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
	})
	if result.IsError {
		t.Fatalf("describe_tool reported an error: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)
	for _, key := range []string{"server", "catalog_revision", "tool_name", "upstream_name", "description", "pinned", "availability", "validation_status", "input_schema"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("describe payload is missing required field %q: %v", key, payload)
		}
	}
	for _, key := range []string{"last_success_at", "catalog_status"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("describe payload unexpectedly contains pruned field %q: %v", key, payload)
		}
	}
	if payload["server"] != "alpha" || payload["upstream_name"] != "read" {
		t.Fatalf("describe provenance = %v; want alpha/read", payload)
	}
	if payload["description"] != "read one row" {
		t.Fatalf("description = %v; want the stored description", payload["description"])
	}
	if payload["validation_status"] != "supported" {
		t.Fatalf("validation_status = %v; want supported", payload["validation_status"])
	}
	if got := canonical(t, payload["input_schema"]); got != canonical(t, json.RawMessage(toolReadSchema)) {
		t.Fatalf("input_schema = %s; want the stored exact schema", got)
	}
	if payload["pinned"] != true {
		t.Fatalf("pinned = %v; want true for the configured pin", payload["pinned"])
	}
	if got := canonical(t, payload["output_schema"]); got != canonical(t, json.RawMessage(outputSchema)) {
		t.Fatalf("output_schema = %s; want the stored exact schema", got)
	}
	upstreamMetadata, ok := payload["upstream_metadata"].(map[string]any)
	if !ok || upstreamMetadata["title"] != "read one row" {
		t.Fatalf("upstream_metadata = %#v; want the source metadata", payload["upstream_metadata"])
	}
	effectiveMetadata, ok := payload["metadata"].(map[string]any)
	if !ok || effectiveMetadata["title"] != "effective read" {
		t.Fatalf("metadata = %#v; want the effective pin metadata", payload["metadata"])
	}
	if _, ok := payload["metadata_override_fields"]; !ok {
		t.Fatalf("describe payload omitted metadata_override_fields: %v", payload)
	}

	unsupported := structured(t, h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.writeName,
		"catalog_revision": h.assembly.CatalogRevision(),
	}))
	if unsupported["validation_status"] != "unsupported" {
		t.Fatalf("validation_status = %v; want unsupported for an unresolvable schema", unsupported["validation_status"])
	}
	if reason, _ := unsupported["validation_reason"].(string); reason == "" {
		t.Fatalf("unsupported describe carries no reason: %v", unsupported)
	}
	if got := canonical(t, unsupported["input_schema"]); got != canonical(t, json.RawMessage(toolUnsupportedSchema)) {
		t.Fatalf("unsupported input_schema = %s; want the stored schema unchanged", got)
	}

	mismatch := h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": strings.Repeat("b", 64),
	})
	if !mismatch.IsError {
		t.Fatal("describe_tool accepted a stale revision")
	}
	if code := structured(t, mismatch)["code"]; code != "catalog_changed" {
		t.Fatalf("stale describe code = %v; want catalog_changed", code)
	}

	// An uncorrected pin with zero source metadata and no patches still
	// reports an explicit empty provenance list, with source description
	// and no invented metadata members.
	writePinConfig := strings.Replace(toolSurfaceConfig, "tool: read", "tool: write", 1)
	writeHarness := newToolHarnessWithDefinitions(t, parseReloadConfig(t, writePinConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)
	writePayload := structured(t, writeHarness.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        writeHarness.writeName,
		"catalog_revision": writeHarness.assembly.CatalogRevision(),
	}))
	if writePayload["description"] != "write one row" {
		t.Errorf("uncorrected write description = %v; want the source description", writePayload["description"])
	}
	if _, present := writePayload["metadata"]; present {
		t.Errorf("uncorrected zero-metadata write invented a metadata member: %v", writePayload)
	}
	if _, present := writePayload["upstream_metadata"]; present {
		t.Errorf("zero-metadata write invented an upstream_metadata member: %v", writePayload)
	}
	if got := canonical(t, writePayload["metadata_override_fields"]); got != "[]" {
		t.Errorf("uncorrected write metadata_override_fields = %s; want [] (present, never null)", got)
	}

	// An exact-tool empty-string description patch is authoritative: the
	// present pin entry wins over the source description.
	emptyDescriptionConfig := strings.Replace(toolSurfaceConfig, "    endpoint: https://alpha.invalid/mcp\n",
		"    endpoint: https://alpha.invalid/mcp\n    tool_metadata:\n      tools:\n        read:\n          description: \"\"\n", 1)
	emptyHarness := newToolHarnessWithDefinitions(t, parseReloadConfig(t, emptyDescriptionConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)
	emptyPayload := structured(t, emptyHarness.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        emptyHarness.readName,
		"catalog_revision": emptyHarness.assembly.CatalogRevision(),
	}))
	if emptyPayload["description"] != "" {
		t.Errorf("empty-description describe description = %v; want \"\" from the exact-tool patch", emptyPayload["description"])
	}
}

// search_tools answers from the durable snapshot: keyword ranking and an
// explicit degradation without a provider.
func TestToolSurfaceSearchToolsReturnsRankedProvenance(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "read row"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	if len(result.Content) != 1 {
		t.Fatalf("search_tools content length = %d; want 1", len(result.Content))
	}
	textContent, ok := result.Content[0].(*mcp.TextContent)
	if !ok || textContent.Text == "" {
		t.Fatalf("search_tools content[0] = %T (%v); want non-empty *mcp.TextContent", result.Content[0], result.Content[0])
	}
	var decodedSearch map[string]any
	if err := json.Unmarshal([]byte(textContent.Text), &decodedSearch); err != nil {
		t.Fatalf("unmarshal search_tools text content: %v", err)
	}
	if decodedSearch["catalog_revision"] != h.assembly.CatalogRevision() {
		t.Fatalf("decoded search revision = %v; want %v", decodedSearch["catalog_revision"], h.assembly.CatalogRevision())
	}
	payload := structured(t, result)
	if payload["catalog_revision"] != h.assembly.CatalogRevision() {
		t.Fatalf("search revision = %v; want the published revision", payload["catalog_revision"])
	}
	if payload["mode"] != search.ModeKeyword {
		t.Fatalf("mode = %v; want %q without an embed provider", payload["mode"], search.ModeKeyword)
	}
	reasons, ok := payload["degraded_reasons"].([]any)
	if !ok || len(reasons) == 0 {
		t.Fatalf("degraded_reasons = %v; want a finite reason without a provider", payload["degraded_reasons"])
	}
	results, ok := payload["results"].([]any)
	if !ok || len(results) != 2 {
		t.Fatalf("results = %v; want both matching tools", payload["results"])
	}
	match, ok := results[0].(map[string]any)
	if !ok {
		t.Fatalf("first search result = %T; want an object", results[0])
	}
	// alpha.read is pinned by toolSurfaceConfig, so the session projection
	// exposes it and the comparable unexposed write precedes it (DC-13/18).
	if match["tool_name"] != "alpha__write" {
		t.Fatalf("first result tool_name = %v; want alpha__write first (unexposed comparable precedes demoted pinned read)", match["tool_name"])
	}
	if match["already_exposed"] != false {
		t.Fatalf("first result already_exposed = %v; want false for the unexposed write", match["already_exposed"])
	}
	if _, present := payload["servers"]; present {
		t.Fatalf("default search payload contains servers key: %v", payload["servers"])
	}
	if strings.Contains(textContent.Text, `"servers"`) {
		t.Fatalf("default search text contains servers field: %s", textContent.Text)
	}
	for _, key := range []string{"catalog_revision", "mode", "degraded_reasons", "results"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("search payload is missing required field %q: %v", key, payload)
		}
	}
	optIn := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "read row", "include_servers": true}))
	servers := searchPayloadServers(t, optIn)
	if len(servers) != 1 || servers[0]["server"] != "alpha" {
		t.Fatalf("servers = %v; want the single alpha backend", servers)
	}
	for _, key := range []string{"server", "status", "availability", "reason", "tools"} {
		if _, ok := servers[0][key]; !ok {
			t.Fatalf("servers[0] is missing required field %q: %v", key, servers[0])
		}
	}
	if servers[0]["tools"] != float64(2) {
		t.Fatalf("servers[0].tools = %v; want published count 2", servers[0]["tools"])
	}
	for _, key := range []string{"catalog_revision", "mode", "degraded_reasons", "results"} {
		if !reflect.DeepEqual(payload[key], optIn[key]) {
			t.Fatalf("opt-in changed field %q: default=%v opt-in=%v", key, payload[key], optIn[key])
		}
	}
	if _, ok := payload["backends"]; ok {
		t.Fatalf("search payload unexpectedly contains backends: %v", payload["backends"])
	}
	for _, result := range results {
		row, ok := result.(map[string]any)
		if !ok {
			t.Fatalf("search result = %T; want an object", result)
		}
		for _, key := range []string{"tool_name", "description", "score"} {
			if _, ok := row[key]; !ok {
				t.Fatalf("search result is missing required field %q: %v", key, row)
			}
		}
		score, ok := row["score"].(float64)
		if !ok || score <= 0 {
			t.Fatalf("search result score = %v; want a positive score", row["score"])
		}
		for _, key := range []string{"last_success_at", "catalog_status", "catalog_revision"} {
			if _, ok := row[key]; ok {
				t.Fatalf("search result unexpectedly contains pruned field %q: %v", key, row)
			}
		}
	}

	filtered := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "read row", "servers": []string{"gamma"}})
	if !filtered.IsError {
		t.Fatal("search_tools accepted an unconfigured server filter")
	}
	if code := structured(t, filtered)["code"]; code != string(search.CodeInvalidFilter) {
		t.Fatalf("filter rejection code = %v; want %q", code, search.CodeInvalidFilter)
	}
}

// newPromptSearchHarness builds a live tool surface whose alpha generation
// carries the given tools and discovered prompts (AC1/AC4/AC5 oracles).
func newPromptSearchHarness(t *testing.T, prompts []storage.Prompt, defs []core.ToolDefinition) *toolHarness {
	t.Helper()
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	upstream := &recordingClient{}
	runtime := service.NewRuntime()
	assembly, err := runtime.Reload(parseReloadConfig(t, toolSurfaceConfig), service.ReloadDeps{
		Discover: func(config.Server) ([]core.ToolDefinition, error) { return defs, nil },
		DiscoverPrompts: func(config.Server) ([]storage.Prompt, error) {
			return prompts, nil
		},
		NewClient: func(config.Server) (core.Upstream, error) { return upstream, nil },
		Now: func() time.Time {
			return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
		},
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             func(*storage.Snapshot) error { return nil },
	})
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return startToolHarness(t, runtime, assembly, upstream, service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})
}

func promptSearchRows(t *testing.T, payload map[string]any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(payload["results"])
	if err != nil {
		t.Fatalf("marshal results: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("results = %v; want an array of objects", payload["results"])
	}
	return rows
}

func promptRowByName(rows []map[string]any, name string) (map[string]any, bool) {
	for _, row := range rows {
		if row["tool_name"] == name {
			return row, true
		}
	}
	return nil, false
}

// AC5: a prompt result renders exactly seven fields (public prompt name,
// owning server, normalized description, score, read_only null, kind
// prompt, already_exposed false) while a tool result renders exactly six
// fields (the same minus server, plus already_exposed); the raw upstream
// prompt name never appears in the payload.
func TestSearchToolsPromptResultShape(t *testing.T) {
	prompt := storage.Prompt{
		ServerID:    "alpha",
		RawName:     "secretrawgreet",
		PublicName:  core.PromptPublicName("alpha", "secretrawgreet"),
		Description: "salute the team",
		Arguments:   json.RawMessage(`[{"name":"audience","description":"who to salute"}]`),
	}
	defs := []core.ToolDefinition{{RawName: "read", Description: "salute one row", InputSchema: json.RawMessage(toolReadSchema)}}
	h := newPromptSearchHarness(t, []storage.Prompt{prompt}, defs)

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "salute"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)
	if _, present := payload["servers"]; present {
		t.Fatalf("default prompt search payload contains servers key: %v", payload["servers"])
	}
	rows := promptSearchRows(t, payload)
	promptRow, ok := promptRowByName(rows, prompt.PublicName)
	if !ok {
		t.Fatalf("results = %v; want the prompt row under its public name %q", rows, prompt.PublicName)
	}
	if len(promptRow) != 7 {
		t.Fatalf("prompt row = %v; want exactly seven fields", promptRow)
	}
	for _, key := range []string{"tool_name", "server", "description", "score", "read_only", "kind", "already_exposed"} {
		if _, present := promptRow[key]; !present {
			t.Fatalf("prompt row is missing field %q: %v", key, promptRow)
		}
	}
	if promptRow["server"] != "alpha" || promptRow["kind"] != "prompt" || promptRow["description"] != "salute the team" {
		t.Fatalf("prompt row = %v; want server alpha, kind prompt, upstream description", promptRow)
	}
	if promptRow["read_only"] != nil {
		t.Fatalf("prompt row read_only = %v; want null", promptRow["read_only"])
	}
	if score, ok := promptRow["score"].(float64); !ok || score <= 0 {
		t.Fatalf("prompt row score = %v; want a positive score", promptRow["score"])
	}
	toolRow, ok := promptRowByName(rows, "alpha__read")
	if !ok {
		t.Fatalf("results = %v; want the matching tool row", rows)
	}
	if len(toolRow) != 6 {
		t.Fatalf("tool row = %v; want exactly six fields incl. already_exposed", toolRow)
	}
	// The harness config pins alpha.read, so the publisher session's
	// projection exposes it: already_exposed must be present and true.
	if exposed, ok := toolRow["already_exposed"].(bool); !ok || !exposed {
		t.Fatalf("tool row already_exposed = %v; want present true for the pinned tool", toolRow["already_exposed"])
	}
	if exposed, ok := promptRow["already_exposed"].(bool); !ok || exposed {
		t.Fatalf("prompt row already_exposed = %v; want present false (kind gate)", promptRow["already_exposed"])
	}
	if _, leaked := toolRow["server"]; leaked {
		t.Fatalf("tool row leaked a server field: %v", toolRow)
	}
	if strings.Contains(canonical(t, payload), "secretrawgreet") {
		t.Fatalf("payload exposes the raw upstream prompt name: %v", payload)
	}
	optIn := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "salute", "include_servers": true}))
	servers := searchPayloadServers(t, optIn)
	if len(servers) != 1 || servers[0]["tools"] != float64(2) {
		t.Fatalf("servers = %v; want alpha counting tool+prompt documents (2)", servers)
	}
}

// AC1: a term occurring only in a prompt argument description matches the
// prompt through the synthesized schema surface, keyword and kind-filtered.
func TestPromptArgumentDescriptionMatchesSearch(t *testing.T) {
	prompt := storage.Prompt{
		ServerID:    "alpha",
		RawName:     "greet",
		PublicName:  core.PromptPublicName("alpha", "greet"),
		Description: "friendly opener",
		Arguments:   json.RawMessage(`[{"name":"topic","description":"zephyrquill subject"}]`),
	}
	defs := []core.ToolDefinition{{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)}}
	h := newPromptSearchHarness(t, []storage.Prompt{prompt}, defs)

	for _, args := range []map[string]any{
		{"query": "zephyrquill"},
		{"query": "zephyrquill", "kind": []string{"prompt"}},
	} {
		result := h.call(t, catalog.ToolSearchTools, args)
		if result.IsError {
			t.Fatalf("search_tools %v reported an error: %s", args, canonical(t, structured(t, result)))
		}
		rows := promptSearchRows(t, structured(t, result))
		row, ok := promptRowByName(rows, prompt.PublicName)
		if !ok || row["kind"] != "prompt" {
			t.Fatalf("args %v results = %v; want only the prompt matched by its argument description", args, rows)
		}
		if len(rows) != 1 {
			t.Fatalf("args %v results = %v; want exactly the prompt (no tool matches)", args, rows)
		}
	}
}

// AC4: prompts whose stored Arguments are an object (non-array) or carry a
// non-string argument name are absent from results even by name term and
// do not count as server documents; the publishable control is returned.
func TestPromptSearchExcludesUnpublishableArguments(t *testing.T) {
	objectArgs := storage.Prompt{
		ServerID: "alpha", RawName: "objectargs", PublicName: core.PromptPublicName("alpha", "objectargs"),
		Description: "objectargs sharedtoken", Arguments: json.RawMessage(`{"name":"topic","description":"sharedtoken"}`),
	}
	nonStringName := storage.Prompt{
		ServerID: "alpha", RawName: "arrayargs", PublicName: core.PromptPublicName("alpha", "arrayargs"),
		Description: "arrayargs sharedtoken", Arguments: json.RawMessage(`[{"name":123,"description":"sharedtoken"}]`),
	}
	control := storage.Prompt{
		ServerID: "alpha", RawName: "goodargs", PublicName: core.PromptPublicName("alpha", "goodargs"),
		Description: "goodargs sharedtoken", Arguments: json.RawMessage(`[{"name":"topic","description":"sharedtoken argument"}]`),
	}
	defs := []core.ToolDefinition{{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)}}
	h := newPromptSearchHarness(t, []storage.Prompt{objectArgs, nonStringName, control}, defs)

	for _, query := range []string{"sharedtoken", "objectargs", "arrayargs"} {
		result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": query})
		if result.IsError {
			t.Fatalf("search_tools %q reported an error: %s", query, canonical(t, structured(t, result)))
		}
		rows := promptSearchRows(t, structured(t, result))
		for _, bad := range []storage.Prompt{objectArgs, nonStringName} {
			if _, leaked := promptRowByName(rows, bad.PublicName); leaked {
				t.Fatalf("query %q results = %v; unpublishable prompt %q must be absent", query, rows, bad.PublicName)
			}
		}
		if query == "sharedtoken" {
			if _, ok := promptRowByName(rows, control.PublicName); !ok {
				t.Fatalf("results = %v; want the publishable control prompt", rows)
			}
		}
	}
	defaultPayload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "sharedtoken"}))
	if _, present := defaultPayload["servers"]; present {
		t.Fatalf("default search payload contains servers key: %v", defaultPayload["servers"])
	}
	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "sharedtoken", "include_servers": true}))
	servers := searchPayloadServers(t, payload)
	if len(servers) != 1 || servers[0]["tools"] != float64(2) {
		t.Fatalf("servers = %v; want one tool + publishable control only (2 documents)", servers)
	}
}

type staticPrincipalResolver struct{ principal *auth.Principal }

func (r staticPrincipalResolver) Resolve(context.Context, string) (*auth.Principal, bool) {
	if r.principal == nil {
		return nil, false
	}
	return r.principal, true
}

const toolSurfaceTwoServerConfig = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: TOOLS_ALPHA_SECRET}
  - id: beta
    endpoint: https://beta.invalid/mcp
    credentials:
      bearer: {env: TOOLS_BETA_SECRET}
client_auth:
  bearer_tokens:
    - {env: TOOLS_CLIENT_TOKEN}
pins: []
`

func newServersBlockHarness(t *testing.T, betaDefs []core.ToolDefinition, policy auth.Policy, principal *auth.Principal) *toolHarness {
	t.Helper()
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_BETA_SECRET", "beta-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	upstream := &recordingClient{}
	runtime := service.NewRuntime()
	alphaDefs := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(toolReadSchema)},
	}
	assembly, err := runtime.Reload(parseReloadConfig(t, toolSurfaceTwoServerConfig), service.ReloadDeps{
		Discover: func(server config.Server) ([]core.ToolDefinition, error) {
			if server.ID == "beta" {
				return betaDefs, nil
			}
			return alphaDefs, nil
		},
		NewClient:           func(config.Server) (core.Upstream, error) { return upstream, nil },
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             func(*storage.Snapshot) error { return nil },
	})
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return startToolHarness(t, runtime, assembly, upstream, service.ToolSurfaceConfig{
		Model:    search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Policy:   policy,
		Resolver: staticPrincipalResolver{principal: principal},
	})
}

func searchPayloadServers(t *testing.T, payload map[string]any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(payload["servers"])
	if err != nil {
		t.Fatalf("marshal servers: %v", err)
	}
	var servers []map[string]any
	if err := json.Unmarshal(raw, &servers); err != nil {
		t.Fatalf("servers = %v; want an array of objects", payload["servers"])
	}
	return servers
}

func searchPayloadReasons(payload map[string]any) []string {
	raw, _ := json.Marshal(payload["degraded_reasons"])
	var reasons []string
	_ = json.Unmarshal(raw, &reasons)
	return reasons
}

func serverByName(servers []map[string]any, name string) (map[string]any, bool) {
	for _, s := range servers {
		if s["server"] == name {
			return s, true
		}
	}
	return nil, false
}

func TestToolSurfaceSearchToolsServersBlock(t *testing.T) {
	betaPresent := []core.ToolDefinition{
		{RawName: "write", Description: "beta write row", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "delete", Description: "beta delete row", InputSchema: json.RawMessage(toolReadSchema)},
	}
	alphaOnlyPolicy := auth.Policy{Enabled: true, Scopes: map[string]auth.Grant{
		"alpha-tool": {Tools: []auth.ToolGrant{{Server: "alpha", Tool: "read"}}},
	}}
	alphaPrincipal := &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"alpha-tool"}}
	betaToolPolicy := auth.Policy{Enabled: true, Scopes: map[string]auth.Grant{
		"beta-tool": {Tools: []auth.ToolGrant{{Server: "beta", Tool: "write"}}},
	}}
	betaPrincipal := &auth.Principal{Kind: auth.PrincipalOAuth, Subject: "user-1", Scopes: []string{"beta-tool"}}

	search := func(t *testing.T, h *toolHarness, args map[string]any) map[string]any {
		t.Helper()
		result := h.call(t, catalog.ToolSearchTools, args)
		if result.IsError {
			t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
		}
		return structured(t, result)
	}

	t.Run("policy disabled mirrors eligible backends and servers filter narrows together", func(t *testing.T) {
		h := newServersBlockHarness(t, nil, auth.Policy{}, nil)
		defaultPayload := search(t, h, map[string]any{"query": "row"})
		if _, present := defaultPayload["servers"]; present {
			t.Fatalf("default payload contains servers key: %v", defaultPayload["servers"])
		}
		if !strings.Contains(strings.Join(searchPayloadReasons(defaultPayload), ","), "upstream_unavailable:beta") {
			t.Fatalf("default degraded_reasons = %v; want upstream_unavailable:beta", searchPayloadReasons(defaultPayload))
		}
		payload := search(t, h, map[string]any{"query": "row", "include_servers": true})
		servers := searchPayloadServers(t, payload)
		if len(servers) != 2 || servers[0]["server"] != "alpha" || servers[1]["server"] != "beta" {
			t.Fatalf("servers = %v; want sorted [alpha beta]", servers)
		}
		if servers[0]["tools"] != float64(2) || servers[1]["tools"] != float64(0) {
			t.Fatalf("tools counts = %v/%v; want published 2/0", servers[0]["tools"], servers[1]["tools"])
		}
		if !strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
			t.Fatalf("degraded_reasons = %v; want upstream_unavailable:beta for absent beta", searchPayloadReasons(payload))
		}
		alphaOnly := search(t, h, map[string]any{"query": "row", "servers": []string{"alpha"}, "include_servers": true})
		if got := searchPayloadServers(t, alphaOnly); len(got) != 1 || got[0]["server"] != "alpha" {
			t.Fatalf("servers filter alpha: servers = %v; want [alpha]", got)
		}
		if strings.Contains(strings.Join(searchPayloadReasons(alphaOnly), ","), "upstream_unavailable:beta") {
			t.Fatalf("servers filter alpha: degraded_reasons = %v; want no beta upstream entry", searchPayloadReasons(alphaOnly))
		}
		betaOnly := search(t, h, map[string]any{"query": "row", "servers": []string{"beta"}, "include_servers": true})
		if got := searchPayloadServers(t, betaOnly); len(got) != 1 || got[0]["server"] != "beta" || got[0]["tools"] != float64(0) {
			t.Fatalf("servers filter beta: servers = %v; want absent beta only", got)
		}
		if !strings.Contains(strings.Join(searchPayloadReasons(betaOnly), ","), "upstream_unavailable:beta") {
			t.Fatalf("servers filter beta: degraded_reasons = %v; want upstream_unavailable:beta", searchPayloadReasons(betaOnly))
		}
	})

	t.Run("policy enabled without beta grant hides absent beta everywhere", func(t *testing.T) {
		h := newServersBlockHarness(t, nil, alphaOnlyPolicy, alphaPrincipal)
		defaultPayload := search(t, h, map[string]any{"query": "row"})
		if _, present := defaultPayload["servers"]; present {
			t.Fatalf("default payload contains servers key: %v", defaultPayload["servers"])
		}
		payload := search(t, h, map[string]any{"query": "row", "include_servers": true})
		servers := searchPayloadServers(t, payload)
		if _, present := serverByName(servers, "beta"); present {
			t.Fatalf("servers = %v; want beta hidden without server grant or allowed binding", servers)
		}
		if entry, present := serverByName(servers, "alpha"); !present || entry["tools"] != float64(2) {
			t.Fatalf("alpha entry = %v (present %v); want visible with published count 2", entry, present)
		}
		if strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
			t.Fatalf("degraded_reasons = %v; want no upstream_unavailable:beta leak", searchPayloadReasons(payload))
		}
		if len(searchPayloadReasons(payload)) == 0 {
			t.Fatalf("degraded_reasons = %v; want global reasons unchanged", searchPayloadReasons(payload))
		}
		if got := searchPayloadReasons(defaultPayload); len(got) != len(searchPayloadReasons(payload)) {
			t.Fatalf("default degraded_reasons = %v; want same as opt-in %v", got, searchPayloadReasons(payload))
		}
	})

	t.Run("policy enabled per-tool grant on present beta shows published count", func(t *testing.T) {
		h := newServersBlockHarness(t, betaPresent, betaToolPolicy, betaPrincipal)
		payload := search(t, h, map[string]any{"query": "row", "include_servers": true})
		servers := searchPayloadServers(t, payload)
		entry, present := serverByName(servers, "beta")
		if !present {
			t.Fatalf("servers = %v; want beta visible via per-tool grant on a published binding", servers)
		}
		if entry["tools"] != float64(2) {
			t.Fatalf("beta tools = %v; want published count 2, not allowed-tool count 1", entry["tools"])
		}
	})

	t.Run("policy enabled per-tool grant on absent beta hides it", func(t *testing.T) {
		h := newServersBlockHarness(t, nil, betaToolPolicy, betaPrincipal)
		payload := search(t, h, map[string]any{"query": "row", "include_servers": true})
		servers := searchPayloadServers(t, payload)
		if _, present := serverByName(servers, "beta"); present {
			t.Fatalf("servers = %v; want absent beta hidden (no published binding to grant)", servers)
		}
		if strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
			t.Fatalf("degraded_reasons = %v; want no upstream_unavailable:beta leak", searchPayloadReasons(payload))
		}
	})
}

func TestToolSurfaceSearchToolsIncludeServersContract(t *testing.T) {
	h := newCompactSearchHarness(t, matchingSearchDefinitions("needle", 4), search.Config{TopKDefault: 3, TopKMax: 4})

	defaultResult := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle"})
	defaultPayload := structured(t, defaultResult)
	if _, present := defaultPayload["servers"]; present {
		t.Fatalf("default search payload contains servers key: %v", defaultPayload["servers"])
	}
	text, ok := defaultResult.Content[0].(*mcp.TextContent)
	if !ok || strings.Contains(text.Text, `"servers"`) {
		t.Fatalf("default search text content = %v; want no servers field", defaultResult.Content[0])
	}

	for _, args := range []map[string]any{
		{"query": "needle", "include_servers": false},
		{"query": "needle", "include_servers": nil},
	} {
		result := h.call(t, catalog.ToolSearchTools, args)
		if result.IsError {
			t.Fatalf("search_tools %v reported an error: %s", args, canonical(t, structured(t, result)))
		}
		payload := structured(t, result)
		if _, present := payload["servers"]; present {
			t.Fatalf("search_tools %v emitted servers key: %v", args, payload["servers"])
		}
		for _, key := range []string{"catalog_revision", "mode", "degraded_reasons", "results"} {
			if !reflect.DeepEqual(defaultPayload[key], payload[key]) {
				t.Fatalf("search_tools %v changed field %q: %v vs %v", args, key, payload[key], defaultPayload[key])
			}
		}
	}

	for _, value := range []any{"true", 1, map[string]any{}, []string{}} {
		result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "include_servers": value})
		if !result.IsError {
			t.Fatalf("include_servers %#v accepted; want invalid_arguments", value)
		}
		if code := structured(t, result)["code"]; code != string(search.CodeInvalidArguments) {
			t.Fatalf("include_servers %#v error code = %v; want invalid_arguments", value, code)
		}
	}
	if result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "unknown": true}); !result.IsError {
		t.Fatal("unknown search field accepted; want rejection")
	}

	optInResult := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "include_servers": true})
	optIn := structured(t, optInResult)
	rows := searchPayloadServers(t, optIn)
	if len(rows) != 1 || rows[0]["server"] != "alpha" || rows[0]["tools"] != float64(5) {
		t.Fatalf("opt-in servers = %v; want alpha with 5 published documents", rows)
	}
	delete(optIn, "servers")
	if !reflect.DeepEqual(defaultPayload, optIn) {
		t.Fatalf("opt-in changed fields beyond servers:\ndefault = %#v\nopt-in  = %#v", defaultPayload, optIn)
	}

	filtered := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "servers": []string{"alpha"}, "include_servers": true}))
	if rows := searchPayloadServers(t, filtered); len(rows) != 1 || rows[0]["server"] != "alpha" {
		t.Fatalf("servers input filter with opt-in = %v; want alpha", rows)
	}

	empty := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "nomatchterm", "include_servers": true}))
	if results, ok := empty["results"].([]any); !ok || len(results) != 0 {
		t.Fatalf("empty-hit results = %v; want empty array", empty["results"])
	}
	if rows := searchPayloadServers(t, empty); len(rows) != 1 || rows[0]["server"] != "alpha" {
		t.Fatalf("empty-hit opt-in servers = %v; want alpha row", rows)
	}
}

func TestToolSurfaceSearchToolsManyServerByteBudget(t *testing.T) {
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	const serverCount = 48
	var cfg strings.Builder
	cfg.WriteString("schema_version: 1\nservers:\n")
	for index := range serverCount {
		fmt.Fprintf(&cfg, "  - id: server-%02d\n    endpoint: https://server-%02d.invalid/mcp\n", index, index)
	}
	cfg.WriteString("client_auth:\n  bearer_tokens:\n    - {env: TOOLS_CLIENT_TOKEN}\npins: []\n")
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, cfg.String()), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, []core.ToolDefinition{
		{RawName: "read", Description: "needle read row", InputSchema: json.RawMessage(toolReadSchema)},
	})

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)
	if _, present := payload["servers"]; present {
		t.Fatalf("many-server default payload contains servers key")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal many-server search result: %v", err)
	}
	if len(encoded) > 2048 {
		t.Fatalf("many-server default serialized CallToolResult = %d bytes; want <= 2048", len(encoded))
	}
	if strings.Contains(string(encoded), `"servers"`) {
		t.Fatalf("many-server default wire contains servers field: %s", encoded)
	}

	optIn := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "include_servers": true}))
	rows := searchPayloadServers(t, optIn)
	if len(rows) != serverCount {
		t.Fatalf("many-server opt-in rows = %d; want %d", len(rows), serverCount)
	}
	if rows[0]["server"] != "server-00" || rows[serverCount-1]["server"] != "server-47" {
		t.Fatalf("many-server opt-in rows not sorted: first=%v last=%v", rows[0]["server"], rows[serverCount-1]["server"])
	}
}

func TestToolSurfaceSearchToolsUsesWireBoundaryAndFallbackNames(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	longRawName := strings.Repeat("x", 64)
	boundaryRawName := strings.Repeat("x", 57)
	definitions := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "read.v2", Description: "candidate invalid", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: longRawName, Description: "candidate long", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: boundaryRawName, Description: "candidate boundary", InputSchema: json.RawMessage(toolReadSchema)},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "candidate"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	results, ok := structured(t, result)["results"].([]any)
	if !ok || len(results) != 3 {
		t.Fatalf("search results = %v; want the invalid, long, and boundary tools", structured(t, result)["results"])
	}
	expected := map[string]struct{}{
		core.PublicName("alpha", "read.v2"):   {},
		core.PublicName("alpha", longRawName): {},
		"alpha__" + boundaryRawName:           {},
	}
	for _, item := range results {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("search result = %T; want an object", item)
		}
		toolName, ok := entry["tool_name"].(string)
		if !ok {
			t.Errorf("search result tool_name = %v; want a string", entry["tool_name"])
			continue
		}
		if _, found := expected[toolName]; !found {
			t.Errorf("search returned unexpected tool_name %q", toolName)
			continue
		}
		delete(expected, toolName)
	}
	if len(expected) != 0 {
		t.Errorf("search omitted fallback tool names: %v", expected)
	}
}
func matchingSearchDefinitions(term string, count int) []core.ToolDefinition {
	definitions := []core.ToolDefinition{
		{RawName: "read", Description: "pinned read", InputSchema: json.RawMessage(toolReadSchema)},
	}
	for index := range count {
		definitions = append(definitions, core.ToolDefinition{
			RawName:     fmt.Sprintf("%s_%d", term, index),
			Description: term,
			InputSchema: json.RawMessage(toolReadSchema),
		})
	}
	return definitions
}

func newCompactSearchHarness(t *testing.T, definitions []core.ToolDefinition, cfg search.Config) *toolHarness {
	t.Helper()
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	return newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Search: cfg,
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, definitions)
}

func TestToolSurfaceSearchToolsCompactHitFields(t *testing.T) {
	h := newCompactSearchHarness(t, []core.ToolDefinition{
		{RawName: "read", Description: "pinned read", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "compact", Description: "first line\nsecond\tline", InputSchema: json.RawMessage(toolReadSchema)},
	}, search.Config{})

	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "compact"}))
	results, ok := payload["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("search results = %v; want one compact hit", payload["results"])
	}
	row, ok := results[0].(map[string]any)
	if !ok {
		t.Fatalf("search hit = %T; want an object", results[0])
	}
	if len(row) != 6 {
		t.Fatalf("search hit fields = %v; want exactly already_exposed, description, kind, read_only, score, tool_name", row)
	}
	for _, key := range []string{"already_exposed", "description", "kind", "read_only", "score", "tool_name"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("search hit is missing %q: %v", key, row)
		}
	}
	if row["kind"] != "tool" {
		t.Fatalf("search hit kind = %v; want tool for a production tool entry", row["kind"])
	}
	if value, present := row["read_only"]; !present || value != nil {
		t.Fatalf("search hit read_only = %v (present %v); want present null for an annotation-less tool", value, present)
	}
	if row["description"] != "first line second line" {
		t.Fatalf("search hit description = %q; want normalized one-line text", row["description"])
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal search payload: %v", err)
	}
	for _, key := range []string{"input_schema", "output_schema"} {
		if strings.Contains(string(encoded), key) {
			t.Fatalf("search payload contains schema field %q: %s", key, encoded)
		}
	}
}

func TestSearchToolsResultKindAndShape(t *testing.T) {
	h := newCompactSearchHarness(t, []core.ToolDefinition{
		{RawName: "read", Description: "pinned read", InputSchema: json.RawMessage(toolReadSchema)},
		{RawName: "compact", Description: "first line\nsecond\tline", InputSchema: json.RawMessage(toolReadSchema)},
	}, search.Config{})

	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "compact", "kind": []string{"tool"}}))
	results, ok := payload["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("search results = %v; want one compact hit for kind tool", payload["results"])
	}
	row, ok := results[0].(map[string]any)
	if !ok {
		t.Fatalf("search hit = %T; want an object", results[0])
	}
	if len(row) != 6 {
		t.Fatalf("search hit fields = %v; want exactly already_exposed, description, kind, read_only, score, tool_name", row)
	}
	for _, key := range []string{"already_exposed", "description", "kind", "read_only", "score", "tool_name"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("search hit is missing %q: %v", key, row)
		}
	}
	if row["kind"] != "tool" {
		t.Fatalf("search hit kind = %v; want tool", row["kind"])
	}
	if row["tool_name"] != "alpha__compact" {
		t.Fatalf("search hit tool_name = %v; want alpha__compact", row["tool_name"])
	}
	if row["description"] != "first line second line" {
		t.Fatalf("search hit description = %q; want normalized one-line text", row["description"])
	}
	if _, present := row["read_only"]; !present {
		t.Fatalf("search hit read_only missing: %v", row)
	}
	if _, ok := row["score"].(float64); !ok {
		t.Fatalf("search hit score = %T %v; want numeric score", row["score"], row["score"])
	}

	// A kind absent from a tool-only index is a successful empty result.
	payload = structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "compact", "kind": []string{"prompt"}}))
	results, ok = payload["results"].([]any)
	if !ok || len(results) != 0 {
		t.Fatalf("search results for absent kind prompt = %v; want successful empty page", payload["results"])
	}
}

// searchReadOnlyHit searches for one unique term and returns the single
// hit row, asserting the read_only key is present on it.
func searchReadOnlyHit(t *testing.T, h *toolHarness, query string) map[string]any {
	t.Helper()
	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": query}))
	results, ok := payload["results"].([]any)
	if !ok || len(results) != 1 {
		t.Fatalf("search %q results = %v; want one hit", query, payload["results"])
	}
	row, ok := results[0].(map[string]any)
	if !ok {
		t.Fatalf("search %q hit = %T; want an object", query, results[0])
	}
	if _, present := row["read_only"]; !present {
		t.Fatalf("search %q hit = %v; want read_only key always present", query, row)
	}
	return row
}

func TestToolSurfaceSearchToolsReadOnlyTriState(t *testing.T) {
	h := newCompactSearchHarness(t, []core.ToolDefinition{
		{RawName: "read", Description: "pinned zzrotrue tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":true}`)}},
		{RawName: "rofalse", Description: "zzrofalse tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":false}`)}},
		{RawName: "roempty", Description: "zzroempty tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{}`)}},
		{RawName: "roabsent", Description: "zzroabsent tool", InputSchema: json.RawMessage(toolReadSchema)},
	}, search.Config{})

	cases := []struct {
		query string
		want  any
	}{
		{"zzrotrue", true},
		{"zzrofalse", false},
		{"zzroempty", nil},
		{"zzroabsent", nil},
	}
	for _, tc := range cases {
		row := searchReadOnlyHit(t, h, tc.query)
		if row["read_only"] != tc.want {
			t.Errorf("search %q read_only = %v; want %v", tc.query, row["read_only"], tc.want)
		}
	}
}

const readOnlyPrecedenceConfig = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: TOOLS_ALPHA_SECRET}
    tool_metadata:
      defaults:
        annotations:
          readOnlyHint: true
      tools:
        exactfalse:
          annotations:
            readOnlyHint: false
client_auth:
  bearer_tokens:
    - {env: TOOLS_CLIENT_TOKEN}
pins:
  - {server: alpha, tool: read}
`

func TestToolSurfaceSearchToolsReadOnlyPrecedence(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, readOnlyPrecedenceConfig), service.ToolSurfaceConfig{
		Search: search.Config{},
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, []core.ToolDefinition{
		{RawName: "read", Description: "pinned zzropinned tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":false}`)}},
		{RawName: "defaulttrue", Description: "zzrodefault tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":false}`)}},
		{RawName: "exactfalse", Description: "zzroexact tool", InputSchema: json.RawMessage(toolReadSchema),
			Metadata: core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":true}`)}},
	})

	cases := []struct {
		query string
		want  any
	}{
		{"zzropinned", true},
		{"zzrodefault", true},
		{"zzroexact", false},
	}
	for _, tc := range cases {
		row := searchReadOnlyHit(t, h, tc.query)
		if row["read_only"] != tc.want {
			t.Errorf("search %q read_only = %v; want %v", tc.query, row["read_only"], tc.want)
		}
	}
}

func TestToolSurfaceSearchToolsDefaultCount(t *testing.T) {
	h := newCompactSearchHarness(t, matchingSearchDefinitions("needle", 5), search.Config{
		TopKDefault: 5,
		TopKMax:     20,
	})

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)
	results, ok := payload["results"].([]any)
	if !ok || len(results) != 3 {
		t.Fatalf("default search result count = %v; want 3", payload["results"])
	}
}

func TestToolSurfaceSearchToolsRejectsTopKAboveCap(t *testing.T) {
	h := newCompactSearchHarness(t, matchingSearchDefinitions("needle", 5), search.Config{
		TopKDefault: 5,
		TopKMax:     20,
	})

	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "top_k": 5})
	if !result.IsError {
		t.Fatal("search_tools accepted top_k=5 above the bridge cap")
	}
	payload := structured(t, result)
	if payload["code"] != "invalid_arguments" {
		t.Fatalf("top_k=5 error code = %v; want invalid_arguments", payload["code"])
	}
	if _, ok := payload["results"]; ok {
		t.Fatalf("rejected search unexpectedly returned results: %v", payload)
	}
}

func TestToolSurfaceSearchToolsClipMetadata(t *testing.T) {
	definitions := matchingSearchDefinitions("needle", 6)
	definitions = append(definitions,
		core.ToolDefinition{RawName: "few_a", Description: "few", InputSchema: json.RawMessage(toolReadSchema)},
		core.ToolDefinition{RawName: "few_b", Description: "few", InputSchema: json.RawMessage(toolReadSchema)},
	)
	h := newCompactSearchHarness(t, definitions, search.Config{TopKDefault: 3, TopKMax: 4})

	clipped := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "top_k": 4}))
	results, ok := clipped["results"].([]any)
	if !ok || len(results) != 4 {
		t.Fatalf("clipped result count = %v; want 4", clipped["results"])
	}
	if clipped["match_count"] != float64(6) || clipped["truncated"] != true {
		t.Fatalf("clipped metadata = match_count:%v truncated:%v; want 6/true", clipped["match_count"], clipped["truncated"])
	}

	unclipped := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "few", "top_k": 4}))
	unclippedResults, ok := unclipped["results"].([]any)
	if !ok || len(unclippedResults) != 2 {
		t.Fatalf("unclipped result count = %v; want 2", unclipped["results"])
	}
	for _, key := range []string{"match_count", "truncated"} {
		if _, ok := unclipped[key]; ok {
			t.Fatalf("unclipped payload unexpectedly contains %q: %v", key, unclipped)
		}
	}
}

func TestToolSurfaceSearchToolsDescriptionBounded(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		want      string
		truncated bool
	}{
		{
			name:      "controls",
			input:     strings.Repeat("verbose ", 8) + "\t\n\x00\x1f\x7f\u0085\u2028\u2029" + strings.Repeat(" suffix", 8),
			want:      strings.Repeat("verbose ", 4) + "v…",
			truncated: true,
		},
		{name: "quotes", input: strings.Repeat("\"", 24), want: strings.Repeat("\"", 16) + "…", truncated: true},
		{name: "exact", input: strings.Repeat("\"", 18), want: strings.Repeat("\"", 18)},
		{name: "over", input: strings.Repeat("a", 37), want: strings.Repeat("a", 33) + "…", truncated: true},
		{name: "unicode", input: "漢", want: "漢"},
		{name: "empty", input: "", want: ""},
		{name: "fitting", input: "alpha\nbeta", want: "alpha beta"},
	}
	definitions := []core.ToolDefinition{
		{RawName: "read", Description: "pinned read", InputSchema: json.RawMessage(toolReadSchema)},
	}
	for _, test := range cases {
		definitions = append(definitions, core.ToolDefinition{
			RawName:     test.name,
			Description: test.input,
			InputSchema: json.RawMessage(toolReadSchema),
		})
	}
	h := newCompactSearchHarness(t, definitions, search.Config{})

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			query := test.name
			result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": query})
			if result.IsError {
				t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
			}
			payload := structured(t, result)
			results, ok := payload["results"].([]any)
			if !ok || len(results) != 1 {
				t.Fatalf("search results = %v; want one hit for %q", payload["results"], query)
			}
			row, ok := results[0].(map[string]any)
			if !ok {
				t.Fatalf("search hit = %T; want an object", results[0])
			}
			description, ok := row["description"].(string)
			if !ok {
				t.Fatalf("search description = %T; want a string", row["description"])
			}
			if description != test.want {
				t.Fatalf("search description = %q; want %q", description, test.want)
			}
			encoded, err := json.Marshal(description)
			if err != nil {
				t.Fatalf("marshal search description: %v", err)
			}
			encodedBytes := len(encoded) - 2
			if encodedBytes > 36 {
				t.Fatalf("encoded description bytes = %d; want <=36 (%q)", encodedBytes, description)
			}
			if got := strings.HasSuffix(description, "…"); got != test.truncated {
				t.Fatalf("description truncated = %v; want %v (%q)", got, test.truncated, description)
			}
			if test.name == "controls" {
				for _, r := range description {
					if r <= 0x1f || (r >= 0x7f && r <= 0x9f) || r == '\u2028' || r == '\u2029' {
						t.Fatalf("normalized description contains control/line-separator U+%04X: %q", r, description)
					}
				}
				repeated, ok := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": query}))["results"].([]any)
				if !ok || len(repeated) != 1 {
					t.Fatalf("repeated search results = %v; want one hit", repeated)
				}
				repeatedRow, _ := repeated[0].(map[string]any)
				if repeatedRow["description"] != description {
					t.Fatalf("normalized description changed across calls: %q != %q", repeatedRow["description"], description)
				}
			}
		})
	}
}

func TestToolSurfaceSearchToolsByteBudget(t *testing.T) {
	tests := []struct {
		name                 string
		matchCount           int
		inputDescription     string
		wantDescription      string
		encodedDescriptionBy int
		clipped              bool
	}{
		{
			name:                 "exact max unmarked escape",
			matchCount:           4,
			inputDescription:     strings.Repeat("\"", 6),
			wantDescription:      strings.Repeat("\"", 6),
			encodedDescriptionBy: 12,
		},
		{
			name:                 "clipped degraded unmarked escape",
			matchCount:           6,
			inputDescription:     strings.Repeat("\"", 6),
			wantDescription:      strings.Repeat("\"", 6),
			encodedDescriptionBy: 12,
			clipped:              true,
		},
		{
			name:                 "clipped degraded marked escape",
			matchCount:           6,
			inputDescription:     strings.Repeat("\"", 6) + "…",
			wantDescription:      strings.Repeat("\"", 6) + "…",
			encodedDescriptionBy: 15,
			clipped:              true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definitions := []core.ToolDefinition{
				{RawName: "read", Description: "pinned read", InputSchema: json.RawMessage(toolReadSchema)},
			}
			for index := range test.matchCount {
				definitions = append(definitions, core.ToolDefinition{
					RawName:     fmt.Sprintf("needle_%d", index),
					Description: test.inputDescription,
					InputSchema: json.RawMessage(toolReadSchema),
				})
			}
			h := newCompactSearchHarness(t, definitions, search.Config{TopKDefault: 4, TopKMax: 4})

			result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "needle", "top_k": 4})
			if result.IsError {
				t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
			}
			payload := structured(t, result)
			results, ok := payload["results"].([]any)
			if !ok || len(results) != 4 {
				t.Fatalf("search result count = %v; want 4", payload["results"])
			}
			if test.clipped {
				if payload["match_count"] != float64(test.matchCount) || payload["truncated"] != true {
					t.Fatalf("clip metadata = match_count:%v truncated:%v; want %d/true", payload["match_count"], payload["truncated"], test.matchCount)
				}
				if payload["mode"] != search.ModeKeyword {
					t.Fatalf("search mode = %v; want degraded keyword mode", payload["mode"])
				}
				reasons, ok := payload["degraded_reasons"].([]any)
				if !ok || len(reasons) == 0 {
					t.Fatalf("degraded_reasons = %v; want a degradation reason", payload["degraded_reasons"])
				}
			} else {
				for _, key := range []string{"match_count", "truncated"} {
					if _, ok := payload[key]; ok {
						t.Fatalf("unclipped payload unexpectedly contains %q: %v", key, payload)
					}
				}
			}

			for _, rawResult := range results {
				row, ok := rawResult.(map[string]any)
				if !ok {
					t.Fatalf("search hit = %T; want an object", rawResult)
				}
				toolName, ok := row["tool_name"].(string)
				if !ok || len(toolName) != 15 {
					t.Fatalf("search hit tool_name = %v; want a 15-character wire name", row["tool_name"])
				}
				description, ok := row["description"].(string)
				if !ok || description != test.wantDescription {
					t.Fatalf("search hit description = %q; want %q", row["description"], test.wantDescription)
				}
				encodedDescription, err := json.Marshal(description)
				if err != nil {
					t.Fatalf("marshal search description: %v", err)
				}
				if got := len(encodedDescription) - 2; got != test.encodedDescriptionBy {
					t.Fatalf("encoded description bytes = %d; want %d", got, test.encodedDescriptionBy)
				}
			}

			measured, err := measureResult(result)
			if err != nil {
				t.Fatalf("measure full CallToolResult: %v", err)
			}
			if measured > 2048 {
				t.Fatalf("serialized CallToolResult = %d bytes; want <=2048", measured)
			}
		})
	}
}

// measureResult mirrors the service package's package-private helper for this
// external-package end-to-end test.
func measureResult(result *mcp.CallToolResult) (int, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return 0, err
	}
	return len(encoded), nil
}

// The advertised tool list remains stable across reload, with one of each built-in
// plus its configured pin.
func TestToolSurfaceSurvivesReloadWithoutDuplicatingTools(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})
	before, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list before reload: %v", err)
	}
	after, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list after reload: %v", err)
	}
	if !reflect.DeepEqual(before.Tools, after.Tools) {
		t.Fatal("the advertised tool list changed without a reload")
	}
	assertAdvertisedBuiltinsAndPin(t, after.Tools, config.WireToolName("alpha", "read"), 3, 4)
}
func TestToolSurfaceDescribeToolReturnsTextContent(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	result := h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
	})
	if result.IsError {
		t.Fatalf("describe_tool reported an error: %s", canonical(t, structured(t, result)))
	}
	if len(result.Content) != 1 {
		t.Fatalf("describe_tool content length = %d; want 1", len(result.Content))
	}
	textContent, ok := result.Content[0].(*mcp.TextContent)
	if !ok || textContent.Text == "" {
		t.Fatalf("describe_tool content[0] = %T (%v); want non-empty *mcp.TextContent", result.Content[0], result.Content[0])
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(textContent.Text), &decoded); err != nil {
		t.Fatalf("unmarshal describe_tool text content: %v", err)
	}
	if decoded["tool_name"] != h.readName || decoded["server"] != "alpha" || decoded["upstream_name"] != "read" {
		t.Fatalf("decoded describe fields = %v; want tool_name, server, and upstream_name matching payload", decoded)
	}
}

// TestToolSurfaceConcurrentSearcher races many concurrent search_tools calls
// against the searcher cache: every goroutine starts before the cache is
// populated, so they contend on the cache-miss rebuild and the cached store,
// and later rounds contend on the cache-hit read. A lost lock around
// t.cached/t.cacheKey surfaces as a data race under the race detector.
// Failures are collected per goroutine and asserted on the test goroutine,
// never with t.Fatal inside a worker.
func TestToolSurfaceConcurrentSearcher(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	const workers = 16
	const callsPerWorker = 4
	results := make([]*mcp.CallToolResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			for range callsPerWorker {
				result, err := h.callErr(catalog.ToolSearchTools, map[string]any{"query": "read"})
				if err != nil {
					errs[slot] = fmt.Errorf("worker %d call: %w", slot, err)
					return
				}
				if result.IsError {
					errs[slot] = fmt.Errorf("worker %d search_tools answered with an error: %v", slot, result.StructuredContent)
					return
				}
				results[slot] = result
			}
		}(i)
	}
	wg.Wait()
	for slot, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
		if results[slot] == nil {
			t.Fatalf("worker %d produced no result", slot)
		}
	}
}

func TestAdmissionFailureLogNamesTool(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	var stdout, stderr syncBuffer
	logger := observe.NewLogger(&stdout, &stderr)
	h := newToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Logger: logger,
	})

	mcpCompletions := func() []map[string]any {
		t.Helper()
		var completions []map[string]any
		for _, record := range decodeToolLogRecords(t, stdout.String()+stderr.String()) {
			if record["event"] == "mcp_complete" {
				completions = append(completions, record)
			}
		}
		return completions
	}
	reset := func() {
		stdout.Reset()
		stderr.Reset()
	}
	callArgs := func(name string, arguments map[string]any) map[string]any {
		return map[string]any{"tool_name": name, "catalog_revision": h.assembly.CatalogRevision(), "arguments": arguments}
	}

	result := h.call(t, catalog.ToolCallTool, callArgs(h.readName, map[string]any{"limit": 0}))
	payload := structured(t, result)
	completions := mcpCompletions()
	if len(completions) != 1 || completions[0]["level"] != "warn" || completions[0]["tool"] != payload["tool_name"] || completions[0]["server"] != "alpha" {
		t.Fatalf("schema-rejection mcp_complete records = %#v; payload = %#v", completions, payload)
	}

	reset()
	unknownName := "t_" + strings.Repeat("a", 52)
	result = h.call(t, catalog.ToolCallTool, callArgs(unknownName, map[string]any{}))
	payload = structured(t, result)
	completions = mcpCompletions()
	if len(completions) != 1 || completions[0]["tool"] != unknownName {
		t.Fatalf("unknown-tool mcp_complete records = %#v", completions)
	}
	if _, exists := completions[0]["server"]; exists {
		t.Fatalf("unknown-tool mcp_complete has server: %#v", completions[0])
	}

	reset()
	result = h.call(t, catalog.ToolCallTool, callArgs("\x01bad", map[string]any{}))
	if result == nil {
		t.Fatal("control-character tool name returned no result")
	}
	completions = mcpCompletions()
	if len(completions) != 1 {
		t.Fatalf("sanitizer mcp_complete records = %#v; want the existing single emission", completions)
	}
	if _, exists := completions[0]["tool"]; exists {
		t.Fatalf("control-character tool name was logged: %#v", completions[0])
	}
	rawLogs := strings.TrimSpace(stdout.String() + stderr.String())
	for _, line := range strings.Split(rawLogs, "\n") {
		var record map[string]any
		if line == "" || json.Unmarshal([]byte(line), &record) != nil || record["schema_version"] == nil {
			t.Fatalf("admission log is not a valid versioned JSON line: %q", line)
		}
	}

	reset()
	describeArgs := map[string]any{"tool_name": h.readName, "unexpected": true}
	h.call(t, catalog.ToolDescribeTool, describeArgs)
	if got := len(mcpCompletions()); got != 0 {
		t.Fatalf("payload-only describe rejection emitted %d mcp_complete records", got)
	}
	reset()
	duplicate := h.call(t, catalog.ToolExposeTools, map[string]any{"tool_names": []string{h.readName, h.readName}, "catalog_revision": h.assembly.CatalogRevision()})
	duplicatePayload := structured(t, duplicate)
	if !duplicate.IsError || duplicatePayload["tool_name"] != h.readName || len(duplicatePayload) != 5 {
		t.Fatalf("duplicate expose attribution = %#v", duplicatePayload)
	}
	if got := len(mcpCompletions()); got != 0 {
		t.Fatalf("payload-only duplicate expose rejection emitted %d mcp_complete records", got)
	}
}

// TestSearchTopKLoadBoundary is the consumer-boundary proof for GH #165
// (AC5): a masked reversed pair yields no loadable config, so no ToolSurface
// advertisement or search.DecodeRequest admission can be built from it; the
// equality pair still loads and admits at the capped effective bounds.
func TestSearchTopKLoadBoundary(t *testing.T) {
	parseTopK := func(t *testing.T, defaultTopK, maxTopK int) (*config.Config, error) {
		t.Helper()
		document := fmt.Sprintf("schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\nsearch:\n  default_top_k: %d\n  max_top_k: %d\npins: []\n", defaultTopK, maxTopK)
		return config.Parse([]byte(document), filepath.Join(t.TempDir(), "config.yaml"))
	}

	// (a) Masked 10/5: clamping would silently yield a coherent 3/4, so only
	// the raw load check can reject it. Nil config means there is nothing to
	// feed NewToolSurface advertisement (tools.go) or DecodeRequest admission.
	cfg, err := parseTopK(t, 10, 5)
	if err == nil {
		t.Fatal("masked 10/5 loaded successfully; want top_k_order load rejection (no config may reach consumers)")
	}
	if cfg != nil {
		t.Fatalf("masked 10/5 returned a non-nil config (%+v); want nil so no advertisement/admission can be constructed from it", cfg)
	}
	var diags *config.Diagnostics
	if !errors.As(err, &diags) || diags == nil {
		t.Fatalf("masked 10/5 error = %v; want config.Diagnostics", err)
	}
	if len(diags.Records) != 1 {
		t.Fatalf("masked 10/5 diagnostics = %d records; want exactly 1 top_k_order record", len(diags.Records))
	}
	if record := diags.Records[0]; record.Code != "top_k_order" || record.Key != "search.default_top_k" {
		t.Fatalf("masked 10/5 record = %+v; want code=top_k_order key=search.default_top_k", record)
	}

	// (b) Positive control: equality 4/4 parses.
	cfg, err = parseTopK(t, 4, 4)
	if err != nil {
		t.Fatalf("equality 4/4 rejected at load: %v", err)
	}
	if cfg == nil {
		t.Fatal("equality 4/4 returned a nil config; want a loadable config")
	}

	// Explicitly authorized inline copy of the two top-k assignments of
	// production searchSettings (cmd/mcp-bridge/wiring.go:378-379):
	// TopKDefault: settings.DefaultTopK, TopKMax: settings.MaxTopK. Literal
	// reuse is not claimed: searchSettings is unexported package-main and
	// cfg.Command() fails closed on missing sections, so this search-only
	// fixture cannot go through it. Remaining fields stay harness zero
	// values; the search layer applies its own defaults (withDefaults), as
	// in the compact-search harness constructions above.
	settings := config.SearchSettings{DefaultTopK: 4, MaxTopK: 4}
	searchCfg := search.Config{
		TopKDefault: settings.DefaultTopK,
		TopKMax:     settings.MaxTopK,
	}

	effectiveDefault, effectiveMax := searchCfg.EffectiveBounds()
	if effectiveDefault != 3 || effectiveMax != 4 {
		t.Fatalf("EffectiveBounds() for raw 4/4 = (%d, %d); want exactly (3, 4) after caps 3/4", effectiveDefault, effectiveMax)
	}

	schema := catalog.SearchToolsInputSchema(effectiveDefault, effectiveMax)
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("SearchToolsInputSchema properties = %T; want an object", schema["properties"])
	}
	topKSchema, ok := properties["top_k"].(map[string]any)
	if !ok {
		t.Fatalf("SearchToolsInputSchema top_k = %T; want an object", properties["top_k"])
	}
	schemaDefault, okDefault := topKSchema["default"].(int)
	schemaMaximum, okMaximum := topKSchema["maximum"].(int)
	if !okDefault || !okMaximum {
		t.Fatalf("top_k schema default=%v maximum=%v; want integers", topKSchema["default"], topKSchema["maximum"])
	}
	if schemaDefault != 3 || schemaMaximum != 4 || schemaDefault > schemaMaximum {
		t.Fatalf("top_k schema default=%d maximum=%d; want default 3 <= maximum 4", schemaDefault, schemaMaximum)
	}

	request, err := search.DecodeRequest(json.RawMessage(`{"query":"needle"}`), searchCfg)
	if err != nil {
		t.Fatalf("query-only request rejected against 4/4 search config: %v", err)
	}
	if request.TopK != 3 {
		t.Fatalf("omitted top_k admitted at %d; want the effective default 3", request.TopK)
	}
}

// Live #185 TC-6/TC-7: an upstream tool-reported failure through call_tool
// must answer with schema-valid structuredContent carrying the attributed
// error (result/code/message/tool_name/server/retryable/execution_state),
// not only the provenance envelope, so a caller SDK validating against the
// advertised {result:string,required:[result],x-fastmcp-wrap-result:true}
// schema does not throw unattributed.
func TestToolSurfaceCallToolUpstreamErrorAttribution(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema), OutputSchema: json.RawMessage(`{"type":"object","properties":{"result":{"type":"string"}},"required":["result"],"x-fastmcp-wrap-result":true}`)},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(toolUnsupportedSchema)},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, defs)
	h.upstream.result = json.RawMessage(`{"content":[{"type":"text","text":"Output validation error: outputSchema defined but no structured output returned"}],"isError":true}`)

	result := h.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
		"arguments":        map[string]any{"limit": 1},
	})
	if !result.IsError {
		t.Fatalf("upstream failure answered successfully: %s", canonical(t, structured(t, result)))
	}
	payload := structured(t, result)
	if payload["code"] != "upstream_tool_error" || payload["retryable"] != false || payload["execution_state"] != "executed" {
		t.Fatalf("attributed error fields missing: %#v", payload)
	}
	if payload["tool_name"] != h.readName || payload["server"] != "alpha" {
		t.Fatalf("attribution = %#v", payload)
	}
	message, _ := payload["message"].(string)
	outResult, _ := payload["result"].(string)
	if message == "" || outResult == "" {
		t.Fatalf("message/result missing: %#v", payload)
	}
	upstream, ok := payload["upstream_result"].(map[string]any)
	if !ok || upstream["isError"] != true {
		t.Fatalf("upstream_result lost: %#v", payload["upstream_result"])
	}
	schema := `{"type":"object","properties":{"result":{"type":"string"},"code":{"type":"string"},"message":{"type":"string"},"tool_name":{"type":"string"},"server":{"type":"string"},"retryable":{"type":"boolean"},"execution_state":{"type":"string"}},"required":["result"],"x-fastmcp-wrap-result":true}`
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.ValidateSchema(schema, string(encoded)); err != nil {
		t.Fatalf("failure structuredContent violates advertised schema: %v (%s)", err, encoded)
	}
}

// AC10(b) service-layer half (GH #14 T3): the marshaled search_tools
// description is the pre-change bounded projection literal, never the raw
// upstream description and never carrying schema-only tokens; the tools/list
// descriptor field set for the enriched tool is exactly the pre-change set.
func TestSearchResultBoundedProjectionNotGrownV2(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "alpha beta gamma delta epsilon zeta eta theta",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"logqltoken":{"type":"string","enum":["enumonlytoken"],"description":"schema only words"}}}`)},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(`{"type":"object"}`)},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, defs)

	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "logqltoken"}))
	results, ok := payload["results"].([]any)
	if !ok || len(results) == 0 {
		t.Fatalf("search by schema-only token returned no results: %v", payload)
	}
	var found map[string]any
	for _, item := range results {
		entry, _ := item.(map[string]any)
		if entry["tool_name"] == config.WireToolName("alpha", "read") {
			found = entry
		}
	}
	if found == nil {
		t.Fatalf("search results = %v; want pinned read tool", results)
	}
	const wantDescription = "alpha beta gamma delta epsilon ze…"
	if found["description"] != wantDescription {
		t.Fatalf("marshaled description = %q; want bounded literal %q (raw upstream is %q)", found["description"], wantDescription, defs[0].Description)
	}
	marshaled, err := json.Marshal(found)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(marshaled), `"description":"alpha beta gamma delta epsilon ze…"`) {
		t.Fatalf("marshaled result = %s; want bounded description literal", marshaled)
	}
	for _, token := range []string{"logqltoken", "enumonlytoken"} {
		if strings.Contains(string(marshaled), token) {
			t.Fatalf("marshaled result leaks schema-only token %q: %s", token, marshaled)
		}
	}

	listed, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tool := range listed.Tools {
		if tool.Name != config.WireToolName("alpha", "read") {
			continue
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"name", "description", "inputSchema"} {
			if _, present := fields[want]; !present {
				t.Fatalf("tools/list descriptor for enriched tool missing field %q: %s", want, raw)
			}
		}
		if len(fields) != 3 {
			t.Fatalf("tools/list descriptor fields = %v; want exactly the pre-change set {name,description,inputSchema}: %s", fields, raw)
		}
		return
	}
	t.Fatal("tools/list omitted the pinned enriched tool")
}

// AC11 (GH #14 T3): post-upgrade degradation over a directly injected
// reconciled snapshot. Starting from v1 embeddings reconciled against the v2
// model digest, the injected snapshot holds zero embeddings; with a failing
// embedder on refresh and a non-nil provider, search answers keyword mode
// with vectors_absent and still hits via BM25 over the v2 indexed text.
func TestSearchDegradesVisiblyWhenVectorsInvalidAndEmbedFails(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	enriched := core.ToolDefinition{RawName: "read", Description: "alpha read",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"logqltoken":{"type":"string","description":"schema only words"}}}`)}
	base := publishedSnapshot(t)
	durable := durableSnapshot(t, base,
		durableServer{serverID: "alpha", def: enriched, fingerprint: strings.Repeat("a", 64), status: storage.StatusFresh, digest: durableStaleDigest},
		durableServer{serverID: "beta", def: core.ToolDefinition{RawName: "write", Description: "beta write", InputSchema: json.RawMessage(`{"type":"object"}`)}, fingerprint: strings.Repeat("b", 64), status: storage.StatusFresh, digest: durableStaleDigest},
	)
	model := search.ModelIdentity{Provider: "fixture", Model: "embed-1", Dimensions: dimensions, FormatVersion: search.FormatVersion}
	var configured []storage.ConfiguredServer
	for _, binding := range durable.Bindings {
		configured = append(configured, storage.ConfiguredServer{ServerID: binding.ServerID, EndpointFingerprint: binding.EndpointFingerprint})
	}
	reconciled, err := storage.Reconcile(durable, storage.ReconcileInput{
		CreatedAt:               base.Envelope.CreatedAt,
		ConfigPublicFingerprint: base.Envelope.ConfigPublicFingerprint,
		CatalogRevision:         base.Envelope.CatalogRevision,
		ModelIdentityDigest:     model.Digest(),
		Servers:                 configured,
	})
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(reconciled.Embeddings) != 0 {
		t.Fatalf("fixture precondition: reconciled snapshot carries %d embeddings; want 0", len(reconciled.Embeddings))
	}

	h := newAdmittedToolHarness(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Search:   search.Config{MaxQueryLength: 128, TopKDefault: 3, TopKMax: 4},
		Provider: durableProvider{},
		Model:    model,
	}, reconciled, model.Digest())

	if _, err := h.runtime.Reload(parseReloadConfig(t, toolSurfaceConfig), service.ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return []core.ToolDefinition{enriched}, nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return h.upstream, nil },
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: model.Digest(),
		Persist:             func(*storage.Snapshot) error { return nil },
		Embed:               func([]search.Document) ([]storage.Embedding, error) { return nil, errors.New("provider unavailable") },
	}); err != nil {
		t.Fatalf("Reload with failing embedder: %v", err)
	}

	payload := structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "logqltoken", "include_servers": true}))
	for _, key := range []string{"catalog_revision", "mode", "results", "servers", "degraded_reasons"} {
		if _, present := payload[key]; !present {
			t.Fatalf("search envelope missing key %q: %v", key, payload)
		}
	}
	if payload["mode"] != "keyword" {
		t.Fatalf("mode = %v; want keyword (%v)", payload["mode"], payload)
	}
	reasons := searchPayloadReasons(payload)
	foundReason := false
	for _, reason := range reasons {
		if reason == "vectors_absent" {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatalf("degraded_reasons = %v; want vectors_absent", reasons)
	}
	results, _ := payload["results"].([]any)
	hit := false
	for _, item := range results {
		if entry, _ := item.(map[string]any); entry["tool_name"] == config.WireToolName("alpha", "read") {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("property-name-only query missed via BM25 v2 text: %v", payload)
	}
}

// AC6 (GH #14 T3): tools/list bytes for a fixed multi-tool fixture including
// an enriched-schema tool equal the pre-change golden exactly.
func TestToolsListWireByteIdenticalV2(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "alpha read", InputSchema: json.RawMessage(`{"type":"object","properties":{"logqltoken":{"type":"string","description":"schema only words"}}}`)},
		{RawName: "write", Description: "beta write", InputSchema: json.RawMessage(`{"type":"object"}`)},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, defs)
	listed, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var upstream []*mcp.Tool
	for _, tool := range listed.Tools {
		if strings.HasPrefix(tool.Name, "alpha__") {
			upstream = append(upstream, tool)
		}
	}
	raw, err := json.Marshal(upstream)
	if err != nil {
		t.Fatal(err)
	}
	const golden = `[{"description":"alpha read","inputSchema":{"properties":{"logqltoken":{"description":"schema only words","type":"string"}},"type":"object"},"name":"alpha__read"}]`
	if string(raw) != golden {
		t.Fatalf("tools/list bytes changed:\n got %s\nwant %s", raw, golden)
	}
}

// searchToolsMetricExposition scrapes the harness metrics instance.
func searchToolsMetricExposition(t *testing.T, metrics *observe.Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return recorder.Body.String()
}

// searchToolsDurationCount reads one mode's search-duration count.
func searchToolsDurationCount(t *testing.T, exp, mode string) float64 {
	t.Helper()
	prefix := `bridge_search_duration_seconds_count{mode="` + mode + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable count line %q: %v", line, err)
			}
			return value
		}
	}
	return 0
}

// TestSearchToolsHandlerRecordsSearchDuration pins AC9 at the search_tools
// handler: one observation per search call including degraded embed failures,
// and none for requests rejected before search begins. The harness provider
// is nil, so searches classify lexical-only (bm25_fallback).
func TestSearchToolsHandlerRecordsSearchDuration(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	metrics := observe.NewMetrics(nil)
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Search:  search.Config{CacheEntries: 4, CacheTTL: time.Minute},
		Model:   search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Metrics: metrics,
	}, []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)},
	})
	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "read"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	exp := searchToolsMetricExposition(t, metrics)
	if count := searchToolsDurationCount(t, exp, observe.SearchModeBM25Fallback); count != 1 {
		t.Fatalf("bm25_fallback count after one search = %v; want exactly 1", count)
	}
	// A request rejected before search begins (invalid arguments) records
	// nothing further.
	h.call(t, catalog.ToolSearchTools, map[string]any{"query": ""})
	exp = searchToolsMetricExposition(t, metrics)
	if count := searchToolsDurationCount(t, exp, observe.SearchModeBM25Fallback); count != 1 {
		t.Fatalf("pre-search rejection changed count to %v; want still 1", count)
	}
	for _, mode := range []string{observe.SearchModeHybrid, observe.SearchModeCacheHit} {
		if count := searchToolsDurationCount(t, exp, mode); count != 0 {
			t.Fatalf("unexpected %s count %v", mode, count)
		}
	}
}

// TestSearchToolsHandlerRecordsNoEmbeddingWithoutProvider pins R8/AD7's
// no-provider-call-no-observation rule at the wired search_tools handler: the
// harness provider is nil, so the keyword path never reaches the query-vector
// seam and records no embedding series.
func TestSearchToolsHandlerRecordsNoEmbeddingWithoutProvider(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	metrics := observe.NewMetrics(nil)
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Search:  search.Config{CacheEntries: 4, CacheTTL: time.Minute},
		Model:   search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		Metrics: metrics,
	}, []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(toolReadSchema)},
	})
	result := h.call(t, catalog.ToolSearchTools, map[string]any{"query": "read"})
	if result.IsError {
		t.Fatalf("search_tools reported an error: %s", canonical(t, structured(t, result)))
	}
	exp := searchToolsMetricExposition(t, metrics)
	if strings.Contains(exp, "bridge_embedding_requests_total{") {
		t.Fatal("provider-less search must not record embedding observations")
	}
	if strings.Contains(exp, "bridge_embedding_coverage_ratio{") {
		t.Fatal("search must never move the coverage gauge")
	}
}
