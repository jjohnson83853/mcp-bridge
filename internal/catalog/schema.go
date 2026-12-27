// Package catalog holds the bridge's own MCP tool schemas and the exact
// JSON Schema admission applied to upstream tool arguments (r8 plan §4.4).
package catalog

// Bridge tool names advertised on the single /mcp endpoint (r8 §4.4).
const (
	ToolSearchTools    = "search_tools"
	ToolDescribeTool   = "describe_tool"
	ToolCallTool       = "call_tool"
	ToolRetrieveResult = "retrieve_result"
	ToolExposeTools    = "expose_tools"
	ToolListCatalog    = "list_catalog"
)

// Draft202012 is the JSON Schema draft URI.
const Draft202012 = "https://json-schema.org/draft/2020-12/schema"

// Exact §4.4 patterns for the bridge's own parameter values.
const (
	PublicToolNamePattern           = `^(t_[a-z2-7]{52}|[a-z][a-z0-9-]{0,31}__[a-zA-Z0-9_-]{1,94})$`
	CatalogRevisionPattern          = "^[a-f0-9]{64}$"
	ToolInputCatalogRevisionPattern = "^$|^[a-f0-9]{64}$"
	ServerIDPattern                 = "^[a-z][a-z0-9-]{0,31}$"
)

// Fixed bounds for the bridge's own parameters.
const (
	QueryMaxLength           = 2048
	ServerFilterMax          = 32
	MaxServerIdentity        = 1024
	MaxExposeToolsPerRequest = 8
)

// SearchToolsInputSchema returns the search_tools input schema with effective top_k bounds.
func SearchToolsInputSchema(topKDefault, topKMax int) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"query"},
		"properties": map[string]any{
			"query": map[string]any{
				"type":      "string",
				"minLength": 1,
				"maxLength": QueryMaxLength,
			},
			"top_k": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"maximum": topKMax,
				"default": topKDefault,
			},
			"servers": map[string]any{
				"type":        "array",
				"uniqueItems": true,
				"items":       map[string]any{"type": "string", "pattern": ServerIDPattern},
			},
			"read_only": map[string]any{
				"type": "boolean",
			},
			"read_only_only": map[string]any{
				"type": "boolean",
			},
			"include_servers": map[string]any{
				"type": "boolean",
			},
			"exclude_servers": map[string]any{
				"type":        "array",
				"uniqueItems": true,
				"maxItems":    32,
				"items":       map[string]any{"type": "string", "pattern": ServerIDPattern},
			},
			"kind": map[string]any{
				"type":        "array",
				"uniqueItems": true,
				"maxItems":    32,
				"items":       map[string]any{"type": "string", "enum": []string{"tool", "prompt", "resource"}},
			},
		},
	}
}

// ListCatalogInputSchema returns the exact list_catalog inputSchema.
func ListCatalogInputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"catalog_revision": map[string]any{"type": "string", "pattern": ToolInputCatalogRevisionPattern},
			"servers": map[string]any{
				"type":        "array",
				"uniqueItems": true,
				"items":       map[string]any{"type": "string", "pattern": ServerIDPattern},
			},
			"limit": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"maximum": 100,
				"default": 50,
			},
			"offset": map[string]any{
				"type":    "integer",
				"minimum": 0,
				"default": 0,
			},
		},
	}
}

// DescribeToolInputSchema returns the exact describe_tool inputSchema (r8 §4.4).
func DescribeToolInputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"tool_name"},
		"properties": map[string]any{
			"tool_name":        map[string]any{"type": "string", "pattern": PublicToolNamePattern},
			"catalog_revision": map[string]any{"type": "string", "pattern": ToolInputCatalogRevisionPattern},
		},
	}
}

// ExposeToolsInputSchema returns the expose_tools input schema.
func ExposeToolsInputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"tool_names"},
		"properties": map[string]any{
			"tool_names": map[string]any{
				"type":        "array",
				"minItems":    1,
				"maxItems":    MaxExposeToolsPerRequest,
				"uniqueItems": true,
				"items":       map[string]any{"type": "string", "pattern": PublicToolNamePattern},
			},
			"catalog_revision": map[string]any{"type": "string", "pattern": ToolInputCatalogRevisionPattern},
		},
	}
}

// CallToolInputSchema returns the exact call_tool inputSchema (r8 §4.4).
func CallToolInputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"tool_name", "arguments"},
		"properties": map[string]any{
			"tool_name":        map[string]any{"type": "string", "pattern": PublicToolNamePattern},
			"catalog_revision": map[string]any{"type": "string", "pattern": ToolInputCatalogRevisionPattern},
			"arguments": map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"description":          "Arguments for the upstream tool invocation",
			},
			"projection": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"full": map[string]any{"type": "boolean"},
					"fields": map[string]any{
						"type":     "array",
						"minItems": 1,
						"maxItems": 16,
						"items": map[string]any{
							"type":      "string",
							"minLength": 1,
							"maxLength": 64,
							"pattern":   "^[A-Za-z0-9_]+$",
						},
					},
				},
			},
		},
	}
}
