package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

func TestProjectedResultEncodeFailureAttribution(t *testing.T) {
	previousAllowlist := projectionAllowlist
	projectionAllowlist = append(append([]projectionEntry(nil), projectionAllowlist...), projectionEntry{
		Server: "alpha", Tool: "EndpointList", DefaultFields: []string{"Id", "Name", "Type"},
	})
	t.Cleanup(func() { projectionAllowlist = previousAllowlist })

	client := &toolEdgeClient{rawResult: json.RawMessage(`{"content":[{"type":"text","text":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"}],"structuredContent":{"result":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"},"isError":false}`)}
	surface, assembly := newToolEdgeSurface(t, client, core.ToolDefinition{
		RawName: "EndpointList", InputSchema: json.RawMessage(`{"type":"object"}`),
	})
	var stdout, stderr bytes.Buffer
	surface.logger = observe.NewLogger(&stdout, &stderr)
	previousEncoder := projectedResultEncoder
	projectedResultEncoder = func(any) ([]byte, error) { return nil, errors.New("encoder fixture failure") }
	t.Cleanup(func() { projectedResultEncoder = previousEncoder })

	name := core.PublicName("alpha", "EndpointList")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{}}`
	result, err := surface.callTool(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("encode failure structured content has type %T", result.StructuredContent)
	}
	if !result.IsError || payload["tool_name"] != name || payload["server"] != "alpha" || payload["code"] != codeInternalError || payload["execution_state"] != core.ExecutionUnknown {
		t.Fatalf("projected-result encode failure = isError:%v payload:%#v", result.IsError, payload)
	}
	if _, exists := payload["property_path"]; exists {
		t.Fatalf("projected-result encode failure has property_path: %#v", payload)
	}
	if client.calls != 1 {
		t.Fatalf("projected-result encode fixture dispatched %d calls, want one", client.calls)
	}
	if strings.Contains(stdout.String()+stderr.String(), `"event":"mcp_complete"`) {
		t.Fatalf("payload-only projected encode failure emitted mcp_complete: %s%s", stdout.String(), stderr.String())
	}
}
