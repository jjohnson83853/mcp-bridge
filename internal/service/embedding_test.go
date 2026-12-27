package service_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// The indexing/embedding slice (r8 plan §4.8/§4.9; AC-13): every build writes
// this cycle's exact catalog into the durable rows and completes their vectors,
// reusing a stored vector exactly while the embedded text and the model
// identity are unchanged, so a schema-only change never re-embeds (plan §4.8).

// indexingEmbedder is the fixture embedding provider. It answers one vector per
// document, keyed by the document's own content identity, records every pass it
// was asked for, and can be made to fail or to answer malformed rows.
type indexingEmbedder struct {
	digest string
	budget int

	mu        sync.Mutex
	passes    [][]search.Document
	fail      error
	responses func(documents []search.Document) ([]storage.Embedding, error)
}

func newIndexingEmbedder(digest string) *indexingEmbedder {
	return &indexingEmbedder{digest: digest}
}

func (e *indexingEmbedder) embed(documents []search.Document) ([]storage.Embedding, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.passes = append(e.passes, append([]search.Document(nil), documents...))
	if e.fail != nil {
		return nil, e.fail
	}
	if e.responses != nil {
		return e.responses(documents)
	}
	rows := make([]storage.Embedding, 0, len(documents))
	for _, document := range documents {
		identity := storage.ToolIdentity(document.ServerID, document.RawName)
		if document.Kind == search.KindPrompt {
			identity = storage.PromptIdentity(document.ServerID, document.RawName)
		}
		rows = append(rows, storage.Embedding{
			ToolIdentity:        identity,
			ContentHash:         search.ContentHashWithVocabulary(document.RawName, document.Description, document.InputSchema, document.Vocabulary, e.budget),
			ModelIdentityDigest: e.digest,
			Dimensions:          dimensions,
			FormatVersion:       search.FormatVersion,
			Vector:              durableVector(),
		})
	}
	return rows, nil
}

// documents is every document the embedder was asked for, flattened over passes.
func (e *indexingEmbedder) documents() []search.Document {
	e.mu.Lock()
	defer e.mu.Unlock()
	var all []search.Document
	for _, pass := range e.passes {
		all = append(all, pass...)
	}
	return all
}

func (e *indexingEmbedder) requests() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.passes)
}

func (e *indexingEmbedder) embedder() func([]search.Document) ([]storage.Embedding, error) {
	return func(documents []search.Document) ([]storage.Embedding, error) {
		return e.embed(documents)
	}
}

// reloaded reloads one candidate on the harness with the given embedder and
// returns the snapshot the runtime persisted for it.
func reloaded(t *testing.T, harness *reloadHarness, embed *indexingEmbedder) *storage.Snapshot {
	t.Helper()
	deps := harness.deps()
	if embed != nil {
		deps.Embed = embed.embedder()
	}
	cfg := parseReloadConfig(t, reloadTwoServers)
	if _, err := harness.runtime.Reload(cfg, deps); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	persisted := harness.persisted()
	if len(persisted) == 0 {
		t.Fatal("Reload persisted no snapshot")
	}
	return persisted[len(persisted)-1]
}

func toolRow(t *testing.T, snapshot *storage.Snapshot, serverID, rawName string) storage.Tool {
	t.Helper()
	for _, row := range snapshot.Tools {
		if row.ServerID == serverID && row.RawName == rawName {
			return row
		}
	}
	t.Fatalf("snapshot has no tool row for %s/%s", serverID, rawName)
	return storage.Tool{}
}

func embeddingRow(snapshot *storage.Snapshot, serverID, rawName string) (storage.Embedding, bool) {
	identity := storage.ToolIdentity(serverID, rawName)
	for _, row := range snapshot.Embeddings {
		if row.ToolIdentity == identity {
			return row, true
		}
	}
	return storage.Embedding{}, false
}

// assertVectorsMatchRows is the invariant every published snapshot must hold:
// a stored vector exists only for a row whose current content identity it
// carries, so no vector can ever answer for other text or another model.
func assertVectorsMatchRows(t *testing.T, snapshot *storage.Snapshot) {
	t.Helper()
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("published snapshot is invalid: %v", err)
	}
	for _, row := range snapshot.Embeddings {
		var tool *storage.Tool
		for i := range snapshot.Tools {
			if storage.ToolIdentity(snapshot.Tools[i].ServerID, snapshot.Tools[i].RawName) == row.ToolIdentity {
				tool = &snapshot.Tools[i]
			}
		}
		if tool == nil {
			t.Fatalf("vector for unknown tool identity %q", row.ToolIdentity)
		}
		if row.ContentHash != tool.EmbeddingContentHash {
			t.Fatalf("vector of %q carries content hash %s; the row says %s", row.ToolIdentity, row.ContentHash, tool.EmbeddingContentHash)
		}
	}
}

// AC-13: a reload writes this cycle's exact definitions into the durable rows and
// stores one current vector per tool, so the published catalog and its vectors
// survive a restart instead of living only in memory.
func TestReloadIndexesTheExactCatalogWithCurrentVectors(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	digest := strings.Repeat("a", 64)
	embedder := newIndexingEmbedder(digest)

	snapshot := reloaded(t, harness, embedder)
	assertVectorsMatchRows(t, snapshot)

	if got := len(snapshot.Tools); got != 2 {
		t.Fatalf("indexed %d tool rows; want 2", got)
	}
	for serverID, rawName := range map[string]string{"alpha": "read", "beta": "write"} {
		def := harness.defs[serverID][0]
		row := toolRow(t, snapshot, serverID, rawName)
		if row.PublicName != core.PublicName(serverID, rawName) {
			t.Fatalf("row %s/%s public name = %q", serverID, rawName, row.PublicName)
		}
		if row.DefinitionHash != core.DefinitionDigest(serverID, rawName, def) {
			t.Fatalf("row %s/%s definition hash is not the exact definition digest", serverID, rawName)
		}
		if row.EmbeddingContentHash != search.ContentHash(rawName, def.Description, def.InputSchema, 0) {
			t.Fatalf("row %s/%s embedding content hash = %q", serverID, rawName, row.EmbeddingContentHash)
		}
		if string(row.InputSchema) != string(def.InputSchema) {
			t.Fatalf("row %s/%s input schema = %s; want the exact definition %s", serverID, rawName, row.InputSchema, def.InputSchema)
		}
		vector, ok := embeddingRow(snapshot, serverID, rawName)
		if !ok {
			t.Fatalf("no current vector stored for %s/%s", serverID, rawName)
		}
		if vector.ModelIdentityDigest != digest || vector.Dimensions != dimensions {
			t.Fatalf("vector of %s/%s = digest %s dimensions %d", serverID, rawName, vector.ModelIdentityDigest, vector.Dimensions)
		}
	}

	documents := embedder.documents()
	if len(documents) != 2 {
		t.Fatalf("embedded %d documents; want the 2 tools with no current vector", len(documents))
	}
	for _, document := range documents {
		if document.PublicName != core.PublicName(document.ServerID, document.RawName) {
			t.Fatalf("document %s/%s carries public name %q", document.ServerID, document.RawName, document.PublicName)
		}
		if document.Description != harness.defs[document.ServerID][0].Description {
			t.Fatalf("document %s/%s carries description %q", document.ServerID, document.RawName, document.Description)
		}
	}
}

// AC-13: a second pass over an unchanged catalog reuses every stored vector and
// asks the provider for nothing; changing one description re-embeds exactly that
// tool and keeps the other vector.
func TestReloadReusesVectorsAndReembedsOnlyChangedText(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	first := newIndexingEmbedder(strings.Repeat("a", 64))
	before := reloaded(t, harness, first)
	if len(before.Embeddings) != 2 {
		t.Fatalf("first pass stored %d vectors; want 2", len(before.Embeddings))
	}

	reuse := newIndexingEmbedder(strings.Repeat("a", 64))
	repeated := reloaded(t, harness, reuse)
	if got := reuse.requests(); got != 0 {
		t.Fatalf("an unchanged catalog triggered %d embedding passes; want 0 (%v)", got, reuse.documents())
	}
	if len(repeated.Embeddings) != 2 {
		t.Fatalf("reused %d vectors; want 2", len(repeated.Embeddings))
	}
	alphaBefore, _ := embeddingRow(before, "alpha", "read")
	alphaAfter, _ := embeddingRow(repeated, "alpha", "read")
	if alphaAfter.ContentHash != alphaBefore.ContentHash || len(alphaAfter.Vector) != len(alphaBefore.Vector) {
		t.Fatal("the reused vector of an unchanged tool changed")
	}

	harness.mu.Lock()
	harness.defs["alpha"] = []core.ToolDefinition{{RawName: "read", Description: "alpha read revised", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	harness.mu.Unlock()
	changed := newIndexingEmbedder(strings.Repeat("a", 64))
	after := reloaded(t, harness, changed)

	documents := changed.documents()
	if len(documents) != 1 || documents[0].ServerID != "alpha" || documents[0].RawName != "read" {
		t.Fatalf("re-embedded %v; want only alpha/read", documents)
	}
	reembedded, ok := embeddingRow(after, "alpha", "read")
	if !ok {
		t.Fatal("the re-embedded tool has no current vector")
	}
	if reembedded.ContentHash != search.ContentHash("read", "alpha read revised", json.RawMessage(`{"type":"object"}`), 0) {
		t.Fatalf("re-embedded vector content hash = %q", reembedded.ContentHash)
	}
	betaVector, _ := embeddingRow(after, "beta", "write")
	if betaVector.ContentHash != search.ContentHash("write", "beta write", json.RawMessage(`{"type":"object"}`), 0) {
		t.Fatal("an unrelated change replaced the beta vector")
	}
	assertVectorsMatchRows(t, after)
}

// GH #14 v2: a schema change visible to the formatter (a new top-level
// property rendered into the indexed text) moves both the exact definition
// hash and the embedding content identity, re-embeds exactly that tool, and
// keeps unrelated vectors. Renderer-invisible schema changes keep the vector
// (TestSchemaOnlyChangeReusesVectorV2).
func TestReloadReembedsOnVisibleSchemaChange(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	_ = reloaded(t, harness, newIndexingEmbedder(strings.Repeat("a", 64)))
	before := harness.persisted()[0]

	schema := json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`)
	harness.mu.Lock()
	harness.defs["alpha"] = []core.ToolDefinition{{RawName: "read", Description: "alpha read", InputSchema: schema}}
	harness.mu.Unlock()
	embedder := newIndexingEmbedder(strings.Repeat("a", 64))
	after := reloaded(t, harness, embedder)

	documents := embedder.documents()
	if len(documents) != 1 || documents[0].ServerID != "alpha" || documents[0].RawName != "read" {
		t.Fatalf("visible schema change re-embedded %v; want only alpha/read", documents)
	}
	alphaBefore := toolRow(t, before, "alpha", "read")
	alphaAfter := toolRow(t, after, "alpha", "read")
	if alphaAfter.DefinitionHash == alphaBefore.DefinitionHash {
		t.Fatal("a schema change kept the exact definition hash")
	}
	wantHash := search.ContentHash("read", "alpha read", schema, 0)
	if alphaAfter.EmbeddingContentHash != wantHash {
		t.Fatalf("alpha row hash = %q; want v2 hash %q", alphaAfter.EmbeddingContentHash, wantHash)
	}
	vectorAfter, ok := embeddingRow(after, "alpha", "read")
	if !ok || vectorAfter.ContentHash != wantHash {
		t.Fatal("visible schema change left no current vector for the changed tool")
	}
	betaVector, ok := embeddingRow(after, "beta", "write")
	if !ok || betaVector.ContentHash != search.ContentHash("write", "beta write", json.RawMessage(`{"type":"object"}`), 0) {
		t.Fatal("a visible schema change replaced an unrelated vector")
	}
	assertVectorsMatchRows(t, after)
}

// AC-13 degradation: a provider failure must not reject the generation and must
// never leave a vector behind for text it no longer covers.
func TestReloadKeepsOnlyReusableVectorsWhenEmbeddingFails(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	_ = reloaded(t, harness, newIndexingEmbedder(strings.Repeat("a", 64)))

	harness.mu.Lock()
	harness.defs["alpha"] = []core.ToolDefinition{{RawName: "read", Description: "alpha read revised", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	harness.mu.Unlock()
	failing := newIndexingEmbedder(strings.Repeat("a", 64))
	failing.fail = errors.New("provider unavailable")

	after := reloaded(t, harness, failing)
	assertVectorsMatchRows(t, after)

	if _, ok := embeddingRow(after, "alpha", "read"); ok {
		t.Fatal("a failed pass kept a vector for text it no longer covers")
	}
	beta, ok := embeddingRow(after, "beta", "write")
	if !ok || beta.ContentHash != search.ContentHash("write", "beta write", json.RawMessage(`{"type":"object"}`), 0) {
		t.Fatal("a failed pass dropped an unrelated current vector")
	}
	if row := toolRow(t, after, "alpha", "read"); row.EmbeddingContentHash != search.ContentHash("read", "alpha read revised", json.RawMessage(`{"type":"object"}`), 0) {
		t.Fatalf("alpha row content hash = %q after the failed pass", row.EmbeddingContentHash)
	}
}

// A malformed provider answer is refused whole: no row of the pass is stored, so
// a wrong vector or another model's vector can never be persisted or served.
func TestReloadRefusesAMalformedEmbeddingPass(t *testing.T) {
	reloadEnv(t)
	for _, test := range []struct {
		name      string
		responses func([]search.Document) ([]storage.Embedding, error)
	}{
		{
			name: "content hash of other text",
			responses: func(documents []search.Document) ([]storage.Embedding, error) {
				rows, _ := newIndexingEmbedder(strings.Repeat("a", 64)).embed(documents)
				rows[0].ContentHash = search.ContentHash("read", "text that was never indexed", nil, 0)
				return rows, nil
			},
		},
		{
			name: "another model identity",
			responses: func(documents []search.Document) ([]storage.Embedding, error) {
				rows, _ := newIndexingEmbedder(strings.Repeat("b", 64)).embed(documents)
				return rows, nil
			},
		},
		{
			name: "dimensions that do not match the vector",
			responses: func(documents []search.Document) ([]storage.Embedding, error) {
				rows, _ := newIndexingEmbedder(strings.Repeat("a", 64)).embed(documents)
				rows[0].Dimensions = dimensions - 1
				return rows, nil
			},
		},
		{
			name: "vector for a tool this snapshot does not index",
			responses: func(documents []search.Document) ([]storage.Embedding, error) {
				rows, _ := newIndexingEmbedder(strings.Repeat("a", 64)).embed(documents)
				rows[0].ToolIdentity = storage.ToolIdentity("alpha", "absent")
				return rows, nil
			},
		},
		{
			name: "two widths in one pass",
			responses: func(documents []search.Document) ([]storage.Embedding, error) {
				rows, _ := newIndexingEmbedder(strings.Repeat("a", 64)).embed(documents)
				narrower := rows[0]
				narrower.ToolIdentity = storage.ToolIdentity("beta", "write")
				narrower.ContentHash = search.ContentHash("write", "beta write", json.RawMessage(`{"type":"object"}`), 0)
				narrower.Dimensions = dimensions - 1
				narrower.Vector = narrower.Vector[:dimensions-1]
				return append(rows, narrower), nil
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			harness := newReloadHarness(t)
			_ = reloaded(t, harness, newIndexingEmbedder(strings.Repeat("a", 64)))

			harness.mu.Lock()
			harness.defs["alpha"] = []core.ToolDefinition{{RawName: "read", Description: "alpha read revised", InputSchema: json.RawMessage(`{"type":"object"}`)}}
			harness.mu.Unlock()
			malformed := newIndexingEmbedder(strings.Repeat("a", 64))
			malformed.responses = test.responses

			after := reloaded(t, harness, malformed)
			assertVectorsMatchRows(t, after)
			if _, ok := embeddingRow(after, "alpha", "read"); ok {
				t.Fatal("a refused pass stored a vector for the changed tool")
			}
			beta, ok := embeddingRow(after, "beta", "write")
			if !ok {
				t.Fatal("a refused pass dropped a current vector of another tool")
			}
			if beta.ModelIdentityDigest != strings.Repeat("a", 64) || beta.Dimensions != dimensions {
				t.Fatalf("a refused pass corrupted the retained vector: %+v", beta)
			}
		})
	}
}

// Plan §4.5: a cold local admission contacts no upstream, so it never asks the
// embedding provider either - it serves the vectors the durable snapshot holds.
func TestStartupNeverAsksTheEmbedder(t *testing.T) {
	reloadEnv(t)
	base := publishedSnapshot(t)
	if len(base.Tools) != 2 {
		t.Fatalf("the first run indexed %d tool rows; want 2", len(base.Tools))
	}
	if len(base.Embeddings) != 0 {
		t.Fatalf("a run without an embedder stored %d vectors; want 0", len(base.Embeddings))
	}
	durable := durableSnapshot(t, base,
		alphaDurableServer(strings.Repeat("a", 64)),
		betaDurableServer(strings.Repeat("a", 64)),
	)
	embedder := newIndexingEmbedder(strings.Repeat("a", 64))
	deps := service.ReloadDeps{
		NewClient: func(config.Server) (core.Upstream, error) {
			return newFakeClient("startup"), nil
		},
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             func(*storage.Snapshot) error { return nil },
		Embed:               embedder.embedder(),
	}
	assembly, err := service.NewRuntime().AdmitStartup(parseReloadConfig(t, reloadTwoServers), deps, durable)
	if err != nil {
		t.Fatalf("AdmitStartup: %v", err)
	}
	if got := embedder.requests(); got != 0 {
		t.Fatalf("a cold startup triggered %d embedding passes; want 0", got)
	}
	if got := len(assembly.Snapshot().Embeddings); got != 2 {
		t.Fatalf("startup kept %d durable vectors; want 2", got)
	}
	assertVectorsMatchRows(t, assembly.Snapshot())
}

// AC4 (GH #14 T3): a durable v1 embedding row - v1 content hash over the
// schema-less v1 text and a model digest predating v2 - is never served under
// v2: admission drops it, the first refresh lists the tool missing, and the
// re-embedded row carries the v2 formatter hash and literal format_version
// "v2".
func TestV1VectorsInvalidatedOnUpgrade(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	v2digest := strings.Repeat("a", 64)
	before := reloaded(t, harness, newIndexingEmbedder(v2digest))
	if len(before.Embeddings) != 2 {
		t.Fatalf("setup stored %d vectors; want 2", len(before.Embeddings))
	}

	// Tamper the durable rows into their pre-upgrade v1 shape: content hash
	// over "v1\n<name>\n<description>", format_version "v1", stale digest.
	tampered := *before
	tampered.Embeddings = append([]storage.Embedding(nil), before.Embeddings...)
	for i := range tampered.Embeddings {
		identity := tampered.Embeddings[i].ToolIdentity
		var rawName, description string
		for _, row := range tampered.Tools {
			if storage.ToolIdentity(row.ServerID, row.RawName) == identity {
				rawName, description = row.RawName, row.Description
			}
		}
		sum := sha256.Sum256([]byte("v1\n" + rawName + "\n" + description))
		tampered.Embeddings[i].ContentHash = hex.EncodeToString(sum[:])
		tampered.Embeddings[i].FormatVersion = "v1"
		tampered.Embeddings[i].ModelIdentityDigest = strings.Repeat("b", 64)
	}
	if err := tampered.Validate(); err != nil {
		t.Fatalf("tampered v1 fixture is invalid: %v", err)
	}

	runtime := service.NewRuntime()
	assembly, err := runtime.AdmitStartup(parseReloadConfig(t, reloadTwoServers), service.ReloadDeps{
		NewClient:           func(config.Server) (core.Upstream, error) { return newFakeClient("startup"), nil },
		Now:                 func() time.Time { return time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC) },
		ModelIdentityDigest: v2digest,
		Persist:             func(*storage.Snapshot) error { return nil },
	}, &tampered)
	if err != nil {
		t.Fatalf("AdmitStartup: %v", err)
	}
	if got := len(assembly.Snapshot().Embeddings); got != 0 {
		t.Fatalf("v1 vectors survived admission: %d embeddings attached; want 0", got)
	}

	embedder := newIndexingEmbedder(v2digest)
	deps := harness.deps()
	deps.Embed = embedder.embedder()
	if _, err := runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	documents := embedder.documents()
	if len(documents) != 2 {
		t.Fatalf("re-embedded %d documents; want both v1-invalidated tools (%v)", len(documents), documents)
	}
	persisted := harness.persisted()
	after := persisted[len(persisted)-1]
	assertVectorsMatchRows(t, after)
	for _, row := range after.Embeddings {
		if row.FormatVersion != "v2" {
			t.Fatalf("re-embedded row format_version = %q; want literal v2", row.FormatVersion)
		}
		if row.ModelIdentityDigest != v2digest {
			t.Fatalf("re-embedded row digest = %q; want current v2 digest", row.ModelIdentityDigest)
		}
	}
	for serverID, rawName := range map[string]string{"alpha": "read", "beta": "write"} {
		row := toolRow(t, after, serverID, rawName)
		def := harness.defs[serverID][0]
		if want := search.ContentHash(rawName, def.Description, def.InputSchema, 0); row.EmbeddingContentHash != want {
			t.Fatalf("row %s/%s hash = %q; want v2 hash %q", serverID, rawName, row.EmbeddingContentHash, want)
		}
	}
}

// AC5 service half (GH #14 T3): a schema-only change invisible to the
// formatter (top-level property type string->integer plus an added nested
// property, same name/description/enum) moves DefinitionDigest but not the
// embedding content identity, keeps the vector, and never calls the embedder.
func TestSchemaOnlyChangeReusesVectorV2(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	digest := strings.Repeat("a", 64)
	harness.setDefs("alpha", core.ToolDefinition{RawName: "read", Description: "alpha read",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","enum":["x"]}}}`)})
	before := reloaded(t, harness, newIndexingEmbedder(digest))

	harness.setDefs("alpha", core.ToolDefinition{RawName: "read", Description: "alpha read",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"integer","enum":["x"],"items":{"type":"object","properties":{"nestedonly":{"type":"string"}}}}}}`)})
	embedder := newIndexingEmbedder(digest)
	after := reloaded(t, harness, embedder)

	if got := embedder.requests(); got != 0 {
		t.Fatalf("schema-only invisible change triggered %d passes; want 0 (%v)", got, embedder.documents())
	}
	alphaBefore := toolRow(t, before, "alpha", "read")
	alphaAfter := toolRow(t, after, "alpha", "read")
	if alphaAfter.DefinitionHash == alphaBefore.DefinitionHash {
		t.Fatal("schema-only change kept the exact definition hash")
	}
	if alphaAfter.EmbeddingContentHash != alphaBefore.EmbeddingContentHash {
		t.Fatal("renderer-invisible schema change moved the embedding content identity")
	}
	vectorBefore, _ := embeddingRow(before, "alpha", "read")
	vectorAfter, ok := embeddingRow(after, "alpha", "read")
	if !ok || vectorAfter.ContentHash != vectorBefore.ContentHash {
		t.Fatal("renderer-invisible schema change dropped a still-current vector")
	}
	assertVectorsMatchRows(t, after)
}

// reloadedWithBudget reloads with an explicit ReloadDeps indexed-text budget
// and an embedder hashing at the same budget, as the production wiring does.
func reloadedWithBudget(t *testing.T, harness *reloadHarness, embed *indexingEmbedder, budget int) *storage.Snapshot {
	t.Helper()
	deps := harness.deps()
	deps.IndexedTextMaxChars = budget
	if embed != nil {
		deps.Embed = embed.embedder()
	}
	cfg := parseReloadConfig(t, reloadTwoServers)
	if _, err := harness.runtime.Reload(cfg, deps); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	persisted := harness.persisted()
	if len(persisted) == 0 {
		t.Fatal("Reload persisted no snapshot")
	}
	return persisted[len(persisted)-1]
}

// AC5 budget-change clause (GH #14 T3): the same unchanged tool rendered at
// budget 4096 then reloaded at effective budget 256 - a tool whose rendered
// text truncates differently at 256 changes hash, is re-embedded, and the
// merged snapshot carries its vector at the 256 hash; a tool fitting within
// 256 keeps hash and vector and is not re-embedded.
func TestBudgetChangeReembedsOnlyTruncatedTools(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	digest := strings.Repeat("a", 64)
	longDescription := "alpha read " + strings.Repeat("longtoken ", 60)
	longSchema := json.RawMessage(`{"type":"object","properties":{"logqltoken":{"type":"string","description":"schema only words"}}}`)
	harness.setDefs("alpha", core.ToolDefinition{RawName: "read", Description: longDescription, InputSchema: longSchema})
	before := reloaded(t, harness, newIndexingEmbedder(digest))
	betaBefore, ok := embeddingRow(before, "beta", "write")
	if !ok {
		t.Fatal("setup stored no beta vector")
	}

	embedder := newIndexingEmbedder(digest)
	embedder.budget = 256
	after := reloadedWithBudget(t, harness, embedder, 256)

	documents := embedder.documents()
	if len(documents) != 1 || documents[0].ServerID != "alpha" || documents[0].RawName != "read" {
		t.Fatalf("re-embedded %v; want only the truncated alpha/read", documents)
	}
	alphaRow := toolRow(t, after, "alpha", "read")
	wantAlphaHash := search.ContentHash("read", longDescription, longSchema, 256)
	if alphaRow.EmbeddingContentHash != wantAlphaHash {
		t.Fatalf("merged alpha row hash = %q; want ContentHash at 256 %q", alphaRow.EmbeddingContentHash, wantAlphaHash)
	}
	alphaVector, ok := embeddingRow(after, "alpha", "read")
	if !ok {
		t.Fatal("truncated tool has no merged vector at the new budget")
	}
	if alphaVector.ContentHash != wantAlphaHash {
		t.Fatalf("merged alpha embedding hash = %q; want row hash %q (mergeVectors must accept the pass)", alphaVector.ContentHash, wantAlphaHash)
	}
	betaRow := toolRow(t, after, "beta", "write")
	wantBetaHash := search.ContentHash("write", "beta write", json.RawMessage(`{"type":"object"}`), 256)
	if betaRow.EmbeddingContentHash != wantBetaHash {
		t.Fatalf("beta row hash = %q; want %q (fits in 256, unchanged)", betaRow.EmbeddingContentHash, wantBetaHash)
	}
	betaAfter, ok := embeddingRow(after, "beta", "write")
	if !ok || betaAfter.ContentHash != betaBefore.ContentHash {
		t.Fatal("a tool fitting the new budget lost its retained vector")
	}
	assertVectorsMatchRows(t, after)
}

// The fixture embedder stamps the same kind-namespaced identity the
// production wiring stamps: prompt documents key PromptIdentity records,
// tool and empty-kind documents key ToolIdentity records, disjoint even for
// the same server and raw name.
func TestIndexingEmbedderStampsKindAwareIdentities(t *testing.T) {
	embed := newIndexingEmbedder(strings.Repeat("c", 64))
	rows, err := embed.embed([]search.Document{
		{ServerID: "alpha", RawName: "greet", PublicName: "p_greet", Description: "greet", Kind: search.KindPrompt},
		{ServerID: "alpha", RawName: "greet", PublicName: "t_greet", Description: "greet"},
		{ServerID: "alpha", RawName: "greet", PublicName: "t_greet", Description: "greet", Kind: search.KindTool},
	})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("embed rows = %d, want 3", len(rows))
	}
	if want := storage.PromptIdentity("alpha", "greet"); rows[0].ToolIdentity != want {
		t.Errorf("prompt row identity = %q, want PromptIdentity %q", rows[0].ToolIdentity, want)
	}
	if want := storage.ToolIdentity("alpha", "greet"); rows[1].ToolIdentity != want || rows[2].ToolIdentity != want {
		t.Errorf("tool/empty-kind row identities = %q/%q, want ToolIdentity %q", rows[1].ToolIdentity, rows[2].ToolIdentity, want)
	}
	if rows[0].ToolIdentity == rows[1].ToolIdentity {
		t.Error("prompt and tool identities collide for the same server and raw name")
	}
}

// TestReloadVocabularyScopedInvalidation pins R3/R5/AC3+AC5 through the
// production reload path: the embedder documents built by fillVectors carry
// the effective vocabulary, its hash matches the indexed row hash, and
// changing one server's tags re-embeds only that server's tools while the
// sibling server's stored vector bytes and content hash stay unchanged.
func TestReloadVocabularyScopedInvalidation(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	digest := strings.Repeat("a", 64)
	withTags := func(tags string) string {
		return strings.Replace(reloadTwoServers, "    endpoint: https://alpha.invalid/mcp\n",
			"    endpoint: https://alpha.invalid/mcp\n    tags: ["+tags+"]\n", 1)
	}
	reloadWith := func(embed *indexingEmbedder, document string) *storage.Snapshot {
		t.Helper()
		deps := harness.deps()
		deps.Embed = embed.embedder()
		if _, err := harness.runtime.Reload(parseReloadConfig(t, document), deps); err != nil {
			t.Fatalf("Reload: %v", err)
		}
		persisted := harness.persisted()
		if len(persisted) == 0 {
			t.Fatal("Reload persisted no snapshot")
		}
		return persisted[len(persisted)-1]
	}

	first := newIndexingEmbedder(digest)
	before := reloadWith(first, withTags("gpucluster"))
	assertVectorsMatchRows(t, before)
	found := false
	for _, document := range first.documents() {
		if document.ServerID == "alpha" && document.RawName == "read" {
			found = true
			if len(document.Vocabulary) != 1 || document.Vocabulary[0] != "gpucluster" {
				t.Fatalf("fillVectors document vocabulary = %v; want [gpucluster]", document.Vocabulary)
			}
		}
		if document.ServerID == "beta" && len(document.Vocabulary) != 0 {
			t.Fatalf("beta document carries vocabulary %v; want none", document.Vocabulary)
		}
	}
	if !found {
		t.Fatal("embedder was never asked for alpha/read")
	}
	alphaBefore := toolRow(t, before, "alpha", "read")
	wantBefore := search.ContentHashWithVocabulary("read", "alpha read", json.RawMessage(`{"type":"object"}`), []string{"gpucluster"}, 0)
	if alphaBefore.EmbeddingContentHash != wantBefore {
		t.Fatalf("alpha row hash = %q; want vocabulary hash %q", alphaBefore.EmbeddingContentHash, wantBefore)
	}
	betaBefore, ok := embeddingRow(before, "beta", "write")
	if !ok {
		t.Fatal("no beta vector after first pass")
	}

	second := newIndexingEmbedder(digest)
	after := reloadWith(second, withTags("othercluster"))
	documents := second.documents()
	if len(documents) != 1 || documents[0].ServerID != "alpha" || documents[0].RawName != "read" {
		t.Fatalf("re-embedded %v; want only alpha/read", documents)
	}
	if len(documents[0].Vocabulary) != 1 || documents[0].Vocabulary[0] != "othercluster" {
		t.Fatalf("re-embedded vocabulary = %v; want [othercluster]", documents[0].Vocabulary)
	}
	alphaAfter := toolRow(t, after, "alpha", "read")
	wantAfter := search.ContentHashWithVocabulary("read", "alpha read", json.RawMessage(`{"type":"object"}`), []string{"othercluster"}, 0)
	if alphaAfter.EmbeddingContentHash != wantAfter || alphaAfter.EmbeddingContentHash == alphaBefore.EmbeddingContentHash {
		t.Fatalf("alpha row hash after tag change = %q; want new vocabulary hash %q", alphaAfter.EmbeddingContentHash, wantAfter)
	}
	betaAfter, ok := embeddingRow(after, "beta", "write")
	if !ok {
		t.Fatal("beta vector lost after alpha tag change")
	}
	sameVector := len(betaAfter.Vector) == len(betaBefore.Vector)
	for i := range betaBefore.Vector {
		if i >= len(betaAfter.Vector) || betaAfter.Vector[i] != betaBefore.Vector[i] {
			sameVector = false
		}
	}
	if betaAfter.ContentHash != betaBefore.ContentHash || !sameVector {
		t.Fatal("sibling beta vector changed when only alpha tags changed")
	}
	assertVectorsMatchRows(t, after)
}

// metricsExposition renders one Metrics instance's Prometheus exposition.
func metricsExposition(t *testing.T, metrics *observe.Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return recorder.Body.String()
}

// embeddingSeries reads one bridge_embedding_requests_total series count;
// a missing line means zero observations.
func embeddingSeries(t *testing.T, exp, server, kind, outcome string) float64 {
	t.Helper()
	prefix := `bridge_embedding_requests_total{kind="` + kind + `",outcome="` + outcome + `",server="` + server + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable count line %q: %v", line, err)
			}
			return value
		}
	}
	return 0
}

// coverageSeries reads one bridge_embedding_coverage_ratio value; -1 marks an
// absent series.
func coverageSeries(t *testing.T, exp, server string) float64 {
	t.Helper()
	prefix := `bridge_embedding_coverage_ratio{server="` + server + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable gauge line %q: %v", line, err)
			}
			return value
		}
	}
	return -1
}

// TestReloadEmbeddingMetricsRecordDocumentSuccessPerServer pins R8/AC36:
// one successful indexing pass records exactly one document success per
// server partition, and the coverage gauge reports each server's fully
// covered index (R8/AC37).
func TestReloadEmbeddingMetricsRecordDocumentSuccessPerServer(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	metrics := observe.NewMetrics([]string{"alpha", "beta"})
	deps := harness.deps()
	deps.Metrics = metrics
	embed := newIndexingEmbedder(strings.Repeat("a", 64))
	deps.Embed = embed.embedder()
	if _, err := harness.runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	exp := metricsExposition(t, metrics)
	for _, server := range []string{"alpha", "beta"} {
		if count := embeddingSeries(t, exp, server, observe.EmbeddingKindDocument, observe.EmbeddingOutcomeSuccess); count != 1 {
			t.Fatalf("%s document success count = %v; want exactly 1", server, count)
		}
		if count := embeddingSeries(t, exp, server, observe.EmbeddingKindDocument, observe.EmbeddingOutcomeFailure); count != 0 {
			t.Fatalf("unexpected %s document failure count %v", server, count)
		}
		if got := coverageSeries(t, exp, server); got != 1 {
			t.Fatalf("%s coverage = %v; want 1 after a fully covering pass", server, got)
		}
	}
	if count := embeddingSeries(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeSuccess); count != 0 {
		t.Fatalf("indexing must never record query observations, got %v", count)
	}
}

// TestReloadEmbeddingFailureRecordsFailureAndNeverRaisesCoverage pins
// R8/AC39: a failed pass records document failure for exactly the servers
// whose rows entered the missing set, and coverage never rises.
func TestReloadEmbeddingFailureRecordsFailureAndNeverRaisesCoverage(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	metrics := observe.NewMetrics([]string{"alpha", "beta"})
	digest := strings.Repeat("a", 64)

	deps := harness.deps()
	deps.Metrics = metrics
	deps.Embed = newIndexingEmbedder(digest).embedder()
	if _, err := harness.runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("first Reload: %v", err)
	}

	// Change alpha's effective vocabulary (re-embeds only alpha) and force
	// the provider to fail.
	deps = harness.deps()
	deps.Metrics = metrics
	failing := newIndexingEmbedder(digest)
	failing.fail = errors.New("embedding provider unavailable")
	deps.Embed = failing.embedder()
	document := strings.Replace(reloadTwoServers, "    endpoint: https://alpha.invalid/mcp\n",
		"    endpoint: https://alpha.invalid/mcp\n    tags: [othercluster]\n", 1)
	if _, err := harness.runtime.Reload(parseReloadConfig(t, document), deps); err != nil {
		t.Fatalf("failing Reload: %v", err)
	}
	exp := metricsExposition(t, metrics)
	if count := embeddingSeries(t, exp, "alpha", observe.EmbeddingKindDocument, observe.EmbeddingOutcomeFailure); count != 1 {
		t.Fatalf("alpha document failure count = %v; want exactly 1", count)
	}
	if count := embeddingSeries(t, exp, "beta", observe.EmbeddingKindDocument, observe.EmbeddingOutcomeFailure); count != 0 {
		t.Fatalf("beta's unchanged rows must not record a failure, got %v", count)
	}
	if got := coverageSeries(t, exp, "alpha"); got != 0 {
		t.Fatalf("alpha coverage after failed re-embed = %v; want 0", got)
	}
	if got := coverageSeries(t, exp, "beta"); got != 1 {
		t.Fatalf("beta coverage after alpha's failed pass = %v; want unchanged 1", got)
	}
}

// TestReloadModelChangeDropsStaleCoverage pins R8/AC38: a model-identity
// change makes every stored row stale, so coverage drops to 0 until rows are
// re-embedded; a failed re-embed leaves the dropped level (never raised).
func TestReloadModelChangeDropsStaleCoverage(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	metrics := observe.NewMetrics([]string{"alpha", "beta"})
	digestA := strings.Repeat("a", 64)
	deps := harness.deps()
	deps.Metrics = metrics
	deps.Embed = newIndexingEmbedder(digestA).embedder()
	if _, err := harness.runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("first Reload: %v", err)
	}
	digestB := strings.Repeat("b", 64)
	deps = harness.deps()
	deps.Metrics = metrics
	deps.ModelIdentityDigest = digestB
	failing := newIndexingEmbedder(digestB)
	failing.fail = errors.New("embedding provider unavailable")
	deps.Embed = failing.embedder()
	if _, err := harness.runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("model-change Reload: %v", err)
	}
	exp := metricsExposition(t, metrics)
	for _, server := range []string{"alpha", "beta"} {
		if got := coverageSeries(t, exp, server); got != 0 {
			t.Fatalf("%s coverage after model change = %v; want 0 (stale coverage dropped)", server, got)
		}
		if count := embeddingSeries(t, exp, server, observe.EmbeddingKindDocument, observe.EmbeddingOutcomeFailure); count != 1 {
			t.Fatalf("%s document failure count after model change = %v; want exactly 1", server, count)
		}
	}
}

// TestReloadEmbeddingNilEmbedderRecordsNothing pins R8/AD7: a nil embedder
// makes no provider call, so no bridge_embedding_requests_total series is
// created; the coverage gauge is still recomputed over the indexed rows.
func TestReloadEmbeddingNilEmbedderRecordsNothing(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	metrics := observe.NewMetrics([]string{"alpha", "beta"})
	deps := harness.deps()
	deps.Metrics = metrics
	if _, err := harness.runtime.Reload(parseReloadConfig(t, reloadTwoServers), deps); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	exp := metricsExposition(t, metrics)
	if strings.Contains(exp, "bridge_embedding_requests_total{") {
		t.Fatal("nil embedder must not create embedding request series")
	}
	for _, server := range []string{"alpha", "beta"} {
		if got := coverageSeries(t, exp, server); got != 0 {
			t.Fatalf("%s coverage with no embedder = %v; want 0", server, got)
		}
	}
}

// TestReloadRepeatWithEmptyMissingSetRecordsNothing pins R8/AD7: a second
// identical pass whose missing set is empty makes no provider call and adds
// no observation.
func TestReloadRepeatWithEmptyMissingSetRecordsNothing(t *testing.T) {
	reloadEnv(t)
	harness := newReloadHarness(t)
	metrics := observe.NewMetrics([]string{"alpha", "beta"})
	digest := strings.Repeat("a", 64)
	deps := harness.deps()
	deps.Metrics = metrics
	deps.Embed = newIndexingEmbedder(digest).embedder()
	cfg := parseReloadConfig(t, reloadTwoServers)
	if _, err := harness.runtime.Reload(cfg, deps); err != nil {
		t.Fatalf("first Reload: %v", err)
	}
	if _, err := harness.runtime.Reload(cfg, deps); err != nil {
		t.Fatalf("second Reload: %v", err)
	}
	exp := metricsExposition(t, metrics)
	for _, server := range []string{"alpha", "beta"} {
		if count := embeddingSeries(t, exp, server, observe.EmbeddingKindDocument, observe.EmbeddingOutcomeSuccess); count != 1 {
			t.Fatalf("%s document success count = %v; want still 1 (empty missing set made no call)", server, count)
		}
	}
}
