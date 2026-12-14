package service

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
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

const (
	maxFailureMessageBytes     = 144
	failureMessagePrefixBytes  = maxFailureMessageBytes - len("[truncated]")
	upstreamErrorNoTextMessage = "upstream tool error (no text content)"
	failureMessageChunk        = "xxxxxxxxxxxxxxxx"
	maximalFailureMessage      = failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk + failureMessageChunk
)

func computePublicationVerdict(schema json.RawMessage, servedName, serverID string) (map[string]any, bool, bool) {
	if len(schema) == 0 || catalog.ValidateSchemaDocument(string(schema)) != nil {
		return nil, false, false
	}
	var document struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
		WrapResult bool                       `json:"x-fastmcp-wrap-result"`
	}
	if err := json.Unmarshal(schema, &document); err != nil {
		return nil, false, false
	}
	maxObject := map[string]any{
		"code":            "upstream_tool_error",
		"message":         maximalFailureMessage,
		"tool_name":       boundedAttributionValue(servedName, maxAttributedToolNameBytes),
		"server":          boundedAttributionValue(serverID, maxAttributedServerBytes),
		"retryable":       false,
		"execution_state": "executed",
	}
	required := make(map[string]struct{}, len(document.Required))
	for _, name := range document.Required {
		required[name] = struct{}{}
	}
	if _, ok := required["property_path"]; ok {
		maxObject["property_path"] = ""
	}
	if _, ok := required["result"]; ok || document.WrapResult {
		maxObject["result"] = maximalFailureMessage
	}
	for _, name := range document.Required {
		if _, filled := maxObject[name]; filled {
			continue
		}
		raw, ok := document.Properties[name]
		if !ok {
			return maxObject, document.WrapResult, false
		}
		var property struct {
			Const json.RawMessage `json:"const"`
		}
		if err := json.Unmarshal(raw, &property); err != nil || len(property.Const) == 0 {
			return maxObject, document.WrapResult, false
		}
		decoder := json.NewDecoder(bytes.NewReader(property.Const))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return maxObject, document.WrapResult, false
		}
		maxObject[name] = value
	}
	if !failureObjectValid(schema, maxObject) {
		return maxObject, document.WrapResult, false
	}
	return maxObject, document.WrapResult, true
}

func realFailureObject(content []mcp.Content, upstreamStructured any, contract structuredContentContract) (map[string]any, bool) {
	message := upstreamFailureMessage(content)
	object := map[string]any{
		"code":            "upstream_tool_error",
		"message":         message,
		"tool_name":       boundedAttributionValue(contract.servedName, maxAttributedToolNameBytes),
		"server":          boundedAttributionValue(contract.server, maxAttributedServerBytes),
		"retryable":       false,
		"execution_state": contract.executionState,
	}
	resultRequired := false
	for _, name := range contract.requiredProperties {
		switch name {
		case "property_path":
			object[name] = ""
		case "result":
			resultRequired = true
		}
	}
	if resultRequired || contract.wrapResult {
		object["result"] = message
	}
	for name, value := range contract.maxObject {
		if _, filled := object[name]; !filled {
			object[name] = value
		}
	}
	upstreamObject, isObject := upstreamStructured.(map[string]any)
	hasUpstreamObject := isObject && upstreamObject != nil
	if !failureObjectValid(contract.schema, object) {
		return copyFailureMaxObject(contract), hasUpstreamObject
	}
	if !hasUpstreamObject {
		return object, false
	}
	merged := make(map[string]any, len(object)+len(upstreamObject))
	for name, value := range object {
		merged[name] = value
	}
	for name, value := range upstreamObject {
		if _, exists := merged[name]; !exists {
			merged[name] = value
		}
	}
	if failureObjectValid(contract.schema, merged) {
		return merged, false
	}
	return object, true
}

// multiplexerFailureFields builds the attributed failure fields merged into
// the call_tool provenance envelope when the upstream tool reports an error
// (live #185 TC-6/TC-7). Repairable upstream schemas reuse the WrapResult
// verdict repair so the fields validate against the advertised schema;
// otherwise a bounded attributed object is synthesized. A string result is
// always carried so the advertised {result:string,required:[result],
// x-fastmcp-wrap-result:true} shape stays satisfiable on the failure path.
func multiplexerFailureFields(content []mcp.Content, upstreamStructured any, schema json.RawMessage, servedName, serverID string) map[string]any {
	contract := outputSchemaContract(serverID, servedName, schema)
	contract.schema = schema
	contract.servedName = servedName
	contract.executionState = "executed"
	maxObject, wrapResult, repairable := computePublicationVerdict(schema, servedName, serverID)
	contract.maxObject = maxObject
	contract.wrapResult = wrapResult
	contract.repairable = repairable

	var object map[string]any
	if repairable {
		object, _ = realFailureObject(content, upstreamStructured, contract)
	} else {
		message := upstreamFailureMessage(content)
		object = map[string]any{
			"code":            "upstream_tool_error",
			"message":         message,
			"retryable":       false,
			"execution_state": "executed",
		}
		if wrapResult {
			object["result"] = message
		}
	}
	if _, present := object["result"]; !present {
		message, _ := object["message"].(string)
		if message == "" {
			message = upstreamFailureMessage(content)
		}
		object["result"] = message
	}
	fields := make(map[string]any, 6)
	for _, key := range []string{"code", "message", "result", "retryable", "execution_state", "property_path"} {
		if value, present := object[key]; present {
			fields[key] = value
		}
	}
	return fields
}

func upstreamFailureMessage(content []mcp.Content) string {
	for _, block := range content {
		text, ok := block.(*mcp.TextContent)
		if !ok || text.Text == "" {
			continue
		}
		prefixEnd, escapedBytes := 0, 0
		for offset := 0; offset < len(text.Text); {
			r, width := utf8.DecodeRuneInString(text.Text[offset:])
			escapedWidth := escapedJSONRuneLength(r)
			if escapedBytes+escapedWidth <= failureMessagePrefixBytes {
				prefixEnd = offset + width
			}
			escapedBytes += escapedWidth
			if escapedBytes > maxFailureMessageBytes {
				return text.Text[:prefixEnd] + "[truncated]"
			}
			offset += width
		}
		return text.Text
	}
	return upstreamErrorNoTextMessage
}

func failureObjectValid(schema json.RawMessage, object map[string]any) bool {
	encoded, err := json.Marshal(object)
	return err == nil && catalog.ValidateSchema(string(schema), string(encoded)) == nil
}

func copyFailureMaxObject(contract structuredContentContract) map[string]any {
	object := make(map[string]any, len(contract.maxObject))
	for name, value := range contract.maxObject {
		object[name] = value
	}
	object["execution_state"] = contract.executionState
	return object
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
