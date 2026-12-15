package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

const (
	promptDigestOld = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	promptDigestNew = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	promptBudget    = 4096
)

func promptRowsForTest(t *testing.T, args json.RawMessage) []storage.Prompt {
	t.Helper()
	rows := indexedPromptRows("alpha", []storage.Prompt{{
		ServerID:    "alpha",
		RawName:     "greet",
		PublicName:  "p_greet",
		Title:       "Greet",
		Description: "greet a person",
		Arguments:   args,
	}}, promptBudget)
	if len(rows) != 1 {
		t.Fatalf("indexedPromptRows = %d rows, want 1", len(rows))
	}
	return rows
}

func promptEmbeddingForTest(prompt storage.Prompt, digest string, vector []float64) storage.Embedding {
	return storage.Embedding{
		ToolIdentity:        storage.PromptIdentity(prompt.ServerID, prompt.RawName),
		ContentHash:         prompt.EmbeddingContentHash,
		ModelIdentityDigest: digest,
		Dimensions:          len(vector),
		FormatVersion:       search.FormatVersion,
		Vector:              vector,
	}
}

// AC1/AC6 argument surface: names sorted by the formatter, last duplicate
// wins, a missing/non-string/empty description contributes no description
// key, and nameless or non-object entries contribute no property.
func TestPromptIndexedSchemaArgumentSurface(t *testing.T) {
	args := json.RawMessage(`[
		{"name":"zeta","description":"third"},
		{"name":"alpha","description":"first only here"},
		{"name":"zeta","description":"last wins"},
		{"name":"nodesc"},
		{"name":"numdesc","description":42},
		{"name":"emptydesc","description":""},
		{"description":"nameless"},
		"plain",
		42
	]`)
	schema := promptIndexedSchema(args)
	if len(schema) == 0 {
		t.Fatal("promptIndexedSchema returned no schema for named arguments")
	}
	var root struct {
		Properties map[string]map[string]string `json:"properties"`
	}
	if err := json.Unmarshal(schema, &root); err != nil {
		t.Fatalf("schema is not a properties object: %v (%s)", err, schema)
	}
	want := map[string]map[string]string{
		"alpha":     {"description": "first only here"},
		"emptydesc": {},
		"nodesc":    {},
		"numdesc":   {},
		"zeta":      {"description": "last wins"},
	}
	if !reflect.DeepEqual(root.Properties, want) {
		t.Fatalf("properties = %#v, want %#v", root.Properties, want)
	}
	text := search.FormatIndexedText("greet", "greet a person", schema, promptBudget)
	for _, wantText := range []string{"greet", "greet a person", "alpha first only here", "zeta last wins", "nodesc", "numdesc", "emptydesc"} {
		if !strings.Contains(text, wantText) {
			t.Errorf("indexed text %q does not contain %q", text, wantText)
		}
	}
	if strings.Index(text, "alpha") > strings.Index(text, "zeta") {
		t.Errorf("indexed text %q does not sort argument names ascending", text)
	}
	for _, bad := range []json.RawMessage{nil, {}, []byte(`null`), []byte(`{}`), []byte(`[]`), []byte(`not-json`), []byte(`[{"description":"x"}]`), []byte(`[42]`)} {
		if got := promptIndexedSchema(bad); len(got) != 0 {
			t.Errorf("promptIndexedSchema(%s) = %s, want nil", bad, got)
		}
	}
}

// AC1: the stored hash is exactly the formatter-v2 identity over the same
// synthesized schema the embedder will render, and a title-only change
// moves neither.
func TestIndexedPromptRowsHashMatchesFormatter(t *testing.T) {
	args := json.RawMessage(`[{"name":"who","description":"person to greet"}]`)
	rows := promptRowsForTest(t, args)
	row := rows[0]
	want := search.ContentHash(row.RawName, row.Description, promptIndexedSchema(args), promptBudget)
	if row.EmbeddingContentHash != want {
		t.Fatalf("hash = %q, want formatter hash %q", row.EmbeddingContentHash, want)
	}
	retitled := promptRowsForTest(t, args)
	retitled[0].Title = "A different title"
	again := indexedPromptRows("alpha", retitled, promptBudget)
	if again[0].EmbeddingContentHash != row.EmbeddingContentHash {
		t.Fatal("title-only change must not move the content hash")
	}
	changedArgs := promptRowsForTest(t, json.RawMessage(`[{"name":"who","description":"someone else"}]`))
	if changedArgs[0].EmbeddingContentHash == row.EmbeddingContentHash {
		t.Fatal("argument description change must move the content hash")
	}
}

// AC2: unchanged retention, changed re-embed, removal drop (via the T1
// IndexPrompts retention the helpers compose with), and whole-pass refusal.
func TestPromptVectorLifecycleHelpers(t *testing.T) {
	args := json.RawMessage(`[{"name":"who","description":"person to greet"}]`)
	rows := promptRowsForTest(t, args)
	current := promptEmbeddingForTest(rows[0], promptDigestOld, []float64{1, 0})

	if docs := missingPromptVectors(rows, []storage.Embedding{current}, promptDigestOld, promptBudget); len(docs) != 0 {
		t.Fatalf("unchanged prompt missing = %v, want none", docs)
	}
	if got := mergePromptVectors(rows, []storage.Embedding{current}, promptDigestOld, nil); len(got) != 1 || got[0].ToolIdentity != current.ToolIdentity {
		t.Fatalf("nil pass merge = %v, want retained current vector", got)
	}

	changed := promptRowsForTest(t, json.RawMessage(`[{"name":"who","description":"changed"}]`))
	docs := missingPromptVectors(changed, []storage.Embedding{current}, promptDigestOld, promptBudget)
	if len(docs) != 1 || docs[0].Kind != search.KindPrompt || docs[0].ServerID != "alpha" || docs[0].RawName != "greet" {
		t.Fatalf("changed prompt missing = %#v, want one kind-prompt document", docs)
	}
	embedded := promptEmbeddingForTest(changed[0], promptDigestOld, []float64{0, 1})
	merged := mergePromptVectors(changed, []storage.Embedding{current}, promptDigestOld, []storage.Embedding{embedded})
	if len(merged) != 1 || merged[0].ContentHash != changed[0].EmbeddingContentHash {
		t.Fatalf("merged = %#v, want vector under new hash", merged)
	}

	snapshot := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: rows, Embeddings: []storage.Embedding{current}}
	indexed, err := storage.IndexPrompts(snapshot, "alpha", nil)
	if err != nil {
		t.Fatalf("IndexPrompts removal: %v", err)
	}
	if len(indexed.Prompts) != 0 || len(indexed.Embeddings) != 0 {
		t.Fatalf("removed prompt survived: prompts=%v embeddings=%v", indexed.Prompts, indexed.Embeddings)
	}

	badPasses := map[string][]storage.Embedding{
		"wrong hash":    {{ToolIdentity: current.ToolIdentity, ContentHash: strings.Repeat("9", 64), ModelIdentityDigest: promptDigestOld, Dimensions: 2, FormatVersion: search.FormatVersion, Vector: []float64{1, 0}}},
		"unknown":       {{ToolIdentity: storage.PromptIdentity("alpha", "other"), ContentHash: rows[0].EmbeddingContentHash, ModelIdentityDigest: promptDigestOld, Dimensions: 2, FormatVersion: search.FormatVersion, Vector: []float64{1, 0}}},
		"malformed":     {{ToolIdentity: current.ToolIdentity, ContentHash: rows[0].EmbeddingContentHash, ModelIdentityDigest: promptDigestOld, Dimensions: 3, FormatVersion: search.FormatVersion, Vector: []float64{1, 0}}},
		"mixed dims":    {embedded, {ToolIdentity: current.ToolIdentity, ContentHash: rows[0].EmbeddingContentHash, ModelIdentityDigest: promptDigestOld, Dimensions: 3, FormatVersion: search.FormatVersion, Vector: []float64{1, 0, 0}}},
		"wrong digest":  {{ToolIdentity: current.ToolIdentity, ContentHash: rows[0].EmbeddingContentHash, ModelIdentityDigest: promptDigestNew, Dimensions: 2, FormatVersion: search.FormatVersion, Vector: []float64{1, 0}}},
		"tool identity": {{ToolIdentity: storage.ToolIdentity(rows[0].ServerID, rows[0].RawName), ContentHash: rows[0].EmbeddingContentHash, ModelIdentityDigest: promptDigestOld, Dimensions: 2, FormatVersion: search.FormatVersion, Vector: []float64{1, 0}}},
	}
	for name, pass := range badPasses {
		got := mergePromptVectors(rows, []storage.Embedding{current}, promptDigestOld, pass)
		if len(got) != 1 || !reflect.DeepEqual(got[0], current) {
			t.Errorf("%s: bad pass merge = %#v, want retained current vector refused whole", name, got)
		}
	}
}

// AC2 model change: the stale-digest record is filtered out by the exact
// digest-equality helper, the prompt enters the missing set, a successful
// pass stores the new digest, and a bad/nil pass retains the filtered
// (empty) set rather than the stale record.
func TestPromptVectorModelChangeHelpers(t *testing.T) {
	args := json.RawMessage(`[{"name":"who","description":"person to greet"}]`)
	rows := promptRowsForTest(t, args)
	stale := promptEmbeddingForTest(rows[0], promptDigestOld, []float64{1, 0})

	if got := currentPromptEmbeddings([]storage.Embedding{stale}, promptDigestNew); len(got) != 0 {
		t.Fatalf("currentPromptEmbeddings(stale, new digest) = %v, want filtered out", got)
	}
	if got := currentPromptEmbeddings([]storage.Embedding{stale}, promptDigestOld); len(got) != 1 {
		t.Fatalf("currentPromptEmbeddings(stale, old digest) = %v, want retained", got)
	}
	if got := currentPromptEmbeddings([]storage.Embedding{promptEmbeddingForTest(rows[0], "", []float64{1, 0})}, ""); len(got) != 1 {
		t.Fatalf("empty digest must match only empty digest exactly, got %v", got)
	}
	docs := missingPromptVectors(rows, []storage.Embedding{stale}, promptDigestNew, promptBudget)
	if len(docs) != 1 || docs[0].Kind != search.KindPrompt {
		t.Fatalf("model-change missing = %#v, want the prompt re-embedded under the new digest", docs)
	}
	embedded := promptEmbeddingForTest(rows[0], promptDigestNew, []float64{0, 1})
	merged := mergePromptVectors(rows, []storage.Embedding{stale}, promptDigestNew, []storage.Embedding{embedded})
	if len(merged) != 1 || merged[0].ModelIdentityDigest != promptDigestNew || merged[0].ToolIdentity != stale.ToolIdentity {
		t.Fatalf("successful model-change merge = %#v, want one record under new digest", merged)
	}
	bad := promptEmbeddingForTest(rows[0], promptDigestNew, []float64{1, 0})
	bad.ContentHash = strings.Repeat("9", 64)
	if got := mergePromptVectors(rows, []storage.Embedding{stale}, promptDigestNew, []storage.Embedding{bad}); len(got) != 0 {
		t.Fatalf("bad pass after model change = %#v, want filtered set (no stale record)", got)
	}
	if got := mergePromptVectors(rows, []storage.Embedding{stale}, promptDigestNew, nil); len(got) != 0 {
		t.Fatalf("nil pass after model change = %#v, want filtered set (no stale record)", got)
	}
}

// Ordering: missing prompt documents follow PromptIdentity order regardless
// of input prompt order.
func TestMissingPromptVectorsOrdering(t *testing.T) {
	mk := func(raw string) storage.Prompt {
		rows := indexedPromptRows("alpha", []storage.Prompt{{ServerID: "alpha", RawName: raw, PublicName: "p_" + raw, Description: "d " + raw}}, promptBudget)
		return rows[0]
	}
	prompts := []storage.Prompt{mk("zeta"), mk("alpha"), mk("mid")}
	docs := missingPromptVectors(prompts, nil, promptDigestOld, promptBudget)
	if len(docs) != 3 {
		t.Fatalf("missing = %d docs, want 3", len(docs))
	}
	wantOrder := []string{"alpha", "mid", "zeta"}
	for i, doc := range docs {
		identity := storage.PromptIdentity(doc.ServerID, doc.RawName)
		if doc.RawName != wantOrder[i] {
			t.Fatalf("missing[%d] raw = %q, want PromptIdentity order %v (all %v)", i, doc.RawName, wantOrder, docs)
		}
		if i > 0 {
			prev := storage.PromptIdentity(docs[i-1].ServerID, docs[i-1].RawName)
			if identity < prev {
				t.Fatalf("missing documents out of PromptIdentity order at %d: %q < %q", i, identity, prev)
			}
		}
	}
}
