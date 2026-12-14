package upstream

import (
	"encoding/json"
	"fmt"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
)

// metadataFromSDKTool converts one SDK tool's supported upstream metadata
// (title, icons, annotation object, supported `_meta` keys) into the
// SDK-normalized catalog representation. It is the single discovery-time
// conversion: pointer hints keep their nil/false/true distinction, and the
// scalar hints are the SDK's own bare booleans. Unsupported shapes fail
// discovery rather than silently dropping the metadata.
//
// captured carries the raw wire value kinds of the bare-bool hints for the
// current discovery attempt. When present, it corrects the SDK's always-emit
// marshal: a key the wire omitted or sent as JSON null is deleted instead of
// being stored as the SDK-decoded false. A nil captured record is a capture
// miss and keeps the legacy marshaling unchanged.
func metadataFromSDKTool(tool *mcp.Tool, captured *annotationRecord) (core.ToolMetadata, error) {
	metadata := core.ToolMetadata{Title: tool.Title}
	if len(tool.Icons) > 0 {
		encoded, err := json.Marshal(tool.Icons)
		if err != nil {
			return core.ToolMetadata{}, fmt.Errorf("upstream: tool %q icons: %w", tool.Name, err)
		}
		metadata.Icons = encoded
	}
	if tool.Annotations != nil {
		encoded, err := json.Marshal(tool.Annotations)
		if err != nil {
			return core.ToolMetadata{}, fmt.Errorf("upstream: tool %q annotations: %w", tool.Name, err)
		}
		encoded, err = correctAnnotationPresence(encoded, captured)
		if err != nil {
			return core.ToolMetadata{}, fmt.Errorf("upstream: tool %q annotations: %w", tool.Name, err)
		}
		metadata.Annotations = encoded
	}
	if len(tool.Meta) > 0 {
		encoded, err := json.Marshal(map[string]any(tool.Meta))
		if err != nil {
			return core.ToolMetadata{}, fmt.Errorf("upstream: tool %q _meta: %w", tool.Name, err)
		}
		metadata.Meta = encoded
	}
	if err := metadata.Validate(); err != nil {
		return core.ToolMetadata{}, fmt.Errorf("upstream: tool %q: %w", tool.Name, err)
	}
	return metadata, nil
}

// correctAnnotationPresence deletes the bare-bool hint keys whose raw wire kind
// is absent or present-null. The captured kind is authoritative because the SDK
// bare bool decodes both shapes to false. Keys the wire sent as booleans keep
// the SDK-normalized value; an empty result is stored as `{}`, and unknown keys
// keep the SDK's existing drop behavior because correction starts from the
// struct-marshaled form.
func correctAnnotationPresence(encoded json.RawMessage, captured *annotationRecord) (json.RawMessage, error) {
	if captured == nil || !captured.annotationsPresent {
		return encoded, nil
	}
	members := map[string]json.RawMessage{}
	if err := json.Unmarshal(encoded, &members); err != nil {
		return nil, err
	}
	if captured.readOnlyKind != annotationValueBool {
		delete(members, "readOnlyHint")
	}
	if captured.idempotentKind != annotationValueBool {
		delete(members, "idempotentHint")
	}
	return json.Marshal(members)
}
