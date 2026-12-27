package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type DedicatedOptions struct {
	Server        ServerOptions
	Stateless     bool
	Logger        *observe.Logger
	RetryInterval time.Duration
}

// Dedicated owns one upstream client and session for one configured server.
type Dedicated struct {
	client        *ServerClient
	stateless     bool
	logger        *observe.Logger
	retryInterval time.Duration

	requiresHandshake bool

	mu                sync.Mutex
	session           *mcp.ClientSession
	headerAnnotations map[string]struct{}
	closed            bool
}

type discoveryFailure struct {
	cause       error
	reasonClass string
}

func (e *discoveryFailure) Error() string         { return "upstream discovery failed" }
func (e *discoveryFailure) Unwrap() error         { return e.cause }
func (e *discoveryFailure) RefreshReason() string { return e.reasonClass }

// NewDedicated validates the server identity and builds the dedicated runtime.
func NewDedicated(opts DedicatedOptions) (*Dedicated, error) {
	if opts.Logger == nil {
		return nil, errors.New("upstream: logger is required")
	}
	client, err := NewServerClient(opts.Server)
	if err != nil {
		return nil, err
	}
	client.trackDiscoveryStatus()
	return &Dedicated{
		client: client, stateless: opts.Stateless, logger: opts.Logger, retryInterval: opts.RetryInterval,
	}, nil
}

// Discover returns the complete, deterministically ordered tool catalog of the
// server. Every page must succeed: a partial or malformed discovery is an error
// so the caller keeps its last-known-good catalog instead of a truncated one.
func (d *Dedicated) Discover(ctx context.Context) ([]core.ToolDefinition, error) {
	d.client.annotations.beginAttempt()
	status := &discoveryHTTPStatus{}
	ctx = context.WithValue(ctx, discoveryHTTPStatusKey{}, status)
	var session *mcp.ClientSession
	var err error
	if d.stateless {
		d.mu.Lock()
		if d.closed {
			d.mu.Unlock()
			return nil, d.reportDiscoveryFailure(ctx, status, "initialize", time.Now(), errUnavailable)
		}
		d.mu.Unlock()
		status.reset()
		started := time.Now()
		session, err = d.client.Connect(ctx, nil)
		if err != nil {
			return nil, d.reportDiscoveryFailure(ctx, status, "initialize", started, err)
		}
		defer session.Close()
	} else {
		status.reset()
		started := time.Now()
		session, err = d.sessionFor(ctx)
		if err != nil {
			return nil, d.reportDiscoveryFailure(ctx, status, "initialize", started, err)
		}
	}
	if res := session.InitializeResult(); res != nil && res.ProtocolVersion < "2026-07-28" {
		d.mu.Lock()
		d.requiresHandshake = true
		d.mu.Unlock()
	}
	headerAnnotationNames := make(map[string]struct{})
	var defs []core.ToolDefinition
	cursor := ""
	for {
		status.reset()
		started := time.Now()
		page, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, err)
		}
		if page == nil {
			return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, errors.New("empty tools page"))
		}
		for _, tool := range page.Tools {
			if tool == nil || tool.Name == "" {
				return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, errors.New("invalid tool definition"))
			}
			inputSchema, err := canonicalSchema(tool.InputSchema)
			if err != nil {
				return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, err)
			}
			if hasHeaderAnnotation(inputSchema) {
				headerAnnotationNames[tool.Name] = struct{}{}
			}
			outputSchema, err := canonicalSchema(tool.OutputSchema)
			if err != nil {
				return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, err)
			}
			var captured *annotationRecord
			if record, ok := d.client.annotations.lookup(tool.Name); ok {
				captured = &record
			}
			metadata, err := metadataFromSDKTool(tool, captured)
			if err != nil {
				return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, err)
			}
			defs = append(defs, core.ToolDefinition{
				RawName:      tool.Name,
				Description:  tool.Description,
				InputSchema:  inputSchema,
				OutputSchema: outputSchema,
				Metadata:     metadata,
			})
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return nil, d.reportDiscoveryFailure(ctx, status, "tools_list", started, errors.New("tools cursor did not advance"))
		}
		cursor = page.NextCursor
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].RawName < defs[j].RawName })
	if len(headerAnnotationNames) > 0 {
		d.mu.Lock()
		if d.headerAnnotations == nil {
			d.headerAnnotations = make(map[string]struct{}, len(headerAnnotationNames))
		}
		for rawName := range headerAnnotationNames {
			d.headerAnnotations[rawName] = struct{}{}
		}
		d.mu.Unlock()
	}
	return defs, nil
}

func hasHeaderAnnotation(schema json.RawMessage) bool {
	var root any
	if err := json.Unmarshal(schema, &root); err != nil {
		return false
	}
	var walk func(any, bool) bool
	walk = func(value any, underProperties bool) bool {
		switch value := value.(type) {
		case map[string]any:
			if underProperties {
				if header, ok := value["x-mcp-header"].(string); ok && header != "" {
					return true
				}
			}
			for key, child := range value {
				if key == "properties" {
					if walk(child, true) {
						return true
					}
				} else if walk(child, underProperties) {
					return true
				}
			}
		case []any:
			for _, child := range value {
				if walk(child, underProperties) {
					return true
				}
			}
		}
		return false
	}
	return walk(root, false)
}

// warmPreparePhase distinguishes the internal warm-preparation subclasses of
// AD4. beforeWork is an internal carrier/classifier-only subclass (never
// produced on the production warm path, which unconditionally invokes
// ListTools); duringListTools covers deadlines and other failures observed
// from the invoked upstream ListTools; cancelled covers warm-prepare
// cancellation, where ListTools may have been invoked but CallTool never was.
type warmPreparePhase string

const (
	warmPrepareBeforeWork     warmPreparePhase = "before_work"
	warmPrepareDuringList     warmPreparePhase = "during_list_tools"
	warmPrepareCancelledPhase warmPreparePhase = "cancelled"
)

// warmPrepareError is the internal typed carrier for warm-preparation
// failures. It preserves the preparation origin through the opaque prepare
// error return at runtime.go while Unwrap keeps errors.Is resolution of
// deadline/canceled intact, so every public Code/ExecutionState mapping stays
// byte-identical. It never changes whether ListTools or CallTool is invoked.
type warmPrepareError struct {
	phase warmPreparePhase
	cause error
}

func (e *warmPrepareError) Error() string {
	return fmt.Sprintf("upstream: warm prepare %s: %v", e.phase, e.cause)
}

func (e *warmPrepareError) Unwrap() error { return e.cause }

// originDetail maps the carrier phase plus its cause to the closed core
// origin-detail vocabulary used by the service-side failure classifier.
func (e *warmPrepareError) originDetail() string {
	switch e.phase {
	case warmPrepareBeforeWork:
		return core.OriginDetailBeforeWork
	case warmPrepareCancelledPhase:
		return core.OriginDetailCancelled
	case warmPrepareDuringList:
		if errors.Is(e.cause, context.DeadlineExceeded) {
			return core.OriginDetailListToolsDeadline
		}
		return core.OriginDetailListToolsFailure
	default:
		return ""
	}
}

func warmDefinitionCache(ctx context.Context, session *mcp.ClientSession, rawName string) error {
	cursor := ""
	seenCursors := map[string]struct{}{cursor: {}}
	for {
		page, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			phase := warmPrepareDuringList
			if errors.Is(err, context.Canceled) {
				phase = warmPrepareCancelledPhase
			}
			return &warmPrepareError{phase: phase, cause: err}
		}
		if page == nil {
			return &warmPrepareError{phase: warmPrepareDuringList, cause: errors.New("empty tools page")}
		}
		for _, tool := range page.Tools {
			if tool != nil && tool.Name == rawName {
				return nil
			}
		}
		nextCursor := page.NextCursor
		if nextCursor == "" {
			return nil
		}
		if _, ok := seenCursors[nextCursor]; ok {
			return nil
		}
		seenCursors[nextCursor] = struct{}{}
		cursor = nextCursor
	}
}

func (d *Dedicated) reportDiscoveryFailure(ctx context.Context, status *discoveryHTTPStatus, phase string, started time.Time, cause error) error {
	httpStatus := status.get()
	stage, reason, reasonClass := classifyDiscoveryFailure(ctx, phase, started, cause, httpStatus)
	fields := map[string]any{
		"endpoint":       observe.SanitizeEndpoint(d.client.Endpoint),
		"failure_stage":  stage,
		"failure_reason": reason,
	}
	if httpStatus > 0 {
		fields["http_status"] = httpStatus
	}
	errorInfo := observe.RuntimeErrorInfo(reasonClass)
	if errorInfo.Retryable && d.retryInterval > 0 {
		fields["next_attempt_ms"] = d.retryInterval.Milliseconds()
	}
	d.logger.Log(observe.Entry{
		Level: "warn", Event: "upstream_discovery_failed", Server: d.client.ID,
		Operation: "refresh", Outcome: "failure", Error: errorInfo, Fields: fields,
	})
	return &discoveryFailure{cause: cause, reasonClass: reasonClass}
}

func classifyDiscoveryFailure(ctx context.Context, phase string, started time.Time, err error, status int) (string, string, string) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "auth", "authentication_rejected_during_" + phase, service.RefreshReasonClientMissing
	}
	if errors.Is(err, errUnavailable) {
		return "initialize", "initialize_failed", service.RefreshReasonClientMissing
	}
	stage, reason := discoveryNetworkFailure(err)
	if phase != "initialize" || stage == "" {
		stage = phase
	}
	if timeoutClass, ok := discoveryTimeoutClass(err); ok {
		timeoutMillis := time.Since(started).Milliseconds()
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
			if budget := deadline.Sub(started).Milliseconds(); budget > 0 {
				timeoutMillis = budget
			}
		}
		if timeoutMillis < 1 {
			timeoutMillis = 1
		}
		if timeoutMillis > 86_400_000 {
			timeoutMillis = 86_400_000
		}
		return stage, fmt.Sprintf("timeout_%s_%dms", timeoutClass, timeoutMillis), service.RefreshReasonUnavailable
	}
	if status >= 500 {
		return stage, "upstream_http_error", service.RefreshReasonUnavailable
	}
	if reason != "" {
		return stage, reason, service.RefreshReasonUnavailable
	}
	if phase == "initialize" {
		return "initialize", "initialize_failed", service.RefreshReasonDiscoveryFailed
	}
	return "tools_list", "tools_list_failed", service.RefreshReasonDiscoveryFailed
}

func discoveryNetworkFailure(err error) (string, string) {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns", "dns_lookup_failed"
	}
	var certificateErr *tls.CertificateVerificationError
	if errors.As(err, &certificateErr) {
		return "tls", "tls_handshake_failed"
	}
	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return "tls", "tls_handshake_failed"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		switch strings.ToLower(opErr.Op) {
		case "dial", "connect":
			return "connect", "connect_failed"
		case "tls":
			return "tls", "tls_handshake_failed"
		}
	}
	return "", ""
}

func discoveryTimeoutClass(err error) (string, bool) {
	if errors.Is(err, context.DeadlineExceeded) {
		return "context_deadline_exceeded", true
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		return "network_timeout", true
	}
	return "", false
}

func validProtocolVersion(version string) bool {
	if version == "2026-07-28" {
		return true
	}
	for _, advertised := range service.AdvertisedProtocolVersions() {
		if version == advertised {
			return true
		}
	}
	return false
}

func (d *Dedicated) logEphemeralHandshake(start time.Time, protocolVersion string) {
	fields := map[string]any{"backend_id": d.client.ID}
	if validProtocolVersion(protocolVersion) {
		fields["protocol_version"] = protocolVersion
	}
	d.logger.Log(observe.Entry{
		Level:     "info",
		Event:     "upstream_ephemeral_handshake",
		Operation: "handshake",
		Duration:  time.Since(start),
		Outcome:   "success",
		Fields:    fields,
	})
}

// RequiresHandshake reports whether discovery identified an upstream that
// requires an initialization handshake before tool calls.
func (d *Dedicated) RequiresHandshake() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.requiresHandshake
}

// ID is the configured server identity this runtime is dedicated to.
func (d *Dedicated) ID() string { return d.client.ID }

// Endpoint is the normalized endpoint this runtime is bound to.
func (d *Dedicated) Endpoint() string { return d.client.Endpoint }

// Client exposes the underlying per-server client so probes and breaker state
// stay owned by this runtime alone.
func (d *Dedicated) Client() *ServerClient { return d.client }

// session opens the session on first use and reuses it for the runtime's whole
// lifecycle. A closed runtime never reconnects.
func (d *Dedicated) sessionFor(ctx context.Context) (*mcp.ClientSession, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, &originTaggedError{err: errUnavailable, origin: core.OriginAdmissionRefusal}
	}
	if d.session != nil {
		return d.session, nil
	}
	session, err := d.client.Connect(ctx, nil)
	if err != nil {
		return nil, &originTaggedError{err: fmt.Errorf("upstream: connect %s: %w", d.client.ID, err), origin: core.OriginConnectionHandshake}
	}
	d.session = session
	return session, nil
}

// DiscoverPrompts returns the complete prompt list only when the initialized
// upstream advertises prompt support.
func (d *Dedicated) DiscoverPrompts(ctx context.Context) ([]*mcp.Prompt, error) {
	session, err := d.sessionFor(ctx)
	if err != nil {
		return nil, err
	}
	initialized := session.InitializeResult()
	if initialized == nil || initialized.Capabilities == nil || initialized.Capabilities.Prompts == nil {
		return nil, nil
	}
	return discoverPromptPages(ctx, d.client.ID, func(ctx context.Context, cursor string) (*mcp.ListPromptsResult, error) {
		return session.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: cursor})
	})
}

func discoverPromptPages(ctx context.Context, serverID string, list func(context.Context, string) (*mcp.ListPromptsResult, error)) ([]*mcp.Prompt, error) {
	var prompts []*mcp.Prompt
	cursor := ""
	for {
		page, err := list(ctx, cursor)
		if err != nil {
			return nil, fmt.Errorf("upstream: discover prompts %s: %w", serverID, err)
		}
		if page == nil {
			return nil, fmt.Errorf("upstream: discover prompts %s: empty page", serverID)
		}
		for _, prompt := range page.Prompts {
			if prompt == nil || prompt.Name == "" {
				return nil, fmt.Errorf("upstream: discover prompts %s: prompt without a name", serverID)
			}
			prompts = append(prompts, prompt)
		}
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return nil, fmt.Errorf("upstream: discover prompts %s: pagination cursor did not advance", serverID)
		}
		cursor = page.NextCursor
	}
	sort.Slice(prompts, func(i, j int) bool { return prompts[i].Name < prompts[j].Name })
	return prompts, nil
}

// ResourceLimits bound one server's per-refresh resource discovery. A
// non-positive limit is treated as its upstream default (1000).
type ResourceLimits struct {
	MaxPages     int
	MaxResources int
}

// defaultResourcePages and defaultResourceResources are the upstream defaults
// applied when the optional catalog caps are not configured (spec §4).
const (
	defaultResourcePages     = 1000
	defaultResourceResources = 1000
)

// ErrResourceLimitExceeded is the typed bound-exceedance error (R5): a page
// cap or total cap breach aborts only that server's discovery.
var ErrResourceLimitExceeded = errors.New("upstream: resource discovery bound exceeded")

// ResolveResourceLimits maps zero caps onto the upstream defaults.
func ResolveResourceLimits(limits ResourceLimits) ResourceLimits {
	if limits.MaxPages <= 0 {
		limits.MaxPages = defaultResourcePages
	}
	if limits.MaxResources <= 0 {
		limits.MaxResources = defaultResourceResources
	}
	return limits
}

// DiscoverResources returns the complete static resource list only when the
// initialized upstream advertises resource support. Discovery is bounded by
// the page cap and the total-resource cap: exceeding either returns the typed
// bound error without truncation (R5). Exact duplicate raw URIs are
// deduplicated keeping the first occurrence; rows stay in transported order.
func (d *Dedicated) DiscoverResources(ctx context.Context, limits ResourceLimits) ([]*mcp.Resource, error) {
	session, err := d.sessionFor(ctx)
	if err != nil {
		return nil, err
	}
	initialized := session.InitializeResult()
	if initialized == nil || initialized.Capabilities == nil || initialized.Capabilities.Resources == nil {
		return nil, nil
	}
	return discoverResourcePages(ctx, d.client.ID, ResolveResourceLimits(limits), func(ctx context.Context, cursor string) (*mcp.ListResourcesResult, error) {
		return session.ListResources(ctx, &mcp.ListResourcesParams{Cursor: cursor})
	})
}

func discoverResourcePages(ctx context.Context, serverID string, limits ResourceLimits, list func(context.Context, string) (*mcp.ListResourcesResult, error)) ([]*mcp.Resource, error) {
	var resources []*mcp.Resource
	seen := make(map[string]bool, limits.MaxResources)
	cursor := ""
	for page := 0; page < limits.MaxPages; page++ {
		result, err := list(ctx, cursor)
		if err != nil {
			return nil, fmt.Errorf("upstream: discover resources %s: %w", serverID, err)
		}
		if result == nil {
			return nil, fmt.Errorf("upstream: discover resources %s: empty page", serverID)
		}
		for _, resource := range result.Resources {
			if resource == nil || resource.URI == "" || resource.Name == "" {
				return nil, fmt.Errorf("upstream: discover resources %s: resource without a URI or name", serverID)
			}
			if seen[resource.URI] {
				continue
			}
			if len(resources) >= limits.MaxResources {
				return nil, fmt.Errorf("upstream: discover resources %s: total bound %d exceeded: %w", serverID, limits.MaxResources, ErrResourceLimitExceeded)
			}
			seen[resource.URI] = true
			resources = append(resources, resource)
		}
		if result.NextCursor == "" {
			return resources, nil
		}
		if result.NextCursor == cursor {
			return nil, fmt.Errorf("upstream: discover resources %s: pagination cursor did not advance", serverID)
		}
		cursor = result.NextCursor
	}
	// One more page was still pending when the page cap was reached.
	return nil, fmt.Errorf("upstream: discover resources %s: page bound %d exceeded: %w", serverID, limits.MaxPages, ErrResourceLimitExceeded)
}

// CallTool implements core.Upstream. pub is carried for provenance only; the
// exact raw args bytes reach upstream unchanged. It performs at most one
// upstream execution and reports failures as safe, payload-free outcomes.
func (d *Dedicated) CallTool(ctx context.Context, pub, serverID, rawName string, args json.RawMessage) (json.RawMessage, *core.UpstreamOutcome) {
	_ = pub
	if serverID != "" && serverID != d.client.ID {
		return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "unknown_tool", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginAdmissionRefusal}}
	}
	var session *mcp.ClientSession
	var err error
	if d.stateless {
		d.mu.Lock()
		if d.closed {
			d.mu.Unlock()
			return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginAdmissionRefusal}}
		}
		d.mu.Unlock()
		start := time.Now()
		session, err = d.client.Connect(ctx, nil)
		if err != nil {
			return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginConnectionHandshake}}
		}
		defer session.Close()

		d.mu.Lock()
		reqHandshake := d.requiresHandshake
		d.mu.Unlock()

		if reqHandshake {
			protocolVersion := ""
			if result := session.InitializeResult(); result != nil {
				protocolVersion = result.ProtocolVersion
			}
			d.logEphemeralHandshake(start, protocolVersion)
		}
	} else {
		session, err = d.sessionFor(ctx)
		if err != nil {
			origin, detail := failureOriginOf(err)
			return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted, Origin: origin, OriginDetail: detail}}
		}
	}
	arguments, err := decodeArguments(args)
	if err != nil {
		return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "invalid_arguments", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginPreparation}}
	}
	d.mu.Lock()
	_, headerBound := d.headerAnnotations[rawName]
	d.mu.Unlock()
	var prepare func(context.Context) error
	if headerBound {
		initialized := session.InitializeResult()
		if initialized == nil || initialized.ProtocolVersion == "" || initialized.ProtocolVersion < "2026-07-28" {
			return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{
				Code: "parameter_header_unsupported", ExecutionState: core.ExecutionNotStarted,
				Origin: core.OriginPreparation,
			}}
		}
		prepare = func(callCtx context.Context) error {
			return warmDefinitionCache(callCtx, session, rawName)
		}
	}
	result, err := d.client.callToolPrepared(ctx, session, &mcp.CallToolParams{Name: rawName, Arguments: arguments}, prepare)
	if err != nil {
		return nil, &core.UpstreamOutcome{Failure: failureOutcome(err)}
	}
	if result == nil {
		return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "upstream_protocol_error", ExecutionState: core.ExecutionUnknown, Origin: core.OriginCallToolExecution}}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, &core.UpstreamOutcome{Failure: &core.UpstreamFailure{Code: "upstream_protocol_error", ExecutionState: core.ExecutionUnknown, Origin: core.OriginCallToolExecution}}
	}
	return encoded, nil
}

// Close releases the session and permanently closes the runtime. It is safe to
// call repeatedly.
func (d *Dedicated) Close() error {
	d.mu.Lock()
	session := d.session
	d.session = nil
	d.closed = true
	d.mu.Unlock()
	if session == nil {
		return nil
	}
	return session.Close()
}

// failureOutcome maps an execution error to the §4.4 safe code set. Codes are
// never retryable; the execution state is not_started only before admission.
// On every branch — including the fallback return — the bounded failure-origin
// metadata is copied verbatim from the CallError/origin-wrapped error; it is
// never derived from the code or execution state.
func failureOutcome(err error) *core.UpstreamFailure {
	origin, detail := failureOriginOf(err)
	var callError *CallError
	if errors.As(err, &callError) {
		state := callError.ExecutionState
		if state != core.ExecutionNotStarted {
			state = core.ExecutionUnknown
		}
		return &core.UpstreamFailure{Code: callError.Code, ExecutionState: state, Origin: origin, OriginDetail: detail}
	}
	if IsBusy(err) {
		return &core.UpstreamFailure{Code: "backend_busy", ExecutionState: core.ExecutionNotStarted, Origin: origin, OriginDetail: detail}
	}
	if IsUnavailable(err) {
		return &core.UpstreamFailure{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted, Origin: origin, OriginDetail: detail}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &core.UpstreamFailure{Code: "deadline_exceeded", ExecutionState: core.ExecutionUnknown, Origin: origin, OriginDetail: detail}
	}
	if errors.Is(err, context.Canceled) {
		return &core.UpstreamFailure{Code: "internal_error", ExecutionState: core.ExecutionUnknown, Origin: origin, OriginDetail: detail}
	}
	return &core.UpstreamFailure{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted, Origin: origin, OriginDetail: detail}
}

// failureOriginOf extracts the bounded failure-origin metadata of AD4 from a
// warm-prepare carrier, an explicit origin tag, or a CallError. It returns
// empty values for untagged raw errors — the classifier records no series for
// those (inventoried BLOCKED sub-case), it never guesses.
func failureOriginOf(err error) (core.FailureOrigin, string) {
	var warm *warmPrepareError
	if errors.As(err, &warm) {
		return core.OriginPreparation, warm.originDetail()
	}
	var tagged *originTaggedError
	if errors.As(err, &tagged) {
		return tagged.origin, tagged.detail
	}
	var callError *CallError
	if errors.As(err, &callError) {
		return callError.Origin, callError.OriginDetail
	}
	return "", ""
}

// decodeArguments re-materialises the exact client args for the SDK call while
// preserving number literals (json.Number) and object key order stability.
func decodeArguments(args json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

// canonicalSchema renders a wire schema as compact JSON so identical schemas
// always produce identical catalog bytes.
func canonicalSchema(schema any) (json.RawMessage, error) {
	switch typed := schema.(type) {
	case nil:
		return nil, nil
	case json.RawMessage:
		return compactJSON(typed)
	case []byte:
		return compactJSON(typed)
	default:
		encoded, err := json.Marshal(schema)
		if err != nil {
			return nil, fmt.Errorf("schema is not JSON: %w", err)
		}
		return compactJSON(encoded)
	}
}

func compactJSON(encoded []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(encoded)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, trimmed); err != nil {
		return nil, fmt.Errorf("schema is not valid JSON: %w", err)
	}
	return json.RawMessage(buffer.Bytes()), nil
}
