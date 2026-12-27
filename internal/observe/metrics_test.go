package observe

import (
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// exposition renders one instance's exposition. Each Metrics owns its registry,
// so tests never share collector state and can run in any order.
func exposition(t *testing.T, m *Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	m.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	if recorder.Code != 200 {
		t.Fatalf("metrics handler status = %d", recorder.Code)
	}
	return recorder.Body.String()
}

func containsServer(t *testing.T, exp, server string) bool {
	t.Helper()
	return strings.Contains(exp, `server="`+server+`"`)
}

// TestBoundaryServerIDs pins the finite server-label vocabulary: an id that does
// not match the configuration's own server-ID rule is refused and never reaches
// the exposition, while the 32-character boundary is accepted.
func TestBoundaryServerIDs(t *testing.T) {
	refused := []string{"Gamma", "gamma_x", "1gamma", strings.Repeat("a", 33), ""}
	for _, id := range refused {
		m := NewMetrics(nil)
		if m.SetCatalogTools(id, 1) {
			t.Fatalf("expected SetCatalogTools refusal for %q", id)
		}
		if m.RecordRefresh(id, "updated", "") {
			t.Fatalf("expected RecordRefresh refusal for %q", id)
		}
		if id != "" && containsServer(t, exposition(t, m), id) {
			t.Fatalf("%q must not appear in exposition", id)
		}
	}
	// The mirror must accept exactly what the schema accepts, including a
	// trailing hyphen, and stop at the schema's 32-character boundary.
	m := NewMetrics(nil)
	for _, id := range []string{strings.Repeat("a", 32), "gamma--"} {
		if !m.SetCatalogTools(id, 1) {
			t.Fatalf("expected schema-valid id %q to be accepted", id)
		}
		if !containsServer(t, exposition(t, m), id) {
			t.Fatalf("schema-valid id %q missing from exposition", id)
		}
	}
}

// TestCardinalityRefusal pins the R-18 cardinality bound: every server the
// configuration admits stays observable, one beyond the bound is refused, and
// the reserved aggregate label is never counted against it.
func TestCardinalityRefusal(t *testing.T) {
	m := NewMetrics(nil)
	for i := 0; i < maxServers; i++ {
		id := fmt.Sprintf("srv%04d", i)
		if !m.SetCatalogTools(id, i) {
			t.Fatalf("expected id %q to be accepted", id)
		}
	}
	if m.SetCatalogTools("overflow", 1) {
		t.Fatal("expected refusal beyond maxServers")
	}
	if containsServer(t, exposition(t, m), "overflow") {
		t.Fatal("refused id must not appear in exposition")
	}
	if !m.SetReadiness(bridgeServerID, ReadinessReady) {
		t.Fatal("the aggregate label must stay valid at the bound")
	}
}

// TestAggregateLabelAlwaysValid pins that the reserved aggregate label is
// accepted without a configured server, so inbound and aggregate work is always
// countable.
func TestAggregateLabelAlwaysValid(t *testing.T) {
	m := NewMetrics(nil)
	if !m.SetReadiness(bridgeServerID, ReadinessReady) {
		t.Fatal("_bridge must stay valid")
	}
	if !strings.Contains(exposition(t, m), `bridge_readiness{server="_bridge"} 2`) {
		t.Fatal("_bridge readiness missing from exposition")
	}
}

// TestServerIDsSorted pins the reported set: seeded servers plus the reserved
// aggregate label, sorted, which is what the ops surface and logs enumerate.
func TestServerIDsSorted(t *testing.T) {
	got := NewMetrics([]string{"beta", "alpha"}).ServerIDs()
	want := []string{"_bridge", "alpha", "beta"}
	if len(got) != len(want) {
		t.Fatalf("ServerIDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ServerIDs = %v, want %v", got, want)
		}
	}
}

// TestConcurrentRegistration pins that a reload storm registering many servers
// at once neither races nor loses an accepted id.
func TestConcurrentRegistration(t *testing.T) {
	m := NewMetrics(nil)
	var group sync.WaitGroup
	for i := 0; i < 100; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			id := fmt.Sprintf("srv%04d", i)
			if !m.SetCatalogTools(id, i) {
				t.Errorf("expected id %q to be accepted", id)
			}
		}(i)
	}
	group.Wait()
	if len(m.ServerIDs()) != 101 { // 100 servers plus the aggregate label
		t.Fatalf("ServerIDs = %d ids, want 101", len(m.ServerIDs()))
	}
}

// TestRefreshReasonIsALabel pins the plan's catalog-refresh shape (§4.11): the
// finite outcome and reason travel as labels, and an unconfigured server never
// creates a series.
func TestRefreshReasonIsALabel(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.RecordRefresh("alpha", "failed", "upstream_unavailable") {
		t.Fatal("expected a configured server to be recorded")
	}
	exp := exposition(t, m)
	if !strings.Contains(exp, `bridge_catalog_refresh_total{outcome="failed",reason="upstream_unavailable",server="alpha"} 1`) {
		t.Fatalf("refresh label set missing: %s", exp)
	}
	if m.RecordRefresh("Gamma", "updated", "") {
		t.Fatal("expected an id outside the schema rule to be refused")
	}
}

// TestInboundRequestsUseTheAggregateLabel pins the inbound request metric
// (§4.11): inbound work lands on the reserved aggregate label, because a single
// request is not attributable to one upstream server.
func TestInboundRequestsUseTheAggregateLabel(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.RecordRequest("request", "success") {
		t.Fatal("expected the aggregate request count to be recorded")
	}
	exp := exposition(t, m)
	if !strings.Contains(exp, `bridge_requests_total{operation="request",outcome="success",server="_bridge"} 1`) {
		t.Fatalf("inbound request metric missing: %s", exp)
	}
	if m.RecordRequest("", "success") || m.RecordRequest("request", "") {
		t.Fatal("an empty operation or outcome must be refused")
	}

	// list_catalog is a tools/call at the metric seam: it surfaces as
	// tools_call, never as an operation="list_catalog" series, and the
	// method-level metric vocabulary refuses the tool name outright.
	compat := NewMetrics([]string{"alpha"})
	if !compat.RecordRequest("tools_call", "success") {
		t.Fatal("expected tools_call to be recorded for a list_catalog tool call")
	}
	exp = exposition(t, compat)
	if !strings.Contains(exp, `bridge_requests_total{operation="tools_call",outcome="success",server="_bridge"} 1`) {
		t.Fatalf("tools_call aggregate series missing: %s", exp)
	}
	if compat.RecordRequest("list_catalog", "success") {
		t.Fatal("list_catalog must be refused as a metric operation")
	}
	exp = exposition(t, compat)
	if strings.Contains(exp, `operation="list_catalog"`) {
		t.Fatalf("exposition carries a list_catalog series: %s", exp)
	}
	if strings.Contains(exp, `bridge_requests_total{operation="tools_call",outcome="success",server="_bridge"} 1`) != true {
		t.Fatal("refused list_catalog record mutated the tools_call series")
	}
}

// TestCatalogAgeAndReadinessArePerServer pins that both gauges carry the finite
// server label and the readiness vocabulary distinguishes unavailable, degraded
// and ready instead of collapsing them.
func TestCatalogAgeAndReadinessArePerServer(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.SetCatalogAge("alpha", 12.5) {
		t.Fatal("expected a configured server's catalog age to be set")
	}
	if !strings.Contains(exposition(t, m), `bridge_catalog_age_seconds{server="alpha"} 12.5`) {
		t.Fatal("catalog age missing from exposition")
	}
	states := []struct {
		state Readiness
		value int
	}{
		{ReadinessUnavailable, 0},
		{ReadinessDegraded, 1},
		{ReadinessReady, 2},
	}
	for _, testCase := range states {
		if !m.SetReadiness("alpha", testCase.state) {
			t.Fatalf("expected readiness %d to be accepted", testCase.state)
		}
		want := fmt.Sprintf(`bridge_readiness{server="alpha"} %d`, testCase.value)
		if !strings.Contains(exposition(t, m), want) {
			t.Fatalf("exposition missing %q", want)
		}
	}
	if m.SetCatalogAge("Gamma", 1) {
		t.Fatal("expected an id outside the schema rule to be refused")
	}
	if containsServer(t, exposition(t, m), "Gamma") {
		t.Fatal("a refused id must not create a series")
	}
}

// TestPromptMetricsBoundedLabels pins the prompt observability contract
// (R-27/AC-29): the prompt surface contributes exactly the finite prompt
// operations to the inbound request metric plus one unlabelled prompt count,
// and no server id, prompt name, argument or payload value can reach the
// exposition.
func TestPromptMetricsBoundedLabels(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.RecordRequest("prompts_list", "success") || !m.RecordRequest("prompts_get", "failure") {
		t.Fatal("the finite prompt operation vocabulary must be recordable")
	}
	// Every value below is something a caller could try to smuggle into a
	// label: an unknown operation, a public name, a raw upstream name, and the
	// configured server id.
	for _, operation := range []string{"search", "prompts_delete", "p_publicname", "raw-secret-name", "alpha"} {
		if m.RecordRequest(operation, "success") {
			t.Fatalf("out-of-vocabulary operation %q was accepted as a label", operation)
		}
	}
	for _, outcome := range []string{"rejected", "raw-secret-name"} {
		if m.RecordRequest("prompts_list", outcome) {
			t.Fatalf("out-of-vocabulary outcome %q was accepted as a label", outcome)
		}
	}
	if !m.SetCatalogPrompts(0) {
		t.Fatal("an empty published prompt set must be recordable")
	}
	if m.SetCatalogPrompts(-1) {
		t.Fatal("a negative prompt count must be refused")
	}
	if !m.SetCatalogPrompts(2) {
		t.Fatal("a published prompt set must be recordable")
	}

	exp := exposition(t, m)
	for _, want := range []string{
		`bridge_requests_total{operation="prompts_list",outcome="success",server="_bridge"} 1`,
		`bridge_requests_total{operation="prompts_get",outcome="failure",server="_bridge"} 1`,
		`bridge_catalog_prompts 2`,
	} {
		if !strings.Contains(exp, want) {
			t.Fatalf("missing %q in exposition: %s", want, exp)
		}
	}
	if strings.Contains(exp, "bridge_catalog_prompts{") {
		t.Fatalf("the prompt count gauge must carry no labels: %s", exp)
	}
	for _, secret := range []string{"alpha", "p_publicname", "raw-secret-name", "search"} {
		if strings.Contains(exp, secret) {
			t.Fatalf("sensitive value %q reached the exposition: %s", secret, exp)
		}
	}
}
func TestPagingMetricsRegistered(t *testing.T) {
	m := NewMetrics(nil)
	retentionCodes := []string{
		"result_capacity_exceeded",
		"result_aggregate_capacity_exceeded",
		"result_namespace_retired",
		"result_entropy_unavailable",
		"result_epoch_unresolved",
	}
	for _, code := range retentionCodes {
		if !m.RecordRetentionRejection(code) {
			t.Fatalf("registered retention code %q was refused", code)
		}
	}
	if m.RecordRetentionRejection("unbounded-value") {
		t.Fatal("unregistered retention label was accepted")
	}
	m.RecordResultsPaged()
	m.RecordResultPageServed()
	m.RecordRetentionEviction()
	m.RecordLogOperationViolation()

	exp := exposition(t, m)
	for _, code := range retentionCodes {
		if !strings.Contains(exp, `bridge_retention_rejections_total{retention="`+code+`"} 1`) {
			t.Errorf("missing closed retention counter for %q: %s", code, exp)
		}
	}
	for _, name := range []string{
		"bridge_results_paged_total",
		"bridge_result_pages_served_total",
		"bridge_retention_evictions_total",
		"bridge_log_operation_violations_total",
	} {
		if !strings.Contains(exp, name+" 1") || strings.Contains(exp, name+"{") {
			t.Errorf("counter %s must be registered without labels: %s", name, exp)
		}
	}
	if strings.Contains(exp, "unbounded-value") {
		t.Fatalf("unregistered label reached exposition: %s", exp)
	}
}

func TestProjectionMetricsBoundedLabelsAndOutcomes(t *testing.T) {
	m := NewMetrics([]string{"portainer"})
	var nilMetrics *Metrics
	nilMetrics.RecordProjection("portainer", "EndpointList", "applied")

	rows := []struct {
		tool    string
		outcome string
	}{
		{"EndpointList", "applied"}, // default APPLY
		{"EndpointList", "applied"}, // fields APPLY
		{"docker_proxy", "applied"},
		{"EndpointList", "skipped"},
		{"docker_proxy", "skipped"},
		{"EndpointList", "rejected"},
		{"not_allowlisted", "rejected"},
	}
	for _, row := range rows {
		m.RecordProjection("portainer", row.tool, row.outcome)
	}
	m.RecordProjection("bad server", "EndpointList", "applied")
	m.RecordProjection("portainer", "unbounded-tool", "skipped")
	m.RecordProjection("portainer", "EndpointList", "unbounded-outcome")

	exp := exposition(t, m)
	for _, want := range []string{
		`bridge_projection_total{outcome="applied",server="portainer",tool="EndpointList"} 2`,
		`bridge_projection_total{outcome="applied",server="portainer",tool="docker_proxy"} 1`,
		`bridge_projection_total{outcome="skipped",server="portainer",tool="EndpointList"} 1`,
		`bridge_projection_total{outcome="skipped",server="portainer",tool="docker_proxy"} 1`,
		`bridge_projection_total{outcome="rejected",server="portainer",tool="EndpointList"} 1`,
		`bridge_projection_total{outcome="rejected",server="portainer",tool="not_allowlisted"} 1`,
	} {
		if !strings.Contains(exp, want) {
			t.Errorf("missing projection counter sample %q in exposition: %s", want, exp)
		}
	}
	for _, unbounded := range []string{"bad server", "unbounded-tool", "unbounded-outcome"} {
		if strings.Contains(exp, unbounded) {
			t.Errorf("unbounded projection label %q reached exposition: %s", unbounded, exp)
		}
	}
}

func TestSubstitutionCounterHarness(t *testing.T) {
	m := NewMetrics(nil)
	var counter *prometheus.CounterVec = m.structuredContentSubstitutions
	if counter == nil {
		t.Fatal("substitution counter is nil")
	}
	frameKinds := []string{"preview", "terminal", "duplicate"}
	for _, frameKind := range frameKinds {
		if !m.RecordStructuredContentSubstitution(frameKind) {
			t.Errorf("registered frame kind %q was refused", frameKind)
		}
	}
	if m.RecordStructuredContentSubstitution("page") {
		t.Fatal("unregistered frame kind was accepted")
	}
	var nilMetrics *Metrics
	if nilMetrics.RecordStructuredContentSubstitution("preview") {
		t.Fatal("nil metrics accepted a substitution")
	}

	exp := exposition(t, m)
	for _, frameKind := range frameKinds {
		want := `bridge_structured_content_substitutions_total{frame_kind="` + frameKind + `"} 1`
		if !strings.Contains(exp, want) {
			t.Errorf("missing substitution sample %q in exposition: %s", want, exp)
		}
	}
	if strings.Contains(exp, `frame_kind="page"`) || strings.Contains(exp, "omission_reason=") ||
		strings.Count(exp, "bridge_structured_content_substitutions_total{") != 3 {
		t.Fatalf("substitution counter has an unbounded or extra label: %s", exp)
	}
}

func TestAuthorizationDenialsMetricEnum(t *testing.T) {
	m := NewMetrics(nil)
	for _, op := range []string{"call_tool", "describe_tool", "expose_tools", "prompts_get"} {
		if !m.RecordAuthorizationDenial(op, "static") {
			t.Errorf("operation %q refused", op)
		}
	}
	for _, bad := range [][2]string{{"tools_list", "oauth"}, {"call_tool", "bearer"}, {"", "oauth"}, {"call_tool", ""}} {
		if m.RecordAuthorizationDenial(bad[0], bad[1]) {
			t.Errorf("bad labels %v accepted", bad)
		}
	}
	exp := exposition(t, m)
	for _, op := range []string{"call_tool", "describe_tool", "expose_tools", "prompts_get"} {
		want := `bridge_authorization_denials_total{auth_kind="static",operation="` + op + `"} 1`
		if !strings.Contains(exp, want) {
			t.Errorf("missing %q:\n%s", want, exp)
		}
	}
	if strings.Contains(exp, "tools_list") && strings.Contains(exp, "bridge_authorization_denials_total") && strings.Contains(exp, `operation="tools_list"`) {
		t.Fatal("unbounded operation label created")
	}
}

func TestTransitionMetricsExposition(t *testing.T) {
	m := NewMetrics(nil)
	m.RecordTransitionStoreFailure()
	m.RecordTransitionStoreFailure()
	if !m.RecordSessionAdjustment("boost") || !m.RecordSessionAdjustment("demote") {
		t.Fatal("bounded session-adjustment kinds must be accepted")
	}
	if m.RecordSessionAdjustment("bogus") {
		t.Fatal("unbounded session-adjustment kind must be refused")
	}
	if !m.SetTransitionsEntries(7) {
		t.Fatal("non-negative transitions entry gauge must be accepted")
	}
	if m.SetTransitionsEntries(-1) {
		t.Fatal("negative transitions entry gauge must be refused")
	}
	exp := exposition(t, m)
	for _, want := range []string{
		"bridge_transition_store_failures_total 2",
		`bridge_search_session_adjustments_total{kind="boost"} 1`,
		`bridge_search_session_adjustments_total{kind="demote"} 1`,
		"bridge_transitions_entries 7",
	} {
		if !strings.Contains(exp, want) {
			t.Errorf("exposition missing %q:\n%s", want, exp)
		}
	}
	if strings.Contains(exp, "bogus") {
		t.Errorf("unbounded label value leaked into exposition:\n%s", exp)
	}
}

// TestInflightGaugeClosedVocabularyAndRefusal pins R6/AC26+AC29: the leaf-seam
// in-flight gauge adjusts by +/-1 on the closed call_tool operation, unknown
// operations and out-of-bounds server IDs are refused without creating a
// series, and inc/dec pairs return the gauge to zero.
func TestInflightGaugeClosedVocabularyAndRefusal(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.AdjustInflight("alpha", InflightOperationCallTool, 1) {
		t.Fatal("expected valid inflight inc to be accepted")
	}
	if got := counterSeriesSum(t, exposition(t, m), "bridge_inflight_requests", `server="alpha"`, `operation="call_tool"`); got != 1 {
		t.Fatalf("inflight gauge = %v, want 1 after one inc", got)
	}
	if !m.AdjustInflight("alpha", InflightOperationCallTool, -1) {
		t.Fatal("expected valid inflight dec to be accepted")
	}
	if got := counterSeriesSum(t, exposition(t, m), "bridge_inflight_requests", `server="alpha"`, `operation="call_tool"`); got != 0 {
		t.Fatalf("inflight gauge = %v, want 0 after inc/dec pair", got)
	}
	for _, tc := range []struct{ server, operation string }{
		{"alpha", "tools/call"},
		{"alpha", "needs-input"},
		{"Alpha", InflightOperationCallTool},
		{"Unknown_Server", InflightOperationCallTool},
	} {
		refused := NewMetrics([]string{"alpha"})
		if refused.AdjustInflight(tc.server, tc.operation, 1) {
			t.Fatalf("expected inflight refusal for %q/%q", tc.server, tc.operation)
		}
		if got := counterSeriesCount(t, exposition(t, refused), "bridge_inflight_requests"); got != 0 {
			t.Fatalf("refused %q/%q created %v series", tc.server, tc.operation, got)
		}
	}
}

// TestActiveSessionsModeClosedVocabulary pins R6/AC27: the gauge sets the
// authoritative store count per explicit mode, unknown modes and negative
// counts are refused without creating a series.
func TestActiveSessionsModeClosedVocabulary(t *testing.T) {
	m := NewMetrics(nil)
	if !m.SetActiveSessions(SessionModeStateful, 2) {
		t.Fatal("expected stateful set to be accepted")
	}
	if !m.SetActiveSessions(SessionModeStateless, 0) {
		t.Fatal("expected stateless set to be accepted")
	}
	exp := exposition(t, m)
	if got := counterSeriesSum(t, exp, "bridge_active_sessions", `mode="stateful"`); got != 2 {
		t.Fatalf("stateful gauge = %v, want 2", got)
	}
	if got := counterSeriesSum(t, exp, "bridge_active_sessions", `mode="stateless"`); got != 0 {
		t.Fatalf("stateless gauge = %v, want 0", got)
	}
	for _, mode := range []string{"", "state", "Stateful", "statefull"} {
		refused := NewMetrics(nil)
		if refused.SetActiveSessions(mode, 1) {
			t.Fatalf("expected active-sessions refusal for %q", mode)
		}
		if got := counterSeriesCount(t, exposition(t, refused), "bridge_active_sessions"); got != 0 {
			t.Fatalf("unknown mode %q created %v series", mode, got)
		}
	}
	if m.SetActiveSessions(SessionModeStateful, -1) {
		t.Fatal("expected negative count refusal")
	}
}

// TestUpstreamReconnectsNoProducerAndRefusal pins R6/AC28: the reconnect
// family is registered but the closed dedicated runtime has no producer, so
// exposition carries zero fabricated series; the recorder refuses unknown
// reasons without creating series and accepts only the closed 4-set.
func TestUpstreamReconnectsNoProducerAndRefusal(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	exp := exposition(t, m)
	if got := counterSeriesCount(t, exp, "bridge_upstream_reconnects_total"); got != 0 {
		t.Fatalf("reconnect family carries %v fabricated series without a producer", got)
	}
	if m.RecordUpstreamReconnect("alpha", "session_lost") {
		t.Fatal("expected unknown reason refusal")
	}
	if m.RecordUpstreamReconnect("Unknown_Server", UpstreamReconnectReasonEOF) {
		t.Fatal("expected unknown server refusal")
	}
	if got := counterSeriesCount(t, exposition(t, m), "bridge_upstream_reconnects_total"); got != 0 {
		t.Fatalf("refusals created %v series", got)
	}
	for _, reason := range []string{
		UpstreamReconnectReasonEOF, UpstreamReconnectReasonTimeout,
		UpstreamReconnectReasonProtocolReset, UpstreamReconnectReasonSessionExpir,
	} {
		if !m.RecordUpstreamReconnect("alpha", reason) {
			t.Fatalf("expected closed reason %q accepted on explicit call", reason)
		}
	}
}

// counterSeriesCount counts exposition series lines of one family prefix.
func counterSeriesCount(t *testing.T, exp, prefix string) int {
	t.Helper()
	count := 0
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix+"{") {
			count++
		}
	}
	return count
}

// counterSeriesSum sums the values of one family's series lines whose labels
// all appear in the line.
func counterSeriesSum(t *testing.T, exp, prefix string, labels ...string) float64 {
	t.Helper()
	sum := 0.0
	for _, line := range strings.Split(exp, "\n") {
		if !strings.HasPrefix(line, prefix+"{") {
			continue
		}
		matched := true
		for _, label := range labels {
			if !strings.Contains(line, label) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("unexpected series line %q", line)
		}
		value, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			t.Fatalf("parse %q: %v", line, err)
		}
		sum += value
	}
	return sum
}

// TestRequestDurationHistogramExpositionAndBuckets pins R1/AC1-AC2+AC5: the
// histogram exports the exact ticket bucket bounds, the server label is the
// truthful attribution, and the operation/outcome labels stay in the existing
// closed vocabularies.
func TestRequestDurationHistogramExpositionAndBuckets(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	if !m.RecordRequestDuration("alpha", "tools_call", "success", 0.3) {
		t.Fatal("expected valid observation accepted")
	}
	exp := exposition(t, m)
	for _, bound := range []string{"0.005", "0.01", "0.025", "0.05", "0.1", "0.25", "0.5", "1", "2.5", "5", "10", "30", "60"} {
		if !strings.Contains(exp, `bridge_request_duration_seconds_bucket{operation="tools_call",outcome="success",server="alpha",le="`+bound+`"}`) {
			t.Errorf("exposition missing bucket le=%q:\n%s", bound, exp)
		}
	}
	if got := counterSeriesSum(t, exp, "bridge_request_duration_seconds_sum", `server="alpha"`); got != 0.3 {
		t.Fatalf("sum = %v, want 0.3", got)
	}
	if got := counterSeriesSum(t, exp, "bridge_request_duration_seconds_count", `server="alpha"`); got != 1 {
		t.Fatalf("count = %v, want 1", got)
	}
	// The aggregate server label is valid for unattributable producers.
	if !m.RecordRequestDuration(BridgeServerID, "initialize", "failure", 0.02) {
		t.Fatal("expected aggregate server observation accepted")
	}
	if got := counterSeriesSum(t, exposition(t, m), "bridge_request_duration_seconds_count", `server="_bridge"`, `outcome="failure"`); got != 1 {
		t.Fatalf("aggregate series count = %v, want 1", got)
	}
}

// TestRequestDurationRefusal pins R1/AC4: out-of-vocabulary operation or
// outcome and out-of-bounds server IDs are refused without creating a series.
func TestRequestDurationRefusal(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	for _, tc := range []struct{ server, operation, outcome string }{
		{"alpha", "list_catalog", "success"},
		{"alpha", "tools_call", "ok"},
		{"Beta", "tools_call", "success"},
		{"", "tools_call", "success"},
	} {
		if m.RecordRequestDuration(tc.server, tc.operation, tc.outcome, 0.1) {
			t.Fatalf("expected refusal for %q/%q/%q", tc.server, tc.operation, tc.outcome)
		}
	}
	if got := counterSeriesCount(t, exposition(t, m), "bridge_request_duration_seconds_bucket"); got != 0 {
		t.Fatalf("refusals must not create series; buckets=%d", got)
	}
}

// TestSearchDurationBucketsAndModeRefusal pins R2/AC6+AC10: the search
// histogram exports the exact ticket buckets per closed mode, and an unknown
// classification is refused.
func TestSearchDurationBucketsAndModeRefusal(t *testing.T) {
	m := NewMetrics(nil)
	for _, mode := range []string{SearchModeHybrid, SearchModeBM25Fallback, SearchModeCacheHit} {
		if !m.RecordSearchDuration(mode, 0.4) {
			t.Fatalf("expected mode %q accepted", mode)
		}
	}
	exp := exposition(t, m)
	for _, mode := range []string{SearchModeHybrid, SearchModeBM25Fallback, SearchModeCacheHit} {
		for _, bound := range []string{"0.001", "0.005", "0.01", "0.025", "0.05", "0.1", "0.25", "0.5", "1", "2.5"} {
			if !strings.Contains(exp, `bridge_search_duration_seconds_bucket{mode="`+mode+`",le="`+bound+`"}`) {
				t.Errorf("mode %q missing bucket le=%q", mode, bound)
			}
		}
		if got := searchDurationCount(t, exp, mode); got != 1 {
			t.Errorf("mode %q count = %v, want 1", mode, got)
		}
	}
	for _, mode := range []string{"", "hybrid_partial", "keyword", "cached"} {
		if m.RecordSearchDuration(mode, 0.1) {
			t.Fatalf("expected unknown mode %q refusal", mode)
		}
	}
}

// searchDurationCount reads the _count series of one mode.
func searchDurationCount(t *testing.T, exp, mode string) float64 {
	t.Helper()
	return counterSeriesSum(t, exp, "bridge_search_duration_seconds_count", `mode="`+mode+`"`)
}

// TestSearchDurationNoSeriesOnRefusal pins R2/R10: a refused mode creates no
// series at all.
func TestSearchDurationNoSeriesOnRefusal(t *testing.T) {
	m := NewMetrics(nil)
	if m.RecordSearchDuration("keyword", 0.1) {
		t.Fatal("expected unknown mode refusal")
	}
	if got := counterSeriesCount(t, exposition(t, m), "bridge_search_duration_seconds_bucket"); got != 0 {
		t.Fatalf("refusal created %v series", got)
	}
}

// TestErrorsTotalClosedVocabularyAndRefusal pins R4/AC15-AC16+AC19: valid
// tuples create series with the exact closed stage/reason strings, unknown
// values and out-of-bounds servers are refused without creating a series, and
// the aggregate server stays valid.
func TestErrorsTotalClosedVocabularyAndRefusal(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	for _, tc := range [][2]string{
		{ErrorStageAuth, ErrorReasonNone},
		{ErrorStageSession, ErrorReasonNone},
		{ErrorStageAdmission, ErrorReasonAdmissionFailed},
		{ErrorStageSchemaValidation, ErrorReasonInvalidConfiguration},
		{ErrorStageStorage, "result_capacity_exceeded"},
	} {
		if !m.RecordError("alpha", tc[0], tc[1]) {
			t.Fatalf("expected %v accepted", tc)
		}
	}
	if !m.RecordError(BridgeServerID, ErrorStageUpstreamTransport, ErrorReasonNone) {
		t.Fatal("expected aggregate server accepted")
	}
	exp := exposition(t, m)
	if got := counterSeriesCount(t, exp, "bridge_errors_total"); got != 6 {
		t.Fatalf("errors series = %d, want 6", got)
	}
	if !strings.Contains(exp, `bridge_errors_total{reason="none",server="alpha",stage="auth"}`) {
		t.Errorf("exposition missing auth/none tuple:\n%s", exp)
	}
	for _, tc := range [][2]string{
		{"handshake", ErrorReasonNone},
		{ErrorStageAuth, "jwt_bad"},
		{"_unknown", ErrorReasonNone},
		{"", ErrorReasonNone},
	} {
		if m.RecordError("alpha", tc[0], tc[1]) {
			t.Fatalf("expected refusal for %v", tc)
		}
	}
	if got := counterSeriesCount(t, exposition(t, m), "bridge_errors_total"); got != 6 {
		t.Fatalf("refusals must not create new series; series=%d", got)
	}
}

// errorSeriesCount counts bridge_errors_total series lines.
func errorSeriesCount(t *testing.T, exp string) int {
	t.Helper()
	return counterSeriesCount(t, exp, "bridge_errors_total")
}

// TestAuthRejectionsClosedVocabularyAndRefusal pins R5/AC21+AC24: the closed
// 6-set records, unknown reasons are refused without creating a series.
func TestAuthRejectionsClosedVocabularyAndRefusal(t *testing.T) {
	m := NewMetrics(nil)
	for _, reason := range []string{
		AuthRejectionReasonMissingToken, AuthRejectionReasonJWTExpired,
		AuthRejectionReasonJWTInvalid, AuthRejectionReasonScopeDenied,
		AuthRejectionReasonUnknownSession, AuthRejectionReasonHostOriginRejected,
	} {
		if !m.RecordAuthRejection(reason) {
			t.Fatalf("expected reason %q accepted", reason)
		}
	}
	for _, reason := range []string{"", "bad_password", "static_invalid"} {
		if m.RecordAuthRejection(reason) {
			t.Fatalf("expected unknown reason %q refusal", reason)
		}
	}
	exp := exposition(t, m)
	for _, reason := range []string{
		AuthRejectionReasonMissingToken, AuthRejectionReasonJWTExpired,
		AuthRejectionReasonJWTInvalid, AuthRejectionReasonScopeDenied,
		AuthRejectionReasonUnknownSession, AuthRejectionReasonHostOriginRejected,
	} {
		if got := counterSeriesSum(t, exp, "bridge_auth_rejections_total", `reason="`+reason+`"`); got != 1 {
			t.Errorf("reason %q series = %v, want 1", reason, got)
		}
	}
	if strings.Contains(exp, `reason="bad_password"`) {
		t.Errorf("unknown reason leaked into exposition:\n%s", exp)
	}
}

// TestAuthRejectionClassificationTable pins the complete deterministic AD3
// live-input mapping: each classified input maps to exactly one closed reason,
// the bare static_invalid input is intentionally unclassifiable, and excluded
// inputs record no series.
func TestAuthRejectionClassificationTable(t *testing.T) {
	for _, tc := range []struct{ input, reason string }{
		{"credentials_missing", AuthRejectionReasonMissingToken},
		{"jwt_expired", AuthRejectionReasonJWTExpired},
		{"bearer_malformed", AuthRejectionReasonJWTInvalid},
		{"jwt_malformed", AuthRejectionReasonJWTInvalid},
		{"jwt_signature_invalid", AuthRejectionReasonJWTInvalid},
		{"jwt_not_yet_valid", AuthRejectionReasonJWTInvalid},
		{"jwt_issuer_invalid", AuthRejectionReasonJWTInvalid},
		{"jwt_audience_invalid", AuthRejectionReasonJWTInvalid},
		{"jwt_invalid_other", AuthRejectionReasonJWTInvalid},
		{"scope_insufficient", AuthRejectionReasonScopeDenied},
		{"session_absent", AuthRejectionReasonUnknownSession},
		{"session_fingerprint_mismatch", AuthRejectionReasonUnknownSession},
		{"session_header_missing", AuthRejectionReasonUnknownSession},
		{"host_rejected", AuthRejectionReasonHostOriginRejected},
		{"origin_rejected", AuthRejectionReasonHostOriginRejected},
		{"host_denied", AuthRejectionReasonHostOriginRejected},
		{"origin_denied", AuthRejectionReasonHostOriginRejected},
	} {
		reason, ok := ClassifyAuthRejection(tc.input)
		if !ok || reason != tc.reason {
			t.Errorf("ClassifyAuthRejection(%q) = %q,%v; want %q,true", tc.input, reason, ok, tc.reason)
		}
	}
	for _, input := range []string{
		"static_invalid", "jwt_key_unavailable", "auth_mode_unavailable", "none",
		"request_too_large", "session_capacity", "route_not_found",
		"protocol_rejected", "upstream_transport_failed", "upstream_auth_failed",
		"tool_error", "unavailable", "totally_unknown",
	} {
		if reason, ok := ClassifyAuthRejection(input); ok {
			t.Errorf("input %q must be excluded, got %q", input, reason)
		}
	}
}

// TestSessionEventsClosedVocabularyAndRefusal pins R5/AC22+AC24: the closed
// event set records (evicted retained in vocabulary, produced nowhere), and
// unknown events are refused without creating a series.
func TestSessionEventsClosedVocabularyAndRefusal(t *testing.T) {
	m := NewMetrics(nil)
	for _, event := range []string{
		SessionEventCreated, SessionEventRehydrated, SessionEventExpired,
		SessionEventRejected, SessionEventEvicted,
	} {
		if !m.RecordSessionEvent(event) {
			t.Fatalf("expected event %q accepted", event)
		}
	}
	for _, event := range []string{"", "evicted_other", "created "} {
		if m.RecordSessionEvent(event) {
			t.Fatalf("expected unknown event %q refusal", event)
		}
	}
	exp := exposition(t, m)
	for _, event := range []string{
		SessionEventCreated, SessionEventRehydrated, SessionEventExpired,
		SessionEventRejected, SessionEventEvicted,
	} {
		if got := counterSeriesSum(t, exp, "bridge_session_events_total", `event="`+event+`"`); got != 1 {
			t.Errorf("event %q series = %v, want 1", event, got)
		}
	}
	if strings.Contains(exp, `event="evicted_other"`) {
		t.Errorf("unknown event leaked into exposition:\n%s", exp)
	}
}

// TestEmbeddingRequestsClosedVocabulary pins R8/AC36+AC40:
// bridge_embedding_requests_total accepts only the closed
// document|query kind and success|failure|cache_hit outcome sets over the
// bounded server set (aggregate always valid); anything else is refused and
// creates no series.
func TestEmbeddingRequestsClosedVocabulary(t *testing.T) {
	refusals := []struct {
		server, kind, outcome string
	}{
		{"alpha", "doc", "success"},
		{"alpha", "document", "ok"},
		{"alpha", "query", "cache-hit"},
		{"alpha", "query", ""},
		{"gamma_x", "document", "success"},
	}
	for _, refusal := range refusals {
		m := NewMetrics([]string{"alpha"})
		if m.RecordEmbeddingRequest(refusal.server, refusal.kind, refusal.outcome) {
			t.Fatalf("expected refusal for %v", refusal)
		}
		if strings.Contains(exposition(t, m), "bridge_embedding_requests_total{") {
			t.Fatalf("refused labels created a series: %v", refusal)
		}
	}
	m := NewMetrics([]string{"alpha"})
	accepted := [][3]string{
		{"alpha", EmbeddingKindDocument, EmbeddingOutcomeSuccess},
		{bridgeServerID, EmbeddingKindDocument, EmbeddingOutcomeFailure},
		{bridgeServerID, EmbeddingKindQuery, EmbeddingOutcomeCacheHit},
	}
	for _, labels := range accepted {
		if !m.RecordEmbeddingRequest(labels[0], labels[1], labels[2]) {
			t.Fatalf("expected acceptance for %v", labels)
		}
	}
	exp := exposition(t, m)
	for _, want := range []string{
		`bridge_embedding_requests_total{kind="document",outcome="success",server="alpha"} 1`,
		`bridge_embedding_requests_total{kind="document",outcome="failure",server="_bridge"} 1`,
		`bridge_embedding_requests_total{kind="query",outcome="cache_hit",server="_bridge"} 1`,
	} {
		if !strings.Contains(exp, want) {
			t.Fatalf("exposition missing %q in:\n%s", want, exp)
		}
	}
}

// TestEmbeddingCoverageRatioBounds pins R8/AC37+AC40: the coverage gauge only
// accepts bounded-server values inside [0,1]; out-of-range or out-of-set
// values are refused and create no series.
func TestEmbeddingCoverageRatioBounds(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	for _, bad := range []struct {
		server string
		ratio  float64
	}{
		{"alpha", -0.01}, {"alpha", 1.01}, {"gamma_x", 0.5},
	} {
		if m.SetEmbeddingCoverage(bad.server, bad.ratio) {
			t.Fatalf("expected refusal for %v", bad)
		}
	}
	if strings.Contains(exposition(t, m), "bridge_embedding_coverage_ratio{") {
		t.Fatal("out-of-range coverage value created a series")
	}
	if !m.SetEmbeddingCoverage(bridgeServerID, 1) {
		t.Fatal("aggregate server must be valid")
	}
	if !m.SetEmbeddingCoverage("alpha", 0) {
		t.Fatal("0 is inside the closed coverage interval")
	}
	if !m.SetEmbeddingCoverage("alpha", 0.5) {
		t.Fatal("expected in-range value to be accepted")
	}
	exp := exposition(t, m)
	for _, want := range []string{
		`bridge_embedding_coverage_ratio{server="alpha"} 0.5`,
		`bridge_embedding_coverage_ratio{server="_bridge"} 1`,
	} {
		if !strings.Contains(exp, want) {
			t.Fatalf("exposition missing %q in:\n%s", want, exp)
		}
	}
}

// TestSnapshotWriteMetricsOutcomeVocabulary pins the closed outcome vocabulary
// of the catalog snapshot write counter (R9/AC42): only success|failure create
// series, an unknown outcome is refused without creating a series, and neither
// family carries a path, server, or free-text label (AC45).
func TestSnapshotWriteMetricsOutcomeVocabulary(t *testing.T) {
	m := NewMetrics(nil)
	if m.RecordSnapshotWrite("partial", 10) {
		t.Fatal("expected unknown outcome refusal")
	}
	if m.RecordSnapshotWrite("", 10) {
		t.Fatal("expected empty outcome refusal")
	}
	exp := exposition(t, m)
	if strings.Contains(exp, "bridge_storage_snapshot_writes_total{") || strings.Contains(exp, "bridge_storage_snapshot_bytes\n") {
		t.Fatal("refused outcomes must not create a series")
	}
	if !m.RecordSnapshotWrite(SnapshotOutcomeSuccess, 42) {
		t.Fatal("expected success outcome to be accepted")
	}
	if !m.RecordSnapshotWrite(SnapshotOutcomeFailure, 0) {
		t.Fatal("expected failure outcome to be accepted")
	}
	exp = exposition(t, m)
	for _, want := range []string{
		`bridge_storage_snapshot_writes_total{outcome="success"} 1`,
		`bridge_storage_snapshot_writes_total{outcome="failure"} 1`,
		`bridge_storage_snapshot_bytes 42`,
	} {
		if !strings.Contains(exp, want) {
			t.Fatalf("exposition missing %q in:\n%s", want, exp)
		}
	}
	for _, forbidden := range []string{`outcome="success",`, `server=`, `path=`} {
		if strings.Contains(exp, "bridge_storage_snapshot_writes_total{"+forbidden) {
			t.Fatalf("snapshot write counter must carry only the outcome label (AC45): %q", forbidden)
		}
	}
	if strings.Contains(exp, "bridge_storage_snapshot_bytes{") {
		t.Fatal("snapshot bytes gauge must carry no labels (AC45)")
	}
}

// TestSnapshotWriteMetricsFailureLeavesBytes pins that a returned-error write
// never moves the bytes gauge (AC43) and a nil-safe recorder refuses quietly.
func TestSnapshotWriteMetricsFailureLeavesBytes(t *testing.T) {
	var nilMetrics *Metrics
	if nilMetrics.RecordSnapshotWrite(SnapshotOutcomeSuccess, 1) {
		t.Fatal("nil recorder must refuse, not panic")
	}
	m := NewMetrics(nil)
	if !m.RecordSnapshotWrite(SnapshotOutcomeSuccess, 42) {
		t.Fatal("expected success accepted")
	}
	if !m.RecordSnapshotWrite(SnapshotOutcomeFailure, 5) {
		t.Fatal("expected failure accepted")
	}
	if m.RecordSnapshotWrite(SnapshotOutcomeFailure, -1) {
		t.Fatal("expected negative size refusal")
	}
	exp := exposition(t, m)
	if !strings.Contains(exp, `bridge_storage_snapshot_bytes 42`) {
		t.Fatalf("failure must leave bytes gauge unchanged in:\n%s", exp)
	}
	if strings.Contains(exp, `bridge_storage_snapshot_writes_total{outcome="failure"} 2`) {
		t.Fatalf("refused negative-size write must not increment in:\n%s", exp)
	}
}

// TestT11IntegrationExpositionFamilies is the stage-verification exposition
// proof: after one legitimate bounded sample per family, the Handler scrape
// exposes every observable family from T2-T10, while the blocked T8 catalog
// gauge (AC31-35, blocked on #74) and any fabricated reconnect series stay out
// of the exposition entirely.
func TestT11IntegrationExpositionFamilies(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	must := func(ok bool, what string) {
		t.Helper()
		if !ok {
			t.Fatalf("expected %s accepted", what)
		}
	}
	must(m.SetCatalogPrompts(1), "catalog prompts gauge")      // pre-existing T10 prerequisite family
	must(m.SetCatalogTools("alpha", 2), "catalog tools gauge") // pre-existing prerequisite family
	must(m.SetCatalogAge("alpha", 3), "catalog age gauge")
	must(m.RecordRefresh("alpha", "updated", "none"), "refresh counter")
	must(m.RecordReload("success", "none"), "reload counter")
	must(m.SetReadiness("alpha", ReadinessReady), "readiness gauge")
	must(m.RecordRequestDuration("alpha", "tools_call", "success", 0.3), "request histogram")                    // T3
	must(m.RecordSearchDuration(SearchModeHybrid, 0.4), "search histogram")                                      // T4
	must(m.RecordError("alpha", ErrorStageUpstreamTransport, ErrorReasonNone), "error counter")                  // T5
	must(m.RecordAuthRejection(AuthRejectionReasonMissingToken), "auth rejection counter")                       // T6
	must(m.RecordSessionEvent(SessionEventCreated), "session event counter")                                     // T6
	must(m.AdjustInflight("alpha", InflightOperationCallTool, 1), "inflight gauge")                              // T7
	must(m.SetActiveSessions(SessionModeStateful, 1), "active sessions gauge")                                   // T7
	must(m.RecordEmbeddingRequest("alpha", EmbeddingKindDocument, EmbeddingOutcomeSuccess), "embedding counter") // T9
	must(m.SetEmbeddingCoverage("alpha", 0.5), "embedding coverage gauge")                                       // T9
	must(m.RecordSnapshotWrite(SnapshotOutcomeSuccess, 42), "snapshot counter")                                  // T10
	m.RecordTransitionStoreFailure()                                                                             // T10 prerequisite family
	exp := exposition(t, m)
	for _, family := range []string{
		"go_goroutines",                        // T2/AC11 Go collector
		"go_gc_duration_seconds",               // T2/AC11 Go collector
		"process_open_fds",                     // T2/AC11 process collector
		"process_resident_memory_bytes",        // T2/AC11 process collector
		"bridge_request_duration_seconds",      // T3
		"bridge_search_duration_seconds",       // T4
		"bridge_errors_total",                  // T5
		"bridge_auth_rejections_total",         // T6
		"bridge_session_events_total",          // T6
		"bridge_inflight_requests",             // T7
		"bridge_active_sessions",               // T7
		"bridge_embedding_requests_total",      // T9
		"bridge_embedding_coverage_ratio",      // T9
		"bridge_storage_snapshot_writes_total", // T10
		"bridge_storage_snapshot_bytes",        // T10
	} {
		if !strings.Contains(exp, "# HELP "+family+" ") {
			t.Errorf("exposition missing family %q", family)
		}
	}
	// T7/AC28: the reconnect family is registered with a refusal-guarded seam
	// but has no producer this revision, so it must expose zero series.
	if got := counterSeriesCount(t, exp, "bridge_upstream_reconnects_total"); got != 0 {
		t.Fatalf("reconnect family carries %v fabricated series without a producer", got)
	}
	// T8/AC31: the catalog-resources gauge is blocked on #74 and must not be
	// registered or fabricated in any form.
	if strings.Contains(exp, "bridge_catalog_resources") {
		t.Fatalf("blocked T8 gauge must not appear in exposition:\n%s", exp)
	}
}
