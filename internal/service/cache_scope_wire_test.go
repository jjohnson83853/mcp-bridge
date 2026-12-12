package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const cacheScopeToken = "cache-scope-token"

func cacheScopeHarness(t *testing.T, stateless bool) *httptest.Server {
	t.Helper()
	runtime := NewRuntime()
	assembly, err := runtime.Reload(progressiveTestConfig(t, "old"), progressiveTestDeps(&progressiveTestUpstream{}))
	if err != nil {
		t.Fatalf("reload cache-scope harness: %v", err)
	}
	server := NewMCPServer()
	surface := progressiveToolSurface(t, runtime, server)
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("publish cache-scope assembly: %v", err)
	}
	handler := NewInboundHandler(
		NewStreamableHandler(server, &mcp.StreamableHTTPOptions{Stateless: stateless}),
		[][32]byte{sha256.Sum256([]byte(cacheScopeToken))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return httpServer
}

func cacheScopePost(t *testing.T, url, token, method string, id int) (int, []byte) {
	t.Helper()
	var body []byte
	if method == "server/discover" {
		body = []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"wire-client","version":"1"},"io.modelcontextprotocol/clientCapabilities":{"sampling":{}}}}}`, id))
	} else {
		body = []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"wire-client","version":"1"},"io.modelcontextprotocol/clientCapabilities":{"sampling":{}}}}}`, id, method))
	}
	req, err := http.NewRequest(http.MethodPost, url+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, responseBody
}

func cacheScopeResult(t *testing.T, payload []byte) map[string]json.RawMessage {
	t.Helper()
	if index := bytes.Index(payload, []byte("data:")); index >= 0 {
		payload = bytes.TrimSpace(payload[index+len("data:"):])
		if end := bytes.IndexByte(payload, '\n'); end >= 0 {
			payload = payload[:end]
		}
	}
	var envelope struct {
		Result map[string]json.RawMessage `json:"result"`
		Error  json.RawMessage            `json:"error"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode response %q: %v", payload, err)
	}
	if envelope.Error != nil {
		t.Fatalf("unexpected error %s in response %q", envelope.Error, payload)
	}
	if envelope.Result == nil {
		t.Fatalf("missing result in response %q", payload)
	}
	return envelope.Result
}

func cacheScopeString(t *testing.T, result map[string]json.RawMessage, field string) string {
	t.Helper()
	raw, ok := result[field]
	if !ok {
		t.Fatalf("result missing %q field: %v", field, result)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode %s=%s: %v", field, raw, err)
	}
	return value
}

func cacheScopeTTL(t *testing.T, result map[string]json.RawMessage) {
	t.Helper()
	raw, ok := result["ttlMs"]
	if !ok {
		t.Fatalf("result missing ttlMs field: %v", result)
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode ttlMs=%s: %v", raw, err)
	}
	if value != 0 {
		t.Fatalf("ttlMs=%d, want 0", value)
	}
}

func TestCacheScopeModernAuthenticatedToolsList(t *testing.T) {
	t.Run("modern", func(t *testing.T) {
		httpServer := cacheScopeHarness(t, true)

		status, body := cacheScopePost(t, httpServer.URL, cacheScopeToken, "server/discover", 1)
		if status != http.StatusOK {
			t.Fatalf("discover status=%d body=%s", status, body)
		}
		discover := cacheScopeResult(t, body)
		var versions []string
		if raw, ok := discover["supportedVersions"]; ok {
			_ = json.Unmarshal(raw, &versions)
		}
		found := false
		for _, v := range versions {
			if v == "2026-07-28" {
				found = true
			}
		}
		if !found {
			t.Fatalf("supportedVersions=%v, want contains 2026-07-28 in %s", versions, body)
		}
		if got := cacheScopeString(t, discover, "cacheScope"); got != "public" && got != "private" {
			t.Fatalf("discover cacheScope=%q, want non-empty enum (expected public)", got)
		} else if got != "public" {
			t.Fatalf("discover cacheScope=%q, want public", got)
		}
		cacheScopeTTL(t, discover)

		status, body = cacheScopePost(t, httpServer.URL, cacheScopeToken, "tools/list", 2)
		if status != http.StatusOK {
			t.Fatalf("tools/list status=%d body=%s", status, body)
		}
		result := cacheScopeResult(t, body)
		if got := cacheScopeString(t, result, "cacheScope"); got != "private" {
			t.Fatalf("tools/list cacheScope=%q, want %q", got, "private")
		}
		cacheScopeTTL(t, result)
		var tools []json.RawMessage
		rawTools, ok := result["tools"]
		if !ok {
			t.Fatalf("tools/list missing tools field: %s", body)
		}
		if err := json.Unmarshal(rawTools, &tools); err != nil {
			t.Fatalf("decode tools: %v", err)
		}
		if len(tools) == 0 {
			t.Fatalf("tools/list returned no tools: %s", body)
		}

		status, body = cacheScopePost(t, httpServer.URL, cacheScopeToken, "prompts/list", 3)
		if status != http.StatusOK {
			t.Fatalf("prompts/list status=%d body=%s", status, body)
		}
		prompts := cacheScopeResult(t, body)
		if got := cacheScopeString(t, prompts, "cacheScope"); got != "public" && got != "private" {
			t.Fatalf("prompts/list cacheScope=%q, want non-empty enum (expected public)", got)
		} else if got != "public" {
			t.Fatalf("prompts/list cacheScope=%q, want public", got)
		}
		cacheScopeTTL(t, prompts)
		rawPrompts, ok := prompts["prompts"]
		if !ok {
			t.Fatalf("prompts/list missing prompts field: %s", body)
		}
		var promptItems []json.RawMessage
		if err := json.Unmarshal(rawPrompts, &promptItems); err != nil {
			t.Fatalf("decode prompts: %v", err)
		}
	})

	t.Run("unauthenticated", func(t *testing.T) {
		httpServer := cacheScopeHarness(t, true)
		status, body := cacheScopePost(t, httpServer.URL, "", "tools/list", 2)
		if status != http.StatusUnauthorized {
			t.Fatalf("unauthenticated tools/list status=%d body=%s, want 401", status, body)
		}
	})

	t.Run("legacy", func(t *testing.T) {
		httpServer := cacheScopeHarness(t, false)
		session := connectProgressiveDiscoveryClient(t, httpServer, cacheScopeToken)
		if got := session.InitializeResult().ProtocolVersion; got != "2025-11-25" {
			t.Fatalf("negotiated version=%q, want 2025-11-25", got)
		}
		result, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
		if err != nil {
			t.Fatalf("legacy ListTools: %v", err)
		}
		if len(result.Tools) == 0 {
			t.Fatal("legacy ListTools returned no tools")
		}
	})

	t.Run("surfaceless-ad2", func(t *testing.T) {
		server := NewMCPServer()
		server.AddTool(&mcp.Tool{Name: "count", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
		httpServer := httptest.NewServer(NewStreamableHandler(server, &mcp.StreamableHTTPOptions{Stateless: true}))
		defer httpServer.Close()
		status, body := cacheScopePost(t, httpServer.URL, "", "tools/list", 2)
		if status != http.StatusOK {
			t.Fatalf("surface-less tools/list status=%d body=%s", status, body)
		}
		result := cacheScopeResult(t, body)
		if got := cacheScopeString(t, result, "cacheScope"); got != "private" {
			t.Fatalf("surface-less tools/list cacheScope=%q, want %q", got, "private")
		}
		cacheScopeTTL(t, result)
	})
}
