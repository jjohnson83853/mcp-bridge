package observe

import (
	"fmt"
	"net/http/httptest"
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
