package service

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

func TestPromptRefreshLKGAcrossRestartAndOutage(t *testing.T) {
	cfg, err := config.Parse([]byte("schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\npins: []\n"), filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	prompt := storage.Prompt{ServerID: "alpha", RawName: "hello", PublicName: "p_opaque", Description: "greeting"}
	digestA := strings.Repeat("a", 64)
	embedder := &promptBuildEmbedder{digest: digestA}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverPrompts:     func(config.Server) ([]storage.Prompt, error) { return []storage.Prompt{prompt}, nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		PersistPrompts:      store.SavePrompts,
		LoadPrompts:         store.LoadPrompts,
		Embed:               embedder.embed,
		Now:                 time.Now,
		ModelIdentityDigest: digestA,
	}
	first, err := NewRuntime().Reload(cfg, deps)
	if err != nil {
		t.Fatalf("initial reload error = %v", err)
	}
	if got := first.Prompts(); len(got) != 1 || got[0].RawName != "hello" {
		t.Fatalf("initial prompts = %#v, want mirrored prompt", got)
	}
	firstEmbeddings := first.PromptEmbeddings()
	if len(firstEmbeddings) != 1 || firstEmbeddings[0].ToolIdentity != storage.PromptIdentity("alpha", "hello") ||
		firstEmbeddings[0].ModelIdentityDigest != digestA || firstEmbeddings[0].ContentHash != first.Prompts()[0].EmbeddingContentHash ||
		firstEmbeddings[0].ContentHash == "" || !reflect.DeepEqual(firstEmbeddings[0].Vector, []float64{1, 0}) {
		t.Fatalf("initial prompt embeddings = %#v, want one current prompt vector carrying the row hash", firstEmbeddings)
	}
	passesAfterFirst := embedder.passes
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	deps.LoadPrompts = store.LoadPrompts
	deps.PersistPrompts = store.SavePrompts
	deps.DiscoverPrompts = func(config.Server) ([]storage.Prompt, error) { return nil, errors.New("upstream outage") }
	runtime := NewRuntime()
	restarted, err := runtime.AdmitStartup(cfg, deps, nil)
	if err != nil {
		t.Fatalf("startup admission error = %v", err)
	}
	if got := restarted.Prompts(); len(got) != 1 || got[0].RawName != "hello" || got[0].EmbeddingContentHash != first.Prompts()[0].EmbeddingContentHash {
		t.Fatalf("restored prompts = %#v, want persisted prompt with retained hash", got)
	}
	if got := restarted.PromptEmbeddings(); !reflect.DeepEqual(got, firstEmbeddings) {
		t.Fatalf("restart prompt embeddings = %#v, want retained %#v with no re-embed", got, firstEmbeddings)
	}
	if embedder.passes != passesAfterFirst {
		t.Fatalf("startup embed passes = %d, want %d (startup embeds nothing)", embedder.passes, passesAfterFirst)
	}
	refreshed, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("outage refresh error = %v", err)
	}
	if got := refreshed.Prompts(); len(got) != 1 || got[0].RawName != "hello" || got[0].EmbeddingContentHash != first.Prompts()[0].EmbeddingContentHash {
		t.Fatalf("prompts after outage = %#v, want last-known-good prompt with retained hash", got)
	}
	if got := refreshed.PromptEmbeddings(); !reflect.DeepEqual(got, firstEmbeddings) {
		t.Fatalf("outage prompt embeddings = %#v, want retained %#v", got, firstEmbeddings)
	}
	stored, err := store.LoadPrompts()
	if err != nil {
		t.Fatalf("load prompts after outage: %v", err)
	}
	if len(stored.Prompts) != 1 || stored.Prompts[0].EmbeddingContentHash != first.Prompts()[0].EmbeddingContentHash || !reflect.DeepEqual(stored.Embeddings, firstEmbeddings) {
		t.Fatalf("persisted prompts after outage = %#v, want retained rows, hashes, and vectors", stored)
	}
}
func TestPromptRefreshPublishesStableOrdering(t *testing.T) {
	cfg, err := config.Parse([]byte("schema_version: 1\nservers:\n  - id: zeta\n    endpoint: https://zeta.invalid/mcp\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\npins: []\n"), filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	prompts := map[string][]storage.Prompt{
		"zeta":  {{ServerID: "zeta", RawName: "b"}, {ServerID: "zeta", RawName: "a"}},
		"alpha": {{ServerID: "alpha", RawName: "b"}, {ServerID: "alpha", RawName: "a"}},
	}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverPrompts:     func(server config.Server) ([]storage.Prompt, error) { return prompts[server.ID], nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	want := []string{"alpha/a", "alpha/b", "zeta/a", "zeta/b"}
	runtime := NewRuntime()
	first, err := runtime.Reload(cfg, deps)
	if err != nil {
		t.Fatalf("initial reload error = %v", err)
	}
	if got := promptKeys(first.Prompts()); !reflect.DeepEqual(got, want) {
		t.Fatalf("prompt order = %v, want %v", got, want)
	}
	second, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh error = %v", err)
	}
	if got := promptKeys(second.Prompts()); !reflect.DeepEqual(got, want) {
		t.Fatalf("refreshed prompt order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(second.Prompts(), first.Prompts()) {
		t.Fatalf("unchanged refresh reordered prompts: got %#v, before %#v", second.Prompts(), first.Prompts())
	}
}

func promptKeys(prompts []storage.Prompt) []string {
	keys := make([]string, 0, len(prompts))
	for _, prompt := range prompts {
		keys = append(keys, prompt.ServerID+"/"+prompt.RawName)
	}
	return keys
}

// promptBuildEmbedder is the internal-package embedder fake for build-level
// prompt lifecycle tests: kind-aware identity stamping, one fixed vector per
// document, pass counting, and an optional failure.
type promptBuildEmbedder struct {
	digest string
	fail   error
	passes int
}

func (e *promptBuildEmbedder) embed(documents []search.Document) ([]storage.Embedding, error) {
	e.passes++
	if e.fail != nil {
		return nil, e.fail
	}
	rows := make([]storage.Embedding, 0, len(documents))
	for _, document := range documents {
		identity := storage.ToolIdentity(document.ServerID, document.RawName)
		if document.Kind == search.KindPrompt {
			identity = storage.PromptIdentity(document.ServerID, document.RawName)
		}
		rows = append(rows, storage.Embedding{
			ToolIdentity:        identity,
			ContentHash:         search.ContentHash(document.RawName, document.Description, document.InputSchema, 0),
			ModelIdentityDigest: e.digest,
			Dimensions:          2,
			FormatVersion:       search.FormatVersion,
			Vector:              []float64{1, 0},
		})
	}
	return rows, nil
}

func promptBuildConfig(t *testing.T, yaml string) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(yaml), filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

const promptBuildAlpha = "schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\npins: []\n"
const promptBuildAlphaBeta = "schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\n  - id: beta\n    endpoint: https://beta.invalid/mcp\npins: []\n"
const promptBuildBetaOnly = "schema_version: 1\nservers:\n  - id: beta\n    endpoint: https://beta.invalid/mcp\npins: []\n"
const promptBuildBetaDisabled = "schema_version: 1\nservers:\n  - id: alpha\n    endpoint: https://alpha.invalid/mcp\n  - id: beta\n    endpoint: https://beta.invalid/mcp\n    prompts_disabled: true\npins: []\n"

// AC2: a model-identity change drops the stale prompt vector at startup by
// the explicit build filter (no embedder call, absent from the serving
// generation), re-embeds it under the new digest on refresh, and a later
// refresh with a failing embedder persists only the digest-filtered set.
func TestPromptVectorModelChangeDropsAtStartupAndReembedsOnRefresh(t *testing.T) {
	cfg := promptBuildConfig(t, promptBuildAlpha)
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	prompt := storage.Prompt{ServerID: "alpha", RawName: "hello", PublicName: "p_hello", Description: "greeting"}
	digestA := strings.Repeat("a", 64)
	embedA := &promptBuildEmbedder{digest: digestA}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverPrompts:     func(config.Server) ([]storage.Prompt, error) { return []storage.Prompt{prompt}, nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Persist:             store.Save,
		PersistPrompts:      store.SavePrompts,
		LoadPrompts:         store.LoadPrompts,
		Embed:               embedA.embed,
		Now:                 time.Now,
		ModelIdentityDigest: digestA,
	}
	first, err := NewRuntime().Reload(cfg, deps)
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	if got := first.PromptEmbeddings(); len(got) != 1 || got[0].ModelIdentityDigest != digestA {
		t.Fatalf("initial prompt embeddings = %#v, want one under digest A", got)
	}
	rowHash := first.Prompts()[0].EmbeddingContentHash
	if rowHash == "" {
		t.Fatal("initial prompt row carries no embedding content hash")
	}

	// Startup under a new digest: stale vector dropped, nothing embedded.
	digestB := strings.Repeat("b", 64)
	embedB := &promptBuildEmbedder{digest: digestB}
	deps.Embed = embedB.embed
	deps.ModelIdentityDigest = digestB
	runtime := NewRuntime()
	started, err := runtime.AdmitStartup(cfg, deps, nil)
	if err != nil {
		t.Fatalf("startup under new digest: %v", err)
	}
	if got := started.PromptEmbeddings(); len(got) != 0 {
		t.Fatalf("startup prompt embeddings under new digest = %#v, want stale vector dropped", got)
	}
	if embedB.passes != 0 {
		t.Fatalf("startup made %d embed passes, want none", embedB.passes)
	}
	if got := started.Prompts(); len(got) != 1 || got[0].EmbeddingContentHash != rowHash {
		t.Fatalf("startup prompts = %#v, want the retained row with its hash", got)
	}

	// Refresh under the new digest re-embeds and persists the new vector.
	refreshed, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh under new digest: %v", err)
	}
	if got := refreshed.PromptEmbeddings(); len(got) != 1 || got[0].ModelIdentityDigest != digestB || got[0].ContentHash != rowHash || got[0].ToolIdentity != storage.PromptIdentity("alpha", "hello") {
		t.Fatalf("refreshed prompt embeddings = %#v, want one re-embedded under digest B", got)
	}
	if got := refreshed.Prompts(); len(got) != 1 || got[0].EmbeddingContentHash != rowHash {
		t.Fatalf("refreshed prompts = %#v, want retained row hash", got)
	}
	stored, err := store.LoadPrompts()
	if err != nil {
		t.Fatalf("load prompts after re-embed refresh: %v", err)
	}
	if len(stored.Embeddings) != 1 || stored.Embeddings[0].ModelIdentityDigest != digestB {
		t.Fatalf("persisted prompt embeddings = %#v, want one under digest B", stored.Embeddings)
	}

	// Refresh under a third digest with a failing embedder persists the
	// filtered-only set: rows stay, no stale (B) vector survives.
	digestC := strings.Repeat("c", 64)
	embedC := &promptBuildEmbedder{digest: digestC, fail: errors.New("embedding outage")}
	deps.Embed = embedC.embed
	deps.ModelIdentityDigest = digestC
	failed, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh with failing embedder: %v", err)
	}
	if got := failed.PromptEmbeddings(); len(got) != 0 {
		t.Fatalf("failing-embedder prompt embeddings = %#v, want filtered-only (empty) set", got)
	}
	stored, err = store.LoadPrompts()
	if err != nil {
		t.Fatalf("load prompts after failing refresh: %v", err)
	}
	if len(stored.Prompts) != 1 || stored.Prompts[0].EmbeddingContentHash != rowHash || len(stored.Embeddings) != 0 {
		t.Fatalf("persisted prompts after failing refresh = %#v, want retained row/hash and no embeddings", stored)
	}
}

// AC3: disabling prompts for a server purges its rows and its prompt
// embeddings at build, in the serving generation and on disk.
func TestPromptDisabledServerPurgesEmbeddings(t *testing.T) {
	cfg := promptBuildConfig(t, promptBuildAlphaBeta)
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	digestA := strings.Repeat("a", 64)
	embedder := &promptBuildEmbedder{digest: digestA}
	promptsByServer := map[string][]storage.Prompt{
		"alpha": {{ServerID: "alpha", RawName: "hello", PublicName: "p_alpha", Description: "alpha greeting"}},
		"beta":  {{ServerID: "beta", RawName: "hello", PublicName: "p_beta", Description: "beta greeting"}},
	}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverPrompts:     func(server config.Server) ([]storage.Prompt, error) { return promptsByServer[server.ID], nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Persist:             store.Save,
		PersistPrompts:      store.SavePrompts,
		LoadPrompts:         store.LoadPrompts,
		Embed:               embedder.embed,
		Now:                 time.Now,
		ModelIdentityDigest: digestA,
	}
	runtime := NewRuntime()
	first, err := runtime.Reload(cfg, deps)
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	if len(first.PromptEmbeddings()) != 2 {
		t.Fatalf("initial prompt embeddings = %#v, want one per server", first.PromptEmbeddings())
	}
	disabledCfg := promptBuildConfig(t, promptBuildBetaDisabled)
	disabled, err := runtime.Reload(disabledCfg, deps)
	if err != nil {
		t.Fatalf("disabled reload: %v", err)
	}
	if got := promptKeys(disabled.Prompts()); !reflect.DeepEqual(got, []string{"alpha/hello"}) {
		t.Fatalf("disabled prompts = %v, want only alpha/hello", got)
	}
	embeddings := disabled.PromptEmbeddings()
	if len(embeddings) != 1 || embeddings[0].ToolIdentity != storage.PromptIdentity("alpha", "hello") {
		t.Fatalf("disabled prompt embeddings = %#v, want only the alpha vector", embeddings)
	}
	stored, err := store.LoadPrompts()
	if err != nil {
		t.Fatalf("load prompts after disabled reload: %v", err)
	}
	if got := promptKeys(stored.Prompts); !reflect.DeepEqual(got, []string{"alpha/hello"}) || len(stored.Embeddings) != 1 || stored.Embeddings[0].ToolIdentity != storage.PromptIdentity("alpha", "hello") {
		t.Fatalf("persisted prompts after disabled reload = %#v, want only alpha row and vector", stored)
	}
}

// AC3: a reinstated server's stale prompt rows and embeddings are purged at
// startup (pending-reinstatement build), while other servers keep theirs.
func TestPromptReinstatementPurgesEmbeddings(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	digestA := strings.Repeat("a", 64)
	embedder := &promptBuildEmbedder{digest: digestA}
	promptsByServer := map[string][]storage.Prompt{
		"alpha": {{ServerID: "alpha", RawName: "stale", PublicName: "p_stale", Description: "stale prompt"}},
		"beta":  {{ServerID: "beta", RawName: "keep", PublicName: "p_keep", Description: "keep prompt"}},
	}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverPrompts:     func(server config.Server) ([]storage.Prompt, error) { return promptsByServer[server.ID], nil },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Persist:             store.Save,
		PersistPrompts:      store.SavePrompts,
		LoadPrompts:         store.LoadPrompts,
		Embed:               embedder.embed,
		Now:                 time.Now,
		ModelIdentityDigest: digestA,
	}
	cfgTwo := promptBuildConfig(t, promptBuildAlphaBeta)
	runtime := NewRuntime()
	if _, err := runtime.Reload(cfgTwo, deps); err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	// Remove alpha: its binding tombstones in the durable snapshot.
	cfgBeta := promptBuildConfig(t, promptBuildBetaOnly)
	removed, err := runtime.Reload(cfgBeta, deps)
	if err != nil {
		t.Fatalf("beta-only reload: %v", err)
	}
	tombstoned := removed.Snapshot()
	// Re-seed the prompt file as the pre-removal run left it: stale alpha
	// rows and vectors beside beta's.
	alphaRows := indexedPromptRows("alpha", promptsByServer["alpha"], 0)
	betaRows := indexedPromptRows("beta", promptsByServer["beta"], 0)
	seed := &storage.PromptSnapshot{
		SchemaVersion: storage.PromptSchemaVersion,
		Prompts:       append(append([]storage.Prompt{}, alphaRows...), betaRows...),
		Embeddings: []storage.Embedding{
			promptEmbeddingForTest(alphaRows[0], digestA, []float64{1, 0}),
			promptEmbeddingForTest(betaRows[0], digestA, []float64{1, 0}),
		},
	}
	if err := store.SavePrompts(seed); err != nil {
		t.Fatalf("seed stale prompts: %v", err)
	}
	passesBefore := embedder.passes
	started, err := NewRuntime().AdmitStartup(cfgTwo, deps, tombstoned)
	if err != nil {
		t.Fatalf("reinstatement startup: %v", err)
	}
	if embedder.passes != passesBefore {
		t.Fatalf("startup made embed passes (%d -> %d), want none", passesBefore, embedder.passes)
	}
	if got := promptKeys(started.Prompts()); !reflect.DeepEqual(got, []string{"beta/keep"}) {
		t.Fatalf("reinstated prompts = %v, want only beta/keep", got)
	}
	embeddings := started.PromptEmbeddings()
	if len(embeddings) != 1 || embeddings[0].ToolIdentity != storage.PromptIdentity("beta", "keep") {
		t.Fatalf("reinstated prompt embeddings = %#v, want only the beta vector", embeddings)
	}
	stored, err := store.LoadPrompts()
	if err != nil {
		t.Fatalf("load prompts after reinstatement startup: %v", err)
	}
	if got := promptKeys(stored.Prompts); !reflect.DeepEqual(got, []string{"beta/keep"}) || len(stored.Embeddings) != 1 || stored.Embeddings[0].ToolIdentity != storage.PromptIdentity("beta", "keep") {
		t.Fatalf("persisted prompts after reinstatement = %#v, want only beta row and vector", stored)
	}
}
