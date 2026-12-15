package observe

import (
	"net/http"
	"regexp"
	"sort"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// serverIDPattern mirrors the config schema's server-ID rule locally:
// lowercase letter start, then lowercase letters/digits/hyphens, 32 chars max.
var serverIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// maxServers bounds the label-cardinality the metrics surface will accept. It
// mirrors the configuration's own admission bound (internal/config rejects a
// document with more than 1024 servers), so every admitted server stays
// observable while a reload storm can never grow the series without bound
// (R-18). The reserved aggregate label is not counted against it.
const maxServers = 1024

// bridgeServerID is the permanently valid aggregate label.
const bridgeServerID = "_bridge"

// reloadOutcomes and reloadReasons bound the reload counter's labels to the
// finite vocabulary the catalog loop reports, so a rejected document's text can
// never become a series.
var (
	reloadOutcomes = map[string]bool{"success": true, "rejected": true}
	reloadReasons  = map[string]bool{"none": true, "invalid_configuration": true, "admission_failed": true}
)
var retentionCodes = map[string]struct{}{
	"result_capacity_exceeded":           {},
	"result_aggregate_capacity_exceeded": {},
	"result_namespace_retired":           {},
	"result_entropy_unavailable":         {},
	"result_epoch_unresolved":            {},
}

var resultReuseOutcomes = map[string]struct{}{"hit": {}, "miss": {}}

var structuredContentFrameKinds = map[string]struct{}{
	"preview": {}, "terminal": {}, "duplicate": {},
}

// requestOperations and requestOutcomes bound inbound metric labels to their
// finite vocabularies, so unrecognized values cannot create metric series.
var (
	requestOperations = map[string]struct{}{
		"request":        {},
		"initialize":     {},
		"initialized":    {},
		"tools_list":     {},
		"tools_call":     {},
		"resources_list": {},
		"resources_read": {},
		"ping":           {},
		"prompts_list":   {},
		"prompts_get":    {},
		"sse_stream":     {},
	}
	requestOutcomes = map[string]bool{"success": true, "failure": true}
)

type serverSet struct {
	mu       sync.RWMutex
	accepted map[string]bool
	// count is the number of configured server ids accepted so far.
	count int
}

func newServerSet(seed []string) *serverSet {
	set := &serverSet{accepted: make(map[string]bool)}
	set.accepted[bridgeServerID] = true
	for _, id := range seed {
		set.valid(id)
	}
	return set
}

// valid reports whether id is accepted, registering it lazily if it fits the
// ID rule and the cardinality bound. Concurrency-safe; no lock across calls.
func (s *serverSet) valid(id string) bool {
	if id == bridgeServerID {
		return true
	}
	if !serverIDPattern.MatchString(id) {
		return false
	}
	s.mu.RLock()
	if s.accepted[id] {
		s.mu.RUnlock()
		return true
	}
	s.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.accepted[id] { // re-check under write lock
		return true
	}
	if s.count >= maxServers {
		return false
	}
	s.accepted[id] = true
	s.count++
	return true
}

// ids returns the accepted set sorted.
func (s *serverSet) ids() []string {
	s.mu.RLock()
	out := make([]string, 0, len(s.accepted))
	for id := range s.accepted {
		out = append(out, id)
	}
	s.mu.RUnlock()
	sort.Strings(out)
	return out
}

// Readiness is the finite readiness vocabulary of plan §4.11: the gauge's value
// is derived from this state, so an unready server is distinguishable from a
// degraded one instead of collapsing both to zero.
type Readiness int

const (
	// ReadinessUnavailable is a server with no usable catalog or no connection.
	ReadinessUnavailable Readiness = iota
	// ReadinessDegraded is a server whose catalog is usable but not complete
	// and fresh.
	ReadinessDegraded
	// ReadinessReady is a server with a complete, fresh, trusted catalog.
	ReadinessReady
)

type Metrics struct {
	servers  *serverSet
	registry *prometheus.Registry

	requestsTotal  *prometheus.CounterVec
	catalogTools   *prometheus.GaugeVec
	catalogPrompts prometheus.Gauge
	catalogAge     *prometheus.GaugeVec
	refreshTotal   *prometheus.CounterVec
	reloadTotal    *prometheus.CounterVec
	readiness      *prometheus.GaugeVec

	retentionRejections            *prometheus.CounterVec
	projectionTotal                *prometheus.CounterVec
	resultsPaged                   prometheus.Counter
	resultPagesServed              prometheus.Counter
	retentionEvictions             prometheus.Counter
	logOperationViolations         prometheus.Counter
	resultReuseTotal               *prometheus.CounterVec
	structuredContentSubstitutions *prometheus.CounterVec
	smallResultsRetained           prometheus.Counter
	authorizationDenialsTotal      *prometheus.CounterVec
	transitionStoreFailures        prometheus.Counter
	searchSessionAdjustments       *prometheus.CounterVec
	transitionsEntries             prometheus.Gauge
}

// Authorization denial operations (target-policy refusals only, AC16).
const (
	AuthorizationOperationCallTool     = "call_tool"
	AuthorizationOperationDescribeTool = "describe_tool"
	AuthorizationOperationExposeTools  = "expose_tools"
	AuthorizationOperationPromptsGet   = "prompts_get"
)

// Authorization auth kinds (AC16).
const (
	AuthorizationAuthKindOAuth  = "oauth"
	AuthorizationAuthKindStatic = "static"
	AuthorizationAuthKindNone   = "none"
)

var authorizationDenialOperations = map[string]struct{}{
	AuthorizationOperationCallTool: {}, AuthorizationOperationDescribeTool: {},
	AuthorizationOperationExposeTools: {}, AuthorizationOperationPromptsGet: {},
}

func validAuthorizationDenialLabels(operation, authKind string) bool {
	if _, ok := authorizationDenialOperations[operation]; !ok {
		return false
	}
	return validAuthKind(authKind)
}

// NewMetrics builds the bridge's metric surface. The collectors live in a
// registry private to this instance, so a process with several bridges (tests,
// an embedded operator) never conflicts on a shared default registry.
func NewMetrics(serverIDs []string) *Metrics {
	m := &Metrics{
		servers:  newServerSet(serverIDs),
		registry: prometheus.NewRegistry(),
		requestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_requests_total",
			Help: "Inbound bridge requests by server, operation, and outcome.",
		}, []string{"server", "operation", "outcome"}),
		catalogTools: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_catalog_tools",
			Help: "Accepted tool count of each server's current catalog.",
		}, []string{"server"}),
		catalogPrompts: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bridge_catalog_prompts",
			Help: "Prompt definitions currently published to inbound clients, across all configured servers.",
		}),
		catalogAge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_catalog_age_seconds",
			Help: "Seconds since the server's complete catalog was last refreshed.",
		}, []string{"server"}),
		refreshTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_catalog_refresh_total",
			Help: "Catalog refresh attempts by server, outcome, and reason.",
		}, []string{"server", "outcome", "reason"}),
		reloadTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_config_reload_total",
			Help: "Configuration reload attempts by outcome and reason.",
		}, []string{"outcome", "reason"}),
		readiness: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_readiness",
			Help: "Readiness by server: 0 unavailable, 1 degraded, 2 ready.",
		}, []string{"server"}),
		retentionRejections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_retention_rejections_total",
			Help: "Retained results rejected by their bounded retention reason.",
		}, []string{"retention"}),
		projectionTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_projection_total",
			Help: "Tool projection decisions by server, tool class, and outcome.",
		}, []string{"server", "tool", "outcome"}),
		resultReuseTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_result_reuse_total",
			Help: "Retained tool results reused by identity lookup outcome.",
		}, []string{"outcome"}),
		structuredContentSubstitutions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_structured_content_substitutions_total",
			Help: "Bounded structured-content substitutions by frame kind.",
		}, []string{"frame_kind"}),
		resultsPaged: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_results_paged_total",
			Help: "Results retained and delivered using paging.",
		}),
		resultPagesServed: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_result_pages_served_total",
			Help: "Retained result pages served.",
		}),
		smallResultsRetained: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_small_results_retained_total",
			Help: "Under-ceiling tool results successfully retained.",
		}),
		retentionEvictions: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_retention_evictions_total",
			Help: "Retained result entries evicted to enforce configured bounds.",
		}),
		logOperationViolations: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_log_operation_violations_total",
			Help: "Log records rejected for unregistered operation or event values.",
		}),
		authorizationDenialsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_authorization_denials_total",
			Help: "Target-policy authorization refusals by operation and auth kind.",
		}, []string{"operation", "auth_kind"}),
		transitionStoreFailures: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "bridge_transition_store_failures_total",
			Help: "Transition store read, write, or unusable-file failures (absent-file cold starts excluded).",
		}),
		searchSessionAdjustments: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_search_session_adjustments_total",
			Help: "Search invocations in which at least one returned entry was session-boosted or demoted, by kind.",
		}, []string{"kind"}),
		transitionsEntries: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bridge_transitions_entries",
			Help: "Current stored transition entry count.",
		}),
	}
	m.registry.MustRegister(
		m.requestsTotal,
		m.catalogTools,
		m.catalogPrompts,
		m.catalogAge,
		m.refreshTotal,
		m.reloadTotal,
		m.readiness,
		m.retentionRejections,
		m.projectionTotal,
		m.resultsPaged,
		m.resultPagesServed,
		m.retentionEvictions,
		m.logOperationViolations,
		m.resultReuseTotal,
		m.structuredContentSubstitutions,
		m.smallResultsRetained,
		m.authorizationDenialsTotal,
		m.transitionStoreFailures,
		m.searchSessionAdjustments,
		m.transitionsEntries,
	)
	return m
}

// Handler serves this instance's Prometheus exposition for the ops listener.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) ServerIDs() []string {
	return m.servers.ids()
}

// RecordRequest counts one inbound bridge request. The aggregate label is fixed
// (inbound work is never attributable to a single configured server) and both
// labels are validated against the finite vocabularies above, so an
// out-of-vocabulary caller is refused instead of creating a series.
func (m *Metrics) RecordRequest(operation, outcome string) bool {
	if _, ok := requestOperations[operation]; !ok || !requestOutcomes[outcome] {
		return false
	}
	m.requestsTotal.WithLabelValues(bridgeServerID, operation, outcome).Inc()
	return true
}

// SetCatalogPrompts publishes the number of prompt definitions the inbound
// surface currently serves. The gauge carries no labels at all, so neither a
// server id nor a prompt name can enter this signal (R-27/AC-29).
func (m *Metrics) SetCatalogPrompts(prompts int) bool {
	if prompts < 0 {
		return false
	}
	m.catalogPrompts.Set(float64(prompts))
	return true
}

func (m *Metrics) SetCatalogTools(server string, tools int) bool {
	if !m.servers.valid(server) {
		return false
	}
	m.catalogTools.WithLabelValues(server).Set(float64(tools))
	return true
}

func (m *Metrics) SetCatalogAge(server string, seconds float64) bool {
	if !m.servers.valid(server) {
		return false
	}
	m.catalogAge.WithLabelValues(server).Set(seconds)
	return true
}

func (m *Metrics) RecordRefresh(server, outcome, reason string) bool {
	if !m.servers.valid(server) {
		return false
	}
	m.refreshTotal.WithLabelValues(server, outcome, reason).Inc()
	return true
}

// RecordReload counts one configuration reload attempt. The labels belong to a
// finite vocabulary, so a rejected document never contributes a free-text
// series (R-18).
func (m *Metrics) RecordReload(outcome, reason string) bool {
	if !reloadOutcomes[outcome] || !reloadReasons[reason] {
		return false
	}
	m.reloadTotal.WithLabelValues(outcome, reason).Inc()
	return true
}

func (m *Metrics) SetReadiness(server string, state Readiness) bool {
	if !m.servers.valid(server) {
		return false
	}
	m.readiness.WithLabelValues(server).Set(float64(state))
	return true
}

// RecordRetentionRejection counts one terminal retention refusal if its code is registered.
func (m *Metrics) RecordRetentionRejection(retention string) bool {
	if _, ok := retentionCodes[retention]; !ok {
		return false
	}
	m.retentionRejections.WithLabelValues(retention).Inc()
	return true
}

// RecordResultReuse counts an identity lookup with a closed outcome label.
func (m *Metrics) RecordResultReuse(outcome string) bool {
	if _, ok := resultReuseOutcomes[outcome]; !ok {
		return false
	}
	m.resultReuseTotal.WithLabelValues(outcome).Inc()
	return true
}

// RecordStructuredContentSubstitution counts an event with a closed frame-kind label.
func (m *Metrics) RecordStructuredContentSubstitution(frameKind string) bool {
	if m == nil {
		return false
	}
	if _, ok := structuredContentFrameKinds[frameKind]; !ok {
		return false
	}
	m.structuredContentSubstitutions.WithLabelValues(frameKind).Inc()
	return true
}

// RecordSmallResultRetained counts one successful under-ceiling retention.
func (m *Metrics) RecordSmallResultRetained() {
	m.smallResultsRetained.Inc()
}

// RecordProjection counts one projection decision with bounded labels.
func (m *Metrics) RecordProjection(server, tool, outcome string) bool {
	if m == nil || !m.servers.valid(server) {
		return false
	}
	switch tool {
	case "EndpointList", "docker_proxy", "not_allowlisted":
	default:
		return false
	}
	switch outcome {
	case "applied", "skipped", "rejected":
	default:
		return false
	}
	m.projectionTotal.WithLabelValues(server, tool, outcome).Inc()
	return true
}

// RecordResultsPaged counts an over-ceiling result retained for paged delivery.
func (m *Metrics) RecordResultsPaged() {
	m.resultsPaged.Inc()
}

// RecordResultPageServed counts one successfully returned retained page.
func (m *Metrics) RecordResultPageServed() {
	m.resultPagesServed.Inc()
}

// RecordRetentionEviction counts one FIFO result eviction.
func (m *Metrics) RecordRetentionEviction() {
	m.retentionEvictions.Inc()
}

// RecordLogOperationViolation counts one rejected log vocabulary value.
func (m *Metrics) RecordLogOperationViolation() {
	m.logOperationViolations.Inc()
}

// RecordAuthorizationDenial counts one target-policy refusal. Labels are
// closed enums; HTTP admission denials never call this (AC16/CR-21).
func (m *Metrics) RecordAuthorizationDenial(operation, authKind string) bool {
	if m == nil || !validAuthorizationDenialLabels(operation, authKind) {
		return false
	}
	m.authorizationDenialsTotal.WithLabelValues(operation, authKind).Inc()
	return true
}

// sessionAdjustmentKinds bounds the adjustment counter's label to its finite
// vocabulary, so a caller can never create an unbounded series.
var sessionAdjustmentKinds = map[string]struct{}{"boost": {}, "demote": {}}

// RecordTransitionStoreFailure counts one failed transitions read, write, or
// unusable-file episode. Absent-file startup is silent cold and never calls
// this (DC-37).
func (m *Metrics) RecordTransitionStoreFailure() {
	if m == nil || m.transitionStoreFailures == nil {
		return
	}
	m.transitionStoreFailures.Inc()
}

// RecordSessionAdjustment counts one search invocation in which at least one
// returned entry was boosted or demoted. The kind label is a closed enum.
func (m *Metrics) RecordSessionAdjustment(kind string) bool {
	if m == nil || m.searchSessionAdjustments == nil {
		return false
	}
	if _, ok := sessionAdjustmentKinds[kind]; !ok {
		return false
	}
	m.searchSessionAdjustments.WithLabelValues(kind).Inc()
	return true
}

// SetTransitionsEntries publishes the current stored transition entry count.
func (m *Metrics) SetTransitionsEntries(entries int) bool {
	if m == nil || m.transitionsEntries == nil || entries < 0 {
		return false
	}
	m.transitionsEntries.Set(float64(entries))
	return true
}
