package service_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// refreshDeps adds the refresh-only classifier to the reload harness so one
// server's outage never rejects the whole pass (plan §4.7).
func refreshDeps(h *reloadHarness) service.RefreshDeps {
	return service.RefreshDeps{
		ReloadDeps: h.deps(),
		Reason:     func(config.Server, error) string { return "upstream_unavailable" },
	}
}

// advancingClock moves the harness clock forward by one minute per call, so a
// pass's attempt and success times are strictly newer than the previous pass's.
func advancingClock(h *reloadHarness) {
	base := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	var step atomic.Int64
	h.now = func() time.Time { return base.Add(time.Duration(step.Add(1)) * time.Minute) }
}

func refreshConfig(t *testing.T, input string) *config.Config {
	t.Helper()
	reloadEnv(t)
	return parseReloadConfig(t, input)
}

func bindingNames(t *testing.T, assembly *service.Assembly) []string {
	t.Helper()
	names := make([]string, 0, len(assembly.Catalog().Bindings()))
	for _, binding := range assembly.Catalog().Bindings() {
		names = append(names, binding.ServerID+"/"+binding.RawName)
	}
	return names
}

// TestRefreshKeepsLastKnownGoodForFailedServer pins the T-07 refresh contract:
// a healthy server publishes its new catalog, a failing server keeps its
// COMPLETE last known good catalog as stale with a finite reason and its
// catalog age, one pointer swap publishes both, and the superseded generation is
// never mutated (plan §4.7).
func TestRefreshKeepsLastKnownGoodForFailedServer(t *testing.T) {
	h := newReloadHarness(t)
	advancingClock(h)
	cfg := refreshConfig(t, reloadTwoServers)

	first, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	if got := bindingNames(t, first); len(got) != 2 {
		t.Fatalf("initial bindings = %v; want the two configured servers", got)
	}

	h.mu.Lock()
	h.defs["alpha"] = append(h.defs["alpha"], core.ToolDefinition{
		RawName:     "read2",
		Description: "alpha second read",
	})
	h.failDiscover["beta"] = errors.New("beta refused the session")
	h.mu.Unlock()

	next, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if next.Generation() != first.Generation()+1 {
		t.Fatalf("generation = %d; want %d", next.Generation(), first.Generation()+1)
	}
	if next.CatalogRevision() == first.CatalogRevision() {
		t.Fatal("revision did not change after a catalog change")
	}
	if got := bindingNames(t, next); len(got) != 3 {
		t.Fatalf("bindings = %v; want alpha's two tools plus beta's retained tool", got)
	}
	if _, ok := next.Catalog().Binding(core.PublicName("beta", "write")); !ok {
		t.Fatal("the failing server lost its last known good tool")
	}
	if _, ok := first.Catalog().Binding(core.PublicName("alpha", "read2")); ok {
		t.Fatal("the superseded generation was mutated by a refresh")
	}

	alpha, ok := next.Health("alpha")
	if !ok {
		t.Fatal("healthy server has no health row")
	}
	if alpha.Status != storage.StatusFresh || alpha.Reason != "" {
		t.Fatalf("alpha health = %+v; want fresh with no reason", alpha)
	}
	if alpha.Availability != service.AvailabilityAvailable {
		t.Fatalf("alpha availability = %q; want available", alpha.Availability)
	}
	beta, ok := next.Health("beta")
	if !ok {
		t.Fatal("failing server has no health row")
	}
	if beta.Status != storage.StatusStale || beta.Reason != "upstream_unavailable" {
		t.Fatalf("beta health = %+v; want stale with the classified reason", beta)
	}
	if beta.Availability != service.AvailabilityUnavailable {
		t.Fatalf("beta availability = %q; want unavailable (its own probe failed, so calls are refused)", beta.Availability)
	}
	if beta.LastSuccessAt.IsZero() || !beta.LastSuccessAt.Equal(firstSuccessAt(t, h, first, "beta")) {
		t.Fatalf("beta last success = %s; want the previous complete success %s",
			beta.LastSuccessAt, firstSuccessAt(t, h, first, "beta"))
	}
	if stale, ok := next.Health("beta"); ok && !stale.LastSuccessAt.Before(alpha.LastSuccessAt) {
		t.Fatalf("beta last success %s did not age behind alpha's %s", stale.LastSuccessAt, alpha.LastSuccessAt)
	}
}

// firstSuccessAt reads the durable row's last success from a published
// generation.
func firstSuccessAt(t *testing.T, _ *reloadHarness, assembly *service.Assembly, serverID string) time.Time {
	t.Helper()
	for _, row := range assembly.Snapshot().Servers {
		if row.ServerID == serverID {
			return row.LastSuccessAt
		}
	}
	t.Fatalf("snapshot has no row for %q", serverID)
	return time.Time{}
}

// TestRefreshPublishesNothingWhenAConfiguredClientIsMissing pins that a refresh
// never creates or rotates a client: a membership or credential change belongs
// to an atomic reload, so the pass fails closed and the published generation,
// its catalog, and its clients stay exactly as they were (plan §4.10).
func TestRefreshPublishesNothingWhenAConfiguredClientIsMissing(t *testing.T) {
	h := newReloadHarness(t)
	cfg := refreshConfig(t, reloadAlphaOnly)

	first, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	persists := len(h.persists)

	t.Setenv("RELOAD_ALPHA_ROTATED", "rotated-secret")
	rotated := refreshConfig(t, strings.Replace(reloadAlphaOnly, "RELOAD_ALPHA_SECRET", "RELOAD_ALPHA_ROTATED", 1))

	if _, err := h.runtime.Refresh(rotated, refreshDeps(h)); err == nil {
		t.Fatal("refresh published a generation for rotated credentials")
	}
	if h.runtime.Current() != first {
		t.Fatal("the published generation changed after a failed refresh")
	}
	if len(h.persists) != persists {
		t.Fatalf("persists = %d; want the failed refresh to persist nothing", len(h.persists))
	}
	if h.runtime.Current().CatalogRevision() != first.CatalogRevision() {
		t.Fatal("the published catalog revision changed after a failed refresh")
	}
}

// TestRefreshKeepsRevisionStableForAnUnchangedCatalog pins that a refresh which
// observes identical definitions keeps the same catalog revision, so an
// expected revision never churns without a real catalog change (plan §4.5).
func TestRefreshKeepsRevisionStableForAnUnchangedCatalog(t *testing.T) {
	h := newReloadHarness(t)
	cfg := refreshConfig(t, reloadTwoServers)

	first, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	next, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if next.CatalogRevision() != first.CatalogRevision() {
		t.Fatalf("revision = %s; want the unchanged %s", next.CatalogRevision(), first.CatalogRevision())
	}
	if next.Generation() != first.Generation()+1 {
		t.Fatalf("generation = %d; want %d", next.Generation(), first.Generation()+1)
	}
}

// TestRefreshPreservesLKGPinsForFailedServer pins the LKG pin contract: when a
// pinned server's discovery is temporarily unreachable, the refresh keeps the
// last-known-good catalog entry for its pinned tool, preserves the binding,
// marks the server stale, and refuses to acquire it so execution fails closed.
func TestRefreshPreservesLKGPinsForFailedServer(t *testing.T) {
	h := newReloadHarness(t)
	advancingClock(h)
	pinnedYAML := strings.Replace(reloadTwoServers, "pins: []", "pins:\n  - {server: beta, tool: write}", 1)
	cfg := refreshConfig(t, pinnedYAML)

	first, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	if len(first.Pins()) != 1 {
		t.Fatalf("initial pins = %d; want 1", len(first.Pins()))
	}

	h.mu.Lock()
	h.failDiscover["beta"] = errors.New("beta connection refused")
	h.mu.Unlock()

	next, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(next.Pins()) != 1 {
		t.Fatalf("next pins = %d; want 1", len(next.Pins()))
	}
	if next.Pins()[0].PinnedTool.RawName != "write" {
		t.Fatalf("next pinned tool = %q; want write", next.Pins()[0].PinnedTool.RawName)
	}
	if next.Pins()[0].Binding == nil {
		t.Fatal("next pin has no binding; want the LKG binding preserved")
	}
	if !next.PinnedNames()[core.PublicName("beta", "write")] {
		t.Fatalf("next pinned names = %v; want to contain beta/write", next.PinnedNames())
	}
	betaHealth, ok := next.Health("beta")
	if !ok {
		t.Fatal("next health has no entry for beta")
	}
	if betaHealth.Status != storage.StatusStale {
		t.Fatalf("beta health = %s; want %s", betaHealth.Status, storage.StatusStale)
	}
	if lease, acquired := next.Acquire("beta"); acquired || lease != nil {
		t.Fatalf("Acquire(beta) = (%v, %t); want a fail-closed nil lease", lease, acquired)
	}
}

// gatedDiscovery blocks the first discovery so a trigger storm can be aimed at
// an in-flight refresh pass.
type gatedDiscovery struct {
	inner   func(config.Server) ([]core.ToolDefinition, error)
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (g *gatedDiscovery) discover(server config.Server) ([]core.ToolDefinition, error) {
	if g.calls.Add(1) == 1 {
		g.entered <- struct{}{}
		<-g.release
	}
	return g.inner(server)
}

// TestRefresherCoalescesTriggerStormIntoOneActiveAndOnePending pins the §4.7
// notification contract: however many triggers arrive while a pass runs, at most
// one further pass is queued and it runs exactly once.
func TestRefresherCoalescesTriggerStormIntoOneActiveAndOnePending(t *testing.T) {
	h := newReloadHarness(t)
	cfg := refreshConfig(t, reloadAlphaOnly)
	if _, err := h.runtime.Reload(cfg, h.deps()); err != nil {
		t.Fatalf("initial reload: %v", err)
	}

	gate := &gatedDiscovery{
		inner:   refreshDeps(h).Discover,
		entered: make(chan struct{}, 8),
		release: make(chan struct{}),
	}
	deps := refreshDeps(h)
	deps.Discover = gate.discover

	refresher := service.NewRefresher(h.runtime, func() *config.Config { return cfg }, deps,
		service.RefresherOptions{Interval: time.Hour})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		refresher.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	refresher.Trigger()
	<-gate.entered
	waitFor(t, "the first refresh pass to run", func() bool { return refresher.Running() })

	for range 5 {
		refresher.Trigger()
	}
	if !refresher.Pending() {
		t.Fatal("a trigger storm was dropped instead of coalescing into one pending pass")
	}
	if gate.calls.Load() != 1 {
		t.Fatalf("discovery calls = %d while the first pass runs; want 1", gate.calls.Load())
	}

	close(gate.release)
	waitFor(t, "the coalesced pass to finish", func() bool {
		return !refresher.Running() && !refresher.Pending()
	})
	if calls := gate.calls.Load(); calls != 2 {
		t.Fatalf("discovery calls = %d; want exactly 2 (one active plus one coalesced)", calls)
	}
}

// waitFor polls a condition until it holds or the test deadline expires.
func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRefreshDoesNotPersistAfterConcurrentGenerationWins(t *testing.T) {
	h := newReloadHarness(t)
	cfg := refreshConfig(t, reloadTwoServers)
	initial, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var released atomic.Bool
	releaseLoser := func() {
		if released.CompareAndSwap(false, true) {
			close(release)
		}
	}
	loserResult := make(chan error, 1)
	var loserPersistCalls atomic.Int32
	loserDeps := refreshDeps(h)
	loserDeps.ReloadDeps.Persist = func(*storage.Snapshot) error {
		loserPersistCalls.Add(1)
		return nil
	}
	discover := loserDeps.ReloadDeps.Discover
	var discoveryCalls atomic.Int32
	loserDeps.ReloadDeps.Discover = func(server config.Server) ([]core.ToolDefinition, error) {
		if discoveryCalls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return discover(server)
	}

	loserFinished := false
	defer func() {
		releaseLoser()
		if !loserFinished {
			select {
			case <-loserResult:
			case <-time.After(5 * time.Second):
				t.Error("losing refresh did not finish after release")
			}
		}
	}()
	go func() {
		_, err := h.runtime.Refresh(cfg, loserDeps)
		loserResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("losing refresh did not enter discovery")
	}

	winner, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("winning refresh: %v", err)
	}
	if winner.Generation() != initial.Generation()+1 {
		t.Fatalf("winner generation = %d; want %d", winner.Generation(), initial.Generation()+1)
	}

	releaseLoser()
	loserErr := <-loserResult
	loserFinished = true
	if loserErr == nil || !strings.Contains(loserErr.Error(), "generation changed") {
		t.Fatalf("losing refresh error = %v; want a stale-generation error", loserErr)
	}
	if calls := loserPersistCalls.Load(); calls != 0 {
		t.Fatalf("losing refresh Persist calls = %d; want 0", calls)
	}
	if current := h.runtime.Current(); current != winner {
		t.Fatalf("current generation = %p; want winning generation %p", current, winner)
	}
}

func TestRefresherKeepsSuccessMetricsForStaleProjectionNoop(t *testing.T) {
	cfgText := strings.Replace(reloadAlphaOnly, "pins: []", "pins:\n  - {server: alpha, tool: read}", 1)
	cfg := refreshConfig(t, cfgText)
	h := newReloadHarness(t)
	h.setDefs("alpha", core.ToolDefinition{
		RawName:     "read",
		Description: "initial projection",
		InputSchema: []byte(`{"type":"object"}`),
	})
	initial, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}

	server := service.NewMCPServer()
	surface, err := service.NewToolSurface(h.runtime, service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Dimensions: 1},
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	if err := surface.Register(server); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := surface.Published(initial); err != nil {
		t.Fatalf("publish initial projection: %v", err)
	}

	h.setDefs("alpha", core.ToolDefinition{
		RawName:     "read",
		Description: "stale refresh projection",
		InputSchema: []byte(`{"type":"object"}`),
	})
	type publicationResult struct {
		newer    *service.Assembly
		staleErr error
		err      error
	}
	publications := make(chan publicationResult, 1)
	metrics := make(chan [3]string, 4)
	refresher := service.NewRefresher(
		h.runtime,
		func() *config.Config { return cfg },
		refreshDeps(h),
		service.RefresherOptions{
			Metrics: func(serverID, status, reason string) {
				metrics <- [3]string{serverID, status, reason}
			},
			Published: func(older *service.Assembly) error {
				h.setDefs("alpha", core.ToolDefinition{
					RawName:     "read",
					Description: "newer projection",
					InputSchema: []byte(`{"type":"object"}`),
				})
				newer, err := h.runtime.Reload(cfg, h.deps())
				if err != nil {
					publications <- publicationResult{err: err}
					return err
				}
				if err := surface.Published(newer); err != nil {
					publications <- publicationResult{newer: newer, err: err}
					return err
				}
				staleErr := surface.Published(older)
				publications <- publicationResult{newer: newer, staleErr: staleErr}
				return staleErr
			},
		},
	)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		refresher.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	refresher.Trigger()
	waitFor(t, "stale projection publication", func() bool { return refresher.Passes() == 1 })
	result := <-publications
	if result.err != nil {
		t.Fatalf("newer projection publication: %v", result.err)
	}
	if result.staleErr != nil {
		t.Fatalf("stale projection publication error = %v; want a no-op", result.staleErr)
	}
	if current := h.runtime.Current(); current != result.newer {
		t.Fatalf("current generation = %p; want newer generation %p", current, result.newer)
	}
	select {
	case got := <-metrics:
		if got != [3]string{"alpha", string(storage.StatusFresh), ""} {
			t.Fatalf("refresh metrics = %v; want alpha fresh", got)
		}
	default:
		t.Fatal("successful refresh emitted no per-server success metric after the stale projection no-op")
	}
	select {
	case got := <-metrics:
		t.Fatalf("unexpected additional refresh metric: %v", got)
	default:
	}

}

// --- T5: restart-free recovery (spec D-F, AC3/AC6) ---

func clearDiscoveryFailure(h *reloadHarness, serverID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failDiscover, serverID)
}

func clearNewClientFailure(h *reloadHarness, serverID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.failNewClient, serverID)
}

func serverToolCount(assembly *service.Assembly, serverID string) int {
	n := 0
	for _, b := range assembly.Catalog().Bindings() {
		if b.ServerID == serverID {
			n++
		}
	}
	return n
}

// TestRefreshRecoveryBranchANeverAdmittedBetaStaleToFresh is T5 row (i):
// Branch A baseline via AdmitStartup, peer-stable failing pass pins revision
// R with stale beta (0 tools, no removed event), then clearing the failure
// and refreshing re-admits beta in the same process.
func TestRefreshRecoveryBranchANeverAdmittedBetaStaleToFresh(t *testing.T) {
	h := newReloadHarness(t)
	advancingClock(h)
	cfg := refreshConfig(t, reloadTwoServers)
	var stdout, stderr bytes.Buffer
	logger := observe.NewLogger(&stdout, &stderr)

	admitDeps := h.deps()
	admitDeps.Logger = logger
	admitted, err := h.runtime.AdmitStartup(cfg, admitDeps, nil)
	if err != nil {
		t.Fatalf("AdmitStartup: %v", err)
	}
	if got := serverToolCount(admitted, "beta"); got != 0 {
		t.Fatalf("beta tools at startup admission = %d; want 0 (never admitted)", got)
	}
	th := startToolHarness(t, h.runtime, admitted, &recordingClient{}, service.ToolSurfaceConfig{
		Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
	})
	searchPayload := func() map[string]any {
		t.Helper()
		defaultResult := th.call(t, catalog.ToolSearchTools, map[string]any{"query": "alpha read"})
		if defaultResult.IsError {
			t.Fatalf("default search_tools error: %s", canonical(t, structured(t, defaultResult)))
		}
		if _, present := structured(t, defaultResult)["servers"]; present {
			t.Fatalf("default refresh search emitted servers block")
		}
		result := th.call(t, catalog.ToolSearchTools, map[string]any{"query": "alpha read", "include_servers": true})
		if result.IsError {
			t.Fatalf("search_tools error: %s", canonical(t, structured(t, result)))
		}
		return structured(t, result)
	}

	rdeps := refreshDeps(h)
	rdeps.Logger = logger

	// First failing pass stamps beta stale with zero tools.
	h.failDiscovery("beta", errors.New("beta refused the session"))
	stale, err := h.runtime.Refresh(cfg, rdeps)
	if err != nil {
		t.Fatalf("first failing refresh: %v", err)
	}
	betaHealth, ok := stale.Health("beta")
	if !ok || betaHealth.Status != storage.StatusStale {
		t.Fatalf("beta health after first failing pass = %+v (ok=%v); want stale", betaHealth, ok)
	}
	if got := serverToolCount(stale, "beta"); got != 0 {
		t.Fatalf("beta tools after first failing pass = %d; want 0", got)
	}
	if _, ok := stale.Catalog().Binding(core.PublicName("alpha", "read")); !ok {
		t.Fatal("alpha binding not held after first failing pass")
	}
	revisionR := stale.CatalogRevision()
	genR := stale.Generation()
	if err := th.surface.Published(stale); err != nil {
		t.Fatalf("publish stale generation: %v", err)
	}

	// Peer-stable failed pass: revision must equal R, signals present, and
	// no catalog_server_removed for beta anywhere in the capture.
	stale2, err := h.runtime.Refresh(cfg, rdeps)
	if err != nil {
		t.Fatalf("peer-stable failing refresh: %v", err)
	}
	if stale2.CatalogRevision() != revisionR {
		t.Fatalf("peer-stable failing pass revision = %s; want pinned baseline %s", stale2.CatalogRevision(), revisionR)
	}
	if err := th.surface.Published(stale2); err != nil {
		t.Fatalf("publish peer-stable stale generation: %v", err)
	}
	payload := searchPayload()
	if !strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
		t.Fatalf("pre-recovery degraded_reasons = %v; want upstream_unavailable:beta", searchPayloadReasons(payload))
	}
	servers := searchPayloadServers(t, payload)
	betaEntry, present := serverByName(servers, "beta")
	if !present {
		t.Fatalf("pre-recovery servers = %v; want beta entry", servers)
	}
	if betaEntry["tools"] != float64(0) || betaEntry["status"] != string(storage.StatusStale) || betaEntry["reason"] != "upstream_unavailable" {
		t.Fatalf("pre-recovery beta servers entry = %v; want tools=0 stale upstream_unavailable", betaEntry)
	}
	miss := th.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name": "beta__write", "catalog_revision": stale2.CatalogRevision(), "arguments": map[string]any{},
	})
	if !miss.IsError {
		t.Fatalf("pre-recovery call_tool beta__write succeeded; want lookup miss")
	}
	if got := structured(t, miss)["lookup_miss"]; got != "upstream_unavailable" {
		t.Fatalf("pre-recovery lookup_miss = %v; want upstream_unavailable", got)
	}
	records := decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
	for _, rec := range refreshLifecycleEvents(records, "catalog_server_removed") {
		if rec["server"] == "beta" {
			t.Fatalf("catalog_server_removed fired for never-admitted beta (0->0): %#v", rec)
		}
	}

	// Clear the failure and refresh: stale->fresh, generation+revision
	// advance beyond the pinned baseline, admitted event fires.
	clearDiscoveryFailure(h, "beta")
	recovered, err := h.runtime.Refresh(cfg, rdeps)
	if err != nil {
		t.Fatalf("recovery refresh: %v", err)
	}
	if recovered.Generation() <= stale2.Generation() || recovered.Generation() <= genR {
		t.Fatalf("recovery generation = %d; want > pinned %d/%d", recovered.Generation(), stale2.Generation(), genR)
	}
	if recovered.CatalogRevision() == revisionR {
		t.Fatal("recovery revision did not advance beyond pinned baseline R")
	}
	betaHealth, ok = recovered.Health("beta")
	if !ok || betaHealth.Status != storage.StatusFresh || betaHealth.Reason != "" {
		t.Fatalf("beta health after recovery = %+v (ok=%v); want fresh with cleared reason", betaHealth, ok)
	}
	if got := serverToolCount(recovered, "beta"); got == 0 {
		t.Fatal("beta tools after recovery = 0; want published bindings")
	}
	if err := th.surface.Published(recovered); err != nil {
		t.Fatalf("publish recovered generation: %v", err)
	}
	payload = searchPayload()
	if strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
		t.Fatalf("post-recovery degraded_reasons = %v; want no upstream_unavailable:beta", searchPayloadReasons(payload))
	}
	servers = searchPayloadServers(t, payload)
	if betaEntry, present = serverByName(servers, "beta"); !present || betaEntry["tools"] == float64(0) || betaEntry["status"] != string(storage.StatusFresh) {
		t.Fatalf("post-recovery beta servers entry = %v (present %v); want tools>0 fresh", betaEntry, present)
	}
	described := th.call(t, catalog.ToolDescribeTool, map[string]any{
		"tool_name": core.PublicName("beta", "write"), "catalog_revision": recovered.CatalogRevision(),
	})
	if described.IsError {
		t.Fatalf("post-recovery describe beta__write errored: %s", canonical(t, structured(t, described)))
	}
	if _, present := structured(t, described)["lookup_miss"]; present {
		t.Fatalf("post-recovery describe carries lookup_miss: %#v", structured(t, described))
	}
	records = decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
	admittedEvents := 0
	for _, rec := range refreshLifecycleEvents(records, "catalog_server_admitted") {
		if rec["server"] != "beta" {
			continue
		}
		admittedEvents++
		if rec["tools_before"] != float64(0) {
			t.Fatalf("beta admitted tools_before = %v; want 0", rec["tools_before"])
		}
		if after, _ := rec["tools_after"].(float64); after < 1 {
			t.Fatalf("beta admitted tools_after = %v; want >=1", rec["tools_after"])
		}
	}
	if admittedEvents != 1 {
		t.Fatalf("beta catalog_server_admitted events = %d; want exactly 1", admittedEvents)
	}
	for _, rec := range refreshLifecycleEvents(records, "catalog_server_removed") {
		if rec["server"] == "beta" {
			t.Fatalf("catalog_server_removed fired for beta during recovery schedule: %#v", rec)
		}
	}
}

// TestRefreshRecoveryRunLoopBranchBStaleToFresh is T5 row (ii): the interval
// Run loop alone (no manual Refresh) carries an admitted-then-failing beta
// from stale back to fresh with generation advancement.
func TestRefreshRecoveryRunLoopBranchBStaleToFresh(t *testing.T) {
	h := newReloadHarness(t)
	advancingClock(h)
	cfg := refreshConfig(t, reloadTwoServers)
	if _, err := h.runtime.Reload(cfg, h.deps()); err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	h.failDiscovery("beta", errors.New("beta refused the session"))
	stale, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("failing refresh pinning stale: %v", err)
	}
	if betaHealth, _ := stale.Health("beta"); betaHealth.Status != storage.StatusStale {
		t.Fatalf("beta health = %+v; want stale start", betaHealth)
	}
	if got := serverToolCount(stale, "beta"); got == 0 {
		t.Fatal("Branch B LKG bindings lost; want retained tools>0")
	}
	g0 := stale.Generation()
	passesBefore := int64(0)

	refresher := service.NewRefresher(h.runtime, func() *config.Config { return cfg }, refreshDeps(h),
		service.RefresherOptions{Interval: 5 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		refresher.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	clearDiscoveryFailure(h, "beta")
	// Contains-beta alone never passes: require the stale->fresh transition
	// plus generation advancement after a successful pass.
	waitFor(t, "run loop stale->fresh recovery", func() bool {
		current := h.runtime.Current()
		if current == nil || current.Generation() <= g0 || refresher.Passes() <= passesBefore {
			return false
		}
		betaHealth, ok := current.Health("beta")
		return ok && betaHealth.Status == storage.StatusFresh && serverToolCount(current, "beta") > 0
	})
	if current := h.runtime.Current(); current.Generation() <= g0 {
		t.Fatalf("generation = %d; want > pinned stale generation %d", current.Generation(), g0)
	}
}

// TestRefreshRecoveryTriggerCoalescingBranchA is T5 row (iii): a trigger
// storm during a failing Branch A pass collapses to one pending pass, and
// that pending pass (after the failure clears) recovers beta.
func TestRefreshRecoveryTriggerCoalescingBranchA(t *testing.T) {
	h := newReloadHarness(t)
	advancingClock(h)
	cfg := refreshConfig(t, reloadTwoServers)
	admitted, err := h.runtime.AdmitStartup(cfg, h.deps(), nil)
	if err != nil {
		t.Fatalf("AdmitStartup: %v", err)
	}
	if got := serverToolCount(admitted, "beta"); got != 0 {
		t.Fatalf("beta tools at startup admission = %d; want 0", got)
	}
	h.failDiscovery("beta", errors.New("beta refused the session"))
	stale, err := h.runtime.Refresh(cfg, refreshDeps(h))
	if err != nil {
		t.Fatalf("failing refresh pinning stale: %v", err)
	}
	if betaHealth, _ := stale.Health("beta"); betaHealth.Status != storage.StatusStale {
		t.Fatalf("beta health = %+v; want stale", betaHealth)
	}
	if got := serverToolCount(stale, "beta"); got != 0 {
		t.Fatalf("beta tools = %d; want 0", got)
	}
	gPre := stale.Generation()

	base := refreshDeps(h)
	alphaGateEntered := make(chan struct{}, 1)
	alphaRelease := make(chan struct{})
	var alphaGated atomic.Bool
	alphaGated.Store(true)
	betaPendingEntered := make(chan struct{}, 1)
	betaPendingRelease := make(chan struct{})
	var betaCalls atomic.Int32
	deps := refreshDeps(h)
	inner := base.Discover
	deps.Discover = func(server config.Server) ([]core.ToolDefinition, error) {
		if server.ID == "alpha" && alphaGated.CompareAndSwap(true, false) {
			select {
			case alphaGateEntered <- struct{}{}:
			default:
			}
			<-alphaRelease
		}
		if server.ID == "beta" && betaCalls.Add(1) == 2 {
			select {
			case betaPendingEntered <- struct{}{}:
			default:
			}
			<-betaPendingRelease
		}
		return inner(server)
	}

	refresher := service.NewRefresher(h.runtime, func() *config.Config { return cfg }, deps,
		service.RefresherOptions{Interval: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		refresher.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	refresher.Trigger()
	select {
	case <-alphaGateEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first (failing) pass did not enter discovery")
	}
	waitFor(t, "active failing pass", func() bool { return refresher.Running() })
	for range 3 {
		refresher.Trigger()
	}
	close(alphaRelease)
	// Active pass fails (beta still failing, its 1st gated call); the single
	// coalesced pending pass blocks at beta's 2nd call.
	select {
	case <-betaPendingEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("coalesced pending pass did not reach gated beta discovery")
	}
	clearDiscoveryFailure(h, "beta")
	close(betaPendingRelease)
	waitFor(t, "pending pass recovery", func() bool {
		current := h.runtime.Current()
		if current == nil || refresher.Passes() < 2 {
			return false
		}
		betaHealth, ok := current.Health("beta")
		return ok && betaHealth.Status == storage.StatusFresh
	})
	current := h.runtime.Current()
	if current.Generation() <= gPre {
		t.Fatalf("generation = %d; want > G_pre %d", current.Generation(), gPre)
	}
	if got := serverToolCount(current, "beta"); got == 0 {
		t.Fatal("beta tools after pending-pass recovery = 0; want published")
	}
	if passes := refresher.Passes(); passes != 2 {
		t.Fatalf("passes = %d; want exactly 2 (one active + one coalesced pending)", passes)
	}
}

// TestRecoverySameConfigReloadAfterNewClientFailure is T5 row (iv):
// client-missing recovery is via same-config Reload (Refresh rejection
// remains pinned by TestRefreshPublishesNothingWhenAConfiguredClientIsMissing).
func TestRecoverySameConfigReloadAfterNewClientFailure(t *testing.T) {
	h := newReloadHarness(t)
	cfg := refreshConfig(t, reloadAlphaOnly)
	first, err := h.runtime.Reload(cfg, h.deps())
	if err != nil {
		t.Fatalf("initial reload: %v", err)
	}
	h.mu.Lock()
	h.failNewClient["beta"] = errors.New("beta client refused")
	h.mu.Unlock()
	two := refreshConfig(t, reloadTwoServers)
	if _, err := h.runtime.Reload(two, h.deps()); err == nil {
		t.Fatal("reload with failing beta NewClient succeeded; want error")
	}
	if h.runtime.Current() != first {
		t.Fatal("published generation changed after failed reload")
	}
	clearNewClientFailure(h, "beta")
	recovered, err := h.runtime.Reload(two, h.deps())
	if err != nil {
		t.Fatalf("same-config reload after clearing NewClient failure: %v", err)
	}
	if recovered.Generation() <= first.Generation() {
		t.Fatalf("recovery generation = %d; want > %d", recovered.Generation(), first.Generation())
	}
	if _, ok := recovered.Catalog().Binding(core.PublicName("beta", "write")); !ok {
		t.Fatal("beta binding not published by same-config reload recovery")
	}
}
