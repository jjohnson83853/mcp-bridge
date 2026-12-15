package storage_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

const (
	promptHashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	promptHashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	promptHashC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	promptModel = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
)

func promptEmbedding(serverID, rawName, hash string) storage.Embedding {
	return storage.Embedding{
		ToolIdentity:        storage.PromptIdentity(serverID, rawName),
		ContentHash:         hash,
		ModelIdentityDigest: promptModel,
		Dimensions:          3,
		FormatVersion:       "v1",
		Vector:              []float64{1, 2, 3},
	}
}

func promptRow(serverID, rawName, publicName, hash string) storage.Prompt {
	return storage.Prompt{
		ServerID:             serverID,
		RawName:              rawName,
		PublicName:           publicName,
		EmbeddingContentHash: hash,
		Arguments:            json.RawMessage(`[]`),
	}
}

func TestPromptStoreIndependentRecoveryAndRollback(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	toolSnapshot := validSnapshot()
	if err := store.Save(toolSnapshot); err != nil {
		t.Fatal(err)
	}
	toolBytes, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	loadedTool, err := store.Load()
	if err != nil {
		t.Fatalf("old tool-only snapshot load error = %v", err)
	}
	if loadedTool.CatalogRevision != toolSnapshot.CatalogRevision {
		t.Fatalf("catalog revision = %q, want %q", loadedTool.CatalogRevision, toolSnapshot.CatalogRevision)
	}
	promptSet := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{{ServerID: "alpha", RawName: "raw", PublicName: "p_opaque", Title: "Prompt"}}}
	if err := store.SavePrompts(promptSet); err != nil {
		t.Fatalf("SavePrompts error = %v", err)
	}
	loadedPrompts, err := store.LoadPrompts()
	if err != nil {
		t.Fatalf("LoadPrompts error = %v", err)
	}
	if len(loadedPrompts.Prompts) != 1 || loadedPrompts.Prompts[0].RawName != "raw" {
		t.Fatalf("prompts = %#v, want saved prompt", loadedPrompts.Prompts)
	}
	cases := []struct {
		name string
		data []byte
	}{
		{name: "corrupt", data: []byte("not-json")},
		{name: "checksum-invalid", data: []byte("{\"schema_version\":1,\"prompts\":[],\"checksum\":\"bad\"}")},
		{name: "future-version", data: []byte("{\"schema_version\":999,\"prompts\":[],\"checksum\":\"bad\"}")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(store.PromptPath(), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := store.LoadPrompts(); err == nil {
				t.Fatalf("LoadPrompts error = %v, want corrupt prompt data rejected", err)
			}
			got, err := store.Load()
			if err != nil {
				t.Fatalf("tool Load error = %v, want prompt corruption isolated", err)
			}
			gotBytes, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotBytes, toolBytes) {
				t.Fatalf("tool snapshot bytes changed after %s prompt object", tc.name)
			}
			if got.CatalogRevision != toolSnapshot.CatalogRevision {
				t.Fatalf("tool catalog revision = %q, want active %q", got.CatalogRevision, toolSnapshot.CatalogRevision)
			}
		})
	}
}

func TestPromptIdentityDisjointFromToolIdentity(t *testing.T) {
	rawNames := []string{"x", "a\x00b", `a","b`, `["prompt","alpha","x"]`, "a/b", "]", "\uFFFD", "sp ace", `quote"back\slash`}
	for _, raw := range rawNames {
		if storage.PromptIdentity("alpha", raw) == storage.ToolIdentity("alpha", raw) {
			t.Fatalf("identities collide for raw %q: %q", raw, storage.PromptIdentity("alpha", raw))
		}
	}
	// Injective over pairs a naive separator concat would collapse.
	pairs := [][2]string{{"alpha", "beta\x00gamma"}, {"alpha\x00beta", "gamma"}, {"alpha", `b","c`}, {`alpha","b`, "c"}}
	seen := make(map[string][2]string, len(pairs))
	for _, pair := range pairs {
		id := storage.PromptIdentity(pair[0], pair[1])
		if prev, dup := seen[id]; dup {
			t.Fatalf("PromptIdentity(%q,%q) collides with (%q,%q): %q", pair[0], pair[1], prev[0], prev[1], id)
		}
		seen[id] = pair
	}
	if got := storage.PromptIdentity("alpha", "x"); !strings.HasPrefix(got, "[") {
		t.Fatalf("PromptIdentity = %q, want JSON-array encoding", got)
	}
	// Tool identity legacy byte layout unchanged.
	if got, want := storage.ToolIdentity("alpha", "x"), "alpha\x00x"; got != want {
		t.Fatalf("ToolIdentity = %q, want legacy %q", got, want)
	}
}

func TestPromptIndexPromptsRetainsUnchangedAndDropsChangedAndRemoved(t *testing.T) {
	base := &storage.PromptSnapshot{
		SchemaVersion: storage.PromptSchemaVersion,
		Prompts: []storage.Prompt{
			promptRow("alpha", "r1", "p_alpha_r1", promptHashA),
			promptRow("alpha", "r2", "p_alpha_r2", promptHashB),
			promptRow("beta", "r3", "p_beta_r3", promptHashC),
		},
		Embeddings: []storage.Embedding{
			promptEmbedding("alpha", "r1", promptHashA),
			promptEmbedding("alpha", "r2", promptHashB),
			promptEmbedding("beta", "r3", promptHashC),
		},
	}
	// Unchanged hash retains; other server untouched.
	next, err := storage.IndexPrompts(base, "alpha", []storage.Prompt{
		promptRow("alpha", "r2", "p_alpha_r2", promptHashB),
		promptRow("alpha", "r1", "p_alpha_r1", promptHashA),
	})
	if err != nil {
		t.Fatalf("IndexPrompts unchanged: %v", err)
	}
	if len(next.Embeddings) != 3 {
		t.Fatalf("unchanged: embeddings = %d, want 3 retained", len(next.Embeddings))
	}
	// Canonical ordering: prompts by (server, raw), embeddings by identity.
	wantOrder := []string{"r1", "r2", "r3"}
	for i, raw := range wantOrder {
		if next.Prompts[i].RawName != raw {
			t.Fatalf("prompts order[%d] = %q, want %q (all=%#v)", i, next.Prompts[i].RawName, raw, next.Prompts)
		}
	}
	for i := 1; i < len(next.Embeddings); i++ {
		if next.Embeddings[i-1].ToolIdentity >= next.Embeddings[i].ToolIdentity {
			t.Fatalf("embeddings not sorted by identity: %#v", next.Embeddings)
		}
	}
	// Input not mutated.
	if base.Prompts[0].RawName != "r1" || len(base.Embeddings) != 3 {
		t.Fatalf("input mutated: %#v", base)
	}
	// Changed hash for r1 drops its vector; removed r2 drops its vector; beta retained.
	changed, err := storage.IndexPrompts(base, "alpha", []storage.Prompt{
		promptRow("alpha", "r1", "p_alpha_r1", promptHashC),
	})
	if err != nil {
		t.Fatalf("IndexPrompts changed: %v", err)
	}
	if len(changed.Embeddings) != 1 || changed.Embeddings[0].ToolIdentity != storage.PromptIdentity("beta", "r3") {
		t.Fatalf("changed/removed: embeddings = %#v, want only beta retained", changed.Embeddings)
	}
	if len(changed.Prompts) != 2 {
		t.Fatalf("changed: prompts = %d, want 2 (alpha r1 + beta r3)", len(changed.Prompts))
	}
	// Wrong-server row and nil snapshot rejected.
	if _, err := storage.IndexPrompts(base, "alpha", []storage.Prompt{promptRow("beta", "x", "p_x", promptHashA)}); err == nil {
		t.Fatal("expected error for wrong-server row")
	}
	if _, err := storage.IndexPrompts(nil, "alpha", nil); err == nil {
		t.Fatal("expected error for nil snapshot")
	}
}

func TestPromptValidateInvalidUTF8AndEmbeddingAgreement(t *testing.T) {
	invalid := string([]byte{0xff, 0xfe})
	validReplacement := "\uFFFD"
	cases := []struct {
		name string
		snap *storage.PromptSnapshot
	}{
		{name: "invalid-utf8", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", invalid, "p_bad", promptHashA)}}},
		{name: "invalid-utf8-pair-cannot-co-validate", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", invalid, "p_bad", promptHashA), promptRow("alpha", validReplacement, "p_repl", promptHashB)}}},
		{name: "bad-hex-hash", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", "not-hex")}}},
		{name: "embedding-beside-empty-hash", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", "")}, Embeddings: []storage.Embedding{promptEmbedding("alpha", "r", promptHashA)}}},
		{name: "embedding-hash-mismatch", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}, Embeddings: []storage.Embedding{promptEmbedding("alpha", "r", promptHashB)}}},
		{name: "embedding-unknown-identity", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}, Embeddings: []storage.Embedding{promptEmbedding("alpha", "other", promptHashA)}}},
		{name: "duplicate-prompt-identity", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_one", promptHashA), promptRow("alpha", "r", "p_two", promptHashA)}}},
		{name: "duplicate-embedding-identity", snap: &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}, Embeddings: []storage.Embedding{promptEmbedding("alpha", "r", promptHashA), promptEmbedding("alpha", "r", promptHashA)}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.snap.Validate(); err == nil {
				t.Fatal("expected Validate error")
			}
		})
	}
	// Malformed vectors mirror main snapshot validation.
	for _, tc := range []struct {
		name   string
		mutate func(*storage.Embedding)
	}{
		{name: "zero-norm", mutate: func(e *storage.Embedding) { e.Vector = []float64{0, 0, 0} }},
		{name: "dim-mismatch", mutate: func(e *storage.Embedding) { e.Dimensions = 2 }},
		{name: "empty-format", mutate: func(e *storage.Embedding) { e.FormatVersion = " " }},
		{name: "bad-model-digest", mutate: func(e *storage.Embedding) { e.ModelIdentityDigest = "xyz" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emb := promptEmbedding("alpha", "r", promptHashA)
			tc.mutate(&emb)
			snap := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}, Embeddings: []storage.Embedding{emb}}
			if err := snap.Validate(); err == nil {
				t.Fatal("expected Validate error for malformed embedding")
			}
		})
	}
	// IndexPrompts rejects invalid-UTF-8 rows.
	base := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}}
	if _, err := storage.IndexPrompts(base, "alpha", []storage.Prompt{promptRow("alpha", invalid, "p_bad", promptHashA)}); err == nil {
		t.Fatal("expected IndexPrompts error for invalid-UTF-8 RawName")
	}
	// Valid snapshot with agreeing embedding passes, and equality holds after round-trip via JSON.
	good := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: []storage.Prompt{promptRow("alpha", "r", "p_r", promptHashA)}, Embeddings: []storage.Embedding{promptEmbedding("alpha", "r", promptHashA)}}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid prompt snapshot rejected: %v", err)
	}
	raw, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"embeddings"`) || !strings.Contains(string(raw), `"embedding_content_hash"`) {
		t.Fatalf("encoded prompt snapshot missing new fields: %s", raw)
	}
	var decoded storage.PromptSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.Prompts, good.Prompts) || !reflect.DeepEqual(decoded.Embeddings, good.Embeddings) {
		t.Fatalf("JSON round-trip mismatch: %#v vs %#v", decoded, good)
	}
}
