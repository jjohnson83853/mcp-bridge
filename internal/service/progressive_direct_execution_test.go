package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

type directExecutionCall struct {
	serverID string
	rawName  string
	args     json.RawMessage
}

type directExecutionUpstream struct {
	calls         chan directExecutionCall
	started       chan struct{}
	startedOnce   sync.Once
	release       chan struct{}
	waitForCancel bool
	panicOnCall   bool
	result        json.RawMessage
	outcome       *core.UpstreamOutcome
}

func (u *directExecutionUpstream) CallTool(ctx context.Context, _, serverID, rawName string, args json.RawMessage) (json.RawMessage, *core.UpstreamOutcome) {
	u.calls <- directExecutionCall{serverID: serverID, rawName: rawName, args: append(json.RawMessage(nil), args...)}
	if u.started != nil {
		u.startedOnce.Do(func() { close(u.started) })
	}
	if u.panicOnCall {
		panic("direct upstream panic")
	}
	if u.waitForCancel {
		<-ctx.Done()
		return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "cancelled", ExecutionState: core.ExecutionUnknown}}
	}
	if u.release != nil {
		select {
		case <-u.release:
		case <-ctx.Done():
			return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "cancelled", ExecutionState: core.ExecutionUnknown}}
		}
	}
	return append(json.RawMessage(nil), u.result...), u.outcome
}

func newDirectExecutionFixture(t *testing.T, upstream *directExecutionUpstream) (*progressiveSessionHarness, string, projectionOwner, *toolProjection, projectedTool, *Assembly) {
	t.Helper()
	harness := newProgressiveSessionHarness(t)
	sessionID := harness.initialize(t)
	listed := harness.send(t, http.MethodPost, sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, nil)
	if listed.Response == nil || listed.Response.StatusCode != http.StatusOK {
		t.Fatalf("tools/list failed: %#v %s", listed.Response, listed.body)
	}
	owner := harness.owner(t, sessionID)
	projection := harness.projection(owner)
	if projection == nil || len(projection.tools) == 0 {
		t.Fatal("session projection has no direct tools")
	}
	name := projection.tools[0].Name
	projected, ok := projection.byName[name]
	if !ok || projected.binding == nil {
		t.Fatalf("projected tool %q has no binding", name)
	}
	original := harness.surface.runtime.Current()
	assembly := *original
	assembly.servers = make(map[string]ServerRuntime, len(original.servers))
	for id, server := range original.servers {
		assembly.servers[id] = server
	}
	server, ok := assembly.servers[projected.binding.ServerID]
	if !ok {
		t.Fatalf("assembly has no server %q", projected.binding.ServerID)
	}
	server.Client = upstream
	assembly.servers[projected.binding.ServerID] = server
	coordinator := harness.surface.projectionCoordinator()
	coordinator.barrier.Lock()
	harness.surface.runtime.current.Store(&assembly)
	coordinator.barrier.Unlock()
	harness.assembly = &assembly
	return harness, sessionID, owner, projection, projected, &assembly
}

func directCallBody(name string, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
}

const schemaFixtureOutputSchema = `{"type":"object","properties":{"result":{"type":"string"}},"required":["result"],"x-fastmcp-wrap-result":true}`

func newSchemaDirectFixture(t *testing.T, upstream *directExecutionUpstream, serverID, rawName string, outputSchema json.RawMessage, advertised bool) (*progressiveSessionHarness, string, projectionOwner, *toolProjection, projectedTool, *Assembly) {
	t.Helper()
	cfg := progressiveTestConfig(t, rawName)
	return newSchemaDirectFixtureWithConfig(t, upstream, serverID, rawName, outputSchema, advertised, cfg)
}

func newSchemaDirectFixtureWithConfig(t *testing.T, upstream *directExecutionUpstream, serverID, rawName string, outputSchema json.RawMessage, advertised bool, cfg *config.Config) (*progressiveSessionHarness, string, projectionOwner, *toolProjection, projectedTool, *Assembly) {
	t.Helper()
	t.Setenv("PROGRESSIVE_ALPHA_SECRET", "alpha-secret")
	t.Setenv("PROGRESSIVE_CLIENT_TOKEN", "client-token")
	definition := core.ToolDefinition{RawName: rawName, Description: "schema fixture", InputSchema: json.RawMessage(`{"type":"object"}`), OutputSchema: outputSchema}
	deps := progressiveTestDeps(upstream)
	deps.Discover = func(config.Server) ([]core.ToolDefinition, error) {
		return []core.ToolDefinition{definition}, nil
	}
	harness := newProgressiveSessionHarness(t, withProgressiveHarnessConfig(cfg), withProgressiveHarnessDeps(deps))
	sessionID := harness.initialize(t)
	listed := harness.send(t, http.MethodPost, sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, nil)
	if listed.Response == nil || listed.Response.StatusCode != http.StatusOK {
		t.Fatalf("tools/list failed: %#v %s", listed.Response, listed.body)
	}
	name := publishedToolName(serverID, rawName)
	servedSchema := directListOutputSchema(t, listed.body, name)
	if (len(servedSchema) > 0) != advertised {
		t.Fatalf("tools/list outputSchema present=%t, want %t for %q", len(servedSchema) > 0, advertised, name)
	}
	owner := harness.owner(t, sessionID)
	projection := harness.projection(owner)
	projected, ok := projection.byName[name]
	if !ok || projected.binding == nil {
		t.Fatalf("projected tool %q has no binding", name)
	}
	return harness, sessionID, owner, projection, projected, harness.assembly
}

func directListOutputSchema(t *testing.T, body []byte, name string) json.RawMessage {
	t.Helper()
	payload := bytes.TrimSpace(body)
	if start := bytes.Index(payload, []byte("data: ")); start >= 0 {
		payload = payload[start+len("data: "):]
		if end := bytes.IndexByte(payload, '\n'); end >= 0 {
			payload = payload[:end]
		}
	}
	var response struct {
		Result struct {
			Tools []struct {
				Name         string          `json:"name"`
				OutputSchema json.RawMessage `json:"outputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		t.Fatalf("decode tools/list response: %v; body=%s", err, body)
	}
	for _, tool := range response.Result.Tools {
		if tool.Name == name {
			return tool.OutputSchema
		}
	}
	t.Fatalf("tools/list has no tool %q", name)
	return nil
}

func schemaFixtureConfig(t *testing.T, rawName string, delivery, preview, retained uint64) *config.Config {
	t.Helper()
	t.Setenv("PROGRESSIVE_ALPHA_SECRET", "alpha-secret")
	t.Setenv("PROGRESSIVE_CLIENT_TOKEN", "client-token")
	text := fmt.Sprintf(progressiveConfig, rawName) + fmt.Sprintf(`retained_results:
  delivery_ceiling_bytes: %d
  preview_ceiling_bytes: %d
  max_retained_result_bytes: %d
  max_bytes_per_namespace: %d
  max_entries_per_namespace: 16
  max_bytes_aggregate: %d
  max_upstream_code_bytes: 11
  max_markers_per_namespace: 16
`, delivery, preview, retained, retained*2, retained*2)
	cfg, err := config.Parse([]byte(text), "schema-direct-test.yaml")
	if err != nil {
		t.Fatalf("parse schema direct fixture config: %v", err)
	}
	return cfg
}

func schemaFixtureMaxObject(name, server string) map[string]any {
	message := strings.Repeat("x", 144)
	return map[string]any{
		"code":            "upstream_tool_error",
		"message":         message,
		"tool_name":       name,
		"server":          server,
		"retryable":       false,
		"execution_state": "executed",
		"result":          message,
	}
}

func TestUpstreamErrorSchemaValidDelivery(t *testing.T) {
	message := strings.Repeat("🙂", 37)
	upstreamResult, err := json.Marshal(map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": message}},
		"structuredContent": map[string]any{"origin": "upstream"},
		"isError":           true,
	})
	if err != nil {
		t.Fatal(err)
	}
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 2), result: upstreamResult}
	rawName := strings.Repeat("x", 65)
	harness, sessionID, _, projection, projected, _ := newSchemaDirectFixture(t, upstream, "alpha", rawName, json.RawMessage(schemaFixtureOutputSchema), true)
	call := func() directToolResultWire {
		response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
		if response.Response == nil || response.Response.StatusCode != http.StatusOK {
			t.Fatalf("schema-valid upstream error response: %#v %s", response.Response, response.body)
		}
		return decodeDirectToolResponse(t, response.body).Result
	}
	first := call()
	if !first.IsError {
		t.Fatal("upstream failure lost IsError=true")
	}
	encoded, err := json.Marshal(first.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.ValidateSchema(string(projected.binding.Def.OutputSchema), string(encoded)); err != nil {
		t.Fatalf("delivered structured content fails served outputSchema: %v; content=%s", err, encoded)
	}
	if first.StructuredContent["code"] != "upstream_tool_error" || first.StructuredContent["tool_name"] != projection.tools[0].Name || first.StructuredContent["server"] != "alpha" || first.StructuredContent["retryable"] != false || first.StructuredContent["execution_state"] != "executed" {
		t.Fatalf("failure attribution = %#v", first.StructuredContent)
	}
	wantMessage := strings.Repeat("🙂", 33) + "[truncated]"
	if first.StructuredContent["message"] != wantMessage || first.StructuredContent["result"] != wantMessage {
		t.Fatalf("bounded failure message/result = %#v/%#v, want %q", first.StructuredContent["message"], first.StructuredContent["result"], wantMessage)
	}
	if first.StructuredContent["origin"] != "upstream" || len(first.Content) != 1 || first.Content[0].Text != message {
		t.Fatalf("merged failure delivery = %#v; content=%#v", first.StructuredContent, first.Content)
	}
	second := call()
	firstJSON, _ := json.Marshal(first.StructuredContent)
	secondJSON, _ := json.Marshal(second.StructuredContent)
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Fatalf("under-ceiling duplicate structured content = %s, want stored frame %s", secondJSON, firstJSON)
	}
}

func TestUpstreamErrorMergeFailureDeliversRealObject(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"code":{"type":"string"},"message":{"type":"string"},"tool_name":{"type":"string"},"server":{"type":"string"},"retryable":{"type":"boolean"},"execution_state":{"type":"string"},"result":{"type":"string"}},"required":["result"],"x-fastmcp-wrap-result":true}`)
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1), result: json.RawMessage(`{"content":[{"type":"text","text":"denied"}],"structuredContent":{"extra":"not allowed"},"isError":true}`)}
	harness, sessionID, _, projection, projected, _ := newSchemaDirectFixture(t, upstream, "alpha", "merge", schema, true)
	response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
	result := decodeDirectToolResponse(t, response.body).Result
	if result.StructuredContent["message"] != "denied" || result.StructuredContent["result"] != "denied" {
		t.Fatalf("merge-failure structured content = %#v; want real bridge object", result.StructuredContent)
	}
	if _, exists := result.StructuredContent["extra"]; exists {
		t.Fatalf("invalid upstream member was merged: %#v", result.StructuredContent)
	}
	if len(result.Content) != 2 || !strings.HasPrefix(result.Content[1].Text, "upstream structured content: ") || !strings.Contains(result.Content[1].Text, `"extra":"not allowed"`) {
		t.Fatalf("unmerged upstream structure was not labeled in content: %#v", result.Content)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	if err := catalog.ValidateSchema(string(projected.binding.Def.OutputSchema), string(encoded)); err != nil {
		t.Fatalf("real bridge object fails served outputSchema: %v", err)
	}
}

func TestUpstreamErrorMaxObjectFallback(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"message":{"type":"string","minLength":144},"result":{"type":"string","minLength":144}},"required":["message","result"],"x-fastmcp-wrap-result":true}`)
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1), result: json.RawMessage(`{"content":[{"type":"text","text":"short"}],"isError":true}`)}
	harness, sessionID, _, projection, projected, _ := newSchemaDirectFixture(t, upstream, "alpha", "fallback", schema, true)
	response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
	result := decodeDirectToolResponse(t, response.body).Result
	want := strings.Repeat("x", 144)
	if result.StructuredContent["message"] != want || result.StructuredContent["result"] != want {
		t.Fatalf("real-object validation fallback = %#v; want maxObject message/result", result.StructuredContent)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	if err := catalog.ValidateSchema(string(projected.binding.Def.OutputSchema), string(encoded)); err != nil {
		t.Fatalf("maxObject fails served outputSchema: %v", err)
	}
}

func TestUpstreamErrorBothFailDeliversMaxObject(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"code":{"type":"string"},"message":{"type":"string","minLength":144},"tool_name":{"type":"string"},"server":{"type":"string"},"retryable":{"type":"boolean"},"execution_state":{"type":"string"},"result":{"type":"string","minLength":144}},"required":["result"],"x-fastmcp-wrap-result":true}`)
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1), result: json.RawMessage(`{"content":[{"type":"text","text":"short"}],"structuredContent":{"extra":"not allowed"},"isError":true}`)}
	harness, sessionID, _, projection, projected, _ := newSchemaDirectFixture(t, upstream, "alpha", "both-fail", schema, true)
	response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
	result := decodeDirectToolResponse(t, response.body).Result
	want := strings.Repeat("x", 144)
	if result.StructuredContent["message"] != want || result.StructuredContent["result"] != want {
		t.Fatalf("both-fail fallback = %#v; want maxObject", result.StructuredContent)
	}
	if len(result.Content) != 2 || !strings.HasPrefix(result.Content[1].Text, "upstream structured content: ") {
		t.Fatalf("both-fail upstream block = %#v; want labeled original object", result.Content)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	if err := catalog.ValidateSchema(string(projected.binding.Def.OutputSchema), string(encoded)); err != nil {
		t.Fatalf("both-fail maxObject fails served outputSchema: %v", err)
	}
}

func TestUpstreamErrorOverCeilingUsesMaxObject(t *testing.T) {
	rawName := "over-ceiling"
	serverName := publishedToolName("alpha", rawName)
	maxFrame, err := json.Marshal(terminalResult("", true, 0, "result_capacity_exceeded", "", schemaFixtureMaxObject(serverName, "alpha")))
	if err != nil {
		t.Fatal(err)
	}
	preview := uint64(len(maxFrame) - 1)
	delivery := preview + 1024
	retained := delivery + 1024
	cfg := schemaFixtureConfig(t, rawName, delivery, preview, retained)
	bodyText := strings.Repeat("z", int(retained+512))
	upstreamResult, _ := json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": bodyText}}, "isError": true})
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1), result: upstreamResult}
	harness, sessionID, _, projection, _, _ := newSchemaDirectFixtureWithConfig(t, upstream, "alpha", rawName, json.RawMessage(schemaFixtureOutputSchema), true, cfg)
	response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
	result := decodeDirectToolResponse(t, response.body).Result
	want := schemaFixtureMaxObject(serverName, "alpha")
	if !result.IsError || len(result.StructuredContent) != len(want) || result.StructuredContent["message"] != strings.Repeat("x", 144) || result.StructuredContent["result"] != strings.Repeat("x", 144) {
		t.Fatalf("over-ceiling terminal structured content = %#v; want maxObject", result.StructuredContent)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	if err := catalog.ValidateSchema(schemaFixtureOutputSchema, string(encoded)); err != nil {
		t.Fatalf("over-ceiling maxObject fails served schema: %v", err)
	}
}

func TestUpstreamErrorOverCeilingDuplicateUsesMaxObject(t *testing.T) {
	rawName := "over-duplicate"
	serverName := publishedToolName("alpha", rawName)
	maxFrame, err := json.Marshal(terminalResult("", true, 0, "result_capacity_exceeded", "", schemaFixtureMaxObject(serverName, "alpha")))
	if err != nil {
		t.Fatal(err)
	}
	preview := uint64(len(maxFrame) - 1)
	delivery := preview + 1024
	retained := delivery + 1024
	cfg := schemaFixtureConfig(t, rawName, delivery, preview, retained)
	bodyText := strings.Repeat("z", int(delivery+100))
	upstreamResult, _ := json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": bodyText}}, "isError": true})
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 2), result: upstreamResult}
	harness, sessionID, _, projection, _, _ := newSchemaDirectFixtureWithConfig(t, upstream, "alpha", rawName, json.RawMessage(schemaFixtureOutputSchema), true, cfg)
	call := func() directToolResultWire {
		response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
		return decodeDirectToolResponse(t, response.body).Result
	}
	first := call()
	second := call()
	for label, result := range map[string]directToolResultWire{"preview": first, "duplicate": second} {
		if !result.IsError || result.StructuredContent["message"] != strings.Repeat("x", 144) || result.StructuredContent["result"] != strings.Repeat("x", 144) {
			t.Fatalf("over-ceiling %s structured content = %#v; want maxObject", label, result.StructuredContent)
		}
	}
}

func TestRepairableWrapSuccessUnchanged(t *testing.T) {
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1), result: json.RawMessage(`{"content":[{"type":"text","text":"ok"}],"structuredContent":{"result":"wrapped"},"isError":false}`)}
	harness, sessionID, _, projection, _, _ := newSchemaDirectFixture(t, upstream, "alpha", "wrap-success", json.RawMessage(schemaFixtureOutputSchema), true)
	response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
	result := decodeDirectToolResponse(t, response.body).Result
	if result.IsError || len(result.StructuredContent) != 1 || result.StructuredContent["result"] != "wrapped" {
		t.Fatalf("repairable success was normalized: %#v", result)
	}
}

func trackerLeaseCount(tracker *leaseTracker) int {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return tracker.leases
}
func cloneDirectTestProjection(coordinator *projectionCoordinator, owner projectionOwner) *toolProjection {
	coordinator.barrier.Lock()
	current := coordinator.projections[owner]
	next := *current
	next.byName = make(map[string]projectedTool, len(current.byName))
	for name, tool := range current.byName {
		next.byName[name] = tool
	}
	next.tools = append([]*mcp.Tool(nil), current.tools...)
	coordinator.barrier.Unlock()
	return &next
}

func replaceDirectTestProjection(coordinator *projectionCoordinator, owner projectionOwner, next *toolProjection) {
	coordinator.barrier.Lock()
	coordinator.projections[owner] = next
	coordinator.barrier.Unlock()
}

func removeDirectTestProjectionTool(coordinator *projectionCoordinator, owner projectionOwner, name string) {
	next := cloneDirectTestProjection(coordinator, owner)
	delete(next.byName, name)
	tools := make([]*mcp.Tool, 0, len(next.tools))
	for _, tool := range next.tools {
		if tool.Name != name {
			tools = append(tools, tool)
		}
	}
	next.tools = tools
	replaceDirectTestProjection(coordinator, owner, next)
}

func directAdapterForTest(t *testing.T, surface *ToolSurface, assembly *Assembly, projected projectedTool, schema json.RawMessage) boundDirectExecution {
	t.Helper()
	lease, ok := assembly.Acquire(projected.binding.ServerID)
	if !ok {
		t.Fatal("could not acquire direct adapter test lease")
	}
	binding := projected.binding
	if schema != nil {
		binding = cloneProjectionBinding(binding)
		binding.Def.InputSchema = append(json.RawMessage(nil), schema...)
	}
	return boundDirectExecution{
		surface:     surface,
		assembly:    assembly,
		target:      projected.target,
		binding:     binding,
		inputSchema: append(json.RawMessage(nil), schemaOrProjected(schema, projected.inputSchema)...),
		lease:       lease,
	}
}

func schemaOrProjected(schema, projected json.RawMessage) json.RawMessage {
	if schema != nil {
		return schema
	}
	return projected
}

type directToolResultWire struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent map[string]any  `json:"structuredContent"`
	IsError           bool            `json:"isError"`
	Meta              json.RawMessage `json:"_meta"`
}

type directToolResponseWire struct {
	Result directToolResultWire `json:"result"`
}

func decodeDirectToolResponse(t *testing.T, body []byte) directToolResponseWire {
	t.Helper()
	var response directToolResponseWire
	payload := body
	if dataStart := strings.Index(string(body), "data: "); dataStart >= 0 {
		payload = body[dataStart+len("data: "):]
		if end := strings.IndexByte(string(payload), '\n'); end >= 0 {
			payload = payload[:end]
		}
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		t.Fatalf("decode direct tool response: %v; body=%s", err, body)
	}
	return response
}

func assertDirectErrorFields(t *testing.T, isError bool, structured map[string]any, code, message, executionState, toolName, server string) {
	t.Helper()
	if !isError {
		t.Fatal("direct error result IsError = false, want true")
	}
	if len(structured) != 6 {
		t.Fatalf("direct error structured content = %#v, want four standard fields plus tool_name and server", structured)
	}
	if got := structured["code"]; got != code {
		t.Errorf("direct error code = %v, want %q", got, code)
	}
	if got := structured["message"]; got != message {
		t.Errorf("direct error message = %v, want %q", got, message)
	}
	if got, ok := structured["retryable"].(bool); !ok || got {
		t.Errorf("direct error retryable = %#v, want false", structured["retryable"])
	}
	if got := structured["execution_state"]; got != executionState {
		t.Errorf("direct error execution_state = %v, want %q", got, executionState)
	}
	if got := structured["tool_name"]; got != toolName {
		t.Errorf("direct error tool_name = %v, want %q", got, toolName)
	}
	if got := structured["server"]; got != server {
		t.Errorf("direct error server = %v, want %q", got, server)
	}
	if _, exists := structured["property_path"]; exists {
		t.Errorf("direct error unexpectedly has property_path: %#v", structured)
	}
}

func assertDirectErrorResult(t *testing.T, result *mcp.CallToolResult, code, message, executionState, toolName, server string) {
	t.Helper()
	if result == nil {
		t.Fatal("direct error result is nil")
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("direct error structured content has type %T, want an object", result.StructuredContent)
	}
	assertDirectErrorFields(t, result.IsError, structured, code, message, executionState, toolName, server)
	assertFailureTextMatchesStructured(t, result)
}

func TestProgressiveMetadataCapturedDirectExecution(t *testing.T) {
	upstream := &directExecutionUpstream{
		calls:   make(chan directExecutionCall, 1),
		started: make(chan struct{}),
		release: make(chan struct{}),
		result:  json.RawMessage(`{"content":[{"type":"text","text":"captured-result"}]}`),
	}
	harness, sessionID, owner, projection, projected, assembly := newDirectExecutionFixture(t, upstream)
	name := projection.tools[0].Name
	coordinator := harness.surface.projectionCoordinator()
	captured := make(chan struct{})
	resume := make(chan struct{})
	var resumeOnce sync.Once
	resumeCall := func() { resumeOnce.Do(func() { close(resume) }) }
	releaseUpstream := func() {
		select {
		case <-upstream.release:
		default:
			close(upstream.release)
		}
	}
	coordinator.testAfterDirectCapture = func() {
		close(captured)
		<-resume
	}
	defer func() {
		resumeCall()
		coordinator.testAfterDirectCapture = nil
		releaseUpstream()
	}()

	response := make(chan progressiveHTTPResponse, 1)
	go func() {
		response <- harness.send(t, http.MethodPost, sessionID, directCallBody(name, `{"captured":"value"}`), nil)
	}()
	select {
	case <-captured:
	case <-time.After(5 * time.Second):
		t.Fatal("direct call did not reach its captured-admission barrier")
	}
	// Make the live schema stricter after capture; execution must keep validating
	// against the schema paired with the admitted binding.
	currentProjection := cloneDirectTestProjection(coordinator, owner)
	currentTool := currentProjection.byName[name]
	currentTool.binding = cloneProjectionBinding(currentTool.binding)
	currentSchema := json.RawMessage(`{"type":"object","required":["live"]}`)
	currentTool.binding.Def.InputSchema = append(json.RawMessage(nil), currentSchema...)
	currentTool.inputSchema = append(json.RawMessage(nil), currentSchema...)
	currentProjection.byName[name] = currentTool
	replaceDirectTestProjection(coordinator, owner, currentProjection)

	server := assembly.servers[projected.binding.ServerID]
	if leases := trackerLeaseCount(server.tracker); leases != 1 {
		t.Errorf("captured direct admission owns %d leases, want 1", leases)
	}
	coordinator.server.RemoveTools(name)
	next := &Assembly{servers: make(map[string]ServerRuntime)}
	if err := harness.surface.runtime.accept(next, assembly); err != nil {
		t.Fatalf("advance accepted runtime: %v", err)
	}
	retirePrevious(assembly, next, ReloadDeps{Close: func(core.Upstream) error { return nil }})
	resumeCall()

	select {
	case <-upstream.started:
	case <-time.After(5 * time.Second):
		t.Fatal("admitted direct call did not dispatch after registry removal and runtime advancement")
	}
	barrierAvailable := make(chan struct{})
	go func() {
		coordinator.barrier.Lock()
		coordinator.barrier.Unlock()
		close(barrierAvailable)
	}()
	select {
	case <-barrierAvailable:
	case <-time.After(5 * time.Second):
		t.Fatal("coordination barrier remained held during upstream execution")
	}
	releaseUpstream()

	var got progressiveHTTPResponse
	select {
	case got = <-response:
	case <-time.After(5 * time.Second):
		t.Fatal("direct call did not return after upstream release")
	}
	if got.Response == nil || got.Response.StatusCode != http.StatusOK || !strings.Contains(string(got.body), "captured-result") {
		t.Fatalf("captured direct result was not preserved: %#v %s", got.Response, got.body)
	}
	call := <-upstream.calls
	if call.serverID != projected.binding.ServerID || call.rawName != projected.binding.RawName || string(call.args) != `{"captured":"value"}` {
		t.Fatalf("dispatch did not use captured binding and raw arguments: %#v", call)
	}
	if leases := trackerLeaseCount(server.tracker); leases != 0 {
		t.Fatalf("captured lease remains after completion: %d", leases)
	}
}

func TestProgressiveMetadataDirectLeaseOwnership(t *testing.T) {
	upstream := &directExecutionUpstream{
		calls:   make(chan directExecutionCall, 1),
		started: make(chan struct{}),
		release: make(chan struct{}),
		result:  json.RawMessage(`{"content":[{"type":"text","text":"lease-result"}]}`),
	}
	harness, sessionID, _, projection, projected, assembly := newDirectExecutionFixture(t, upstream)
	name := projection.tools[0].Name
	server := assembly.servers[projected.binding.ServerID]
	coordinator := harness.surface.projectionCoordinator()
	captured := make(chan struct{})
	resume := make(chan struct{})
	var resumeOnce sync.Once
	resumeCall := func() { resumeOnce.Do(func() { close(resume) }) }
	releaseUpstream := func() {
		select {
		case <-upstream.release:
		default:
			close(upstream.release)
		}
	}
	coordinator.testAfterDirectCapture = func() {
		close(captured)
		<-resume
	}
	defer func() {
		resumeCall()
		coordinator.testAfterDirectCapture = nil
		releaseUpstream()
	}()

	drained := make(chan struct{}, 1)
	response := make(chan progressiveHTTPResponse, 1)
	go func() {
		response <- harness.send(t, http.MethodPost, sessionID, directCallBody(name, `{}`), nil)
	}()
	select {
	case <-captured:
	case <-time.After(5 * time.Second):
		t.Fatal("direct call did not reach lease transfer")
	}
	if leases := trackerLeaseCount(server.tracker); leases != 1 {
		t.Errorf("lease count before adapter transfer is %d, want 1", leases)
	}
	server.tracker.retire(func() { drained <- struct{}{} })
	select {
	case <-drained:
		t.Fatal("assembly drained while the direct adapter still owned its lease")
	default:
	}
	resumeCall()
	select {
	case <-upstream.started:
	case <-time.After(5 * time.Second):
		t.Fatal("accepted direct call did not reach upstream")
	}
	select {
	case <-drained:
		t.Fatal("assembly drained before execution released its lease")
	default:
	}
	releaseUpstream()
	select {
	case got := <-response:
		if got.Response == nil || got.Response.StatusCode != http.StatusOK || !strings.Contains(string(got.body), "lease-result") {
			t.Fatalf("direct result changed while owning lease: %#v %s", got.Response, got.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("direct call did not return")
	}
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("transferred lease did not drain after execution")
	}
	if leases := trackerLeaseCount(server.tracker); leases != 0 {
		t.Fatalf("lease count after execution is %d, want 0", leases)
	}
	if got := len(upstream.calls); got != 1 {
		t.Fatalf("upstream dispatch count is %d, want 1", got)
	}
	t.Run("validation error releases transferred lease", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		schema := json.RawMessage(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, schema)
		server := assembly.servers[projected.binding.ServerID]
		drained := make(chan struct{}, 1)
		server.tracker.retire(func() { drained <- struct{}{} })
		result, err := execution.call(context.Background(), json.RawMessage(`[]`))
		if err != nil || result == nil {
			t.Fatalf("validation result: result=%#v err=%v", result, err)
		}
		assertDirectErrorResult(t, result, "invalid_arguments", "arguments do not satisfy the tool's stored input schema", core.ExecutionNotStarted, publishedToolName(projected.binding.ServerID, projected.binding.RawName), projected.binding.ServerID)
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("validation rejection did not release the transferred lease")
		}
		if leases := trackerLeaseCount(server.tracker); leases != 0 {
			t.Errorf("validation rejection retained %d leases, want 0", leases)
		}
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("invalid arguments dispatched %d upstream calls", got)
		}
	})
	t.Run("upstream error releases lease", func(t *testing.T) {
		upstream := &directExecutionUpstream{
			calls:  make(chan directExecutionCall, 1),
			result: json.RawMessage(`{}`),
			outcome: &core.UpstreamOutcome{Failure: &core.UpstreamFailure{
				Code: "upstream_failed", ExecutionState: core.ExecutionUnknown,
			}},
		}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
		server := assembly.servers[projected.binding.ServerID]
		drained := make(chan struct{}, 1)
		server.tracker.retire(func() { drained <- struct{}{} })
		result, err := execution.call(context.Background(), json.RawMessage(`{}`))
		if err != nil || result == nil {
			t.Fatalf("upstream error mapping: result=%#v err=%v", result, err)
		}
		assertDirectErrorResult(t, result, "upstream_failed", "the upstream call did not complete", core.ExecutionUnknown, publishedToolName(projected.binding.ServerID, projected.binding.RawName), projected.binding.ServerID)
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("upstream error did not release the transferred lease")
		}
		if leases := trackerLeaseCount(server.tracker); leases != 0 {
			t.Errorf("upstream error retained %d leases, want 0", leases)
		}
		if got := len(upstream.calls); got != 1 {
			t.Fatalf("upstream error dispatch count is %d, want 1", got)
		}
	})
	t.Run("tool-reported error preserves upstream result", func(t *testing.T) {
		upstream := &directExecutionUpstream{
			calls:  make(chan directExecutionCall, 1),
			result: json.RawMessage(`{"content":[{"type":"text","text":"upstream-reported failure"}],"structuredContent":{"origin":"upstream","details":{"count":2}},"isError":true}`),
		}
		harness, sessionID, _, projection, projected, _ := newDirectExecutionFixture(t, upstream)
		got := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
		if got.Response == nil || got.Response.StatusCode != http.StatusOK {
			t.Fatalf("tool-reported error response: %#v %s", got.Response, got.body)
		}
		result := decodeDirectToolResponse(t, got.body).Result
		if !result.IsError {
			t.Fatal("tool-reported error lost IsError=true")
		}
		if len(result.Content) != 1 || result.Content[0].Type != "text" || result.Content[0].Text != "upstream-reported failure" {
			t.Fatalf("tool-reported error content = %#v, want the original upstream text block", result.Content)
		}
		details, ok := result.StructuredContent["details"].(map[string]any)
		if len(result.StructuredContent) != 4 || !ok || result.StructuredContent["origin"] != "upstream" || len(details) != 1 || details["count"] != float64(2) || result.StructuredContent["tool_name"] != publishedToolName(projected.binding.ServerID, projected.binding.RawName) || result.StructuredContent["server"] != projected.binding.ServerID {
			t.Fatalf("tool-reported error structured content = %#v, want upstream fields plus tool_name and server", result.StructuredContent)
		}
		if _, substituted := result.StructuredContent["code"]; substituted {
			t.Fatalf("tool-reported error was replaced with a bridge error envelope: %#v", result.StructuredContent)
		}
		if got := len(upstream.calls); got != 1 {
			t.Fatalf("tool-reported error dispatch count is %d, want 1", got)
		}
		if leases := trackerLeaseCount(harness.assembly.servers[projected.binding.ServerID].tracker); leases != 0 {
			t.Fatalf("tool-reported error retained %d leases", leases)
		}
	})
	t.Run("cancellation releases lease", func(t *testing.T) {
		upstream := &directExecutionUpstream{
			calls:         make(chan directExecutionCall, 1),
			started:       make(chan struct{}),
			waitForCancel: true,
		}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
		server := assembly.servers[projected.binding.ServerID]
		drained := make(chan struct{}, 1)
		server.tracker.retire(func() { drained <- struct{}{} })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan struct{})
		var result *mcp.CallToolResult
		var callErr error
		go func() {
			result, callErr = execution.call(ctx, json.RawMessage(`{}`))
			close(done)
		}()
		select {
		case <-upstream.started:
		case <-time.After(5 * time.Second):
			t.Fatal("cancel test did not reach upstream")
		}
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled execution did not return")
		}
		if callErr != nil {
			t.Fatalf("cancelled execution returned error: %v", callErr)
		}
		assertDirectErrorResult(t, result, "cancelled", "the upstream call did not complete", core.ExecutionUnknown, publishedToolName(projected.binding.ServerID, projected.binding.RawName), projected.binding.ServerID)
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("cancellation did not release the transferred lease")
		}
		if leases := trackerLeaseCount(server.tracker); leases != 0 {
			t.Errorf("cancelled execution retained %d leases, want 0", leases)
		}
		if got := len(upstream.calls); got != 1 {
			t.Errorf("cancelled execution dispatch count is %d, want 1", got)
		}
	})
	t.Run("panic unwinding releases lease", func(t *testing.T) {
		upstream := &directExecutionUpstream{
			calls:       make(chan directExecutionCall, 1),
			panicOnCall: true,
		}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
		server := assembly.servers[projected.binding.ServerID]
		drained := make(chan struct{}, 1)
		server.tracker.retire(func() { drained <- struct{}{} })
		var panicValue any
		func() {
			defer func() { panicValue = recover() }()
			_, _ = execution.call(context.Background(), json.RawMessage(`{}`))
		}()
		if panicValue == nil {
			t.Fatal("upstream panic did not unwind through the bound adapter")
		}
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("panic unwinding did not release the transferred lease")
		}
	})
	t.Run("pre-transfer panic releases admission lease", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		coordinator := harness.surface.projectionCoordinator()
		execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
		server := assembly.servers[projected.binding.ServerID]
		drained := make(chan struct{}, 2)
		var leasesAtCapture int
		sentinel := &struct{ message string }{message: "before transfer"}
		coordinator.testAfterDirectCapture = func() {
			leasesAtCapture = trackerLeaseCount(server.tracker)
			server.tracker.retire(func() { drained <- struct{}{} })
			panic(sentinel)
		}
		defer func() { coordinator.testAfterDirectCapture = nil }()

		var panicValue any
		func() {
			defer func() { panicValue = recover() }()
			_, _ = harness.surface.callDirectExecution(context.Background(), execution, json.RawMessage(`{}`))
		}()
		if panicValue != sentinel {
			t.Fatalf("pre-transfer panic = %#v, want sentinel %#v", panicValue, sentinel)
		}
		if leasesAtCapture != 1 {
			t.Fatalf("lease count at capture was %d, want 1", leasesAtCapture)
		}
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("pre-transfer panic did not release the admission lease")
		}
		select {
		case <-drained:
			t.Fatal("pre-transfer panic drained the server more than once")
		default:
		}
		if leases := trackerLeaseCount(server.tracker); leases != 0 {
			t.Fatalf("pre-transfer panic retained %d leases", leases)
		}
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("pre-transfer panic dispatched %d upstream calls", got)
		}
	})
	t.Run("invisible names and stale projections do not dispatch", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, sessionA, ownerA, projectionA, projected, assembly := newDirectExecutionFixture(t, upstream)
		name := projectionA.tools[0].Name
		for _, hidden := range []string{"unknown-name", "undiscovered-name"} {
			harness.send(t, http.MethodPost, sessionA, directCallBody(hidden, `{}`), nil)
		}
		sessionB := harness.initialize(t)
		harness.send(t, http.MethodPost, sessionB, `{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, nil)
		ownerB := harness.owner(t, sessionB)
		originalB := harness.projection(ownerB)

		inconsistent := cloneDirectTestProjection(harness.surface.projectionCoordinator(), ownerB)
		inconsistent.owner = ownerA
		replaceDirectTestProjection(harness.surface.projectionCoordinator(), ownerB, inconsistent)
		harness.send(t, http.MethodPost, sessionB, directCallBody(name, `{}`), nil)
		replaceDirectTestProjection(harness.surface.projectionCoordinator(), ownerB, originalB)

		stale := cloneDirectTestProjection(harness.surface.projectionCoordinator(), ownerB)
		stale.runtimeGeneration = assembly.Generation() - 1
		replaceDirectTestProjection(harness.surface.projectionCoordinator(), ownerB, stale)
		harness.send(t, http.MethodPost, sessionB, directCallBody(name, `{}`), nil)
		replaceDirectTestProjection(harness.surface.projectionCoordinator(), ownerB, originalB)

		coordinator := harness.surface.projectionCoordinator()
		coordinator.barrier.Lock()
		coordinator.acceptedGeneration = assembly.Generation() + 1
		coordinator.barrier.Unlock()
		harness.send(t, http.MethodPost, sessionA, directCallBody(name, `{}`), nil)
		coordinator.barrier.Lock()
		coordinator.acceptedGeneration = assembly.Generation()
		coordinator.barrier.Unlock()

		removeDirectTestProjectionTool(coordinator, ownerA, name)
		harness.send(t, http.MethodPost, sessionA, directCallBody(name, `{}`), nil)
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("invisible direct names dispatched %d upstream calls", got)
		}
		if leases := trackerLeaseCount(assembly.servers[projected.binding.ServerID].tracker); leases != 0 {
			t.Fatalf("rejected direct calls retained %d leases", leases)
		}
	})
	t.Run("inconsistent captured schema rejects admission", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, sessionID, owner, projection, projected, assembly := newDirectExecutionFixture(t, upstream)
		name := projection.tools[0].Name
		inconsistent := cloneDirectTestProjection(harness.surface.projectionCoordinator(), owner)
		current := inconsistent.byName[name]
		current.inputSchema = append(append(json.RawMessage(nil), current.inputSchema...), ' ')
		inconsistent.byName[name] = current
		replaceDirectTestProjection(harness.surface.projectionCoordinator(), owner, inconsistent)

		got := harness.send(t, http.MethodPost, sessionID, directCallBody(name, `{}`), nil)
		if got.Response == nil || got.Response.StatusCode != http.StatusOK {
			t.Fatalf("inconsistent-schema rejection response: %#v %s", got.Response, got.body)
		}
		result := decodeDirectToolResponse(t, got.body).Result
		assertDirectErrorFields(t, result.IsError, result.StructuredContent, "catalog_changed", "the catalog revision changed", core.ExecutionNotStarted, publishedToolName(projected.binding.ServerID, projected.binding.RawName), projected.binding.ServerID)
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("inconsistent-schema call dispatched %d upstream calls", got)
		}
		if leases := trackerLeaseCount(assembly.servers[projected.binding.ServerID].tracker); leases != 0 {
			t.Fatalf("inconsistent-schema rejection retained %d leases", leases)
		}
	})
	t.Run("draining server rejects without dispatch", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, sessionID, _, projection, projected, assembly := newDirectExecutionFixture(t, upstream)
		server := assembly.servers[projected.binding.ServerID]
		server.tracker.retire(func() {})
		harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("draining direct call dispatched %d upstream calls", got)
		}
		if leases := trackerLeaseCount(server.tracker); leases != 0 {
			t.Fatalf("draining rejection retained %d leases", leases)
		}
	})
}

func TestUpstreamErrorCarriesAttribution(t *testing.T) {
	execute := func(t *testing.T, rawResult string) (directToolResultWire, projectedTool, *progressiveSessionHarness) {
		t.Helper()
		upstream := &directExecutionUpstream{
			calls:  make(chan directExecutionCall, 1),
			result: json.RawMessage(rawResult),
		}
		harness, sessionID, _, projection, projected, _ := newDirectExecutionFixture(t, upstream)
		response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
		if response.Response == nil || response.Response.StatusCode != http.StatusOK {
			t.Fatalf("upstream error response: %#v %s", response.Response, response.body)
		}
		result := decodeDirectToolResponse(t, response.body).Result
		if !result.IsError {
			t.Fatal("upstream error lost IsError=true")
		}
		if len(result.Content) != 1 || result.Content[0].Type != "text" || result.Content[0].Text != "upstream-reported failure" {
			t.Fatalf("upstream error content = %#v, want the original upstream text block", result.Content)
		}
		if got := len(upstream.calls); got != 1 {
			t.Fatalf("upstream error dispatch count is %d, want 1", got)
		}
		if leases := trackerLeaseCount(harness.assembly.servers[projected.binding.ServerID].tracker); leases != 0 {
			t.Fatalf("upstream error retained %d leases", leases)
		}
		return result, projected, harness
	}
	assertAttribution := func(t *testing.T, structured map[string]any, projected projectedTool) {
		t.Helper()
		if structured["tool_name"] != publishedToolName(projected.binding.ServerID, projected.binding.RawName) || structured["server"] != projected.binding.ServerID {
			t.Fatalf("upstream error attribution = %#v, want tool_name and server from the binding", structured)
		}
	}

	t.Run("missing structured content", func(t *testing.T) {
		result, projected, _ := execute(t, `{"content":[{"type":"text","text":"upstream-reported failure"}],"isError":true}`)
		if len(result.StructuredContent) != 2 {
			t.Fatalf("upstream error structured content = %#v, want exactly tool_name and server", result.StructuredContent)
		}
		assertAttribution(t, result.StructuredContent, projected)
		for _, key := range []string{"code", "message", "execution_state", "retryable"} {
			if _, exists := result.StructuredContent[key]; exists {
				t.Errorf("upstream error synthesized %q: %#v", key, result.StructuredContent)
			}
		}
	})
	t.Run("preserves upstream fields", func(t *testing.T) {
		result, projected, _ := execute(t, `{"content":[{"type":"text","text":"upstream-reported failure"}],"structuredContent":{"code":"not_found","message":"upstream message","retryable":true},"isError":true}`)
		if len(result.StructuredContent) != 5 || result.StructuredContent["code"] != "not_found" || result.StructuredContent["message"] != "upstream message" || result.StructuredContent["retryable"] != true {
			t.Fatalf("upstream error structured content = %#v, want upstream fields preserved with attribution", result.StructuredContent)
		}
		assertAttribution(t, result.StructuredContent, projected)
	})
	t.Run("preserves upstream tool name", func(t *testing.T) {
		result, projected, _ := execute(t, `{"content":[{"type":"text","text":"upstream-reported failure"}],"structuredContent":{"tool_name":"upstream-tool"},"isError":true}`)
		if len(result.StructuredContent) != 2 || result.StructuredContent["tool_name"] != "upstream-tool" || result.StructuredContent["server"] != projected.binding.ServerID {
			t.Fatalf("upstream error structured content = %#v, want upstream tool_name and attributed server", result.StructuredContent)
		}
	})
	t.Run("replaces non-object structured content", func(t *testing.T) {
		upstream := &directExecutionUpstream{
			calls:  make(chan directExecutionCall, 1),
			result: json.RawMessage(`{"content":[{"type":"text","text":"upstream-reported failure"}],"structuredContent":"upstream details","isError":true}`),
		}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
		result, err := execution.call(context.Background(), json.RawMessage(`{}`))
		if err != nil || result == nil {
			t.Fatalf("non-object upstream error result: result=%#v err=%v", result, err)
		}
		if !result.IsError || len(result.Content) != 1 {
			t.Fatalf("non-object upstream error result = %#v, want one upstream text block and IsError=true", result)
		}
		text, ok := result.Content[0].(*mcp.TextContent)
		if !ok || text.Text != "upstream-reported failure" {
			t.Fatalf("non-object upstream error content = %#v, want the original upstream text", result.Content)
		}
		structured, ok := result.StructuredContent.(map[string]any)
		if !ok || len(structured) != 2 {
			t.Fatalf("non-object upstream error structured content = %#v, want exactly tool_name and server", result.StructuredContent)
		}
		assertAttribution(t, structured, projected)
		if got := len(upstream.calls); got != 1 {
			t.Fatalf("non-object upstream error dispatch count is %d, want 1", got)
		}
		if leases := trackerLeaseCount(assembly.servers[projected.binding.ServerID].tracker); leases != 0 {
			t.Fatalf("non-object upstream error retained %d leases", leases)
		}
	})
	t.Run("preserves origin and details while adding attribution", func(t *testing.T) {
		result, projected, _ := execute(t, `{"content":[{"type":"text","text":"upstream-reported failure"}],"structuredContent":{"origin":"upstream","details":{"count":2}},"isError":true}`)
		details, ok := result.StructuredContent["details"].(map[string]any)
		if len(result.StructuredContent) != 4 || !ok || result.StructuredContent["origin"] != "upstream" || len(details) != 1 || details["count"] != float64(2) {
			t.Fatalf("upstream error structured content = %#v, want all upstream fields preserved", result.StructuredContent)
		}
		assertAttribution(t, result.StructuredContent, projected)
		if _, exists := result.StructuredContent["code"]; exists {
			t.Fatalf("upstream error synthesized code: %#v", result.StructuredContent)
		}
	})
	t.Run("admission errors retain their bridge shape", func(t *testing.T) {
		upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
		harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
		execution := directAdapterForTest(t, harness.surface, assembly, projected, json.RawMessage(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`))
		result, err := execution.call(context.Background(), json.RawMessage(`[]`))
		if err != nil || result == nil {
			t.Fatalf("admission error result: result=%#v err=%v", result, err)
		}
		assertDirectErrorResult(t, result, "invalid_arguments", "arguments do not satisfy the tool's stored input schema", core.ExecutionNotStarted, publishedToolName(projected.binding.ServerID, projected.binding.RawName), projected.binding.ServerID)
		if got := len(upstream.calls); got != 0 {
			t.Fatalf("admission error dispatched %d upstream calls", got)
		}
	})
}

func TestPinnedCallRejectionAttributionSources(t *testing.T) {
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
	harness, sessionID, _, projection, _, _ := newDirectExecutionFixture(t, upstream)
	name := projection.tools[0].Name
	var stdout, stderr bytes.Buffer
	harness.surface.logger = observe.NewLogger(&stdout, &stderr)
	logs := func() []map[string]any {
		t.Helper()
		var records []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(stdout.String()+stderr.String()), "\n") {
			if line == "" {
				continue
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatalf("decode pinned admission log: %v; line=%q", err, line)
			}
			if record["event"] == "mcp_complete" {
				records = append(records, record)
			}
		}
		return records
	}
	withoutRequest, err := harness.surface.callPinnedTool(context.Background(), nil, name, nil)
	if err != nil {
		t.Fatal(err)
	}
	withoutRequestPayload := withoutRequest.StructuredContent.(map[string]any)
	if !withoutRequest.IsError || len(withoutRequestPayload) != 4 || withoutRequestPayload["tool_name"] != nil || withoutRequestPayload["server"] != nil {
		t.Fatalf("nil-request pinned rejection = %#v", withoutRequestPayload)
	}
	nilLogs := logs()
	if len(nilLogs) != 1 || nilLogs[0]["server"] != nil || nilLogs[0]["tool"] != nil {
		t.Fatalf("nil-request admission log = %#v", nilLogs)
	}
	stdout.Reset()
	stderr.Reset()

	probeServer := NewMCPServer()
	probeName := "owner-rejection-probe"
	probeServer.AddTool(&mcp.Tool{Name: probeName, InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, original *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		request := *original
		request.Params = &mcp.CallToolParamsRaw{Name: name, Arguments: json.RawMessage(`{}`)}
		request.Extra = &mcp.RequestExtra{Header: http.Header{sessionIDHeader: []string{sessionID}, exposureEpochHeaderName: []string{"0"}}}
		return harness.surface.callPinnedTool(ctx, &request, name, nil)
	})
	inbound := NewInboundHandler(NewStreamableHandler(probeServer), [][32]byte{sha256.Sum256([]byte(sessionTestToken))}, InboundOptions{ToolSurface: harness.surface})
	testHTTP := httptest.NewServer(inbound)
	t.Cleanup(testHTTP.Close)
	client := connectProgressiveDiscoveryClient(t, testHTTP, sessionTestToken)
	result, err := client.CallTool(context.Background(), &mcp.CallToolParams{Name: probeName, Arguments: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}

	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("pre-binding pinned payload has type %T", result.StructuredContent)
	}
	wantTool := boundedAttributionValue(name, maxAttributedToolNameBytes)
	if !result.IsError || len(payload) != 5 || payload["tool_name"] != wantTool || payload["server"] != nil {
		t.Fatalf("pre-binding pinned rejection = %#v", payload)
	}
	ownerLogs := logs()
	if len(ownerLogs) != 1 || ownerLogs[0]["tool"] != wantTool || ownerLogs[0]["server"] != nil {
		t.Fatalf("pre-binding admission log = %#v", ownerLogs)
	}
	if got := len(upstream.calls); got != 0 {
		t.Fatalf("pinned rejection dispatched %d upstream calls", got)
	}
}

// Live #185 (2026-12-14) TC-1/TC-2: portainer docker_proxy /containers/json
// returns a wrapped content carrier
// {"content":[{"type":"text","text":"[<array>]"}]} instead of the plain
// array / {"result":"<array>"} shapes above. Projection must unwrap it,
// project, and rewrap in the same carrier shape.
func TestLive185ContentCarrierProjection(t *testing.T) {
	containers := []any{map[string]any{"Id": "ctr-1", "Names": []any{"/web"}, "State": "running", "Image": "nginx", "Hidden": "drop"}}
	containerJSON := mustProjectionJSON(t, containers)
	want := []any{map[string]any{"Id": "ctr-1", "Name": "/web", "State": "running", "Image": "nginx"}}
	args := json.RawMessage(`{"environment_id":3,"path":"/containers/json"}`)
	carrierText := string(mustProjectionJSON(t, map[string]any{
		"content": []any{map[string]any{"type": "text", "text": string(containerJSON)}},
	}))

	t.Run("direct content carrier", func(t *testing.T) {
		result := mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: carrierText}}}
		decision := applyDirectProjection(&result, "portainer", "docker_proxy", args, projectionTestBudget)
		if !decision.Applied || decision.Reason != "" {
			t.Fatalf("decision = %#v", decision)
		}
		outer, err := decodeProjectionJSON([]byte(result.Content[0].(*mcp.TextContent).Text))
		if err != nil {
			t.Fatal(err)
		}
		outerMap, ok := outer.(map[string]any)
		if !ok {
			t.Fatalf("projected carrier lost wrapper: %#v", outer)
		}
		blocks, ok := outerMap["content"].([]any)
		if !ok || len(blocks) != 1 {
			t.Fatalf("projected carrier content = %#v", outerMap["content"])
		}
		inner := blocks[0].(map[string]any)["text"].(string)
		if got := decodeProjectionList(t, inner); len(got) != 1 {
			t.Fatalf("projected inner = %#v", got)
		} else if got[0].(map[string]any)["Name"] != "/web" {
			t.Fatalf("projected inner name = %#v", got)
		}
		assertDisclosure(t, result.StructuredContent.(map[string]any), true, "portainer.docker_proxy /containers/json", projectionModeDefault, []string{"Id", "Name", "State", "Image"}, "")
	})

	t.Run("multiplexer content carrier", func(t *testing.T) {
		raw, upstream := fakeProjectionUpstream(t, carrierText, nil, false, nil)
		decision, err := decideProjection("portainer", "docker_proxy", "/containers/json", map[string]any{"path": "/containers/json"}, 0, projectionTestBudget)
		if err != nil {
			t.Fatal(err)
		}
		decision, err = transformProjectionResult(&upstream, decision, "portainer", "docker_proxy", "/containers/json", map[string]any{"path": "/containers/json"}, projectionTestBudget)
		if err != nil || !decision.Applied {
			t.Fatalf("decision=%#v err=%v string(carrier)=%s", decision, err, carrierText)
		}
		value, err := multiplexerUpstreamResult(raw, upstream, decision)
		if err != nil {
			t.Fatal(err)
		}
		obj := value.(map[string]any)
		block := obj["content"].([]any)[0].(map[string]any)
		got := decodeProjectionList(t, block["text"].(string))
		if len(got) != 1 || got[0].(map[string]any)["Image"] != "nginx" {
			t.Fatalf("multiplexer projected = %#v", got)
		}
		_ = want
	})

	t.Run("structured result content carrier", func(t *testing.T) {
		structured := map[string]any{"result": map[string]any{
			"content": []any{map[string]any{"type": "text", "text": string(containerJSON)}},
		}}
		_, upstream := fakeProjectionUpstream(t, string(containerJSON), structured, false, nil)
		decision, err := decideProjection("portainer", "docker_proxy", "/containers/json", map[string]any{"path": "/containers/json"}, 0, projectionTestBudget)
		if err != nil {
			t.Fatal(err)
		}
		decision, err = transformProjectionResult(&upstream, decision, "portainer", "docker_proxy", "/containers/json", map[string]any{"path": "/containers/json"}, projectionTestBudget)
		if err != nil || !decision.Applied {
			t.Fatalf("decision=%#v err=%v", decision, err)
		}
		sc := upstream.StructuredContent.(map[string]any)
		carrier, ok := sc["result"].(map[string]any)
		if !ok {
			t.Fatalf("structured result carrier lost: %#v", sc["result"])
		}
		block := carrier["content"].([]any)[0].(map[string]any)
		got := decodeProjectionList(t, block["text"].(string))
		if len(got) != 1 || got[0].(map[string]any)["State"] != "running" {
			t.Fatalf("structured projected = %#v", got)
		}
		if _, hidden := got[0].(map[string]any)["Hidden"]; hidden {
			t.Fatalf("structured projected kept hidden: %#v", got)
		}
	})
}

// Live #185 TC-3: upstream select already applied by the server
// (applied:false reason:upstream_select_present) must not advertise the
// bridge default fields as if they were the selection.
func TestLive185SelectDisclosureOmitsFields(t *testing.T) {
	decision, err := decideProjection("portainer", "docker_proxy", "/containers/json", map[string]any{"path": "/containers/json", "select": "name,state"}, 0, projectionTestBudget)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Applied || decision.Reason != projectionReasonUpstreamSelectPresent {
		t.Fatalf("decision=%#v", decision)
	}
	disclosure := projectionDisclosure(decision)
	if _, present := disclosure["fields"]; present {
		t.Fatalf("select disclosure carries fields: %#v", disclosure)
	}
	if disclosure["reason"] != projectionReasonUpstreamSelectPresent || disclosure["applied"] != false {
		t.Fatalf("disclosure=%#v", disclosure)
	}
}

// TestDirectPathSchemaRejectRecordsSchemaValidation proves the direct-path
// stored-schema rejections record schema_validation/invalid_configuration
// exactly once at each return site, attributed to the tool's upstream server,
// with zero upstream dispatches.
func TestDirectPathSchemaRejectRecordsSchemaValidation(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	upstream := &directExecutionUpstream{calls: make(chan directExecutionCall, 1)}
	harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
	harness.surface.cfg.Metrics = metrics
	schemaValidation := []string{`server="alpha"`, `stage="schema_validation"`}
	before := errorExposition(t, metrics, schemaValidation...)

	schema := json.RawMessage(`{"type":"object","properties":{"x":{"$ref":"#/$defs/missing"}}}`)
	execution := directAdapterForTest(t, harness.surface, assembly, projected, schema)
	result, err := execution.call(context.Background(), json.RawMessage(`{}`))
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("schema reject result: result=%#v err=%v", result, err)
	}
	if got := errorExposition(t, metrics, schemaValidation...) - before; got != 1 {
		t.Fatalf("direct schema reject recorded %v schema_validation series, want exactly 1", got)
	}
	if got := len(upstream.calls); got != 0 {
		t.Fatalf("schema reject dispatched %d upstream calls, want 0", got)
	}
}

// TestDirectPathDispatchErrorRecordsClassifierTuple proves the direct path
// records one classified failure at its dispatch-error return through the
// identical shared classifier — mutually exclusive with the catalog path.
func TestDirectPathDispatchErrorRecordsClassifierTuple(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	upstream := &directExecutionUpstream{
		calls: make(chan directExecutionCall, 1),
		outcome: &core.UpstreamOutcome{Failure: &core.UpstreamFailure{
			Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted,
			Origin: core.OriginAdmissionRefusal,
		}},
	}
	harness, _, _, _, projected, assembly := newDirectExecutionFixture(t, upstream)
	harness.surface.cfg.Metrics = metrics
	admission := []string{`stage="admission"`, `reason="admission_failed"`}
	transport := []string{`stage="upstream_transport"`}
	beforeAdmission := errorExposition(t, metrics, admission...)
	beforeTransport := errorExposition(t, metrics, transport...)

	execution := directAdapterForTest(t, harness.surface, assembly, projected, nil)
	result, err := execution.call(context.Background(), json.RawMessage(`{}`))
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("dispatch failure result: result=%#v err=%v", result, err)
	}
	if got := errorExposition(t, metrics, admission...) - beforeAdmission; got != 1 {
		t.Fatalf("direct dispatch refusal recorded %v admission series, want exactly 1", got)
	}
	if got := errorExposition(t, metrics, transport...) - beforeTransport; got != 0 {
		t.Fatalf("direct dispatch refusal leaked %v into transport, want 0", got)
	}
}
