package service_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// AC9 cross-surface oracle (GH #166 T6): for one fixture catalog mixing
// source, patch, and pin cases, the effective readOnlyHint tri-state must
// agree on search_tools, list_catalog, and describe_tool for every tool,
// before and after a storage reload + rediscovery cycle. Expected
// tri-states and describe branches below are hand-written per tool; the
// production effectiveReadOnlyHint helper is never the oracle. The describe
// tri-state is decoded solely from the describe payload: the metadata block
// when one is emitted (no fall-through to source when its annotations lack
// the key), else the upstream_metadata block, else null.

const ro6Config = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: RO6_ALPHA_SECRET}
    tool_metadata:
      defaults:
        annotations:
          readOnlyHint: true
      tools:
        exactfalse:
          annotations:
            readOnlyHint: false
  - id: beta
    endpoint: https://beta.invalid/mcp
    credentials:
      bearer: {env: RO6_BETA_SECRET}
    tool_metadata:
      defaults:
        title: ro6 beta effective title
  - id: zeta
    endpoint: https://zeta.invalid/mcp
    credentials:
      bearer: {env: RO6_ZETA_SECRET}
client_auth:
  bearer_tokens:
    - {env: RO6_CLIENT_TOKEN}
pins:
  - {server: alpha, tool: read}
  - {server: zeta, tool: pinstrue}
  - {server: zeta, tool: pinsfalse}
`

type ro6Expectation struct {
	server        string
	rawName       string
	token         string // unique search term carried only by this tool's description
	want          any    // hand-written effective tri-state: true, false, or nil
	branch        string // hand-written describe branch: metadata, metadata-nokey, upstream, neither
	branchStartup string // describe branch in the startup (pins=nil) generation, when it differs from branch
	describe      string
}

// ro6FixtureDefs builds a fresh copy of the fixture catalog on every call so
// each discovery cycle starts from identical source definitions.
func ro6FixtureDefs() map[string][]core.ToolDefinition {
	ann := func(raw string) core.ToolMetadata {
		return core.ToolMetadata{Annotations: json.RawMessage(raw)}
	}
	return map[string][]core.ToolDefinition{
		"alpha": {
			// Pinned: the generation pin view derives server-default
			// readOnlyHint:true over source false -> metadata true.
			{RawName: "read", Description: "zzro6pinviewtrue tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":false}`)},
			// Unpinned: server default true over source false -> metadata true.
			{RawName: "defaulttrue", Description: "zzro6defaulttrue tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":false}`)},
			// Unpinned: exact-tool false over source true and the server
			// default -> metadata false.
			{RawName: "exactfalse", Description: "zzro6exactfalse tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":true}`)},
		},
		"beta": {
			// Unpinned with a title-only patch: the derived metadata block
			// is emitted but its annotations ({}) carry no readOnlyHint key
			// -> metadata-nokey null, with no fall-through to source.
			{RawName: "keyless", Description: "zzro6keyless tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{}`)},
		},
		"zeta": {
			// Unpinned, no patches: source annotations surface upstream-only.
			{RawName: "upstrue", Description: "zzro6upstrue tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":true}`)},
			{RawName: "upsfalse", Description: "zzro6upsfalse tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":false}`)},
			// Unpinned with no metadata at all: neither block is emitted.
			{RawName: "neither", Description: "zzro6neither tool", InputSchema: json.RawMessage(toolReadSchema)},
			// Pinned on a patch-free server: no pin view exists, so the
			// pinned fallback presents the source metadata as the effective
			// metadata block (with empty provenance) on describe in
			// resolved-pin generations, and the source definition supplies
			// the tri-state on all surfaces. The startup generation
			// (pins=nil) instead takes the unpinned upstream branch.
			{RawName: "pinstrue", Description: "zzro6pinstrue tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":true}`)},
			{RawName: "pinsfalse", Description: "zzro6pinsfalse tool", InputSchema: json.RawMessage(toolReadSchema),
				Metadata: ann(`{"readOnlyHint":false}`)},
		},
	}
}

func ro6Expectations() []ro6Expectation {
	return []ro6Expectation{
		{server: "alpha", rawName: "read", token: "zzro6pinviewtrue", want: true, branch: "metadata"},
		{server: "alpha", rawName: "defaulttrue", token: "zzro6defaulttrue", want: true, branch: "metadata"},
		{server: "alpha", rawName: "exactfalse", token: "zzro6exactfalse", want: false, branch: "metadata"},
		{server: "beta", rawName: "keyless", token: "zzro6keyless", want: nil, branch: "metadata-nokey"},
		{server: "zeta", rawName: "upstrue", token: "zzro6upstrue", want: true, branch: "upstream"},
		{server: "zeta", rawName: "upsfalse", token: "zzro6upsfalse", want: false, branch: "upstream"},
		{server: "zeta", rawName: "neither", token: "zzro6neither", want: nil, branch: "neither"},
		{server: "zeta", rawName: "pinstrue", token: "zzro6pinstrue", want: true, branch: "metadata", branchStartup: "upstream"},
		{server: "zeta", rawName: "pinsfalse", token: "zzro6pinsfalse", want: false, branch: "metadata", branchStartup: "upstream"},
	}
}

// ro6DescribeTriState decodes the describe oracle from the payload alone,
// per AC9: metadata block first (never falling through to source when its
// annotations lack the key), then upstream_metadata, else null.
func ro6DescribeTriState(t *testing.T, payload map[string]any) (string, any) {
	t.Helper()
	decode := func(block map[string]any, branch string) (string, any) {
		raw, present := block["annotations"]
		if !present {
			return branch + "-nokey", nil
		}
		annotations, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("describe annotations = %T (%v); want an object", raw, raw)
		}
		value, present := annotations["readOnlyHint"]
		if !present {
			return branch + "-nokey", nil
		}
		return branch, value
	}
	if block, ok := payload["metadata"].(map[string]any); ok {
		return decode(block, "metadata")
	}
	if block, ok := payload["upstream_metadata"].(map[string]any); ok {
		return decode(block, "upstream")
	}
	return "neither", nil
}

// ro6ListingTriStates concatenates list_catalog pages (limit 3) under the
// harness's current revision and returns the hand-checkable name -> value map.
func ro6ListingTriStates(t *testing.T, h *toolHarness) map[string]any {
	t.Helper()
	revision := h.assembly.CatalogRevision()
	got := map[string]any{}
	for offset := 0; ; offset += 3 {
		result := h.call(t, catalog.ToolListCatalog, map[string]any{
			"catalog_revision": revision, "limit": 3, "offset": offset,
		})
		if result.IsError {
			t.Fatalf("list_catalog offset %d reported an error: %s", offset, canonical(t, structured(t, result)))
		}
		payload := structured(t, result)
		if payload["catalog_revision"] != revision {
			t.Fatalf("list_catalog catalog_revision = %v; want %q", payload["catalog_revision"], revision)
		}
		raw, ok := payload["tools"].([]any)
		if !ok {
			t.Fatalf("list_catalog tools = %T (%v); want an array", payload["tools"], payload["tools"])
		}
		for _, item := range raw {
			entry, ok := item.(map[string]any)
			if !ok {
				t.Fatalf("list_catalog entry = %T (%v); want an object", item, item)
			}
			if len(entry) != 2 {
				t.Fatalf("list_catalog entry = %v; want exactly {tool_name, read_only}", entry)
			}
			name, _ := entry["tool_name"].(string)
			value, present := entry["read_only"]
			if !present {
				t.Fatalf("list_catalog entry %v lacks the read_only key", entry)
			}
			if _, dup := got[name]; dup {
				t.Fatalf("list_catalog page concatenation duplicates %q", name)
			}
			got[name] = value
		}
		if payload["has_more"] != true {
			break
		}
	}
	return got
}

// ro6AssertCrossSurface asserts search == listing == describe == the
// hand-written expectation for every fixture tool on one harness phase.
func ro6AssertCrossSurface(t *testing.T, h *toolHarness, phase string) {
	t.Helper()
	expectations := ro6Expectations()
	listing := ro6ListingTriStates(t, h)
	if len(listing) != len(expectations) {
		t.Fatalf("%s: listing carries %d tools %v; want the %d fixture tools", phase, len(listing), listing, len(expectations))
	}
	revision := h.assembly.CatalogRevision()
	for _, want := range expectations {
		// Search and listing carry the wire tool name; describe_tool
		// resolves the same wire name.
		public := config.WireToolName(want.server, want.rawName)

		searchValue := searchReadOnlyHit(t, h, want.token)["read_only"]

		listingValue, present := listing[public]
		if !present {
			t.Errorf("%s: listing lacks %q (has %v)", phase, public, listing)
		}

		result := h.call(t, catalog.ToolDescribeTool, map[string]any{
			"tool_name": public, "catalog_revision": revision,
		})
		if result.IsError {
			t.Fatalf("%s: describe_tool %q reported an error: %s", phase, public, canonical(t, structured(t, result)))
		}
		branch, describeValue := ro6DescribeTriState(t, structured(t, result))

		if searchValue != want.want {
			t.Errorf("%s: search %q read_only = %v; want hand-written %v", phase, public, searchValue, want.want)
		}
		if present && listingValue != want.want {
			t.Errorf("%s: listing %q read_only = %v; want hand-written %v", phase, public, listingValue, want.want)
		}
		if describeValue != want.want {
			t.Errorf("%s: describe %q tri-state = %v; want hand-written %v", phase, public, describeValue, want.want)
		}
		wantBranch := want.branch
		if phase == "storage reload" && want.branchStartup != "" {
			// Startup generation (pins=nil, AdmitStartup before the first
			// live refresh): describe takes the unpinned branch, excluded
			// from the resolved-pin effective-metadata guarantee.
			wantBranch = want.branchStartup
		}
		if branch != wantBranch {
			t.Errorf("%s: describe %q branch = %q; want hand-written %q", phase, public, branch, wantBranch)
		}
		if searchValue != listingValue || listingValue != describeValue {
			t.Errorf("%s: %q surfaces disagree: search=%v listing=%v describe=%v",
				phase, public, searchValue, listingValue, describeValue)
		}
	}
}

func TestReadOnlyHintCrossSurfaceEquality(t *testing.T) {
	t.Setenv("RO6_ALPHA_SECRET", "alpha-secret")
	t.Setenv("RO6_BETA_SECRET", "beta-secret")
	t.Setenv("RO6_ZETA_SECRET", "zeta-secret")
	t.Setenv("RO6_CLIENT_TOKEN", "client-token")
	cfg := parseReloadConfig(t, ro6Config)
	surfaceCfg := service.ToolSurfaceConfig{
		Search: search.Config{},
		Model:  search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	}
	now := func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) }
	discover := func(server config.Server) ([]core.ToolDefinition, error) {
		return ro6FixtureDefs()[server.ID], nil
	}

	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close() }()

	// Phase 1: initial discovery. Persist writes the real durable snapshot
	// that the storage-reload phase below reads back.
	upstream := &recordingClient{}
	runtime := service.NewRuntime()
	assembly, err := runtime.Reload(cfg, service.ReloadDeps{
		Discover:            discover,
		NewClient:           func(config.Server) (core.Upstream, error) { return upstream, nil },
		Now:                 now,
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             store.Save,
	})
	if err != nil {
		t.Fatalf("initial Reload: %v", err)
	}
	first := startToolHarness(t, runtime, assembly, upstream, surfaceCfg)
	ro6AssertCrossSurface(t, first, "initial discovery")

	// Phase 2: storage reload. The snapshot saved by phase 1 is loaded from
	// the real store and admitted without any discovery contact.
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("load stored snapshot: %v", err)
	}
	upstream2 := &recordingClient{}
	runtime2 := service.NewRuntime()
	assembly2, err := runtime2.AdmitStartup(cfg, service.ReloadDeps{
		Discover: func(config.Server) ([]core.ToolDefinition, error) {
			return nil, errors.New("a startup admission must not discover")
		},
		NewClient:           func(config.Server) (core.Upstream, error) { return upstream2, nil },
		Now:                 now,
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             store.Save,
	}, loaded)
	if err != nil {
		t.Fatalf("AdmitStartup from stored snapshot: %v", err)
	}
	second := startToolHarness(t, runtime2, assembly2, upstream2, surfaceCfg)
	ro6AssertCrossSurface(t, second, "storage reload")

	// Phase 3: rediscovery on the reloaded runtime returns the same source
	// definitions; every surface must still carry the same tri-states.
	assembly3, err := runtime2.Reload(cfg, service.ReloadDeps{
		Discover:            discover,
		NewClient:           func(config.Server) (core.Upstream, error) { return upstream2, nil },
		Now:                 now,
		ModelIdentityDigest: strings.Repeat("a", 64),
		Persist:             store.Save,
	})
	if err != nil {
		t.Fatalf("rediscovery Reload: %v", err)
	}
	if err := second.surface.Published(assembly3); err != nil {
		t.Fatalf("publish rediscovered assembly: %v", err)
	}
	second.assembly = assembly3
	ro6AssertCrossSurface(t, second, "rediscovery")
}
