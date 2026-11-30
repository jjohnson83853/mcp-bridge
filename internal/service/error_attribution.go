package service

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxAttributedToolNameBytes     = 128
	maxAttributedServerBytes       = 128
	maxAttributedPropertyPathBytes = 256
)

type errorAttribution struct {
	toolName     string
	server       string
	propertyPath string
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
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: message}},
		StructuredContent: structured,
	}
}

// errorResult is the structured failure every bridge tool answers with.
func errorResult(code, message, executionState string) *mcp.CallToolResult {
	return errorResultWithAttribution(code, message, executionState, errorAttribution{})
}

// projectedResultEncoder keeps the production encoder as json.Marshal while allowing the encode-failure branch to be exercised deterministically in tests.
var projectedResultEncoder func(any) ([]byte, error) = json.Marshal
