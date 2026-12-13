package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// T8 composed wire verification (spec r11 line 88). Exercises the real
// composed server (serve.go wiring, runContext subprocess-in-process) over
// HTTP/JSON-RPC with a counting fake upstream. Production defects found here
// are reported to the owning task, never patched in T8.

const (
	authzStaticEnvA   = "AUTHZ_TOKEN_A"
	authzStaticEnvB   = "AUTHZ_TOKEN_B"
	authzStaticOld    = "authz-static-a-old"
	authzStaticNew    = "authz-static-a-new"
	authzStaticBInit  = "authz-static-b-init"
	authzStaticB2     = "authz-static-b-second"
	authzReadWire     = "alpha__read_note"
	authzWriteWire    = "alpha__write_note"
	authzPinnedWire   = "alpha__pinned_note"
	authzBigWire      = "alpha__big_note"
	authzRequiredChal = `Bearer error="insufficient_scope", scope="mcp:connect"`
)

type authzWireHarness struct {
	*oauthTestHarness
	configPath string
	dispatches *atomic.Int64
}

func (h *authzWireHarness) dispatchCount() int64 { return h.dispatches.Load() }

func authzConfigText(t *testing.T, path string, grantWriteToRead bool) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bridge config: %v", err)
	}
	text := string(raw)
	text = strings.Replace(text, "    - {env: SERVE_CLIENT_TOKEN}",
		"    - {env: AUTHZ_TOKEN_A, id: cred-a, tools: [{server: alpha, tool: read_note}]}\n"+
			"    - {env: AUTHZ_TOKEN_B, id: cred-b, tools: [{server: alpha, tool: read_note}]}", 1)
	if !strings.Contains(text, "AUTHZ_TOKEN_A") {
		t.Fatal("bearer_tokens block was not replaced")
	}
	readTools := "{tools: [{server: alpha, tool: read_note}, {server: alpha, tool: big_note}]}"
	if grantWriteToRead {
		readTools = "{tools: [{server: alpha, tool: read_note}, {server: alpha, tool: big_note}, {server: alpha, tool: write_note}]}"
	}
	block := "authorization:\n" +
		"  scopes:\n" +
		"    notes:read: " + readTools + "\n" +
		"    notes:write: {tools: [{server: alpha, tool: write_note}]}\n" +
		"    notes:prompts: {servers: [alpha]}\n"
	text = strings.Replace(text, "pins: []\n", block+"pins:\n  - {server: alpha, tool: pinned_note}\n", 1)
	if !strings.Contains(text, "authorization:") || !strings.Contains(text, "pinned_note") {
		t.Fatal("authorization/pins block was not injected")
	}
	return text
}

func startAuthzWireHarness(t *testing.T, extraEnv map[string]string) *authzWireHarness {
	t.Helper()
	if _, exists := os.LookupEnv("MCP_RESOURCE_URL"); !exists {
		t.Setenv("MCP_RESOURCE_URL", oauthResource)
	}
	t.Setenv("POCKET_ID_ISSUER", oauthIssuer)
	t.Setenv("MCP_REQUIRED_SCOPE", oauthScope)
	t.Setenv("SERVE_CLIENT_TOKEN", serveClientToken)
	t.Setenv("SERVE_EMBEDDING_KEY", serveEmbeddingKey)
	t.Setenv("MCP_SESSION_ADMISSION_ENABLED", "true")
	t.Setenv(authzStaticEnvA, authzStaticOld)
	t.Setenv(authzStaticEnvB, authzStaticBInit)
	for key, value := range extraEnv {
		t.Setenv(key, value)
	}

	// JWKS fixture identical in shape to serve_oauth_test.go.
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	public, err := jwk.FromRaw(&private.PublicKey)
	if err != nil {
		t.Fatalf("derive public jwk: %v", err)
	}
	if err := public.Set(jwk.KeyIDKey, oauthKeyID); err != nil {
		t.Fatalf("set kid: %v", err)
	}
	if err := public.Set(jwk.AlgorithmKey, jwa.RS256); err != nil {
		t.Fatalf("set alg: %v", err)
	}
	if err := public.Set(jwk.KeyUsageKey, jwk.ForSignature); err != nil {
		t.Fatalf("set usage: %v", err)
	}
	set := jwk.NewSet()
	if err := set.AddKey(public); err != nil {
		t.Fatalf("build jwks set: %v", err)
	}
	payload, err := json.Marshal(set)
	if err != nil {
		t.Fatalf("marshal jwks: %v", err)
	}
	var jwksFetches atomic.Int64
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		jwksFetches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(jwks.Close)
	t.Setenv("POCKET_ID_JWKS_URL", jwks.URL+"/.well-known/jwks.json")

	// Counting fake upstream: alpha with read/write/pinned/big tools + prompt.
	var dispatches atomic.Int64
	upstream := mcp.NewServer(&mcp.Implementation{Name: "authz-upstream", Version: "1"}, nil)
	schema := json.RawMessage(`{"type":"object","properties":{},"additionalProperties":true}`)
	addTool := func(name, text string) {
		upstream.AddTool(&mcp.Tool{Name: name, Description: name + " tool", InputSchema: schema},
			func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				dispatches.Add(1)
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
			})
	}
	addTool("read_note", "read-ok")
	addTool("write_note", "write-ok")
	addTool("pinned_note", "pinned-ok")
	upstream.AddTool(&mcp.Tool{Name: "big_note", Description: "big tool", InputSchema: schema},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			dispatches.Add(1)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{
				Text: strings.Repeat("x", 1<<19),
			}}}, nil
		})
	upstream.AddPrompt(&mcp.Prompt{Name: "alpha_prompt", Description: "alpha prompt"},
		func(_ context.Context, _ *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{
				Role: mcp.Role("user"), Content: &mcp.TextContent{Text: "prompt-ok"},
			}}}, nil
		})
	upstreamServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return upstream },
		&mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(upstreamServer.Close)
	embeddings := fakeEmbeddings(t)

	httpAddress := freeAddress(t)
	opsAddress := freeAddress(t)
	directory := t.TempDir()
	configPath := filepath.Join(directory, "bridge.yaml")
	writeBridgeConfig(t, configPath, httpAddress, opsAddress, filepath.Join(directory, "state"),
		embeddings.URL, []bridgeServerSpec{{id: "alpha", endpoint: upstreamServer.URL}})
	if err := os.WriteFile(configPath, []byte(authzConfigText(t, configPath, false)), 0o600); err != nil {
		t.Fatalf("write authorization config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stdout, stderr := &syncWriter{}, &syncWriter{}
	done := make(chan int, 1)
	go func() { done <- runContext(ctx, []string{"--config", configPath}, stdout, stderr) }()
	base := &oauthTestHarness{
		jwks: jwks, jwksFetches: &jwksFetches, private: private, public: public,
		httpURL: "http://" + httpAddress, opsURL: "http://" + opsAddress,
		ctx: ctx, cancel: cancel, done: done, stdout: stdout, stderr: stderr,
	}
	t.Cleanup(base.stop)
	harness := &authzWireHarness{oauthTestHarness: base, configPath: configPath, dispatches: &dispatches}
	harness.awaitLive(t)
	harness.awaitReady(t)
	return harness
}

// rpc performs one raw JSON-RPC POST and decodes the (possibly SSE-wrapped)
// response payload. Raw text is returned for substring assertions.
func (h *authzWireHarness) rpc(t *testing.T, token, sessionID, body string) (int, http.Header, map[string]any, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, h.httpURL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if sessionID != "" {
		request.Header.Set("Mcp-Session-Id", sessionID)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer response.Body.Close()
	raw, _ := readAll(response)
	text := strings.TrimSpace(raw)
	for _, line := range strings.Split(raw, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok && strings.TrimSpace(data) != "" {
			text = strings.TrimSpace(data)
		}
	}
	var payload map[string]any
	if text != "" {
		_ = json.Unmarshal([]byte(text), &payload)
	}
	return response.StatusCode, response.Header.Clone(), payload, raw
}

func rpcID(id int, method, params string) string {
	if params == "" {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q}`, id, method)
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params)
}

func (h *authzWireHarness) initialize(t *testing.T, token string) (int, http.Header, map[string]any) {
	t.Helper()
	status, header, payload, raw := h.rpc(t, token, "",
		rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-authz","version":"1"}}`))
	if status != http.StatusOK {
		t.Fatalf("initialize: status=%d want 200 body=%s", status, raw)
	}
	return status, header, payload
}

// callBridgeTool invokes a bridge builtin (call_tool/describe_tool/search_tools/
// retrieve_result) via tools/call.
func (h *authzWireHarness) callBridgeTool(t *testing.T, token, sessionID, builtin, args string) map[string]any {
	t.Helper()
	params := fmt.Sprintf(`{"name":%q,"arguments":%s}`, builtin, args)
	status, _, payload, raw := h.rpc(t, token, sessionID, rpcID(7, "tools/call", params))
	if status != http.StatusOK {
		t.Fatalf("%s: HTTP status=%d want 200 body=%s", builtin, status, raw)
	}
	result, _ := payload["result"].(map[string]any)
	if result == nil {
		t.Fatalf("%s: response lacks result: %s", builtin, raw)
	}
	return result
}

func callToolArgs(wireName string) string {
	return fmt.Sprintf(`{"tool_name":%q,"arguments":{}}`, wireName)
}

func structured(result map[string]any) map[string]any {
	sc, _ := result["structuredContent"].(map[string]any)
	return sc
}

func requireInsufficientScopeResult(t *testing.T, result map[string]any, what string) {
	t.Helper()
	if result["isError"] != true {
		t.Fatalf("%s: isError=%v want true (result=%v)", what, result["isError"], result)
	}
	sc := structured(result)
	if sc == nil || sc["code"] != "insufficient_scope" || sc["message"] != "insufficient scope" {
		t.Fatalf("%s: structuredContent=%v want {code:insufficient_scope,message:\"insufficient scope\"}", what, sc)
	}
}

func (h *authzWireHarness) authzLogCount() int {
	return strings.Count(h.stdout.String()+h.stderr.String(), `"stage":"authorization"`)
}

// requireOneDenialEmission waits for exactly one new authorization record.
func (h *authzWireHarness) requireOneDenialEmission(t *testing.T, before int, what string) {
	t.Helper()
	waitFor(t, "authorization denial record for "+what, func() bool {
		return h.authzLogCount() >= before+1
	})
	if got := h.authzLogCount(); got != before+1 {
		t.Fatalf("%s: authorization records=%d want exactly %d (one emission)", what, got, before+1)
	}
}

func (h *authzWireHarness) metricValue(t *testing.T, operation, kind string) (int, bool) {
	t.Helper()
	_, body := getBody(t, h.opsURL+"/metrics")
	prefix := `bridge_authorization_denials_total{auth_kind="` + kind + `",operation="` + operation + `"} `
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, prefix) {
			fields := strings.Fields(line)
			if len(fields) == 2 {
				n := 0
				for _, ch := range fields[1] {
					if ch >= '0' && ch <= '9' {
						n = n*10 + int(ch-'0')
					}
				}
				return n, true
			}
		}
	}
	return 0, false
}

func (h *authzWireHarness) requireMetricDelta(t *testing.T, operation, kind string, before, wantDelta int, what string) {
	t.Helper()
	waitFor(t, "metric "+operation+"/"+kind+" for "+what, func() bool {
		v, _ := h.metricValue(t, operation, kind)
		return v >= before+wantDelta
	})
	got, _ := h.metricValue(t, operation, kind)
	if got != before+wantDelta {
		t.Fatalf("%s: metric %s/%s=%d want %d", what, operation, kind, got, before+wantDelta)
	}
}

func sendSIGHUP(t *testing.T) {
	t.Helper()
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGHUP)
	defer signal.Stop(ch)
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatalf("raise SIGHUP: %v", err)
	}
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal("SIGHUP was not delivered to the test process")
	}
}

func TestServeOAuthAuthorizationWire(t *testing.T) {
	h := startAuthzWireHarness(t, nil)
	now := time.Now().UTC()
	tokenFull := h.oauthToken(t, now, map[string]any{"scope": "mcp:connect notes:read notes:write notes:prompts"})
	tokenRead := h.oauthToken(t, now, map[string]any{"scope": "mcp:connect notes:read"})
	tokenRenewed := h.oauthToken(t, now.Add(time.Second), map[string]any{"scope": "mcp:connect notes:read"})

	// --- Scoped-token initialize (session-bound admission enabled). ---
	_, header, _ := h.initialize(t, tokenFull)
	sessionID := header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("initialize omitted Mcp-Session-Id")
	}
	status, _, _, raw := h.rpc(t, "", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if status != http.StatusOK && status != http.StatusAccepted {
		t.Fatalf("initialized notification: status=%d body=%s", status, raw)
	}

	// --- Pre-renewal controls (matched credential succeeds). ---
	if got := h.dispatchCount(); got != 0 {
		t.Fatalf("dispatches before controls = %d want 0", got)
	}
	res := h.callBridgeTool(t, "", sessionID, "call_tool", callToolArgs(authzWriteWire))
	if res["isError"] == true {
		t.Fatalf("pre-renewal authorized write denied: %v logs=%s", structured(res), h.stderr.String())
	}
	if got := h.dispatchCount(); got != 1 {
		t.Fatalf("dispatches after authorized write = %d want 1", got)
	}
	// Retained handle created pre-renewal via the big-result tool.
	res = h.callBridgeTool(t, "", sessionID, "call_tool", callToolArgs(authzBigWire))
	handle := ""
	if meta, ok := res["_meta"].(map[string]any); ok {
		if paging, ok := meta["mcp-bridge/paging"].(map[string]any); ok {
			handle, _ = paging["handle"].(string)
		}
	}
	if handle == "" {
		handle, _ = structured(res)["handle"].(string)
	}
	if handle == "" {
		t.Fatalf("big_note call retained no handle: structured=%v result=%v", structured(res), res)
	}
	if got := h.dispatchCount(); got != 2 {
		t.Fatalf("dispatches after big_note = %d want 2", got)
	}
	// Prompt name discovered under the server-granted token (control).
	_, _, payload, rawPromptList := h.rpc(t, tokenFull, sessionID,
		rpcID(8, "prompts/list", `{}`))
	promptName := ""
	if result, ok := payload["result"].(map[string]any); ok {
		if prompts, ok := result["prompts"].([]any); ok && len(prompts) > 0 {
			if first, ok := prompts[0].(map[string]any); ok {
				promptName, _ = first["name"].(string)
			}
		}
	}
	if promptName == "" {
		t.Fatalf("prompts/list under server grant found no prompt: %s", rawPromptList)
	}
	_, _, payload, rawPromptGet := h.rpc(t, tokenFull, sessionID,
		rpcID(9, "prompts/get", fmt.Sprintf(`{"name":%q}`, promptName)))
	if _, hasError := payload["error"]; hasError {
		t.Fatalf("pre-renewal authorized prompts/get denied: %s", rawPromptGet)
	}

	// Pre-renewal tokenless search still finds the authorized write tool
	// (the notes:prompts server grant covers alpha pre-renewal, so pinned
	// hiding is controlled on the read-only ordinary session below).
	_, _, payload, rawList := h.rpc(t, "", sessionID, rpcID(10, "tools/list", `{}`))
	if payload == nil {
		t.Fatalf("tools/list undecodable: %s", rawList)
	}
	searchRes := h.callBridgeTool(t, "", sessionID, "search_tools", `{"query":"write"}`)
	if !strings.Contains(fmt.Sprint(searchRes), authzWriteWire) {
		t.Fatalf("pre-renewal search_tools missing authorized write tool: %v", searchRes)
	}

	// --- Ordinary-session leg (F1): fresh initialize-issued session,
	// tokenless authorized succeeds, unauthorized denied via identity
	// fallback. ---
	_, ordHeader, _ := h.initialize(t, tokenRead)
	ordSession := ordHeader.Get("Mcp-Session-Id")
	if ordSession == "" {
		t.Fatal("ordinary initialize omitted Mcp-Session-Id")
	}
	_, _, _, _ = h.rpc(t, "", ordSession, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	// Tokenless list/search hides unauthorized (pinned + write) here too.
	_, _, _, rawOrdList := h.rpc(t, "", ordSession, rpcID(20, "tools/list", `{}`))
	if strings.Contains(rawOrdList, authzPinnedWire) || strings.Contains(rawOrdList, authzWriteWire) {
		t.Fatalf("ordinary tokenless tools/list leaked unauthorized tool: %s", rawOrdList)
	}
	ordSearch := h.callBridgeTool(t, "", ordSession, "search_tools", `{"query":"pinned"}`)
	if strings.Contains(fmt.Sprint(ordSearch), "pinned_note") {
		t.Fatalf("ordinary search_tools leaked unauthorized pinned tool: %v", ordSearch)
	}
	beforeLogs := h.authzLogCount()
	beforeMetric, _ := h.metricValue(t, "call_tool", "oauth")
	res = h.callBridgeTool(t, "", ordSession, "call_tool", callToolArgs(authzReadWire))
	if res["isError"] == true {
		t.Fatalf("ordinary-session tokenless authorized call denied: %v", structured(res))
	}
	beforeDispatch := h.dispatchCount()
	res = h.callBridgeTool(t, "", ordSession, "call_tool", callToolArgs(authzWriteWire))
	requireInsufficientScopeResult(t, res, "ordinary-session unauthorized call_tool")
	if got := h.dispatchCount(); got != beforeDispatch {
		t.Fatalf("ordinary unauthorized dispatch count = %d want %d (0 new)", got, beforeDispatch)
	}
	h.requireOneDenialEmission(t, beforeLogs, "ordinary-session call_tool")
	h.requireMetricDelta(t, "call_tool", "oauth", beforeMetric, 1, "ordinary-session call_tool")

	// --- Renewal with reduced scopes on the SAME session. ---
	status, _, _, raw = h.rpc(t, tokenRenewed, sessionID, rpcID(11, "tools/list", `{}`))
	if status != http.StatusOK {
		t.Fatalf("renewal request: status=%d body=%s", status, raw)
	}

	// --- Post-renewal tokenless: hiding is silent (no emissions). ---
	beforeLogs = h.authzLogCount()
	searchRes = h.callBridgeTool(t, "", sessionID, "search_tools", `{"query":"write"}`)
	if strings.Contains(fmt.Sprint(searchRes), "write_note") {
		t.Fatalf("post-renewal search_tools leaked newly-unauthorized write tool: %v", searchRes)
	}
	searchRes = h.callBridgeTool(t, "", sessionID, "search_tools", `{"query":"read"}`)
	if !strings.Contains(fmt.Sprint(searchRes), authzReadWire) {
		t.Fatalf("post-renewal search_tools missing retained read tool: %v", searchRes)
	}
	_, _, _, rawList = h.rpc(t, "", sessionID, rpcID(12, "tools/list", `{}`))
	if strings.Contains(rawList, authzWriteWire) || strings.Contains(rawList, authzPinnedWire) {
		t.Fatalf("post-renewal tools/list leaked unauthorized tool: %s", rawList)
	}
	_, _, payload, rawPromptList = h.rpc(t, "", sessionID, rpcID(13, "prompts/list", `{}`))
	if strings.Contains(rawPromptList, promptName) {
		t.Fatalf("post-renewal prompts/list leaked unauthorized prompt: %s", rawPromptList)
	}
	_ = payload
	if got := h.authzLogCount(); got != beforeLogs {
		t.Fatalf("silent hiding emitted %d authorization records, want 0 delta", got-beforeLogs)
	}

	// --- Post-renewal denials: describe/call/pinned/prompts-get, dispatch 0,
	// exactly one emission each. ---
	deny := func(operation, what string, invoke func() map[string]any) {
		t.Helper()
		logsBefore := h.authzLogCount()
		metricBefore, _ := h.metricValue(t, operation, "oauth")
		dispatchBefore := h.dispatchCount()
		result := invoke()
		_ = result
		if got := h.dispatchCount(); got != dispatchBefore {
			t.Fatalf("%s: dispatched %d times on denial, want 0", what, got-dispatchBefore)
		}
		h.requireOneDenialEmission(t, logsBefore, what)
		h.requireMetricDelta(t, operation, "oauth", metricBefore, 1, what)
	}
	deny("describe_tool", "post-renewal describe_tool", func() map[string]any {
		result := h.callBridgeTool(t, "", sessionID, "describe_tool",
			fmt.Sprintf(`{"tool_name":%q}`, authzWriteWire))
		requireInsufficientScopeResult(t, result, "post-renewal describe_tool")
		return result
	})
	deny("call_tool", "post-renewal call_tool", func() map[string]any {
		result := h.callBridgeTool(t, "", sessionID, "call_tool", callToolArgs(authzWriteWire))
		requireInsufficientScopeResult(t, result, "post-renewal call_tool")
		return result
	})
	deny("call_tool", "post-renewal pinned direct", func() map[string]any {
		status, _, payload, raw := h.rpc(t, "", sessionID,
			rpcID(14, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":{}}`, authzPinnedWire)))
		if status != http.StatusOK {
			t.Fatalf("pinned direct: HTTP status=%d body=%s", status, raw)
		}
		result, _ := payload["result"].(map[string]any)
		requireInsufficientScopeResult(t, result, "post-renewal pinned direct")
		return result
	})
	// prompts/get exact pair {CodeInvalidRequest -32600, insufficient_scope}.
	logsBefore := h.authzLogCount()
	metricBefore, _ := h.metricValue(t, "prompts_get", "oauth")
	dispatchBefore := h.dispatchCount()
	_, _, payload, raw = h.rpc(t, "", sessionID,
		rpcID(15, "prompts/get", fmt.Sprintf(`{"name":%q}`, promptName)))
	errObj, _ := payload["error"].(map[string]any)
	if errObj == nil || errObj["code"] != float64(-32600) || errObj["message"] != "insufficient_scope" {
		t.Fatalf("prompts/get denial error=%v want {code:-32600,message:insufficient_scope} body=%s", errObj, raw)
	}
	if got := h.dispatchCount(); got != dispatchBefore {
		t.Fatalf("prompts/get dispatched on denial")
	}
	h.requireOneDenialEmission(t, logsBefore, "post-renewal prompts/get")
	h.requireMetricDelta(t, "prompts_get", "oauth", metricBefore, 1, "post-renewal prompts/get")

	// --- Retained handle retrievable post-renewal. ---
	res = h.callBridgeTool(t, "", sessionID, "retrieve_result",
		fmt.Sprintf(`{"handle":%q,"page":1}`, handle))
	if res["isError"] == true {
		t.Fatalf("retained handle retrieval denied post-renewal: %v", structured(res))
	}

	// --- Reload-ignore on grant change (restart-only authorization). ---
	currentConfig, err := os.ReadFile(h.configPath)
	if err != nil {
		t.Fatalf("read current config for grant change: %v", err)
	}
	grantChanged := strings.Replace(string(currentConfig),
		"notes:read: {tools: [{server: alpha, tool: read_note}, {server: alpha, tool: big_note}]}",
		"notes:read: {tools: [{server: alpha, tool: read_note}, {server: alpha, tool: big_note}, {server: alpha, tool: write_note}]}", 1)
	if grantChanged == string(currentConfig) {
		t.Fatal("grant-change rewrite did not modify the authorization block")
	}
	if err := os.WriteFile(h.configPath, []byte(grantChanged), 0o600); err != nil {
		t.Fatalf("write grant-changed config: %v", err)
	}
	sendSIGHUP(t)
	waitFor(t, "authorization_reload_ignored log", func() bool {
		return strings.Contains(h.stderr.String()+h.stdout.String(), "authorization_reload_ignored")
	})
	// Old snapshot still governs: write remains denied for the read principal.
	beforeDispatch = h.dispatchCount()
	res = h.callBridgeTool(t, "", sessionID, "call_tool", callToolArgs(authzWriteWire))
	requireInsufficientScopeResult(t, res, "post-reload-ignore call_tool")
	if got := h.dispatchCount(); got != beforeDispatch {
		t.Fatalf("reload-ignore leg dispatched on denial")
	}

	// --- Token-only SIGHUP: rotated static value, same credential id. ---
	if err := os.Setenv(authzStaticEnvA, authzStaticNew); err != nil {
		t.Fatalf("rotate static env: %v", err)
	}
	sendSIGHUP(t)
	waitFor(t, "new static token accepted", func() bool {
		status, _, _, _ := h.rpc(t, authzStaticNew, "",
			rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-static","version":"1"}}`))
		return status == http.StatusOK
	})

	// --- STATIC wire leg: static-bearer initialize, tokenless allowlist. ---
	_, staticHeader, _ := h.initialize(t, authzStaticNew)
	staticSession := staticHeader.Get("Mcp-Session-Id")
	if staticSession == "" {
		t.Fatal("static initialize omitted Mcp-Session-Id")
	}
	_, _, _, _ = h.rpc(t, "", staticSession, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	_, _, _, rawList = h.rpc(t, "", staticSession, rpcID(16, "tools/list", `{}`))
	if strings.Contains(rawList, authzPinnedWire) || strings.Contains(rawList, authzWriteWire) {
		t.Fatalf("static tokenless tools/list leaked unlisted tool: %s", rawList)
	}
	beforeDispatch = h.dispatchCount()
	res = h.callBridgeTool(t, "", staticSession, "call_tool", callToolArgs(authzReadWire))
	if res["isError"] == true {
		t.Fatalf("static tokenless listed call denied: %v", structured(res))
	}
	if got := h.dispatchCount(); got != beforeDispatch+1 {
		t.Fatalf("static listed dispatch=%d want exactly one new dispatch", got-beforeDispatch)
	}
	logsBefore = h.authzLogCount()
	metricBefore, _ = h.metricValue(t, "call_tool", "static")
	res = h.callBridgeTool(t, "", staticSession, "call_tool", callToolArgs(authzWriteWire))
	requireInsufficientScopeResult(t, res, "static tokenless unlisted call_tool")
	if got := h.dispatchCount(); got != beforeDispatch+1 {
		t.Fatalf("static unlisted call dispatched")
	}
	h.requireOneDenialEmission(t, logsBefore, "static unlisted call_tool")
	h.requireMetricDelta(t, "call_tool", "static", metricBefore, 1, "static unlisted call_tool")

	// Old static value rejected outright.
	status, _, _, _ = h.rpc(t, authzStaticOld, "",
		rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-static-old","version":"1"}}`))
	if status != http.StatusUnauthorized {
		t.Fatalf("old static value initialize: status=%d want 401", status)
	}

	// --- Cross-kind bearer on bound sessions rejected (CR-20). ---
	status, _, _, raw = h.rpc(t, authzStaticNew, sessionID, rpcID(17, "tools/list", `{}`))
	if status != http.StatusUnauthorized {
		t.Fatalf("static bearer on OAuth session: status=%d want 401 body=%s", status, raw)
	}
	status, _, _, raw = h.rpc(t, tokenRenewed, staticSession, rpcID(18, "tools/list", `{}`))
	if status != http.StatusUnauthorized {
		t.Fatalf("OAuth bearer on static session: status=%d want 401 body=%s", status, raw)
	}

	// --- Second SIGHUP: dropped value assigned to another credential must
	// resolve no credential. B2 acceptance proves the final reload landed. ---
	if err := os.Setenv(authzStaticEnvB, authzStaticOld); err != nil {
		t.Fatalf("assign dropped value to cred-b: %v", err)
	}
	sendSIGHUP(t)
	if err := os.Setenv(authzStaticEnvB, authzStaticB2); err != nil {
		t.Fatalf("rotate cred-b env: %v", err)
	}
	sendSIGHUP(t)
	waitFor(t, "cred-b second value accepted", func() bool {
		status, _, _, _ := h.rpc(t, authzStaticB2, "",
			rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-static-b","version":"1"}}`))
		return status == http.StatusOK
	})
	status, _, _, _ = h.rpc(t, authzStaticOld, "",
		rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-static-dropped","version":"1"}}`))
	if status != http.StatusUnauthorized {
		t.Fatalf("dropped static value initialize: status=%d want 401", status)
	}
	// The rotated cred-a session still executes its allowlist tokenless.
	res = h.callBridgeTool(t, "", staticSession, "call_tool", callToolArgs(authzReadWire))
	if res["isError"] == true {
		t.Fatalf("static session after dropped-value reloads denied listed call: %v", structured(res))
	}
}

func TestServeOAuthAuthorizationAdmissionZero(t *testing.T) {
	h := startAuthzWireHarness(t, nil)
	now := time.Now().UTC()

	// Fresh-path admission denial: valid token lacking MCP_REQUIRED_SCOPE.
	unscoped := h.oauthToken(t, now, map[string]any{"scope": "openid email"})
	status, header, _, raw := h.rpc(t, unscoped, "",
		rpcID(1, "initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t8-admission","version":"1"}}`))
	if status != http.StatusForbidden {
		t.Fatalf("admission denial: status=%d want 403 body=%s", status, raw)
	}
	if got := header.Get("WWW-Authenticate"); got != authzRequiredChal {
		t.Fatalf("admission denial challenge=%q want %q", got, authzRequiredChal)
	}
	if _, present := h.metricValue(t, "call_tool", "oauth"); present {
		t.Fatalf("admission denial created a bridge_authorization_denials_total series")
	}
	_, metricsBody := getBody(t, h.opsURL+"/metrics")
	if strings.Contains(metricsBody, "bridge_authorization_denials_total") {
		t.Fatalf("admission denial incremented authorization metric:\n%s", metricsBody)
	}
	if got := h.authzLogCount(); got != 0 {
		t.Fatalf("admission denial emitted %d authorization records, want 0", got)
	}

	// Positive control on the SAME instance: a target-policy denial increments.
	admitted := h.oauthToken(t, now, nil) // required scope only, no tool grants
	_, header, _ = h.initialize(t, admitted)
	sessionID := header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("positive-control initialize omitted Mcp-Session-Id")
	}
	_, _, _, _ = h.rpc(t, "", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	beforeDispatch := h.dispatchCount()
	res := h.callBridgeTool(t, "", sessionID, "call_tool", callToolArgs(authzReadWire))
	requireInsufficientScopeResult(t, res, "admission-zero positive control")
	if got := h.dispatchCount(); got != beforeDispatch {
		t.Fatalf("positive control dispatched on denial")
	}
	h.requireMetricDelta(t, "call_tool", "oauth", 0, 1, "admission-zero positive control")
}

func TestServeOAuthAuthorizationStateless(t *testing.T) {
	h := startAuthzWireHarness(t, map[string]string{"MCP_STATELESS": "true"})
	now := time.Now().UTC()
	token := h.oauthToken(t, now, map[string]any{"scope": "mcp:connect notes:read"})

	res := h.callBridgeTool(t, token, "", "call_tool", callToolArgs(authzReadWire))
	if res["isError"] == true {
		t.Fatalf("stateless authorized call denied: %v logs=%s", structured(res), h.stderr.String())
	}
	beforeDispatch := h.dispatchCount()
	logsBefore := h.authzLogCount()
	res = h.callBridgeTool(t, token, "", "call_tool", callToolArgs(authzWriteWire))
	requireInsufficientScopeResult(t, res, "stateless unauthorized call_tool")
	if got := h.dispatchCount(); got != beforeDispatch {
		t.Fatalf("stateless unauthorized dispatched")
	}
	h.requireOneDenialEmission(t, logsBefore, "stateless unauthorized call_tool")

	// Empty-id / no-claims request denied when Enabled.
	status, _, _, _ := h.rpc(t, "", "", rpcID(19, "tools/call",
		`{"name":"call_tool","arguments":{"tool_name":"alpha__read_note","arguments":{}}}`))
	if status != http.StatusUnauthorized {
		t.Fatalf("stateless no-claims call: status=%d want 401", status)
	}
}
