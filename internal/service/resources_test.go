package service

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// testResourceDigest is the canonical model identity digest every test
// build requires.
var testResourceDigest = strings.Repeat("a", 64)

func resourceTestConfig(t *testing.T, servers ...string) *config.Config {
	t.Helper()
	body := "schema_version: 1\nservers:\n"
	for _, id := range servers {
		body += "  - id: " + id + "\n    endpoint: https://" + id + ".invalid/mcp\n"
	}
	body += "pins: []\n"
	cfg, err := config.Parse([]byte(body), filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return cfg
}

func resourceRow(serverID, rawURI, name string) storage.Resource {
	return storage.Resource{ServerID: serverID, RawURI: rawURI, Name: name}
}

func resourceDeps(resources map[string][]storage.Resource, failing map[string]error) func(config.Server) ([]storage.Resource, error) {
	return func(server config.Server) ([]storage.Resource, error) {
		if err, ok := failing[server.ID]; ok {
			return nil, err
		}
		return resources[server.ID], nil
	}
}

// AC1/R1/R2: two servers exposing the same raw URI publish two distinct
// bridge URIs that decode to exactly one (serverID, rawURI) each.
func TestResourceCrossServerCollisionStaysDistinct(t *testing.T) {
	cfg := resourceTestConfig(t, "zeta", "alpha")
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources:   resourceDeps(map[string][]storage.Resource{"zeta": {resourceRow("zeta", "file:///README.md", "readme")}, "alpha": {resourceRow("alpha", "file:///README.md", "readme")}}, nil),
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(cfg, deps, nil); err != nil {
		t.Fatalf("startup: %v", err)
	}
	assembly, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	rows := assembly.Resources()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d: %+v", len(rows), rows)
	}
	first, second := core.BridgeResourceURI("alpha", "file:///README.md"), core.BridgeResourceURI("zeta", "file:///README.md")
	if first == second {
		t.Fatal("cross-server URIs must not collide")
	}
	for _, uri := range []string{first, second} {
		serverID, rawURI, ok := core.ParseBridgeResourceURI(uri)
		if !ok {
			t.Fatalf("bridge URI %q does not decode", uri)
		}
		found := false
		for _, row := range rows {
			if row.ServerID == serverID && row.RawURI == rawURI {
				found = true
			}
		}
		if !found {
			t.Fatalf("decoded row (%q,%q) missing from publication %v", serverID, rawURI, rows)
		}
	}
}

// AC4/R4/R5: a server whose tool pass or resource discovery fails clears only
// its own rows while peers keep serving.
func TestResourcePartialFailureClearsOnlyFailedServer(t *testing.T) {
	cfg := resourceTestConfig(t, "zeta", "alpha")
	toolFailures := map[string]error{}
	resourceFailures := map[string]error{}
	deps := ReloadDeps{
		Discover: func(server config.Server) ([]core.ToolDefinition, error) {
			if err, ok := toolFailures[server.ID]; ok {
				return nil, err
			}
			return nil, nil
		},
		DiscoverResources: resourceDeps(map[string][]storage.Resource{
			"zeta":  {resourceRow("zeta", "z://1", "one")},
			"alpha": {resourceRow("alpha", "a://1", "one")},
		}, resourceFailures),
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(cfg, deps, nil); err != nil {
		t.Fatalf("startup: %v", err)
	}
	first, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(first.Resources()) != 2 {
		t.Fatalf("expected both servers' rows, got %+v", first.Resources())
	}

	// One server's tool discovery fails this refresh.
	toolFailures["alpha"] = errors.New("down")
	refreshed, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	for _, row := range refreshed.Resources() {
		if row.ServerID == "alpha" {
			t.Fatalf("failed server must contribute no rows: %+v", refreshed.Resources())
		}
	}
	if len(refreshed.Resources()) != 1 {
		t.Fatalf("peer rows must survive: %+v", refreshed.Resources())
	}

	// Bound exceedance (typed upstream error) clears only that server.
	delete(toolFailures, "alpha")
	resourceFailures["alpha"] = errors.New("bound")
	afterBound, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh after bound: %v", err)
	}
	if len(afterBound.Resources()) != 1 || afterBound.Resources()[0].ServerID != "zeta" {
		t.Fatalf("bound exceedance must clear only alpha: %+v", afterBound.Resources())
	}
}

// AC4/R6: startup serves persisted rows before the first refresh, a restart
// keeps them durable, and a stale endpoint fingerprint is dropped.
func TestResourceStartupDurabilityAndEndpointMismatch(t *testing.T) {
	dir := t.TempDir()
	cfg := resourceTestConfig(t, "alpha")
	row := resourceRow("alpha", "file:///ünïcode/a.md", "doc")
	row.EndpointFingerprint = endpointFingerprint("https://alpha.invalid/mcp")
	icons := []byte(`[{"src":"https://x/i.png"}]`)
	annotations := []byte(`{"audience":["user"],"priority":0.5}`)
	row.Icons = icons
	row.Annotations = annotations
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := store.SaveResources(&storage.ResourceSnapshot{SchemaVersion: storage.ResourceSchemaVersion, Resources: storage.SortResourceRows([]storage.Resource{row})}); err != nil {
		t.Fatalf("save: %v", err)
	}
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources:   func(config.Server) ([]storage.Resource, error) { return nil, errors.New("no discovery before startup") },
		LoadResources:       store.LoadResources,
		PersistResources:    store.SaveResources,
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	startup, err := NewRuntime().AdmitStartup(cfg, deps, nil)
	if err != nil {
		t.Fatalf("startup: %v", err)
	}
	rows := startup.Resources()
	if len(rows) != 1 || rows[0].RawURI != row.RawURI || rows[0].Name != row.Name ||
		string(rows[0].Icons) != string(icons) || string(rows[0].Annotations) != string(annotations) {
		t.Fatalf("restored rows mismatch: %+v", rows)
	}
	// Metadata round trip unchanged (R3): the URI derives purely.
	if rows[0].BridgeURI() != core.BridgeResourceURI("alpha", "file:///ünïcode/a.md") {
		t.Fatalf("bridge URI mismatch: %q", rows[0].BridgeURI())
	}
	counts := startup.ResourceCounts()
	if counts["alpha"].Static != 1 || counts["alpha"].Template != 0 {
		t.Fatalf("resource counts mismatch: %+v", counts["alpha"])
	}

	// Endpoint change: restored rows for the new endpoint fingerprint are
	// dropped at the next startup until a refresh re-discovers.
	moved := resourceTestConfig(t, "alpha")
	moved.Servers[0].Endpoint = "https://alpha.invalid/v2/mcp"
	restarted, err := NewRuntime().AdmitStartup(moved, deps, nil)
	if err != nil {
		t.Fatalf("restarted startup: %v", err)
	}
	if len(restarted.Resources()) != 0 {
		t.Fatalf("stale fingerprint rows must drop: %+v", restarted.Resources())
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

// AC6/R7: an opted-out server's rows vanish across publication and
// persistence, and its resources stay unreadable (absent from the surface).
func TestResourceOptOutPurges(t *testing.T) {
	cfg := resourceTestConfig(t, "alpha")
	row := resourceRow("alpha", "a://1", "one")
	row.EndpointFingerprint = endpointFingerprint("https://alpha.invalid/mcp")
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	if err := store.SaveResources(&storage.ResourceSnapshot{SchemaVersion: storage.ResourceSchemaVersion, Resources: storage.SortResourceRows([]storage.Resource{row})}); err != nil {
		t.Fatalf("save: %v", err)
	}
	loader := store.LoadResources
	persister := store.SaveResources
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources:   resourceDeps(map[string][]storage.Resource{"alpha": {row}}, nil),
		LoadResources:       loader,
		PersistResources:    persister,
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(cfg, deps, nil); err != nil {
		t.Fatalf("startup: %v", err)
	}
	published, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(published.Resources()) != 1 {
		t.Fatalf("enabled server must publish rows: %+v", published.Resources())
	}
	// Opt out and refresh: rows purge everywhere.
	optedOut := resourceTestConfig(t, "alpha")
	optedOut.Servers[0].ResourcesDisabled = true
	after, err := runtime.Refresh(optedOut, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh after opt-out: %v", err)
	}
	if len(after.Resources()) != 0 {
		t.Fatalf("opted-out server must contribute no rows: %+v", after.Resources())
	}
	snapshot, err := store.LoadResources()
	if err != nil {
		t.Fatalf("load after opt-out: %v", err)
	}
	if len(snapshot.Resources) != 0 {
		t.Fatalf("opt-out must purge persisted rows: %+v", snapshot.Resources)
	}
}

// A resource persistence failure keeps the previous generation serving
// (mirrors the prompt persistence fallback).
func TestResourcePersistFailureFallsBack(t *testing.T) {
	cfg := resourceTestConfig(t, "alpha")
	seed := resourceRow("alpha", "a://seeded", "seeded")
	seed.EndpointFingerprint = endpointFingerprint("https://alpha.invalid/mcp")
	deps := ReloadDeps{
		Discover:          func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources: resourceDeps(map[string][]storage.Resource{"alpha": {resourceRow("alpha", "a://1", "one")}}, nil),
		LoadResources: func() (*storage.ResourceSnapshot, error) {
			return &storage.ResourceSnapshot{SchemaVersion: storage.ResourceSchemaVersion, Resources: []storage.Resource{seed}}, nil
		},
		PersistResources:    func(*storage.ResourceSnapshot) error { return errors.New("disk full") },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(cfg, deps, nil); err != nil {
		t.Fatalf("startup: %v", err)
	}
	first, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(first.Resources()) != 1 {
		t.Fatalf("first publication must carry rows: %+v", first.Resources())
	}
	second, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(second.Resources()) != 1 {
		t.Fatalf("persist fallback must retain serving rows: %+v", second.Resources())
	}
}

// AC8: ResourceCounts reports static counts per server and zero template
// until #75, including servers without rows.
func TestResourceCountsIncludeEmptyServers(t *testing.T) {
	cfg := resourceTestConfig(t, "zeta", "alpha")
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources:   resourceDeps(map[string][]storage.Resource{"alpha": {resourceRow("alpha", "a://1", "one"), resourceRow("alpha", "a://2", "two")}}, nil),
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	runtime := NewRuntime()
	if _, err := runtime.AdmitStartup(cfg, deps, nil); err != nil {
		t.Fatalf("startup: %v", err)
	}
	assembly, err := runtime.Refresh(cfg, RefreshDeps{ReloadDeps: deps, Reason: func(config.Server, error) string { return RefreshReasonUnavailable }})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	counts := assembly.ResourceCounts()
	if counts["alpha"].Static != 2 || counts["alpha"].Template != 0 {
		t.Fatalf("alpha counts = %+v", counts["alpha"])
	}
	if counts["zeta"].Static != 0 || counts["zeta"].Template != 0 {
		t.Fatalf("zeta counts must be explicit zeros: %+v", counts["zeta"])
	}
}

// The startup resource_load degradation path continues with empty resources.
func TestResourceStartupLoadCorruptDegrades(t *testing.T) {
	cfg := resourceTestConfig(t, "alpha")
	deps := ReloadDeps{
		Discover:            func(config.Server) ([]core.ToolDefinition, error) { return nil, nil },
		DiscoverResources:   resourceDeps(nil, nil),
		LoadResources:       func() (*storage.ResourceSnapshot, error) { return nil, errors.New("corrupt") },
		NewClient:           func(config.Server) (core.Upstream, error) { return &core.UpstreamRecorder{}, nil },
		Now:                 time.Now,
		ModelIdentityDigest: testResourceDigest,
	}
	startup, err := NewRuntime().AdmitStartup(cfg, deps, nil)
	if err != nil {
		t.Fatalf("startup must degrade, not fail: %v", err)
	}
	if len(startup.Resources()) != 0 {
		t.Fatalf("degraded startup must serve no rows: %+v", startup.Resources())
	}
	if strings.Contains("", "impossible") {
		t.Fatal("unreachable")
	}
}
