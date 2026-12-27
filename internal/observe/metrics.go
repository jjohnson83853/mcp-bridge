package observe

import (
	"net/http"
	"regexp"
	"sort"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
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

// BridgeServerID is the exported aggregate label: inbound work that cannot be
// attributed to a single configured server (AD1) records under this value.
const BridgeServerID = bridgeServerID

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

// Error stages and reasons of bridge_errors_total (R4/AC15-AC16). The stage
// vocabulary is scoped to this family only; the reason strings reuse the
// existing closed vocabularies above verbatim — no new strings are invented.
const (
	ErrorStageAuth              = "auth"
	ErrorStageSession           = "session"
	ErrorStageAdmission         = "admission"
	ErrorStageSchemaValidation  = "schema_validation"
	ErrorStageUpstreamTransport = "upstream_transport"
	ErrorStageUpstreamProtocol  = "upstream_protocol"
	ErrorStageToolIsError       = "tool_is_error"
	ErrorStageStorage           = "storage"

	ErrorReasonNone                            = "none"
	ErrorReasonInvalidConfiguration            = "invalid_configuration"
	ErrorReasonAdmissionFailed                 = "admission_failed"
	ErrorReasonResultCapacityExceeded          = "result_capacity_exceeded"
	ErrorReasonResultAggregateCapacityExceeded = "result_aggregate_capacity_exceeded"
	ErrorReasonResultNamespaceRetired          = "result_namespace_retired"
	ErrorReasonResultEntropyUnavailable        = "result_entropy_unavailable"
	ErrorReasonResultEpochUnresolved           = "result_epoch_unresolved"
)

var errorStages = map[string]struct{}{
	ErrorStageAuth: {}, ErrorStageSession: {}, ErrorStageAdmission: {},
	ErrorStageSchemaValidation: {}, ErrorStageUpstreamTransport: {},
	ErrorStageUpstreamProtocol: {}, ErrorStageToolIsError: {}, ErrorStageStorage: {},
}

var errorReasons = map[string]struct{}{
	ErrorReasonNone: {}, ErrorReasonInvalidConfiguration: {}, ErrorReasonAdmissionFailed: {},
	ErrorReasonResultCapacityExceeded: {}, ErrorReasonResultAggregateCapacityExceeded: {},
	ErrorReasonResultNamespaceRetired: {}, ErrorReasonResultEntropyUnavailable: {},
	ErrorReasonResultEpochUnresolved: {},
}

var resultReuseOutcomes = map[string]struct{}{"hit": {}, "miss": {}}

var structuredContentFrameKinds = map[string]struct{}{
	"preview": {}, "terminal": {}, "duplicate": {},
}

// searchModes bounds the search-duration histogram's mode label to the
// closed classification vocabulary of R2/AD2: hybrid only when a non-empty
// semantic ranked list was actually fused, bm25_fallback for every
// lexical-only outcome, cache_hit when the vector cache served the query.
const (
	SearchModeHybrid       = "hybrid"
	SearchModeBM25Fallback = "bm25_fallback"
	SearchModeCacheHit     = "cache_hit"
)

var searchModes = map[string]struct{}{
	SearchModeHybrid: {}, SearchModeBM25Fallback: {}, SearchModeCacheHit: {},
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

	requestsTotal    *prometheus.CounterVec
	requestDuration  *prometheus.HistogramVec
	searchDuration   *prometheus.HistogramVec
	errorsTotal      *prometheus.CounterVec
	catalogTools     *prometheus.GaugeVec
	catalogPrompts   prometheus.Gauge
	catalogResources *prometheus.GaugeVec
	catalogAge       *prometheus.GaugeVec
	refreshTotal     *prometheus.CounterVec
	reloadTotal      *prometheus.CounterVec
	readiness        *prometheus.GaugeVec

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
	authRejectionsTotal            *prometheus.CounterVec
	sessionEventsTotal             *prometheus.CounterVec
	inflightRequests               *prometheus.GaugeVec
	activeSessions                 *prometheus.GaugeVec
	upstreamReconnects             *prometheus.CounterVec
	embeddingRequestsTotal         *prometheus.CounterVec
	embeddingCoverage              *prometheus.GaugeVec
	snapshotWrites                 *prometheus.CounterVec
	snapshotBytes                  prometheus.Gauge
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

// Auth rejection reasons of bridge_auth_rejections_total (R5/AC21). The
// vocabulary is closed: HTTP-level rejections before MCP dispatch only, every
// live diagnostic input mapped by the deterministic AD3 table below.
const (
	AuthRejectionReasonMissingToken       = "missing_token"
	AuthRejectionReasonJWTExpired         = "jwt_expired"
	AuthRejectionReasonJWTInvalid         = "jwt_invalid"
	AuthRejectionReasonScopeDenied        = "scope_denied"
	AuthRejectionReasonUnknownSession     = "unknown_session"
	AuthRejectionReasonHostOriginRejected = "host_origin_rejected"
)

var authRejectionReasons = map[string]struct{}{
	AuthRejectionReasonMissingToken:       {},
	AuthRejectionReasonJWTExpired:         {},
	AuthRejectionReasonJWTInvalid:         {},
	AuthRejectionReasonScopeDenied:        {},
	AuthRejectionReasonUnknownSession:     {},
	AuthRejectionReasonHostOriginRejected: {},
}

// Session events of bridge_session_events_total (R5/AC22). The vocabulary is
// closed. `evicted` is retained in the vocabulary but has NO producer this
// revision: no code path removes a session to admit another (blocked
// sub-case), so it is incremented nowhere.
const (
	SessionEventCreated    = "created"
	SessionEventRehydrated = "rehydrated"
	SessionEventExpired    = "expired"
	SessionEventEvicted    = "evicted"
	SessionEventRejected   = "rejected"
)

var sessionEvents = map[string]struct{}{
	SessionEventCreated:    {},
	SessionEventRehydrated: {},
	SessionEventExpired:    {},
	SessionEventEvicted:    {},
	SessionEventRejected:   {},
}

// Session modes of bridge_active_sessions (R6/AC27). The vocabulary is closed:
// the mode comes from the explicit MCP_STATELESS evaluation at the serve
// composition root, never from per-request inference.
const (
	SessionModeStateful  = "stateful"
	SessionModeStateless = "stateless"
)

var sessionModes = map[string]struct{}{
	SessionModeStateful:  {},
	SessionModeStateless: {},
}

// InflightOperations bounds bridge_inflight_requests' operation label to the
// closed call-tool operation vocabulary (R6/AC29): the gauge never carries a
// client tool name, so cardinality stays bounded.
const InflightOperationCallTool = "call_tool"

var inflightOperations = map[string]struct{}{
	InflightOperationCallTool: {},
}

// Upstream reconnect reasons of bridge_upstream_reconnects_total (R6/AC28).
// The vocabulary is closed, but the closed dedicated runtime (dedicated.go:376)
// never re-establishes a session, so no producer exists this revision: the
// family is registered and callable, yet receives zero fabricated increments
// (explicit blocked sub-case).
const (
	UpstreamReconnectReasonEOF           = "eof"
	UpstreamReconnectReasonTimeout       = "timeout"
	UpstreamReconnectReasonProtocolReset = "protocol_reset"
	UpstreamReconnectReasonSessionExpir  = "session_expired"
)

var upstreamReconnectReasons = map[string]struct{}{
	UpstreamReconnectReasonEOF:           {},
	UpstreamReconnectReasonTimeout:       {},
	UpstreamReconnectReasonProtocolReset: {},
	UpstreamReconnectReasonSessionExpir:  {},
}

// Embedding request kinds of bridge_embedding_requests_total (R8/AC36).
// `document` covers both indexing provider calls (tool fillVectors and
// prompt fillPromptVectors); `query` covers the search query-vector call.
const (
	EmbeddingKindDocument = "document"
	EmbeddingKindQuery    = "query"
)

// Embedding outcomes of bridge_embedding_requests_total (R8/AC36): cache_hit
// is reserved for cache-served query vectors that make no provider call.
const (
	EmbeddingOutcomeSuccess  = "success"
	EmbeddingOutcomeFailure  = "failure"
	EmbeddingOutcomeCacheHit = "cache_hit"
)

var embeddingKinds = map[string]struct{}{
	EmbeddingKindDocument: {}, EmbeddingKindQuery: {},
}

var embeddingOutcomes = map[string]struct{}{
	EmbeddingOutcomeSuccess: {}, EmbeddingOutcomeFailure: {}, EmbeddingOutcomeCacheHit: {},
}

// Snapshot write outcomes of bridge_storage_snapshot_writes_total (R9/AC42).
// The vocabulary is closed: a catalog Snapshot publish attempt either succeeded
// atomically or returned an error (partial write/sync/rename). The counters
// carry no path, server, or free-text label (AC45).
const (
	SnapshotOutcomeSuccess = "success"
	SnapshotOutcomeFailure = "failure"
)

var snapshotOutcomes = map[string]struct{}{
	SnapshotOutcomeSuccess: {}, SnapshotOutcomeFailure: {},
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
		requestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "bridge_request_duration_seconds",
			Help:    "Inbound bridge request duration in seconds by server, operation, and outcome.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
		}, []string{"server", "operation", "outcome"}),
		searchDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "bridge_search_duration_seconds",
			Help:    "Search duration in seconds by truthful mode classification (hybrid, bm25_fallback, cache_hit).",
			Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
		}, []string{"mode"}),
		errorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_errors_total",
			Help: "Classified bridge failures by server, closed stage, and closed reason (R4/AD4).",
		}, []string{"server", "stage", "reason"}),
		catalogTools: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_catalog_tools",
			Help: "Accepted tool count of each server's current catalog.",
		}, []string{"server"}),
		catalogPrompts: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bridge_catalog_prompts",
			Help: "Prompt definitions currently published to inbound clients, across all configured servers.",
		}),
		catalogResources: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_catalog_resources",
			Help: "Published resource count of each server's current catalog by closed kind (static, template).",
		}, []string{"server", "kind"}),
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
		authRejectionsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_auth_rejections_total",
			Help: "HTTP-level authentication rejections before MCP dispatch by closed rejection reason (R5/AD3).",
		}, []string{"reason"}),
		sessionEventsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_session_events_total",
			Help: "Session lifecycle events by closed event name (R5/AD12).",
		}, []string{"event"}),
		inflightRequests: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_inflight_requests",
			Help: "Upstream call-tool executions currently in flight at the single leaf seam, by server and closed operation.",
		}, []string{"server", "operation"}),
		activeSessions: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_active_sessions",
			Help: "Live inbound sessions tracked by the authoritative store, by explicit session mode (stateful, stateless).",
		}, []string{"mode"}),
		upstreamReconnects: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_upstream_reconnects_total",
			Help: "Upstream session re-establishment attempts by server and closed reason (closed dedicated runtime has no producer: AC28 blocked sub-case).",
		}, []string{"server", "reason"}),
		embeddingRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_embedding_requests_total",
			Help: "Embedding provider calls by server, closed kind (document, query), and closed outcome (success, failure, cache_hit).",
		}, []string{"server", "kind", "outcome"}),
		embeddingCoverage: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bridge_embedding_coverage_ratio",
			Help: "Fraction of a server's current indexed tool rows holding a vector valid for the live model identity, in [0,1].",
		}, []string{"server"}),
		snapshotWrites: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bridge_storage_snapshot_writes_total",
			Help: "Catalog snapshot publish attempts by closed outcome (success, failure); prompt publishes excluded (R9/AC42).",
		}, []string{"outcome"}),
		snapshotBytes: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bridge_storage_snapshot_bytes",
			Help: "Size of the last successfully published catalog snapshot (R9/AC43).",
		}),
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
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requestsTotal,
		m.requestDuration,
		m.searchDuration,
		m.errorsTotal,
		m.catalogTools,
		m.catalogPrompts,
		m.catalogResources,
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
		m.authRejectionsTotal,
		m.sessionEventsTotal,
		m.inflightRequests,
		m.activeSessions,
		m.upstreamReconnects,
		m.embeddingRequestsTotal,
		m.embeddingCoverage,
		m.snapshotWrites,
		m.snapshotBytes,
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

// RecordRequestDuration observes one inbound bridge request's duration in
// seconds. Unlike the request counter, the server label is truthful
// attribution: the attributable upstream server when the producer knows it,
// the aggregate otherwise (AD1). All labels are validated — the server against
// the bounded set, operation and outcome against the finite vocabularies — so
// an out-of-vocabulary caller is refused instead of creating a series.
func (m *Metrics) RecordRequestDuration(server, operation, outcome string, seconds float64) bool {
	if !m.servers.valid(server) {
		return false
	}
	if _, ok := requestOperations[operation]; !ok || !requestOutcomes[outcome] {
		return false
	}
	m.requestDuration.WithLabelValues(server, operation, outcome).Observe(seconds)
	return true
}

// RecordSearchDuration observes one search_tools call's duration in seconds.
// The mode label is validated against the closed hybrid/bm25_fallback/cache_hit
// vocabulary, so an unknown classification is refused instead of creating a
// series (R2/R10).
func (m *Metrics) RecordSearchDuration(mode string, seconds float64) bool {
	if _, ok := searchModes[mode]; !ok {
		return false
	}
	m.searchDuration.WithLabelValues(mode).Observe(seconds)
	return true
}

// RecordEmbeddingRequest counts one embedding provider call (R8/AC36). All
// labels are validated — the server against the bounded set (the aggregate is
// permanently valid), kind and outcome against the closed vocabularies above —
// so an out-of-vocabulary caller is refused instead of creating a series.
func (m *Metrics) RecordEmbeddingRequest(server, kind, outcome string) bool {
	if !m.servers.valid(server) {
		return false
	}
	if _, ok := embeddingKinds[kind]; !ok {
		return false
	}
	if _, ok := embeddingOutcomes[outcome]; !ok {
		return false
	}
	m.embeddingRequestsTotal.WithLabelValues(server, kind, outcome).Inc()
	return true
}

// SetEmbeddingCoverage publishes one server's covered-row fraction over its
// current indexed tool rows (R8/AC37). The value must lie inside the closed
// [0,1] interval and the server must be accepted by the bounded set, so an
// out-of-range or out-of-set caller is refused instead of publishing a
// meaningless gauge.
func (m *Metrics) SetEmbeddingCoverage(server string, ratio float64) bool {
	if !m.servers.valid(server) || ratio < 0 || ratio > 1 {
		return false
	}
	m.embeddingCoverage.WithLabelValues(server).Set(ratio)
	return true
}

// RecordSnapshotWrite counts one catalog Snapshot publish attempt (R9/AC42).
// The outcome label is validated against the closed success|failure vocabulary,
// so an unknown outcome is refused instead of creating a series; neither
// family carries a path, server, or free-text label (AC45). On success the
// size of the published snapshot is published to the bytes gauge; a failure
// and a negative size leave the gauge unchanged (AC43). Nil-safe.
func (m *Metrics) RecordSnapshotWrite(outcome string, size int) bool {
	if m == nil {
		return false
	}
	if _, ok := snapshotOutcomes[outcome]; !ok {
		return false
	}
	if size < 0 {
		return false
	}
	m.snapshotWrites.WithLabelValues(outcome).Inc()
	if outcome == SnapshotOutcomeSuccess {
		m.snapshotBytes.Set(float64(size))
	}
	return true
}

// RecordError counts one classified bridge failure. All three labels are
// validated — server against the bounded set (the aggregate is permanently
// valid), stage and reason against the closed vocabularies of R4 — so an
// out-of-vocabulary caller is refused instead of creating a series.
func (m *Metrics) RecordError(server, stage, reason string) bool {
	if _, ok := errorStages[stage]; !ok {
		return false
	}
	if _, ok := errorReasons[reason]; !ok {
		return false
	}
	if !m.servers.valid(server) {
		return false
	}
	m.errorsTotal.WithLabelValues(server, stage, reason).Inc()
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

// resourceKinds is the closed kind vocabulary of bridge_catalog_resources.
var resourceKinds = [2]string{"static", "template"}

// SetCatalogResources publishes one server's static/template resource counts
// on the same refresh publication lifecycle as bridge_catalog_tools (R8/
// AC31-AC35). It rejects an unknown server or a negative count and always
// writes both kind series, so an empty or cleared server reports 0
// explicitly. Nil-safe: a nil Metrics records nothing.
func (m *Metrics) SetCatalogResources(server string, static, template int) bool {
	if m == nil {
		return false
	}
	if !m.servers.valid(server) || static < 0 || template < 0 {
		return false
	}
	m.catalogResources.WithLabelValues(server, resourceKinds[0]).Set(float64(static))
	m.catalogResources.WithLabelValues(server, resourceKinds[1]).Set(float64(template))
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

// RecordAuthRejection counts one HTTP-level authentication rejection before
// MCP dispatch. The reason label belongs to the closed 6-set of R5/AD3, so an
// out-of-vocabulary caller is refused instead of creating a series.
func (m *Metrics) RecordAuthRejection(reason string) bool {
	if m == nil {
		return false
	}
	if _, ok := authRejectionReasons[reason]; !ok {
		return false
	}
	m.authRejectionsTotal.WithLabelValues(reason).Inc()
	return true
}

// RecordSessionEvent counts one session lifecycle event. The event label
// belongs to the closed 5-set of R5/AC22 (evicted retained in vocabulary,
// produced nowhere this revision), so an out-of-vocabulary caller is refused
// instead of creating a series.
func (m *Metrics) RecordSessionEvent(event string) bool {
	if m == nil {
		return false
	}
	if _, ok := sessionEvents[event]; !ok {
		return false
	}
	m.sessionEventsTotal.WithLabelValues(event).Inc()
	return true
}

// AdjustInflight applies one inc (positive delta) or dec (negative delta) to
// the leaf-seam in-flight gauge. All labels are validated — the server against
// the bounded set, the operation against the closed call-tool vocabulary — so
// an out-of-vocabulary caller is refused instead of creating a series. A
// refused adjustment records nothing on either side, so inc/dec pairs stay
// balanced.
func (m *Metrics) AdjustInflight(server, operation string, delta int) bool {
	if m == nil {
		return false
	}
	if _, ok := inflightOperations[operation]; !ok {
		return false
	}
	if !m.servers.valid(server) {
		return false
	}
	gauge := m.inflightRequests.WithLabelValues(server, operation)
	gauge.Add(float64(delta))
	return true
}

// SetActiveSessions publishes the authoritative store's live-session count for
// one explicit session mode. The mode belongs to the closed
// stateful|stateless vocabulary sourced from the serve composition root's
// single MCP_STATELESS evaluation, so an unknown mode is refused instead of
// creating a series.
func (m *Metrics) SetActiveSessions(mode string, count int) bool {
	if m == nil {
		return false
	}
	if _, ok := sessionModes[mode]; !ok {
		return false
	}
	if count < 0 {
		return false
	}
	m.activeSessions.WithLabelValues(mode).Set(float64(count))
	return true
}

// RecordUpstreamReconnect counts one upstream session re-establishment
// attempt. The reason belongs to the closed 4-set of R6/AC28, so an unknown
// reason is refused instead of creating a series. No production producer
// exists this revision (the closed dedicated runtime never reconnects, AC28
// blocked sub-case): the family must receive zero fabricated increments.
func (m *Metrics) RecordUpstreamReconnect(server, reason string) bool {
	if m == nil {
		return false
	}
	if _, ok := upstreamReconnectReasons[reason]; !ok {
		return false
	}
	if !m.servers.valid(server) {
		return false
	}
	m.upstreamReconnects.WithLabelValues(server, reason).Inc()
	return true
}

// inflightRecorder is the process-scoped bridge wiring for the leaf-seam
// in-flight gauge from the upstream runtime, which stays free of a Metrics
// dependency; the bridge owner binds its Metrics once at construction,
// mirroring BindHTTPFailureStageRecorder.
var (
	inflightMu       sync.RWMutex
	inflightRecorder func(server, operation string, delta int)
)

// BindInflightRecorder installs (or, with nil, removes) the process-scoped
// recorder for leaf-seam in-flight adjustments.
func BindInflightRecorder(recorder func(server, operation string, delta int)) {
	inflightMu.Lock()
	defer inflightMu.Unlock()
	inflightRecorder = recorder
}

// AdjustInflight routes one leaf-seam adjustment through the bound recorder.
// Without a binding it records nothing; label validation happens inside the
// bound recorder's Metrics.
func AdjustInflight(server, operation string, delta int) {
	inflightMu.RLock()
	recorder := inflightRecorder
	inflightMu.RUnlock()
	if recorder == nil {
		return
	}
	recorder(server, operation, delta)
}

// authRejectionRecorder is the process-scoped bridge wiring for auth
// rejection counting from the auth middleware, which stays free of metric
// dependencies; the bridge owner binds its Metrics once at construction,
// mirroring BindHTTPFailureStageRecorder.
var (
	authRejectionMu       sync.RWMutex
	authRejectionRecorder func(reason string)
)

// BindAuthRejectionRecorder installs (or, with nil, removes) the
// process-scoped recorder for classified HTTP-level auth rejections.
func BindAuthRejectionRecorder(recorder func(reason string)) {
	authRejectionMu.Lock()
	defer authRejectionMu.Unlock()
	authRejectionRecorder = recorder
}

// ClassifyAuthRejection maps one HTTP-level failure diagnostic input to its
// closed auth rejection reason per the complete deterministic AD3 table. The
// bare `static_invalid` input is intentionally unclassifiable: its two live
// producer subcases differ (the rejected-credential subcase at the inbound
// authenticate failure records jwt_invalid, the missing-credential subcase
// records missing_token) and are recorded explicitly at those sites.
// Excluded inputs — jwt_key_unavailable and auth_mode_unavailable
// (infrastructure/configuration, not presented-credential rejections; still
// counted under bridge_errors_total stage=auth), and the non-auth inputs
// none|request_too_large|session_capacity|route_not_found|protocol_rejected|
// upstream_transport_failed|upstream_auth_failed|tool_error|unavailable —
// return ok=false and record no series.
func ClassifyAuthRejection(failureReason string) (reason string, ok bool) {
	switch failureReason {
	case "credentials_missing":
		return AuthRejectionReasonMissingToken, true
	case "jwt_expired":
		return AuthRejectionReasonJWTExpired, true
	case "bearer_malformed", "jwt_malformed", "jwt_signature_invalid",
		"jwt_not_yet_valid", "jwt_issuer_invalid", "jwt_audience_invalid",
		"jwt_invalid_other":
		return AuthRejectionReasonJWTInvalid, true
	case "scope_insufficient":
		return AuthRejectionReasonScopeDenied, true
	case "session_absent", "session_fingerprint_mismatch", "session_header_missing":
		return AuthRejectionReasonUnknownSession, true
	case "host_rejected", "origin_rejected", "host_denied", "origin_denied":
		return AuthRejectionReasonHostOriginRejected, true
	}
	return "", false
}

// RecordAuthRejectionFrom routes one HTTP-level failure diagnostic through
// the AD3 classification and the bound recorder. Without a binding, outside
// the classified table, or for an excluded input it records nothing.
func RecordAuthRejectionFrom(failureReason string) {
	authRejectionMu.RLock()
	recorder := authRejectionRecorder
	authRejectionMu.RUnlock()
	if recorder == nil {
		return
	}
	if reason, ok := ClassifyAuthRejection(failureReason); ok {
		recorder(reason)
	}
}

// httpFailureStageRecorder is the process-scoped bridge wiring for stage
// recording of HTTP-level classified failures (R4/AD4). The auth middleware
// stays free of metric dependencies; the bridge owner binds its Metrics once
// at construction, mirroring BindLogOperationViolationCounter.
var (
	httpFailureStageMu       sync.RWMutex
	httpFailureStageRecorder func(stage, reason string)
)

// BindHTTPFailureStageRecorder installs (or, with nil, removes) the
// process-scoped recorder for classified HTTP-level failure stages.
func BindHTTPFailureStageRecorder(recorder func(stage, reason string)) {
	httpFailureStageMu.Lock()
	defer httpFailureStageMu.Unlock()
	httpFailureStageRecorder = recorder
}

// ClassifyHTTPFailureStage maps one HTTP-level failure decision to its closed
// bridge_errors_total stage (R4/AD4): JWT/scope/host/static credential
// rejections before dispatch are stage auth; session_absent and
// session_fingerprint_mismatch session resolution is stage session. Failures
// outside the classified table (e.g. body-limit rejections) record nothing
// rather than inventing a stage. ok=false means no series.
func ClassifyHTTPFailureStage(failureStage, failureReason string) (stage string, ok bool) {
	switch failureReason {
	case "session_absent", "session_fingerprint_mismatch":
		return ErrorStageSession, true
	case "credentials_missing", "bearer_malformed", "jwt_malformed", "jwt_signature_invalid",
		"jwt_key_unavailable", "jwt_expired", "jwt_not_yet_valid", "jwt_issuer_invalid",
		"jwt_audience_invalid", "jwt_invalid_other", "scope_insufficient", "static_invalid",
		"auth_mode_unavailable", "host_denied", "origin_denied", "host_rejected", "origin_rejected":
		return ErrorStageAuth, true
	}
	return "", false
}

// RecordHTTPFailureStage routes one HTTP-level failure decision through the
// closed classification and the bound recorder. Without a binding or outside
// the classified table it records nothing.
func RecordHTTPFailureStage(failureStage, failureReason string) {
	httpFailureStageMu.RLock()
	recorder := httpFailureStageRecorder
	httpFailureStageMu.RUnlock()
	if recorder == nil {
		return
	}
	stage, ok := ClassifyHTTPFailureStage(failureStage, failureReason)
	if !ok {
		return
	}
	recorder(stage, ErrorReasonNone)
}
