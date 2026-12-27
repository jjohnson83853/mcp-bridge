package service_test

import (
	"bytes"
	"errors"
	"strings"
	"sync"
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

// T6 (AC4/AC5/AC6): cross-ticket lifecycle integration. All passes go through
// refresher passes built on refreshDeps (Reason=upstream_unavailable), so the
// metrics oracles are (beta,stale,upstream_unavailable) on failed-discovery
// passes and (beta,fresh,"") — literal empty string — on successful passes.
// AC5 scrape exposition rows remain T4-owned; this file asserts only the
// callback-tuple and JSON-log rows and adds no operations polling.

type catalogAbsenceMetrics struct {
	mu     sync.Mutex
	tuples [][3]string
}

func (m *catalogAbsenceMetrics) record(serverID, status, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tuples = append(m.tuples, [3]string{serverID, status, reason})
}

func (m *catalogAbsenceMetrics) snapshot() [][3]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][3]string(nil), m.tuples...)
}

func (m *catalogAbsenceMetrics) assertContains(t *testing.T, want [3]string) {
	t.Helper()
	for _, tuple := range m.snapshot() {
		if tuple == want {
			return
		}
	}
	t.Fatalf("metrics tuples = %v; want %v present", m.snapshot(), want)
}

func (m *catalogAbsenceMetrics) assertClean(t *testing.T) {
	t.Helper()
	for _, tuple := range m.snapshot() {
		if tuple[2] == "discovery_failed" || tuple[2] == "empty" {
			t.Fatalf("metrics tuple %v uses forbidden reason %q", tuple, tuple[2])
		}
	}
}

func catalogAbsenceRefresher(h *reloadHarness, cfg *config.Config, logger *observe.Logger, metrics *catalogAbsenceMetrics) *service.Refresher {
	rdeps := refreshDeps(h)
	rdeps.Logger = logger
	return service.NewRefresher(h.runtime, func() *config.Config { return cfg }, rdeps, service.RefresherOptions{
		Interval: time.Minute,
		Logger:   logger,
		Metrics:  metrics.record,
	})
}

func catalogAbsenceSearch(t *testing.T, th *toolHarness) map[string]any {
	t.Helper()
	result := th.call(t, catalog.ToolSearchTools, map[string]any{"query": "alpha read", "include_servers": true})
	if result.IsError {
		t.Fatalf("search_tools error: %s", canonical(t, structured(t, result)))
	}
	return structured(t, result)
}

func catalogAbsenceDefaultSearch(t *testing.T, th *toolHarness) map[string]any {
	t.Helper()
	result := th.call(t, catalog.ToolSearchTools, map[string]any{"query": "alpha read"})
	if result.IsError {
		t.Fatalf("search_tools error: %s", canonical(t, structured(t, result)))
	}
	return structured(t, result)
}

func catalogAbsenceLookup(t *testing.T, th *toolHarness, revision string) map[string]any {
	t.Helper()
	result := th.call(t, catalog.ToolCallTool, map[string]any{
		"tool_name": "beta__write", "catalog_revision": revision, "arguments": map[string]any{},
	})
	if !result.IsError {
		t.Fatalf("call_tool beta__write succeeded; want lookup miss or fail-closed error")
	}
	return structured(t, result)
}

// assertCatalogAbsenceConjunction pins the two evaluators' agreement:
// degraded entry present iff lookup upstream_unavailable iff servers
// tools==0 with status fresh/stale. wantAbsent=false asserts the Branch B
// all-false-for-absence oracle.
func assertCatalogAbsenceConjunction(t *testing.T, payload map[string]any, lookup map[string]any, wantAbsent bool) map[string]any {
	t.Helper()
	degradedPresent := false
	for _, reason := range searchPayloadReasons(payload) {
		if reason == "upstream_unavailable:beta" {
			degradedPresent = true
		}
	}
	lookupUpstream := lookup["lookup_miss"] == "upstream_unavailable"
	servers := searchPayloadServers(t, payload)
	entry, present := serverByName(servers, "beta")
	if !present {
		t.Fatalf("servers = %v; want beta entry", servers)
	}
	status, _ := entry["status"].(string)
	serversAbsent := entry["tools"] == float64(0) && (status == string(storage.StatusFresh) || status == string(storage.StatusStale))
	if degradedPresent != wantAbsent || lookupUpstream != wantAbsent || serversAbsent != wantAbsent {
		t.Fatalf("conjunction disagrees: degraded=%v lookup=%v(%v) serversAbsent=%v(entry %v); want all %v",
			degradedPresent, lookupUpstream, lookup["lookup_miss"], serversAbsent, entry, wantAbsent)
	}
	return entry
}

func assertCatalogAbsencePublicationRecords(t *testing.T, records []map[string]any) {
	t.Helper()
	if violations := refreshLifecycleEvents(records, "log_vocabulary_violation"); len(violations) != 0 {
		t.Fatalf("vocabulary violations in capture: %#v", violations)
	}
	for _, record := range records {
		for key := range record {
			lower := strings.ToLower(key)
			for _, forbidden := range []string{"secret", "password", "credential", "api_key", "token"} {
				if strings.Contains(lower, forbidden) {
					t.Fatalf("record carries forbidden key %q: %#v", key, record)
				}
			}
		}
	}
	for _, event := range []string{"catalog_server_removed", "catalog_server_admitted"} {
		for _, record := range refreshLifecycleEvents(records, event) {
			wantKeys := map[string]bool{
				"schema_version": true, "level": true, "service": true, "event": true, "message": true,
				"operation": true, "outcome": true, "server": true, "generation": true,
				"previous_generation": true, "catalog_revision": true, "tools_before": true, "tools_after": true,
			}
			if len(record) != len(wantKeys) {
				t.Fatalf("%s record keys = %v; want exactly %v", event, record, wantKeys)
			}
			for key := range record {
				if !wantKeys[key] {
					t.Fatalf("%s record has unexpected key %q: %#v", event, key, record)
				}
			}
			if record["schema_version"] != float64(1) || record["service"] != "mcp-bridge" || record["operation"] != "publish" {
				t.Fatalf("%s identity mismatch: %#v", event, record)
			}
			if event == "catalog_server_removed" && (record["level"] != "warn" || record["message"] != "catalog server removed" || record["outcome"] != "degraded") {
				t.Fatalf("removed pins mismatch: %#v", record)
			}
			if event == "catalog_server_admitted" && (record["level"] != "info" || record["message"] != "catalog server admitted" || record["outcome"] != "success") {
				t.Fatalf("admitted pins mismatch: %#v", record)
			}
		}
	}
}

func catalogAbsenceBetaEvents(records []map[string]any, event string) []map[string]any {
	var out []map[string]any
	for _, rec := range refreshLifecycleEvents(records, event) {
		if rec["server"] == "beta" {
			out = append(out, rec)
		}
	}
	return out
}

func TestCatalogAbsenceLifecycle(t *testing.T) {
	t.Run("BranchA_never_admitted_stale_to_recovery", func(t *testing.T) {
		h := newReloadHarness(t)
		advancingClock(h)
		cfg := refreshConfig(t, reloadTwoServers)
		var stdout, stderr bytes.Buffer
		logger := observe.NewLogger(&stdout, &stderr)

		// Beta-only baseline via AdmitStartup (no Reload): alpha admitted,
		// beta configured but never admitted (tools==0, status none), with a
		// startup-created client held for later Refresh reuse.
		admitDeps := h.deps()
		admitDeps.Logger = logger
		admitted, err := h.runtime.AdmitStartup(cfg, admitDeps, nil)
		if err != nil {
			t.Fatalf("AdmitStartup: %v", err)
		}
		if got := serverToolCount(admitted, "beta"); got != 0 {
			t.Fatalf("beta tools at startup = %d; want 0 (never admitted)", got)
		}
		if health, ok := admitted.Health("beta"); ok && health.Status != storage.StatusNone && health.Status != "" {
			t.Fatalf("beta health at startup = %+v; want none/cold", health)
		}
		th := startToolHarness(t, h.runtime, admitted, &recordingClient{}, service.ToolSurfaceConfig{
			Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		})
		stdout.Reset()
		stderr.Reset()

		metrics := &catalogAbsenceMetrics{}
		refresher := catalogAbsenceRefresher(h, cfg, logger, metrics)

		// First failing pass stamps beta stale; pin baseline revision R_A.
		h.failDiscovery("beta", errors.New("beta refused the session"))
		runRefreshLifecyclePass(t, refresher, 1)
		baseline := h.runtime.Current()
		if health, _ := baseline.Health("beta"); health.Status != storage.StatusStale {
			t.Fatalf("beta health after first failing pass = %+v; want stale", health)
		}
		if got := serverToolCount(baseline, "beta"); got != 0 {
			t.Fatalf("beta tools after first failing pass = %d; want 0", got)
		}
		if _, ok := baseline.Catalog().Binding(core.PublicName("alpha", "read")); !ok {
			t.Fatal("alpha binding not held at baseline")
		}
		revisionRA := baseline.CatalogRevision()
		if err := th.surface.Published(baseline); err != nil {
			t.Fatalf("publish baseline: %v", err)
		}

		// Asserted failed pass, alpha unchanged: revision == R_A, degraded
		// present, no catalog_server_removed, metrics stale tuple.
		runRefreshLifecyclePass(t, refresher, 2)
		current := h.runtime.Current()
		if current.CatalogRevision() != revisionRA {
			t.Fatalf("asserted pass revision = %s; want pinned baseline %s", current.CatalogRevision(), revisionRA)
		}
		if err := th.surface.Published(current); err != nil {
			t.Fatalf("publish asserted pass: %v", err)
		}
		payload := catalogAbsenceSearch(t, th)
		defaultPayload := catalogAbsenceDefaultSearch(t, th)
		if _, present := defaultPayload["servers"]; present {
			t.Fatalf("default lifecycle search emitted servers block: %v", defaultPayload["servers"])
		}
		if !strings.Contains(strings.Join(searchPayloadReasons(defaultPayload), ","), "upstream_unavailable:beta") {
			t.Fatalf("default lifecycle degraded_reasons = %v; want upstream_unavailable:beta", searchPayloadReasons(defaultPayload))
		}
		lookup := catalogAbsenceLookup(t, th, current.CatalogRevision())
		entry := assertCatalogAbsenceConjunction(t, payload, lookup, true)
		if entry["status"] != string(storage.StatusStale) || entry["reason"] != "upstream_unavailable" {
			t.Fatalf("beta servers entry = %v; want stale/upstream_unavailable", entry)
		}
		if lookup["miss_segment"] != "beta" {
			t.Fatalf("lookup miss_segment = %v; want beta (%#v)", lookup["miss_segment"], lookup)
		}
		metrics.assertContains(t, [3]string{"beta", "stale", "upstream_unavailable"})
		metrics.assertClean(t)
		records := decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
		assertCatalogAbsencePublicationRecords(t, records)
		if removed := catalogAbsenceBetaEvents(records, "catalog_server_removed"); len(removed) != 0 {
			t.Fatalf("catalog_server_removed for never-admitted beta (0->0): %#v", removed)
		}

		// Recovery: clearing the failure re-admits beta in the same process.
		clearDiscoveryFailure(h, "beta")
		runRefreshLifecyclePass(t, refresher, 3)
		recovered := h.runtime.Current()
		if recovered.CatalogRevision() == revisionRA {
			t.Fatal("recovery revision did not advance beyond R_A")
		}
		if health, _ := recovered.Health("beta"); health.Status != storage.StatusFresh {
			t.Fatalf("beta health after recovery = %+v; want fresh", health)
		}
		if got := serverToolCount(recovered, "beta"); got == 0 {
			t.Fatal("beta tools after recovery = 0; want published bindings")
		}
		if err := th.surface.Published(recovered); err != nil {
			t.Fatalf("publish recovered: %v", err)
		}
		payload = catalogAbsenceSearch(t, th)
		if strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
			t.Fatalf("post-recovery degraded_reasons = %v; want cleared", searchPayloadReasons(payload))
		}
		servers := searchPayloadServers(t, payload)
		betaEntry, present := serverByName(servers, "beta")
		if !present || betaEntry["tools"] == float64(0) || betaEntry["status"] != string(storage.StatusFresh) || betaEntry["reason"] != "" {
			t.Fatalf("post-recovery beta entry = %v (present %v); want tools>0 fresh empty reason", betaEntry, present)
		}
		described := th.call(t, catalog.ToolDescribeTool, map[string]any{
			"tool_name": core.PublicName("beta", "write"), "catalog_revision": recovered.CatalogRevision(),
		})
		if described.IsError {
			t.Fatalf("post-recovery describe beta__write errored: %s", canonical(t, structured(t, described)))
		}
		metrics.assertContains(t, [3]string{"beta", "fresh", ""})
		metrics.assertClean(t)
		records = decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
		assertCatalogAbsencePublicationRecords(t, records)
		admittedEvents := catalogAbsenceBetaEvents(records, "catalog_server_admitted")
		if len(admittedEvents) != 1 || admittedEvents[0]["tools_before"] != float64(0) {
			t.Fatalf("beta catalog_server_admitted = %#v; want exactly 1 with tools_before 0", admittedEvents)
		}
		if removed := catalogAbsenceBetaEvents(records, "catalog_server_removed"); len(removed) != 0 {
			t.Fatalf("catalog_server_removed for beta during Branch A schedule: %#v", removed)
		}
	})

	t.Run("BranchB_admitted_LKG_retained", func(t *testing.T) {
		h := newReloadHarness(t)
		advancingClock(h)
		cfg := refreshConfig(t, reloadTwoServers)
		var stdout, stderr bytes.Buffer
		logger := observe.NewLogger(&stdout, &stderr)
		deps := h.deps()
		deps.Logger = logger
		s0, err := h.runtime.Reload(cfg, deps)
		if err != nil {
			t.Fatalf("initial reload: %v", err)
		}
		revisionS0 := s0.CatalogRevision()
		th := startToolHarness(t, h.runtime, s0, &recordingClient{}, service.ToolSurfaceConfig{
			Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		})
		stdout.Reset()
		stderr.Reset()
		metrics := &catalogAbsenceMetrics{}
		refresher := catalogAbsenceRefresher(h, cfg, logger, metrics)

		h.failDiscovery("beta", errors.New("beta refused the session"))
		runRefreshLifecyclePass(t, refresher, 1)
		current := h.runtime.Current()
		if current.CatalogRevision() != revisionS0 {
			t.Fatalf("Branch B revision = %s; want S0 %s unchanged", current.CatalogRevision(), revisionS0)
		}
		// Health/Bindings level: LKG retained stale (Acquire fail-closed is
		// pinned by the existing unmodified LKG pin test).
		if health, _ := current.Health("beta"); health.Status != storage.StatusStale {
			t.Fatalf("beta health = %+v; want stale", health)
		}
		if got := serverToolCount(current, "beta"); got == 0 {
			t.Fatal("Branch B beta tools = 0; want LKG retained tools>0")
		}
		if _, ok := current.Catalog().Binding(core.PublicName("beta", "write")); !ok {
			t.Fatal("Branch B beta binding not retained")
		}
		if err := th.surface.Published(current); err != nil {
			t.Fatalf("publish Branch B generation: %v", err)
		}
		payload := catalogAbsenceSearch(t, th)
		lookup := catalogAbsenceLookup(t, th, current.CatalogRevision())
		entry := assertCatalogAbsenceConjunction(t, payload, lookup, false)
		if entry["status"] != string(storage.StatusStale) || entry["reason"] != "upstream_unavailable" || entry["tools"] == float64(0) {
			t.Fatalf("Branch B beta entry = %v; want tools>0 stale upstream_unavailable", entry)
		}
		if avail, ok := entry["availability"]; ok && avail != "unavailable" {
			t.Fatalf("Branch B beta availability = %v; want unavailable", avail)
		}
		if miss, ok := lookup["lookup_miss"]; ok && miss == "upstream_unavailable" {
			t.Fatalf("Branch B lookup_miss = %v; want not upstream_unavailable (%#v)", miss, lookup)
		}
		metrics.assertContains(t, [3]string{"beta", "stale", "upstream_unavailable"})
		metrics.assertClean(t)
		records := decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
		assertCatalogAbsencePublicationRecords(t, records)
		if removed := catalogAbsenceBetaEvents(records, "catalog_server_removed"); len(removed) != 0 {
			t.Fatalf("catalog_server_removed in Branch B: %#v", removed)
		}
		if admitted := catalogAbsenceBetaEvents(records, "catalog_server_admitted"); len(admitted) != 0 {
			t.Fatalf("catalog_server_admitted in Branch B: %#v", admitted)
		}
	})

	t.Run("BranchC_admitted_then_empty_success_to_recovery", func(t *testing.T) {
		h := newReloadHarness(t)
		advancingClock(h)
		cfg := refreshConfig(t, reloadTwoServers)
		var stdout, stderr bytes.Buffer
		logger := observe.NewLogger(&stdout, &stderr)
		deps := h.deps()
		deps.Logger = logger
		s0, err := h.runtime.Reload(cfg, deps)
		if err != nil {
			t.Fatalf("initial reload: %v", err)
		}
		revisionS0 := s0.CatalogRevision()
		th := startToolHarness(t, h.runtime, s0, &recordingClient{}, service.ToolSurfaceConfig{
			Model: search.ModelIdentity{Provider: "openai", Model: "embed-1", Dimensions: 4, FormatVersion: "v1"},
		})
		// S0: beta present fresh, no upstream reason, describe ok.
		payload := catalogAbsenceSearch(t, th)
		entry := assertCatalogAbsenceConjunction(t, payload, map[string]any{}, false)
		if entry["tools"] == float64(0) || entry["status"] != string(storage.StatusFresh) {
			t.Fatalf("S0 beta entry = %v; want tools>0 fresh", entry)
		}
		described := th.call(t, catalog.ToolDescribeTool, map[string]any{
			"tool_name": core.PublicName("beta", "write"), "catalog_revision": revisionS0,
		})
		if described.IsError {
			t.Fatalf("S0 describe beta__write errored: %s", canonical(t, structured(t, described)))
		}
		stdout.Reset()
		stderr.Reset()
		metrics := &catalogAbsenceMetrics{}
		refresher := catalogAbsenceRefresher(h, cfg, logger, metrics)

		// S1: empty-list success drops beta (>0->0, fresh).
		h.setDefs("beta")
		runRefreshLifecyclePass(t, refresher, 1)
		s1 := h.runtime.Current()
		revisionS1 := s1.CatalogRevision()
		if revisionS1 == revisionS0 {
			t.Fatal("Branch C revision did not change on empty-list success")
		}
		if err := th.surface.Published(s1); err != nil {
			t.Fatalf("publish S1: %v", err)
		}
		payload = catalogAbsenceSearch(t, th)
		described = th.call(t, catalog.ToolDescribeTool, map[string]any{
			"tool_name": "beta__write", "catalog_revision": revisionS1,
		})
		if !described.IsError {
			t.Fatal("S1 describe beta__write succeeded; want lookup miss")
		}
		lookup := structured(t, described)
		entry = assertCatalogAbsenceConjunction(t, payload, lookup, true)
		if entry["status"] != string(storage.StatusFresh) || entry["reason"] != "" {
			t.Fatalf("S1 beta entry = %v; want fresh with literal empty reason", entry)
		}
		if lookup["miss_segment"] != "beta" {
			t.Fatalf("S1 miss_segment = %v; want beta (%#v)", lookup["miss_segment"], lookup)
		}
		metrics.assertContains(t, [3]string{"beta", "fresh", ""})
		metrics.assertClean(t)
		records := decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
		assertCatalogAbsencePublicationRecords(t, records)
		removed := catalogAbsenceBetaEvents(records, "catalog_server_removed")
		if len(removed) != 1 || removed[0]["tools_before"] != float64(1) || removed[0]["tools_after"] != float64(0) {
			t.Fatalf("S1 catalog_server_removed = %#v; want exactly 1 beta 1->0", removed)
		}
		if removed[0]["previous_generation"] != float64(s0.Generation()) || removed[0]["generation"] != float64(s1.Generation()) || removed[0]["catalog_revision"] != revisionS1 {
			t.Fatalf("S1 removed generations/revision mismatch: %#v (s0 gen %d, s1 gen %d, rev %s)", removed[0], s0.Generation(), s1.Generation(), revisionS1)
		}

		// S2: restore defs, same Runtime refresh re-admits beta.
		h.setDefs("beta", core.ToolDefinition{RawName: "write", Description: "beta write", InputSchema: []byte(`{"type":"object"}`)})
		runRefreshLifecyclePass(t, refresher, 2)
		s2 := h.runtime.Current()
		if s2.CatalogRevision() == revisionS1 {
			t.Fatal("S2 revision did not advance on recovery")
		}
		if err := th.surface.Published(s2); err != nil {
			t.Fatalf("publish S2: %v", err)
		}
		payload = catalogAbsenceSearch(t, th)
		if strings.Contains(strings.Join(searchPayloadReasons(payload), ","), "upstream_unavailable:beta") {
			t.Fatalf("S2 degraded_reasons = %v; want cleared", searchPayloadReasons(payload))
		}
		servers := searchPayloadServers(t, payload)
		betaEntry, present := serverByName(servers, "beta")
		if !present || betaEntry["tools"] == float64(0) || betaEntry["status"] != string(storage.StatusFresh) {
			t.Fatalf("S2 beta entry = %v (present %v); want tools>0 fresh", betaEntry, present)
		}
		metrics.assertContains(t, [3]string{"beta", "fresh", ""})
		metrics.assertClean(t)
		records = decodeRefreshLifecycleRecords(t, stdout.String(), stderr.String())
		assertCatalogAbsencePublicationRecords(t, records)
		admittedEvents := catalogAbsenceBetaEvents(records, "catalog_server_admitted")
		if len(admittedEvents) != 1 || admittedEvents[0]["tools_before"] != float64(0) || admittedEvents[0]["tools_after"] != float64(1) {
			t.Fatalf("S2 catalog_server_admitted = %#v; want exactly 1 beta 0->1", admittedEvents)
		}
		if removed = catalogAbsenceBetaEvents(records, "catalog_server_removed"); len(removed) != 1 {
			t.Fatalf("total catalog_server_removed = %#v; want still exactly 1", removed)
		}
	})
}
