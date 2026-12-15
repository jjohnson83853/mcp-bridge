package config

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// MetadataPatch is one metadata override patch: a mapping of supported
// metadata field names (description, title, icons, annotations, _meta) to
// their JSON-encoded values. Values are owned JSON bytes; explicit false,
// empty members and nested null values are preserved exactly as configured —
// a null is a value, never a deletion instruction.
type MetadataPatch map[string]json.RawMessage

// ToolMetadataConfig is the optional server-owned tool_metadata mapping:
// defaults patch eligible targets of the owning server, with exact
// raw-tool-name exception patches layered above those defaults.
type ToolMetadataConfig struct {
	Defaults MetadataPatch            `yaml:"defaults" json:"defaults,omitempty"`
	Tools    map[string]MetadataPatch `yaml:"tools" json:"tools,omitempty"`
}

// supportedMetadataPatchMembers is the finite set of defaults patch members
// this contract admits; anything else rejects the whole candidate.
var supportedMetadataPatchMembers = set("description title icons annotations _meta tags aliases")

// Vocabulary bounds, shared by the server-level lists and both patch
// layers: at most 32 entries per list, at most 64 bytes per entry, ASCII
// [A-Za-z0-9_-] entries, unique after lowercase normalization. Every
// violation at every layer rejects with the single server_vocabulary_value
// diagnostic code and a constant reason; the offending entry is never
// echoed.
const (
	MaxVocabularyEntries      = 32
	MaxVocabularyEntryBytes   = 64
	vocabularyCode            = "server_vocabulary_value"
	vocabularyReasonCount     = "vocabulary list exceeds 32 entries"
	vocabularyReasonLength    = "vocabulary entry exceeds 64 bytes"
	vocabularyReasonCharset   = "vocabulary entry contains unsupported characters"
	vocabularyReasonDuplicate = "vocabulary entries must be unique ignoring case"
	vocabularyReasonNotString = "vocabulary entries must be strings"
	vocabularyReasonNotSeq    = "vocabulary must be a sequence of strings"
)

// NormalizeVocabulary returns the lowercase-normalized copy of a vocabulary
// list, or nil when the list is empty.
func NormalizeVocabulary(entries []string) []string {
	if len(entries) == 0 {
		return nil
	}
	normalized := make([]string, len(entries))
	for i, entry := range entries {
		normalized[i] = strings.ToLower(entry)
	}
	return normalized
}

func vocabularyEntryCharsetValid(entry string) bool {
	if entry == "" {
		return false
	}
	for i := range len(entry) {
		c := entry[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// validateVocabularyNode is the shared shape gate for one vocabulary list
// node (server tags/aliases, patch defaults, or patch exact-tool). The Key
// is the list path for count/sequence failures and the list path plus the
// 1-based entry index for entry failures; the Property is tags|aliases.
func (v *docValidator) validateVocabularyNode(path, property string, node *yaml.Node, server string) *Diagnostics {
	fail := func(key, shape, reason string, at *yaml.Node) *Diagnostics {
		return v.fail(Diagnostic{
			Key: key, Server: server, Line: nodeLine(at), Column: nodeColumn(at),
			Code: vocabularyCode, Property: property, Shape: shape, Reason: reason,
		})
	}
	if node == nil || node.Kind != yaml.SequenceNode {
		return fail(path, "not_a_sequence", vocabularyReasonNotSeq, node)
	}
	if len(node.Content) > MaxVocabularyEntries {
		return fail(path, "count_exceeded", vocabularyReasonCount, node)
	}
	seen := make(map[string]int, len(node.Content))
	for index, element := range node.Content {
		key := fmt.Sprintf("%s[%d]", path, index+1)
		if element.Kind != yaml.ScalarNode || element.Tag != "!!str" {
			return fail(key, "not_a_string", vocabularyReasonNotString, element)
		}
		if len(element.Value) > MaxVocabularyEntryBytes {
			return fail(key, "length_exceeded", vocabularyReasonLength, element)
		}
		if !vocabularyEntryCharsetValid(element.Value) {
			return fail(key, "charset_invalid", vocabularyReasonCharset, element)
		}
		lowered := strings.ToLower(element.Value)
		if first, duplicate := seen[lowered]; duplicate {
			return v.fail(Diagnostic{
				Key: key, Server: server, Line: element.Line, Column: element.Column,
				Code: vocabularyCode, Property: property, Shape: "duplicate", Reason: vocabularyReasonDuplicate,
				RelatedKey:  fmt.Sprintf("%s[%d]", path, first+1),
				RelatedLine: node.Content[first].Line, RelatedColumn: node.Content[first].Column,
			})
		}
		seen[lowered] = index
	}
	return nil
}

// supportedAnnotationKeys mirrors the build layer's annotation inventory in
// core.ToolMetadata.Validate: the SDK ToolAnnotation fields only, so a claim
// the SDK cannot represent rejects at the config layer instead of surfacing
// as a swallowed publication error.
var supportedAnnotationKeys = set("title readOnlyHint destructiveHint idempotentHint openWorldHint")

// UnmarshalYAML converts one patch mapping into owned JSON bytes without
// imposing shape here: structural validation is the typed node walk, so the
// decoder only performs lossless JSON conversion. A null member converts to
// the JSON literal null and stays a value.
func (p *MetadataPatch) UnmarshalYAML(node *yaml.Node) error {
	if node.Tag != "!!map" {
		return fmt.Errorf("metadata patch must be a mapping")
	}
	patch := make(MetadataPatch, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		var decoded any
		if err := node.Content[i+1].Decode(&decoded); err != nil {
			return fmt.Errorf("metadata patch member conversion: %w", err)
		}
		raw, err := json.Marshal(decoded)
		if err != nil {
			return fmt.Errorf("metadata patch member conversion: %w", err)
		}
		patch[key] = raw
	}
	*p = patch
	return nil
}

// ValidatePins keeps config parsing independent of the live tool catalog.
// Exact selector membership is validated against an accepted candidate
// catalog during service reload, after discovery has identified raw names.
func (m *ToolMetadataConfig) ValidatePins(_ string, _ []map[string]string) error {
	return nil
}

// validateDefaultsValue is the parse-time shape gate of one defaults member.
// It rejects unsupported members and unsupported value shapes with the typed,
// metadata-only diagnostics vocabulary — no YAML or value echo — so an
// invalid patch rejects the entire candidate atomically.
func (v *docValidator) validateDefaultsValue(path, key string, keyNode, node *yaml.Node, server string) *Diagnostics {
	if !supportedMetadataPatchMembers[key] {
		return v.fail(Diagnostic{
			Key: path, Server: server, Line: keyNode.Line, Column: keyNode.Column,
			Code: "tool_metadata_unknown_member", Property: "tool_metadata", Shape: "unknown_key",
			Reason: "metadata patches may only override description, title, icons, annotations, _meta, tags and aliases",
		})
	}
	switch key {
	case "tags", "aliases":
		return v.validateVocabularyNode(path, key, node, server)
	case "title", "description":
		if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
			return v.fail(Diagnostic{
				Key: path, Server: server, Line: node.Line, Column: node.Column,
				Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(node),
				Reason: "must be a string",
			})
		}
	case "icons":
		if node.Kind != yaml.SequenceNode {
			return v.fail(Diagnostic{
				Key: path, Server: server, Line: node.Line, Column: node.Column,
				Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(node),
				Reason: "must be a sequence of icon objects",
			})
		}
		for index, element := range node.Content {
			if element.Kind != yaml.MappingNode {
				return v.fail(Diagnostic{
					Key: fmt.Sprintf("%s[%d]", path, index), Server: server, Line: element.Line, Column: element.Column,
					Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(element),
					Reason: "icons elements must be objects",
				})
			}
		}
	case "annotations":
		if node.Kind != yaml.MappingNode {
			return v.fail(Diagnostic{
				Key: path, Server: server, Line: node.Line, Column: node.Column,
				Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(node),
				Reason: "must be a mapping of annotation hints",
			})
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			member := node.Content[i+1]
			if !supportedAnnotationKeys[node.Content[i].Value] {
				return v.fail(Diagnostic{
					Key: joinKey(path, node.Content[i].Value), Server: server,
					Line: node.Content[i].Line, Column: node.Content[i].Column,
					Code: "tool_metadata_value", Property: "tool_metadata", Shape: "unknown_key",
					Reason: "unsupported annotation key",
				})
			}
			if node.Content[i].Value == "title" {
				if member.Kind != yaml.ScalarNode || member.Tag != "!!str" {
					return v.fail(Diagnostic{
						Key: joinKey(path, "title"), Server: server, Line: member.Line, Column: member.Column,
						Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(member),
						Reason: "annotation title must be a string",
					})
				}
				continue
			}
			if member.Kind != yaml.ScalarNode || member.Tag != "!!bool" {
				return v.fail(Diagnostic{
					Key: joinKey(path, node.Content[i].Value), Server: server, Line: member.Line, Column: member.Column,
					Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(member),
					Reason: "annotation hints must be booleans",
				})
			}
		}
	case "_meta":
		if node.Kind != yaml.MappingNode {
			return v.fail(Diagnostic{
				Key: path, Server: server, Line: node.Line, Column: node.Column,
				Code: "tool_metadata_value", Property: "tool_metadata", Shape: shapeOf(node),
				Reason: "must be a mapping",
			})
		}
	}
	return nil
}

// validateMetadataMember is the programmatic shape gate for one decoded
// patch member, mirroring the parse-time node walk's member inventory and
// value types.
func validateMetadataMember(key string, value any) error {
	switch key {
	case "tags", "aliases":
		elements, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s", vocabularyReasonNotSeq)
		}
		if len(elements) > MaxVocabularyEntries {
			return fmt.Errorf("%s", vocabularyReasonCount)
		}
		seen := make(map[string]bool, len(elements))
		for _, element := range elements {
			entry, ok := element.(string)
			if !ok {
				return fmt.Errorf("%s", vocabularyReasonNotString)
			}
			if len(entry) > MaxVocabularyEntryBytes {
				return fmt.Errorf("%s", vocabularyReasonLength)
			}
			if !vocabularyEntryCharsetValid(entry) {
				return fmt.Errorf("%s", vocabularyReasonCharset)
			}
			lowered := strings.ToLower(entry)
			if seen[lowered] {
				return fmt.Errorf("%s", vocabularyReasonDuplicate)
			}
			seen[lowered] = true
		}
	case "title", "description":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("must be a string")
		}
	case "icons":
		elements, ok := value.([]any)
		if !ok {
			return fmt.Errorf("must be a sequence of icon objects")
		}
		for _, element := range elements {
			if _, ok := element.(map[string]any); !ok {
				return fmt.Errorf("icons elements must be objects")
			}
		}
	case "annotations":
		members, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("must be a mapping of annotation hints")
		}
		for key, member := range members {
			if !supportedAnnotationKeys[key] {
				return fmt.Errorf("unsupported annotation key")
			}
			if key == "title" {
				if _, ok := member.(string); !ok {
					return fmt.Errorf("annotation title must be a string")
				}
				continue
			}
			if _, ok := member.(bool); !ok {
				return fmt.Errorf("annotation hints must be booleans")
			}
		}
	case "_meta":
		if _, ok := value.(map[string]any); !ok {
			return fmt.Errorf("must be a mapping")
		}
	}
	return nil
}
