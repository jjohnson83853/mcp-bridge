package service

import (
	"encoding/json"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// indexedToolRows renders one server's exact definitions of this cycle as the
// durable rows of its catalog (plan §4.9). Both identities the storage model
// distinguishes are derived here: the exact definition digest, which changes
// with any real definition change, and the formatter content identity, which
// covers only the embedded text - so a schema-only change keeps the row's
// content hash and therefore its cached vector (plan §4.8, AC-13).
func indexedToolRows(serverID string, defs []core.ToolDefinition, maxChars int) []storage.Tool {
	return indexedToolRowsWithVocabulary(serverID, defs, maxChars, nil)
}

// indexedToolRowsWithVocabulary is indexedToolRows with the content hash
// folding each tool's effective vocabulary (resolved through vocabularyFor),
// so a vocabulary change re-embeds exactly the affected server's tools.
func indexedToolRowsWithVocabulary(serverID string, defs []core.ToolDefinition, maxChars int, vocabularyFor func(serverID, rawName string) []string) []storage.Tool {
	rows := make([]storage.Tool, 0, len(defs))
	for _, def := range defs {
		var vocabulary []string
		if vocabularyFor != nil {
			vocabulary = vocabularyFor(serverID, def.RawName)
		}
		row := storage.Tool{
			ServerID:             serverID,
			RawName:              def.RawName,
			PublicName:           core.PublicName(serverID, def.RawName),
			Description:          def.Description,
			DefinitionHash:       core.DefinitionDigest(serverID, def.RawName, def),
			EmbeddingContentHash: search.ContentHashWithVocabulary(def.RawName, def.Description, def.InputSchema, vocabulary, maxChars),
			InputSchema:          def.InputSchema,
			OutputSchema:         def.OutputSchema,
		}
		if !def.Metadata.IsZero() {
			metadata := def.Metadata.Clone()
			row.Metadata = &metadata
		}
		rows = append(rows, row)
	}
	return rows
}

// indexedPromptRows renders one server's exact prompt definitions as the
// durable rows of its prompt catalog, beside indexedToolRows. The stored
// content identity is the formatter-v2 hash over the raw name, the upstream
// description, and the synthesized argument schema, so the embedder and the
// snapshot hash can never diverge for a prompt. A title-only change keeps
// the hash (title is neither indexed nor part of the identity); every other
// field of the discovered row is preserved verbatim.
func indexedPromptRows(serverID string, prompts []storage.Prompt, maxChars int) []storage.Prompt {
	rows := make([]storage.Prompt, 0, len(prompts))
	for _, prompt := range prompts {
		row := prompt
		row.ServerID = serverID
		if row.PublicName == "" {
			row.PublicName = core.PromptPublicName(serverID, prompt.RawName)
		}
		row.EmbeddingContentHash = search.ContentHash(prompt.RawName, prompt.Description, promptIndexedSchema(prompt.Arguments), maxChars)
		rows = append(rows, row)
	}
	return rows
}

// promptIndexedSchema synthesizes the formatter's input-schema surface for
// one prompt from its stored Arguments: a properties object whose keys are
// the argument names and whose values carry a description only when the
// argument's description is a non-empty string. Empty, null, non-array, and
// unparseable Arguments yield no schema surface (name and description only),
// mirroring the formatter's per-level degradation for tools. Entries without
// a string name and non-object entries contribute no property; duplicate
// names collapse last-wins in array order. No required, type, or enum keys
// are synthesized, and title plays no part. The snapshot builder and the
// missing-vector pass share this helper so they can never diverge.
func promptIndexedSchema(arguments json.RawMessage) json.RawMessage {
	if len(arguments) == 0 {
		return nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(arguments, &entries) != nil {
		return nil
	}
	properties := make(map[string]map[string]string, len(entries))
	for _, entry := range entries {
		var object map[string]json.RawMessage
		if json.Unmarshal(entry, &object) != nil {
			continue
		}
		var name string
		if raw, ok := object["name"]; !ok || json.Unmarshal(raw, &name) != nil || name == "" {
			continue
		}
		property := map[string]string{}
		if raw, ok := object["description"]; ok {
			var description string
			if json.Unmarshal(raw, &description) == nil && description != "" {
				property["description"] = description
			}
		}
		properties[name] = property
	}
	if len(properties) == 0 {
		return nil
	}
	schema, err := json.Marshal(map[string]map[string]map[string]string{"properties": properties})
	if err != nil {
		return nil
	}
	return schema
}
