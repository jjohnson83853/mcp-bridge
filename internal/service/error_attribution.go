package service

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxAttributedToolNameBytes     = 128
	maxAttributedServerBytes       = 128
	maxAttributedPropertyPathBytes = 256
	maxLookupMissBytes             = 32
	maxMissSegmentBytes            = 128
)

type errorAttribution struct {
	toolName     string
	server       string
	propertyPath string
	lookupMiss   string
	missSegment  string
}

func boundedAttributionValue(value string, maxBytes int) string {
	if value == "" || len(value) > maxBytes {
		return ""
	}
	for index := range len(value) {
		if value[index] < 0x20 || value[index] == 0x7f {
			return ""
		}
	}
	return value
}

func requestedToolName(raw json.RawMessage) string {
	var request struct {
		ToolName string `json:"tool_name"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return ""
	}
	return boundedAttributionValue(request.ToolName, maxAttributedToolNameBytes)
}

func errorResultWithAttribution(code, message, executionState string, attribution errorAttribution) *mcp.CallToolResult {
	structured := map[string]any{
		"code":            code,
		"message":         message,
		"retryable":       false,
		"execution_state": executionState,
	}
	if value := boundedAttributionValue(attribution.toolName, maxAttributedToolNameBytes); value != "" {
		structured["tool_name"] = value
	}
	if value := boundedAttributionValue(attribution.server, maxAttributedServerBytes); value != "" {
		structured["server"] = value
	}
	if value := boundedAttributionValue(attribution.propertyPath, maxAttributedPropertyPathBytes); value != "" {
		structured["property_path"] = value
	}
	if value := boundedAttributionValue(attribution.lookupMiss, maxLookupMissBytes); value != "" {
		structured["lookup_miss"] = value
	}
	if value := boundedAttributionValue(attribution.missSegment, maxMissSegmentBytes); value != "" {
		structured["miss_segment"] = value
	}

	contentText := message
	if encoded, err := json.Marshal(structured); err == nil {
		contentText = string(encoded)
	}
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: contentText}},
		StructuredContent: structured,
	}
}

// errorResult is the structured failure every bridge tool answers with.
func errorResult(code, message, executionState string) *mcp.CallToolResult {
	return errorResultWithAttribution(code, message, executionState, errorAttribution{})
}

func attributedUpstreamStructured(upstreamStructured any, attribution errorAttribution) map[string]any {
	upstream, ok := upstreamStructured.(map[string]any)
	if !ok || len(upstream) == 0 {
		return map[string]any{
			"tool_name": attribution.toolName,
			"server":    attribution.server,
		}
	}

	_, hasToolName := upstream["tool_name"]
	_, hasServer := upstream["server"]
	capacity := len(upstream)
	if !hasToolName {
		capacity++
	}
	if !hasServer {
		capacity++
	}
	structured := make(map[string]any, capacity)
	for key, value := range upstream {
		structured[key] = value
	}
	if !hasToolName {
		structured["tool_name"] = attribution.toolName
	}
	if !hasServer {
		structured["server"] = attribution.server
	}
	return structured
}

// projectedResultEncoder keeps the production encoder as json.Marshal while allowing the encode-failure branch to be exercised deterministically in tests.
var projectedResultEncoder func(any) ([]byte, error) = json.Marshal
