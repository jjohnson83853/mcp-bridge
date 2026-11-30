package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

func TestDeliveryFailureAttribution(t *testing.T) {
	const (
		toolName = "alpha__read"
		server   = "alpha"
	)

	assertAttribution := func(t *testing.T, result *mcp.CallToolResult, wantMessage string) {
		t.Helper()
		if result == nil || !result.IsError {
			t.Fatalf("delivery failure result = %#v, want error", result)
		}
		payload, ok := result.StructuredContent.(map[string]any)
		if !ok {
			t.Fatalf("failure structured content has type %T", result.StructuredContent)
		}
		if len(payload) != 6 || payload["code"] != codeInternalError || payload["message"] != wantMessage || payload["retryable"] != false || payload["execution_state"] != core.ExecutionUnknown || payload["tool_name"] != toolName || payload["server"] != server {
			t.Fatalf("delivery failure fields = %#v", payload)
		}
		if _, exists := payload["property_path"]; exists {
			t.Fatalf("delivery failure unexpectedly has property_path: %#v", payload)
		}
		if len(result.Content) != 1 {
			t.Fatalf("delivery failure content has %d blocks, want one", len(result.Content))
		}
		text, ok := result.Content[0].(*mcp.TextContent)
		if !ok || text.Text != wantMessage {
			t.Fatalf("delivery failure content = %#v, want message %q", result.Content[0], wantMessage)
		}
	}
	attribution := errorAttribution{toolName: toolName, server: server}
	assertNoAdmissionLog := func(t *testing.T, logs *bytes.Buffer) {
		t.Helper()
		if strings.Contains(logs.String(), `"event":"mcp_complete"`) {
			t.Fatalf("delivery failure emitted mcp_complete: %s", logs.String())
		}
	}

	t.Run("encode failure", func(t *testing.T) {
		store, owner, resolve, _ := newDeliveryOracle(t)
		var logs bytes.Buffer
		store.logger = observe.NewLogger(&logs, &logs)
		result := &mcp.CallToolResult{StructuredContent: map[string]any{"unencodable": make(chan struct{})}}
		failure := deliverBoundedResultWithIdentity(store, result, owner, resolve, "", nil, attribution, emptyContract())
		assertAttribution(t, failure, "the bridge could not encode the tool result")
		assertNoAdmissionLog(t, &logs)
	})

	t.Run("empty frame guard", func(t *testing.T) {
		failure := guardEmptyBoundedFrame(&mcp.CallToolResult{}, attribution)
		assertAttribution(t, failure, "the bridge could not render the bounded tool result")
		unattributed := guardEmptyBoundedFrame(&mcp.CallToolResult{}, errorAttribution{})
		if payload := unattributed.StructuredContent.(map[string]any); len(payload) != 4 {
			t.Fatalf("unattributed empty-frame payload keys = %#v", payload)
		}
	})

	t.Run("retained handle lookup miss", func(t *testing.T) {
		store, _, _, _ := newDeliveryOracle(t)
		var logs bytes.Buffer
		store.logger = observe.NewLogger(&logs, &logs)
		owner := resultNamespace{sessionID: "delivery-session", epoch: "1"}
		resolveCalls := 0
		resolve := func(requested resultNamespace) (resultNamespace, bool) {
			resolveCalls++
			return requested, resolveCalls <= 2
		}
		result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 2048)}}}
		failure := deliverBoundedResultWithIdentity(store, result, owner, resolve, "", nil, attribution, emptyContract())
		if resolveCalls != 3 {
			t.Fatalf("resolver calls = %d, want commit then lookup miss after the preflight", resolveCalls)
		}
		assertAttribution(t, failure, "the retained tool result is unavailable")
		assertNoAdmissionLog(t, &logs)
	})
}
