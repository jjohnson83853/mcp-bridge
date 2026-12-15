package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
)

// T4 cross-ticket verification (spec r24): AC2 runtime confirmation through
// the signal-driven reload path, AC4 serialized-payload no-leak inspection,
// and AC19 presentation-vs-dispatch byte identity. Joint ranking oracles
// (AC9/AC14) and the AC11 two-session re-confirmation live in
// search_test.go/discovery_ranking_test.go where their seams are reachable.

func enrichmentSearchNames(t *testing.T, session *mcp.ClientSession, query string) []string {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      catalog.ToolSearchTools,
		Arguments: json.RawMessage(`{"query":` + strconv.Quote(query) + `}`),
	})
	if err != nil {
		t.Fatalf("search_tools %q: %v", query, err)
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("search_tools structuredContent = %T; want object", result.StructuredContent)
	}
	raw, ok := payload["results"].([]any)
	if !ok {
		t.Fatalf("search results = %T; want array", payload["results"])
	}
	names := []string{}
	for _, entry := range raw {
		row, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("search result = %T; want object", entry)
		}
		if name, ok := row["tool_name"].(string); ok {
			names = append(names, name)
		}
	}
	return names
}

func enrichmentContains(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// TestDiscoveryEnrichmentSIGHUPPatchWins pins AC2 end-to-end (T4 runtime
// confirmation): a tool_metadata patch delivered through the ordinary
// signal-driven reload replaces the configuration vocabulary per list -
// exact-tool layer wins for alpha/read, defaults layer governs the other
// alpha tool, and the superseded configuration tag no longer matches.
func TestDiscoveryEnrichmentSIGHUPPatchWins(t *testing.T) {
	reloadEnv(t)
	h := newReloadHarness(t)
	h.setDefs("alpha",
		core.ToolDefinition{RawName: "read", Description: "alpha read", InputSchema: json.RawMessage(`{"type":"object"}`)},
		core.ToolDefinition{RawName: "write", Description: "alpha write", InputSchema: json.RawMessage(`{"type":"object"}`)},
	)
	withVocab := func(pin string) string {
		configText := strings.Replace(reloadTwoServers, "    endpoint: https://alpha.invalid/mcp\n",
			"    endpoint: https://alpha.invalid/mcp\n    tags: [basecfgzz]\n"+pin, 1)
		return configText
	}
	candidate := newCandidateHolder(parseReloadConfig(t, withVocab("")))

	surface, err := service.NewToolSurface(h.runtime, service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 1, FormatVersion: "v1"},
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	server := service.NewMCPServer()
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	signals := make(chan struct{}, 1)
	loop, err := service.NewLoop(h.runtime, service.LoopOptions{
		Load:     func() (*config.Config, error) { return candidate.get(), nil },
		Deps:     refreshDeps(h),
		Interval: time.Hour,
		Signals:  signals,
		Published: func(assembly *service.Assembly) error {
			h.recordPublished(assembly)
			return surface.Published(assembly)
		},
	})
	if err != nil {
		t.Fatalf("NewLoop: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startLoop(t, ctx, loop)
	waitFor(t, "startup probe", func() bool { return loop.Refresher().Passes() > 0 })
	const token = "enrichment-test-token"
	inbound := service.NewInboundHandler(
		service.NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		service.InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	// Before the patch: the configuration tag matches alpha/read.
	waitFor(t, "configuration tag to match alpha__read", func() bool {
		return enrichmentContains(enrichmentSearchFresh(httpServer.URL, "basecfgzz"), "alpha__read")
	})

	generation := h.runtime.Current().Generation()
	candidate.set(parseReloadConfig(t, withVocab(
		"    tool_metadata:\n      defaults:\n        tags: [patchtagzz]\n      tools:\n        read:\n          tags: [exacttagzz]\n")))
	signals <- struct{}{}
	waitFor(t, "signal-driven reload to publish a new generation", func() bool {
		return h.runtime.Current() != nil && h.runtime.Current().Generation() > generation
	})
	// Exact-tool patch wins for read; defaults govern write; the
	// configuration list is wholly replaced for both.
	waitFor(t, "exact patch tag to match alpha__read", func() bool {
		return enrichmentContains(enrichmentSearchFresh(httpServer.URL, "exacttagzz"), "alpha__read")
	})
	waitFor(t, "defaults patch tag to match alpha__write", func() bool {
		return enrichmentContains(enrichmentSearchFresh(httpServer.URL, "patchtagzz"), "alpha__write")
	})
	if names := enrichmentSearchFresh(httpServer.URL, "patchtagzz"); enrichmentContains(names, "alpha__read") {
		t.Fatalf("defaults tag matched alpha__read; exact layer must replace it: %v", names)
	}
	if names := enrichmentSearchFresh(httpServer.URL, "basecfgzz"); len(names) != 0 {
		t.Fatalf("superseded configuration tag still matches after patch reload: %v", names)
	}
}

// enrichmentSearchFresh opens a short-lived session (bound to the current
// catalog revision), runs one search_tools query, and closes it. Polling
// loops use it because a reload advances the revision and would otherwise
// strand a long-lived session on catalog_changed.
func enrichmentSearchFresh(endpoint, query string) []string {
	client := mcp.NewClient(&mcp.Implementation{Name: "enrichment-poll", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   endpoint + "/mcp",
		HTTPClient: &http.Client{Transport: toolHarnessAuthTransport{base: http.DefaultTransport, token: "enrichment-test-token"}},
		MaxRetries: -1,
	}, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		return nil
	}
	defer func() { _ = session.Close() }()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      catalog.ToolSearchTools,
		Arguments: json.RawMessage(`{"query":` + strconv.Quote(query) + `}`),
	})
	if err != nil || result == nil {
		return nil
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := payload["results"].([]any)
	if !ok {
		return nil
	}
	names := []string{}
	for _, entry := range raw {
		if row, ok := entry.(map[string]any); ok {
			if name, ok := row["tool_name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names
}

// TestDiscoveryEnrichmentNoVocabularyLeak pins AC4 (T4 confirmation) on the
// serialized wire payloads: tools/list, describe_tool, and search_tools
// contain no vocabulary value and no vocabulary field, while the tag still
// retrieves the tool internally (non-vacuous control).
func TestDiscoveryEnrichmentNoVocabularyLeak(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	configText := strings.Replace(toolSurfaceConfig, "    endpoint: https://alpha.invalid/mcp\n",
		"    endpoint: https://alpha.invalid/mcp\n    tags: [leakytagzz]\n    aliases: [leakyaliaszz]\n    tool_metadata:\n      defaults:\n        tags: [patchleakzz]\n        aliases: [patchaliaszz]\n", 1)
	h := newToolHarness(t, parseReloadConfig(t, configText), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})

	// Control: the effective (patch) vocabulary really is indexed.
	if names := enrichmentSearchNames(t, h.session, "patchleakzz"); !enrichmentContains(names, "alpha__read") {
		t.Fatalf("control failed: patch tag does not retrieve alpha__read: %v", names)
	}
	if names := enrichmentSearchNames(t, h.session, "leakytagzz"); len(names) != 0 {
		t.Fatalf("control failed: superseded config tag still retrieves: %v", names)
	}

	leaks := []string{"leakytagzz", "leakyaliaszz", "patchleakzz", "patchaliaszz", `"vocabulary"`, `"tags":`, `"aliases":`}
	assertNoLeak := func(payload string) {
		t.Helper()
		for _, leak := range leaks {
			if strings.Contains(payload, leak) {
				t.Fatalf("serialized payload leaks %q: %s", leak, payload)
			}
		}
	}

	listed, err := h.session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	listedRaw, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	assertNoLeak(string(listedRaw))

	describeRaw := canonical(t, structured(t, h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
	})))
	assertNoLeak(describeRaw)

	searchRaw := canonical(t, structured(t, h.call(t, catalog.ToolSearchTools, map[string]any{"query": "patchleakzz"})))
	assertNoLeak(searchRaw)
}

// TestDiscoveryEnrichmentPresentationVersusDispatch pins AC19 (T4
// confirmation): presentation normalizes copies only - the stored schema
// bytes are identical before and after describe/list presentation, a
// cyclic schema falls back byte-identically, and dispatch still validates
// and forwards against the original stored schema.
func TestDiscoveryEnrichmentPresentationVersusDispatch(t *testing.T) {
	t.Setenv("TOOLS_ALPHA_SECRET", "alpha-secret")
	t.Setenv("TOOLS_CLIENT_TOKEN", "client-token")
	const inlineable = `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"required":["x"],"additionalProperties":false,"$defs":{"n":{"type":"integer","minimum":1}}}`
	const cyclic = `{"type":"object","properties":{"y":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`
	defs := []core.ToolDefinition{
		{RawName: "read", Description: "read one row", InputSchema: json.RawMessage(inlineable)},
		{RawName: "write", Description: "write one row", InputSchema: json.RawMessage(cyclic)},
	}
	h := newToolHarnessWithDefinitions(t, parseReloadConfig(t, toolSurfaceConfig), service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}, defs)

	storedBefore := append([]byte(nil), toolRow(t, h.assembly.Snapshot(), "alpha", "read").InputSchema...)
	if string(storedBefore) != inlineable {
		t.Fatalf("stored schema = %s; want original bytes", storedBefore)
	}

	described := structured(t, h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
	}))
	presented := canonical(t, described["input_schema"])
	if strings.Contains(presented, "$defs") || strings.Contains(presented, "$ref") {
		t.Fatalf("presented schema was not normalized: %s", presented)
	}
	if got := canonical(t, json.RawMessage(inlineable)); canonical(t, described["input_schema"]) == got {
		t.Fatal("presented schema equals stored bytes; presentation copy must differ")
	}

	// Cyclic fallback is byte-identical to the stored schema.
	cyclicDescribed := structured(t, h.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name":        h.writeName,
		"catalog_revision": h.assembly.CatalogRevision(),
	}))
	if canonical(t, cyclicDescribed["input_schema"]) != canonical(t, json.RawMessage(cyclic)) {
		t.Fatalf("cyclic fallback = %s; want stored bytes verbatim", canonical(t, cyclicDescribed["input_schema"]))
	}

	// Dispatch forwards the original argument bytes and validates against
	// the stored schema (x must be an integer >= 1 through the $ref).
	ok := h.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
		"arguments":        map[string]any{"x": 2},
	})
	if ok.IsError {
		t.Fatalf("dispatch of valid arguments failed: %s", canonical(t, structured(t, ok)))
	}
	calls := h.upstream.recorded()
	if len(calls) != 1 || calls[0].args != `{"x":2}` {
		t.Fatalf("upstream calls = %+v; want one dispatch with original args", calls)
	}
	bad := h.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name":        h.readName,
		"catalog_revision": h.assembly.CatalogRevision(),
		"arguments":        map[string]any{"x": "notanint"},
	})
	if !bad.IsError {
		t.Fatal("dispatch accepted arguments the stored schema rejects")
	}
	if got := len(h.upstream.recorded()); got != 1 {
		t.Fatalf("upstream calls after rejection = %d; want still 1", got)
	}

	// Presentation never entered the store.
	storedAfter := toolRow(t, h.assembly.Snapshot(), "alpha", "read").InputSchema
	if string(storedAfter) != inlineable {
		t.Fatalf("stored schema mutated by presentation: %s", storedAfter)
	}
}
