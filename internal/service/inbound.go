package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

const sessionIDHeader = "Mcp-Session-Id"

// InboundHandler is the inbound edge: it exposes exactly /mcp, authenticates
// every method, applies the admission bounds of the current generation and
// tracks live sessions.
type InboundHandler struct {
	next        http.Handler
	tokenHashes [][32]byte
	options     InboundOptions

	mu          sync.Mutex
	sessions    map[string]sessionRecord
	sdkSessions map[string]string
	sdkToClient map[string]string
	sdkFlights  map[string]chan struct{}
	lastSweep   time.Time
	logger      *observe.Logger
	metrics     *observe.Metrics
	mode        string

	// generator produces the server-owned correlation ID. Default is
	// observe.CorrelationID(""), but tests may replace it per-instance
	// before traffic; production never mutates it after construction.
	generator func() string

	// testBlockBEnrollmentGate is a nil-default test seam invoked at Block B
	// entry before h.mu.Lock(); production never sets it.
	testBlockBEnrollmentGate func(issuedID string)

	// testBootstrapEnrollmentGate is a nil-default test seam invoked after
	// ensureSDKSession returns (err == nil) and before h.mu.Lock() in the
	// bootstrap section; neither lock is held there. Production never sets it.
	testBootstrapEnrollmentGate func(clientSessionID, sdkSessionID string)

	// diagOnce guards the lazy standalone fallback owner construction.
	diagOnce            sync.Once
	fallbackDiagnostics *observe.HTTPDiagnostics
}

type sessionRecord struct {
	token        [32]byte
	lastSeen     time.Time
	epoch        uint64
	authDeadline time.Time
	claims       *auth.Claims
	// tokenExpiry bounds tokenless OAuth admission (claims exp); zero when
	// the token carried no exp claim.
	tokenExpiry time.Time
	// staticCredentialID is the credential a static bearer bound this
	// session to; empty for OAuth-bound records.
	staticCredentialID string
	// ref is the 32 lowercase hexadecimal diagnostic reference drawn once
	// when the live session was admitted; empty means the reference is
	// explicitly unavailable. It is retained only with the session.
	ref string
}

// SessionAdmission reports why a retained session can or cannot supply OAuth
// claims to a tokenless request. Static-bound records admit via their stored
// credential id inside the bind-relative authDeadline only.
func (h *InboundHandler) SessionAdmission(sessionID string) auth.SessionAdmissionOutcome {
	h.mu.Lock()
	defer h.mu.Unlock()
	rec, exists := h.sessions[sessionID]
	if !exists {
		return auth.SessionAdmissionOutcome{Reason: auth.AdmissionNotFound}
	}
	now := h.now()
	if rec.claims != nil {
		if !now.Before(rec.authDeadline) || (!rec.tokenExpiry.IsZero() && !now.Before(rec.tokenExpiry)) {
			return auth.SessionAdmissionOutcome{Reason: auth.AdmissionExpired}
		}
		return auth.SessionAdmissionOutcome{Claims: rec.claims, Reason: auth.AdmissionAdmitted}
	}
	if rec.staticCredentialID != "" {
		if !now.Before(rec.authDeadline) {
			return auth.SessionAdmissionOutcome{Reason: auth.AdmissionExpired}
		}
		return auth.SessionAdmissionOutcome{Reason: auth.AdmissionAdmitted, CredentialID: rec.staticCredentialID}
	}
	return auth.SessionAdmissionOutcome{Reason: auth.AdmissionUnauthenticated}
}

// CredentialPair is one accepted generation of static-token fingerprints
// plus the hash->credential-id map bound to the same generation. Loads are
// single and per-request: the inbound edge loads the pair once and threads
// that snapshot through authenticate, the binding gate, the session
// writers, and ctx static enrichment.
type CredentialPair struct {
	Hashes        [][32]byte
	CredentialIDs map[[32]byte]string
}

// loadCredentialPair returns the request's generation snapshot. When no
// Credentials accessor is dialed it falls back to the static Tokens option.
func (h *InboundHandler) loadCredentialPair() CredentialPair {
	if h.options.Credentials != nil {
		return h.options.Credentials()
	}
	return CredentialPair{Hashes: h.acceptedTokens()}
}

// presentedStaticID resolves the credential id for a presented static
// bearer (no claims) against the request pair snapshot; "" when the bearer
// resolves no id or is not a static bearer.
func presentedStaticID(pair CredentialPair, tokenHash [32]byte, claims *auth.Claims, hasBearer bool) string {
	if !hasBearer || claims != nil {
		return ""
	}
	return pair.CredentialIDs[tokenHash]
}

// applyAuthBinding folds an authenticating request's binding into rec. An
// OAuth bearer replaces claims/expiry and clears any static id; a static
// bearer resolving an id stores it and re-bases the deadline. A static
// bearer resolving no id supplies nothing, and a tokenless request
// preserves the stored binding (deadline included) untouched.
func applyAuthBinding(rec *sessionRecord, now time.Time, claims *auth.Claims, staticID string, hasBearer bool) {
	if !hasBearer {
		return
	}
	if claims != nil {
		rec.claims = claims
		rec.tokenExpiry = claims.ExpiresAt
		rec.staticCredentialID = ""
		rec.authDeadline = now.Add(8 * time.Hour)
		return
	}
	if staticID != "" {
		rec.claims = nil
		rec.tokenExpiry = time.Time{}
		rec.staticCredentialID = staticID
		rec.authDeadline = now.Add(8 * time.Hour)
	}
}

// setSDKSessionLocked records client->sdk and its exact inverse, deleting
// a stale reverse entry when the sdk id is replaced. Caller holds h.mu.
func (h *InboundHandler) setSDKSessionLocked(clientID, sdkSessionID string) {
	if h.sdkToClient == nil {
		h.sdkToClient = make(map[string]string)
	}
	if old := h.sdkSessions[clientID]; old != "" && old != sdkSessionID && h.sdkToClient[old] == clientID {
		delete(h.sdkToClient, old)
	}
	h.sdkSessions[clientID] = sdkSessionID
	h.sdkToClient[sdkSessionID] = clientID
}

// deleteSDKSessionLocked drops client->sdk and its inverse entry. Caller
// holds h.mu.
func (h *InboundHandler) deleteSDKSessionLocked(clientID string) {
	if old := h.sdkSessions[clientID]; old != "" && h.sdkToClient[old] == clientID {
		delete(h.sdkToClient, old)
	}
	delete(h.sdkSessions, clientID)
}

// Resolve implements auth.PrincipalResolver against the live session
// records. An empty sdkSessionID is the only ctx-identity branch; a
// non-empty id resolves record-first (reverse index, then identity
// fallback mirroring reapExpiredLocked) and never falls back to ctx when
// the record is missing, expired, or binding-mismatched.
func (h *InboundHandler) Resolve(ctx context.Context, sdkSessionID string) (*auth.Principal, bool) {
	if sdkSessionID == "" {
		if p := auth.PrincipalFromContext(ctx); p != nil {
			return p, true
		}
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	clientID, stored := h.sdkToClient[sdkSessionID]
	if !stored {
		clientID = sdkSessionID
	}
	rec, exists := h.sessions[clientID]
	if !exists {
		return nil, false
	}
	now := h.now()
	if !rec.authDeadline.IsZero() && !now.Before(rec.authDeadline) {
		return nil, false
	}
	var record *auth.Principal
	switch {
	case rec.claims != nil:
		if !rec.tokenExpiry.IsZero() && !now.Before(rec.tokenExpiry) {
			return nil, false
		}
		record = auth.PrincipalFromClaims(rec.claims)
	case rec.staticCredentialID != "":
		record = auth.StaticPrincipal(rec.staticCredentialID)
	default:
		return nil, false
	}
	// Binding defense: a presented ctx principal whose binding key differs
	// from the record's never borrows the record principal.
	if presented := presentedBindingKey(ctx); presented != "" {
		if bindingKeyOf(rec) != presented {
			return nil, false
		}
	}
	return record, true
}

// PrincipalResolver returns the handler as the auth.PrincipalResolver seam.
func (h *InboundHandler) PrincipalResolver() auth.PrincipalResolver { return h }

// presentedBindingKey is the ctx principal's binding key (OAuth iss/sub or
// static credential id), or "" when ctx carries no principal.
func presentedBindingKey(ctx context.Context) string {
	if claims := auth.ClaimsFromContext(ctx); claims != nil {
		return "oauth\x00" + claims.Issuer + "\x00" + claims.Subject
	}
	if p := auth.PrincipalFromContext(ctx); p != nil {
		if p.Kind == auth.PrincipalStatic {
			return "static\x00" + p.CredentialID
		}
		return "oauth\x00\x00" + p.Subject
	}
	return ""
}

func bindingKeyOf(rec sessionRecord) string {
	if rec.claims != nil {
		return "oauth\x00" + rec.claims.Issuer + "\x00" + rec.claims.Subject
	}
	if rec.staticCredentialID != "" {
		return "static\x00" + rec.staticCredentialID
	}
	return ""
}

// SessionClaims returns the OAuth claims retained for an admitted session.
func (h *InboundHandler) SessionClaims(sessionID string) (*auth.Claims, bool) {
	outcome := h.SessionAdmission(sessionID)
	if outcome.Reason == auth.AdmissionAdmitted {
		return outcome.Claims, true
	}
	return nil, false
}

// InboundBounds are the admission bounds of the currently published generation.
// Every zero field means "unbounded", i.e. today's behaviour; an empty
// AllowedHosts or AllowedOrigins list disables that check.
type InboundBounds struct {
	MaxRequestBytes int64
	MaxSessions     int
	SessionIdle     time.Duration
	AllowedHosts    []string
	AllowedOrigins  []string
}

// InboundOptions are the generation-aware admission options of the inbound
// edge. The accessors are consulted per request so a configuration reload that
// changes tokens or bounds takes effect without restarting the process.
type InboundOptions struct {
	Logger  *observe.Logger
	Metrics *observe.Metrics

	// Diagnostics supplies the shared outer completion owner. nil means the
	// handler claims through its own lazily built fallback owner using the
	// same logger, Now and private generator conventions.
	Diagnostics *observe.HTTPDiagnostics

	// Static bounds, used when Bound is nil.
	MaxRequestBytes int64
	MaxSessions     int
	SessionIdle     time.Duration
	AllowedHosts    []string
	AllowedOrigins  []string

	// Bound returns the bounds of the current generation. nil means the static
	// bounds above.
	Bound func() InboundBounds
	// Tokens returns the accepted token fingerprints of the current
	// generation. nil means the static slice passed to NewInboundHandler.
	Tokens func() [][32]byte
	// Credentials returns the accepted (hashes, hash->credential-id) pair
	// of the current generation from a single load. nil means the pair is
	// built from Tokens above with no credential ids.
	Credentials func() CredentialPair
	// Now is the reaping/expiry clock; nil means time.Now.
	Now func() time.Time

	// NewSessionRef draws one independent diagnostic reference for a newly
	// admitted live session. nil uses cryptographic generation. An error or
	// malformed value leaves the reference explicitly unavailable: no retry,
	// no derived fallback, no substitute identity.
	NewSessionRef func() (string, error)

	// ToolSurface owns the process-local projection incarnation associated
	// with each ordinary response-issued session.
	ToolSurface *ToolSurface

	// Mode is the explicit session mode for bridge_active_sessions
	// (R6/AC27): the serve composition root evaluates MCP_STATELESS once and
	// passes the same boolean decision here and to the streamable options.
	// Empty means stateful. The handler stores it verbatim after
	// normalization; it never infers the mode per request.
	Mode string
}

// NewInboundHandler exposes exactly /mcp and authenticates every method. Tokens
// are supplied as SHA-256 fingerprints so the handler does not retain secrets.
func NewInboundHandler(next http.Handler, tokenHashes [][32]byte, options ...InboundOptions) *InboundHandler {
	var opts InboundOptions
	if len(options) > 0 {
		opts = options[0]
	}
	handler := &InboundHandler{
		next:        next,
		tokenHashes: append([][32]byte(nil), tokenHashes...),
		options:     opts,
		sessions:    make(map[string]sessionRecord),
		sdkSessions: make(map[string]string),
		sdkToClient: make(map[string]string),
		sdkFlights:  make(map[string]chan struct{}),
		logger:      opts.Logger,
		metrics:     opts.Metrics,
		mode:        observe.SessionModeStateful,
		generator: func() string {
			return observe.CorrelationID("")
		},
	}
	if opts.Mode != "" {
		handler.mode = opts.Mode
	}
	if opts.ToolSurface != nil {
		opts.ToolSurface.registerReceivingMiddleware()
	}
	if opts.Metrics != nil {
		// R4/AD4: the bridge owns the auth/session stage recorder for the
		// process-scoped HTTP-level failure hook (auth middleware stays free
		// of metric dependencies). Last construction wins, mirroring the
		// existing process-scoped bind pattern.
		metrics := opts.Metrics
		observe.BindHTTPFailureStageRecorder(func(stage, reason string) {
			metrics.RecordError(observe.BridgeServerID, stage, reason)
		})
		// R5/AD3: the bridge owns the auth rejection recorder for the
		// process-scoped HTTP-level hook in the auth middleware (middleware
		// stays free of metric dependencies). Last construction wins,
		// mirroring the existing process-scoped bind pattern.
		observe.BindAuthRejectionRecorder(func(reason string) {
			metrics.RecordAuthRejection(reason)
		})
		// R6/AD5: the bridge owns the process-scoped leaf-seam inflight
		// recorder for the upstream runtime (runtime stays free of a Metrics
		// dependency). Last construction wins, mirroring the existing
		// process-scoped bind pattern.
		observe.BindInflightRecorder(func(server, operation string, delta int) {
			metrics.AdjustInflight(server, operation, delta)
		})
	}
	return handler
}

// ensureSDKSession creates a fresh SDK-owned stateful session for an admitted
// client session ID that the SDK lost. It runs without h.mu; callers publish
// its result under h.mu only while their reservation remains current.
func (h *InboundHandler) ensureSDKSession(ctx context.Context, origin *http.Request) (string, error) {
	initialize := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"rehydrate","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"mcp-bridge-rehydrator","version":"1"}}}`)).WithContext(ctx)
	initialize.Header.Set("X-Mcp-Bridge-Rehydration", "initialize")
	initialize.Host = origin.Host
	initialize.Header.Set("Content-Type", "application/json")
	initialize.Header.Set("Accept", "application/json, text/event-stream")
	initialize.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	if authorization := origin.Header.Get("Authorization"); authorization != "" {
		initialize.Header.Set("Authorization", authorization)
	}
	parseResponse := func(body []byte) map[string]json.RawMessage {
		var response map[string]json.RawMessage
		if err := json.Unmarshal(body, &response); err == nil && response != nil {
			return response
		}
		for len(body) > 0 {
			line := body
			if newline := bytes.IndexByte(body, '\n'); newline >= 0 {
				line, body = body[:newline], body[newline+1:]
			} else {
				body = nil
			}
			line = bytes.TrimSpace(line)
			if bytes.HasPrefix(line, []byte("data:")) {
				data := bytes.TrimSpace(line[len("data:"):])
				if err := json.Unmarshal(data, &response); err == nil && response != nil {
					return response
				}
			}
		}
		return nil
	}
	validInitializeResponse := func(body []byte) bool {
		if len(bytes.TrimSpace(body)) == 0 {
			return false
		}
		response := parseResponse(body)
		if response == nil {
			return false
		}
		var jsonrpc string
		if err := json.Unmarshal(response["jsonrpc"], &jsonrpc); err != nil || jsonrpc != "2.0" {
			return false
		}
		if _, hasResult := response["result"]; !hasResult {
			return false
		}
		if _, hasError := response["error"]; hasError {
			return false
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(response["result"], &result); err != nil || result == nil {
			return false
		}
		protocolVersion, hasProtocolVersion := result["protocolVersion"]
		if !hasProtocolVersion {
			return false
		}
		var version string
		if err := json.Unmarshal(protocolVersion, &version); err != nil || len(strings.TrimSpace(version)) == 0 {
			return false
		}
		return true
	}
	hasJSONRPCError := func(body []byte) bool {
		response := parseResponse(body)
		if response == nil {
			return false
		}
		_, hasError := response["error"]
		return hasError
	}
	deleteSession := func(sdkID string) {
		if sdkID == "" {
			return
		}
		remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil).WithContext(ctx)
		remove.Host = origin.Host
		remove.Header.Set(sessionIDHeader, sdkID)
		remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		if authorization := origin.Header.Get("Authorization"); authorization != "" {
			remove.Header.Set("Authorization", authorization)
		}
		h.next.ServeHTTP(httptest.NewRecorder(), remove)
		if h.options.ToolSurface != nil {
			h.options.ToolSurface.sweepRetainedResults()
		}
	}

	response := httptest.NewRecorder()
	h.next.ServeHTTP(response, initialize)
	sdkID := response.Header().Get(sessionIDHeader)
	if response.Code != http.StatusOK || sdkID == "" || !validInitializeResponse(response.Body.Bytes()) {
		deleteSession(sdkID)
		return "", errors.New("SDK session initialization failed")
	}
	initialized := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)).WithContext(ctx)
	initialized.Header.Set("X-Mcp-Bridge-Rehydration", "initialized")
	initialized.Host = origin.Host
	initialized.Header.Set("Content-Type", "application/json")
	initialized.Header.Set("Accept", "application/json, text/event-stream")
	initialized.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	initialized.Header.Set(sessionIDHeader, sdkID)
	if authorization := origin.Header.Get("Authorization"); authorization != "" {
		initialized.Header.Set("Authorization", authorization)
	}
	initializedResponse := httptest.NewRecorder()
	h.next.ServeHTTP(initializedResponse, initialized)
	if initializedResponse.Code < http.StatusOK || initializedResponse.Code >= http.StatusMultipleChoices ||
		hasJSONRPCError(initializedResponse.Body.Bytes()) {
		deleteSession(sdkID)
		return "", errors.New("SDK session initialization failed")
	}
	return sdkID, nil
}

func (h *InboundHandler) bounds() InboundBounds {
	if h.options.Bound != nil {
		return h.options.Bound()
	}
	return InboundBounds{
		MaxRequestBytes: h.options.MaxRequestBytes,
		MaxSessions:     h.options.MaxSessions,
		SessionIdle:     h.options.SessionIdle,
		AllowedHosts:    h.options.AllowedHosts,
		AllowedOrigins:  h.options.AllowedOrigins,
	}
}

// publishActiveSessionsLocked sets bridge_active_sessions for the stored
// explicit mode from the authoritative session store count (R6/AC27). Caller
// holds h.mu. Every mutation cluster that adds, removes, or retires a session
// calls this on its way out of the lock, so create, expiry, DELETE, and
// teardown all publish from the store — there is no eviction decrement
// (blocked sub-case, consistent with AC23).
func (h *InboundHandler) publishActiveSessionsLocked() {
	if h.metrics == nil {
		return
	}
	h.metrics.SetActiveSessions(h.mode, len(h.sessions))
}

// liveSessions reports the number of tracked sessions; tests use it to pin the
// session bookkeeping.
func (h *InboundHandler) liveSessions() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

func (h *InboundHandler) acceptedTokens() [][32]byte {
	if h.options.Tokens != nil {
		if tokens := h.options.Tokens(); tokens != nil {
			return tokens
		}
	}
	return h.tokenHashes
}

func (h *InboundHandler) now() time.Time {
	if h.options.Now != nil {
		return h.options.Now()
	}
	return time.Now()
}

// defaultSessionRef draws one independent 128-bit reference cryptographically.
func defaultSessionRef() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(random[:]), nil
}

// newSessionRef draws the diagnostic reference for a newly admitted live
// session. One entropy failure or malformed draw leaves it explicitly
// unavailable: no retry, no recursive logging, no derived fallback.
func (h *InboundHandler) newSessionRef() (string, bool) {
	generate := h.options.NewSessionRef
	if generate == nil {
		generate = defaultSessionRef
	}
	ref, err := generate()
	if err != nil || !validDiagnosticRefShape(ref) {
		return "", false
	}
	return ref, true
}

// validDiagnosticRefShape reports whether the value is the only reference
// shape the typed schema allows: 32 lowercase hexadecimal characters.
func validDiagnosticRefShape(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (h *InboundHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Work on a request-local clone so diagnostic and admission header
	// normalization never mutates the caller's request.
	r = r.Clone(r.Context())
	// The existing outer owner is claimed first; when none is present (a
	// standalone inner deployment) the handler claims through its own lazily
	// built fallback owner using the same logger, clock and generator.
	diagnostics := h.diagnostics()
	writer, r, lease := diagnostics.Claim(w, r)
	if lease.OwnsCompletion() {
		// The claimant lease finalizes the single terminal record on normal
		// return and panic unwinding alike: no recover, no synthetic 500.
		defer lease.Finish()
	}
	// Actual dispatch classification: requests reaching this handler that were
	// not already classified as OAuth-protected were dispatched directly to
	// the inbound edge. First-wins keeps the earlier oauth_protected label.
	observe.ContributeHTTP(r.Context(), observe.HTTPDecision{RouteOutcome: "inbound_direct"})

	var captured *bodyCapture
	var bounded *limitObserver

	// The first decisive admission rejection, recorded exactly at the boundary
	// that rejected the request, in the legacy stage/reason vocabulary.
	var rejection legacyRejection

	// Owned failure state, set exactly at the boundary of failure.
	counted := false // Track whether metrics should be recorded (not for early 404)

	// Request-timing start captured immediately before the defer below is
	// registered (AD1), so the measured interval spans the inbound-handler
	// lifetime through completion, including the post-boundary pre-dispatch
	// gates and the upstream call.
	started := time.Now()

	// The legacy summarisation defer is registered after claimant Finish so
	// LIFO unwinding runs it first: it reads the SAME owner observation the
	// body/delivery classifiers use, then contributes legacy evidence.
	defer func() {
		// Metrics: only for routed requests (not early 404).
		// "early404 previously returned before metrics defer; new logging must not silently start counting it."
		if h.metrics != nil && counted {
			obs := observe.HTTPResponseObservation(r.Context())
			outcome := "success"
			if obs.Status >= http.StatusBadRequest || obs.WriteFailure != observe.HTTPWriteNone {
				outcome = "failure"
			}
			operation := inboundOperation(r, captured)
			h.metrics.RecordRequest(operation, outcome)
			// One idempotent finish: the duration observation happens in the
			// same single deferred body as the counter, so cancel, timeout and
			// panic paths each observe exactly once, as failure when failed.
			h.metrics.RecordRequestDuration(observe.BridgeServerID, operation, outcome, time.Since(started).Seconds())
		}

		if h.logger != nil {
			obs := observe.HTTPResponseObservation(r.Context())
			// Legacy classification from the owner observation.
			legacyStage, legacyReason, operation := h.legacyClassification(r, obs, captured, rejection)

			observe.ContributeLegacyEvidence(r.Context(), observe.HTTPLegacyEvidence{
				Stage: legacyStage, Reason: legacyReason, Operation: operation,
			})
		}
	}()

	if r.URL.Path != "/mcp" {
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			FailureStage: "route", FailureReason: "route_not_found",
			AuthMode: "none",
		})
		http.NotFound(writer, r)
		return
	}

	// Now count metrics for the rest of the request.
	counted = true
	requestID := observe.CorrelationID(r.Header.Get("X-Request-ID"))
	r.Header.Set("X-Request-ID", requestID)
	writer.Header().Set("X-Request-ID", requestID)
	captured = captureRequestMethod(r)

	bounds := h.bounds()
	if !hostAllowed(bounds.AllowedHosts, r.Host) {
		rejection = legacyRejection{"host_admission", "host_rejected"}
		if h.metrics != nil {
			// R5/AD3: live host gate maps to host_origin_rejected.
			h.metrics.RecordAuthRejection(observe.AuthRejectionReasonHostOriginRejected)
		}
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			FailureStage: "host", FailureReason: "host_rejected",
		})
		http.Error(writer, "forbidden", http.StatusForbidden)
		return
	}
	if !originAllowed(bounds.AllowedOrigins, r.Header.Get("Origin")) {
		rejection = legacyRejection{"origin_admission", "origin_rejected"}
		if h.metrics != nil {
			// R5/AD3: live origin gate maps to host_origin_rejected.
			h.metrics.RecordAuthRejection(observe.AuthRejectionReasonHostOriginRejected)
		}
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			FailureStage: "origin", FailureReason: "origin_rejected",
		})
		http.Error(writer, "forbidden", http.StatusForbidden)
		return
	}
	if limits := bounds.MaxRequestBytes; limits > 0 {
		if declared := r.ContentLength; declared > limits {
			rejection = legacyRejection{"request_limits", "request_too_large"}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "body_limit", FailureReason: "request_too_large",
			})
			http.Error(writer, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		// The native writer (not the facade) is passed so net/http's
		// close-on-limit signalling reaches the connection directly; the typed
		// limit error is observed as it passes through without extra reads.
		bounded = &limitObserver{ReadCloser: http.MaxBytesReader(observe.NativeHTTPWriter(r.Context(), writer), r.Body, limits)}
		r.Body = bounded
	}

	// One generation load per request, threaded through authenticate, the
	// binding gate, the session writers, and ctx static enrichment below.
	pair := h.loadCredentialPair()
	tokenHash, ok := h.authenticate(r, pair)
	if !ok {
		writer.Header().Set("WWW-Authenticate", "Bearer")
		rejection = legacyRejection{"client_auth", "client_auth_failed"}
		if h.metrics != nil {
			// R5/AD3: the rejected-credential static_invalid subcase is a
			// presented-credential rejection (jwt_invalid); the distinct
			// missing-credential subcase below records missing_token.
			h.metrics.RecordAuthRejection(observe.AuthRejectionReasonJWTInvalid)
		}
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			FailureStage: "inner_credential", FailureReason: "static_invalid",
			AuthMode: "static", CredentialState: "rejected",
			// The session entry and comparator were not evaluated at this
			// boundary; only header presence (its own slot) is observed.
			SessionState: "not_evaluated",
		})
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
		return
	}

	hasBearer := r.Header.Get("Authorization") != ""
	presentedID := presentedStaticID(pair, tokenHash, auth.ClaimsFromContext(r.Context()), hasBearer)
	if presentedID != "" {
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.StaticPrincipal(presentedID)))
	}

	sessionID := r.Header.Get(sessionIDHeader)
	sdkSessionID := sessionID
	rClone := r.Clone(r.Context())
	removeHeaderCaseInsensitive(rClone.Header, exposureEpochHeaderName)
	var requestMethod string
	if sessionID != "" && r.Method == http.MethodPost && rClone.Body != nil {
		originalBody := rClone.Body
		body, err := io.ReadAll(originalBody)
		if err != nil {
			var maxBytes *http.MaxBytesError
			if errors.As(err, &maxBytes) {
				rejection = legacyRejection{"request_limits", "request_too_large"}
				observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
					FailureStage: "body_limit", FailureReason: "request_too_large",
				})
				http.Error(writer, "request too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(writer, "bad request", http.StatusBadRequest)
			}
			return
		}
		rClone.Body = requestBody{Reader: bytes.NewReader(body), Closer: originalBody}
		var request struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &request)
		requestMethod = request.Method
	}
	initializeRehydration := r.Method == http.MethodPost && requestMethod == "initialize"
	var rehydrated bool
	var setupFlight chan struct{}
	var setupRef string
	if sessionID != "" {
		missingSessionCredential := false
		forwardUnknownMethod := false
		var refAvailable bool
		deleteUnknown := false
		identityConflict := false
		atCapacity := false
		var setupFailed bool
		var needsBootstrap bool
		var waitFlight chan struct{}
		h.mu.Lock()
		now := h.now()
		retiredOwners := h.reapExpiredLocked(now)
		bound, exists := h.sessions[sessionID]
		bindingMatch := exists && subtle.ConstantTimeCompare(bound.token[:], tokenHash[:]) == 1
		incomingClaims := auth.ClaimsFromContext(r.Context())
		if exists && !bindingMatch && incomingClaims != nil && bound.claims != nil {
			if incomingClaims.Subject != bound.claims.Subject || incomingClaims.Issuer != bound.claims.Issuer {
				identityConflict = true
			} else {
				bound.token = tokenHash
				bindingMatch = true
			}
		}
		if exists && !bindingMatch && !identityConflict && hasBearer {
			// Cross-kind / cross-credential gate: an OAuth bearer never
			// claims a static-bound record and vice versa; a static bearer
			// rebinds only to its own credential, and a bearer resolving
			// no credential id conflicts fail-closed (record unchanged).
			switch {
			case incomingClaims != nil && bound.claims == nil:
				identityConflict = true
			case incomingClaims == nil && bound.claims != nil:
				identityConflict = true
			case incomingClaims == nil && bound.claims == nil && bound.staticCredentialID != "":
				if presentedID != "" && presentedID == bound.staticCredentialID {
					bound.token = tokenHash
					bindingMatch = true
				} else {
					identityConflict = true
				}
			}
		}
		if !exists {
			switch {
			case r.Method == http.MethodDelete:
				delete(h.sessions, sessionID)
				h.deleteSDKSessionLocked(sessionID)
				delete(h.sdkFlights, sessionID)
				deleteUnknown = true
			case r.Header.Get("Authorization") == "" && auth.ClaimsFromContext(r.Context()) == nil:
				missingSessionCredential = true
			case r.Method != http.MethodPost && r.Method != http.MethodGet:
				forwardUnknownMethod = true
				rClone.Header.Del(sessionIDHeader)
			case bounds.MaxSessions > 0 && len(h.sessions) >= bounds.MaxSessions:
				atCapacity = true
			default:
				ref, drawn := h.newSessionRef()
				setupRef = ref
				claims := auth.ClaimsFromContext(r.Context())
				bound = sessionRecord{
					token: tokenHash, lastSeen: now, claims: claims, ref: ref,
				}
				applyAuthBinding(&bound, now, claims, presentedID, hasBearer)
				h.sessions[sessionID] = bound
				exists = true
				bindingMatch = true
				rehydrated = true
				refAvailable = drawn
				setupFlight = make(chan struct{})
				h.sdkFlights[sessionID] = setupFlight
				needsBootstrap = !initializeRehydration
			}
		}
		if bindingMatch && !rehydrated {
			if mapped := h.sdkSessions[sessionID]; mapped != "" {
				sdkSessionID = mapped
			} else if flight := h.sdkFlights[sessionID]; flight != nil {
				waitFlight = flight
			} else {
				sdkSessionID = sessionID
			}
		}
		if bindingMatch && !needsBootstrap && waitFlight == nil {
			// Renewal writer: an authenticating bearer replaces the binding
			// (OAuth clears the static id, static stores its id); a
			// tokenless request preserves claims, expiry, static id, and
			// deadline, updating only lastSeen.
			bound.lastSeen = now
			applyAuthBinding(&bound, now, incomingClaims, presentedID, hasBearer)
			h.sessions[sessionID] = bound
			if initializeRehydration && rehydrated {
				rClone.Header.Del(sessionIDHeader)
			} else {
				rClone.Header.Set(sessionIDHeader, sdkSessionID)
			}
			if bound.epoch != 0 {
				rClone.Header.Set(exposureEpochHeaderName, strconv.FormatUint(bound.epoch, 10))
			}
		}
		h.publishActiveSessionsLocked()
		h.mu.Unlock()
		if needsBootstrap {
			var err error
			var retiredBootstrapOwner projectionOwner
			sdkSessionID, err = h.ensureSDKSession(r.Context(), r)
			if err == nil && h.testBootstrapEnrollmentGate != nil {
				h.testBootstrapEnrollmentGate(sessionID, sdkSessionID)
			}
			cleanupSDKID := ""
			h.mu.Lock()
			bound, exists = h.sessions[sessionID]
			setupOwned := exists && setupFlight != nil && h.sdkFlights[sessionID] == setupFlight &&
				bound.ref == setupRef && subtle.ConstantTimeCompare(bound.token[:], tokenHash[:]) == 1
			if err == nil && setupOwned && h.options.ToolSurface != nil {
				if bound.epoch == 0 {
					owner, ownerErr := h.options.ToolSurface.newLiveOwner(sdkSessionID)
					if ownerErr != nil {
						err = ownerErr
						cleanupSDKID = sdkSessionID
					} else {
						bound.epoch = owner.epoch
					}
				} else if sdkSessionID != sessionID {
					// Branch T: Block B minted bound.epoch (E1) for the
					// issued ID while the setup flight was open. Mint and
					// register E2 for sdkSessionID, overwrite the record
					// epoch, and retire (sessionID, E1) from liveOwners —
					// all under h.mu. Projection cleanup runs below,
					// after h.mu.Unlock().
					owner, ownerErr := h.options.ToolSurface.newLiveOwner(sdkSessionID)
					if ownerErr != nil {
						err = ownerErr
						cleanupSDKID = sdkSessionID
						retiredBootstrapOwner = projectionOwner{kind: projectionSession, sessionID: sessionID, epoch: bound.epoch}
						h.options.ToolSurface.retireLiveOwnerAtInboundLock(retiredBootstrapOwner)
					} else {
						retiredBootstrapOwner = projectionOwner{kind: projectionSession, sessionID: sessionID, epoch: bound.epoch}
						bound.epoch = owner.epoch
						h.options.ToolSurface.retireLiveOwnerAtInboundLock(retiredBootstrapOwner)
					}
				}
			}
			if err != nil || !setupOwned {
				if setupOwned {
					delete(h.sessions, sessionID)
					h.deleteSDKSessionLocked(sessionID)
				} else if err == nil {
					cleanupSDKID = sdkSessionID
				}
				setupFailed = true
				bindingMatch = false
			} else {
				bound.lastSeen = h.now()
				h.sessions[sessionID] = bound
				h.setSDKSessionLocked(sessionID, sdkSessionID)
				rClone.Header.Set(sessionIDHeader, sdkSessionID)
				if bound.epoch != 0 {
					rClone.Header.Set(exposureEpochHeaderName, strconv.FormatUint(bound.epoch, 10))
				}
			}
			if h.sdkFlights[sessionID] == setupFlight {
				delete(h.sdkFlights, sessionID)
				close(setupFlight)
			}
			h.publishActiveSessionsLocked()
			h.mu.Unlock()
			if retiredBootstrapOwner.epoch != 0 {
				h.options.ToolSurface.cleanupRetiredOwner(retiredBootstrapOwner)
				h.options.ToolSurface.retireRetainedResultNamespace(retiredBootstrapOwner)
			}
			if cleanupSDKID != "" {
				remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil).WithContext(r.Context())
				remove.Host = r.Host
				remove.Header.Set(sessionIDHeader, cleanupSDKID)
				remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
				if authorization := r.Header.Get("Authorization"); authorization != "" {
					remove.Header.Set("Authorization", authorization)
				}
				h.next.ServeHTTP(httptest.NewRecorder(), remove)
			}
		}
		if waitFlight != nil {
			select {
			case <-waitFlight:
				h.mu.Lock()
				bound, exists = h.sessions[sessionID]
				bindingMatch = exists && subtle.ConstantTimeCompare(bound.token[:], tokenHash[:]) == 1
				sdkSessionID = h.sdkSessions[sessionID]
				if bindingMatch && sdkSessionID != "" {
					now = h.now()
					bound.lastSeen = now
					h.sessions[sessionID] = bound
					rClone.Header.Set(sessionIDHeader, sdkSessionID)
					if bound.epoch != 0 {
						rClone.Header.Set(exposureEpochHeaderName, strconv.FormatUint(bound.epoch, 10))
					}
				} else {
					setupFailed = true
					bindingMatch = false
				}
				h.publishActiveSessionsLocked()
				h.mu.Unlock()
			case <-r.Context().Done():
				setupFailed = true
				bindingMatch = false
			}
		}
		h.cleanupRetiredOwners(retiredOwners)
		if h.options.ToolSurface != nil {
			h.options.ToolSurface.sweepRetainedResults()
		}
		if deleteUnknown {
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				SessionState: "absent", BindingRelation: "not_evaluated",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: "not_applicable", State: "absent", Binding: "not_evaluated",
			})
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		if missingSessionCredential {
			rejection = legacyRejection{"client_auth", "client_auth_failed"}
			if h.metrics != nil {
				h.metrics.RecordError(observe.BridgeServerID, observe.ErrorStageAuth, observe.ErrorReasonNone)
				// R5/AD3: the CredentialState=missing static_invalid subcase
				// is a missing-credential rejection, not an invalid token.
				h.metrics.RecordAuthRejection(observe.AuthRejectionReasonMissingToken)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "inner_credential", FailureReason: "static_invalid",
				AuthMode: "static", CredentialState: "missing",
				SessionState: "absent", BindingRelation: "not_evaluated",
			})
			writer.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		if atCapacity {
			rejection = legacyRejection{"session_admission", "session_capacity"}
			if h.metrics != nil {
				h.metrics.RecordError(observe.BridgeServerID, observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed)
				// R5/AD12: capacity refusal of a supplied session; no session
				// was created and nothing was evicted.
				h.metrics.RecordSessionEvent(observe.SessionEventRejected)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "capacity", FailureReason: "session_capacity",
			})
			http.Error(writer, "session cap reached", http.StatusServiceUnavailable)
			return
		}
		if setupFailed {
			rejection = legacyRejection{"session_admission", "session_unavailable"}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "unavailable", FailureReason: "unavailable",
				SessionState: "absent", BindingRelation: "not_evaluated",
			})
			http.Error(writer, "session unavailable", http.StatusServiceUnavailable)
			return
		}
		if identityConflict {
			if h.metrics != nil {
				h.metrics.RecordError(observe.BridgeServerID, observe.ErrorStageSession, observe.ErrorReasonNone)
				// R5/AD3: inbound session resolution rejecting a supplied
				// session whose fingerprint mismatched, before dispatch.
				h.metrics.RecordAuthRejection(observe.AuthRejectionReasonUnknownSession)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "session", FailureReason: "session_fingerprint_mismatch",
				SessionState: "existing", BindingRelation: "mismatch",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: diagnosticRefState(bound.ref), Ref: bound.ref,
				State: "existing", Binding: "mismatch",
			})
			rejection = legacyRejection{"session_admission", "session_auth_failed"}
			writer.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !bindingMatch && !forwardUnknownMethod {
			// An existing entry bound to a different bearer: the comparator
			// mismatched. The live reference appears in the server record
			// only; it is never written to the response.
			if h.metrics != nil {
				h.metrics.RecordError(observe.BridgeServerID, observe.ErrorStageSession, observe.ErrorReasonNone)
				// R5/AD3: inbound session resolution rejecting a supplied
				// session whose fingerprint mismatched, before dispatch.
				h.metrics.RecordAuthRejection(observe.AuthRejectionReasonUnknownSession)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "session", FailureReason: "session_fingerprint_mismatch",
				SessionState: "existing", BindingRelation: "mismatch",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: diagnosticRefState(bound.ref), Ref: bound.ref,
				State: "existing", Binding: "mismatch",
			})
			rejection = legacyRejection{"session_admission", "session_auth_failed"}
			http.Error(writer, "session not found", http.StatusNotFound)
			return
		}
		if rehydrated {
			if h.metrics != nil {
				// R5/AD12: the emitted rehydrated SessionState maps verbatim
				// to the rehydrated session event (supplied unknown-session
				// rehydration, never the server-issued created path).
				h.metrics.RecordSessionEvent(observe.SessionEventRehydrated)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				SessionState: "rehydrated", BindingRelation: "not_evaluated",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: refEvidenceState(bound.ref, refAvailable), Ref: bound.ref,
				State: "rehydrated", Binding: "not_evaluated",
			})
		} else if bindingMatch {
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				SessionState: "existing", BindingRelation: "match",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: diagnosticRefState(bound.ref), Ref: bound.ref,
				State: "existing", Binding: "match",
			})
		}
	} else {
		// Creating a new session: enforce the session cap after reaping.
		if maximum := bounds.MaxSessions; maximum > 0 {
			h.mu.Lock()
			now := h.now()
			retiredOwners := h.reapExpiredLocked(now)
			atCapacity := len(h.sessions) >= maximum
			h.mu.Unlock()
			h.cleanupRetiredOwners(retiredOwners)
			if h.options.ToolSurface != nil {
				h.options.ToolSurface.sweepRetainedResults()
			}
			if atCapacity {
				rejection = legacyRejection{"session_admission", "session_capacity"}
				if h.metrics != nil {
					h.metrics.RecordError(observe.BridgeServerID, observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed)
					// R5/AD12: capacity refusal with no supplied session;
					// branches are mutually exclusive, no session was created
					// and nothing was evicted.
					h.metrics.RecordSessionEvent(observe.SessionEventRejected)
				}
				observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
					FailureStage: "capacity", FailureReason: "session_capacity",
				})
				http.Error(writer, "session cap reached", http.StatusServiceUnavailable)
				return
			}
		}
	}

	// Preserve the existing server-owned correlation ID hygiene on the clone.
	rClone.Header.Del("X-Mcp-Bridge-Internal-Request-Id")
	if internalID := observe.HTTPRequestID(r.Context()); internalID != "" {
		rClone.Header.Set("X-Mcp-Bridge-Internal-Request-Id", internalID)
	}
	mappedSDKRequest := false
	if sessionID != "" {
		h.mu.Lock()
		mappedSDKRequest = h.sdkSessions[sessionID] != "" && h.sdkSessions[sessionID] == sdkSessionID
		h.mu.Unlock()
	}
	responseObserver := &inboundResponseObserver{ResponseWriter: writer}
	if rehydrated && initializeRehydration {
		responseObserver.clientSessionID = sessionID
		responseObserver.rewriteSessionID = true
	}
	h.next.ServeHTTP(responseObserver, rClone)
	if mappedSDKRequest && responseObserver.missingSession() {
		h.mu.Lock()
		record, exists := h.sessions[sessionID]
		var retiredOwner projectionOwner
		if exists && h.sdkSessions[sessionID] == sdkSessionID {
			delete(h.sessions, sessionID)
			h.deleteSDKSessionLocked(sessionID)
			if record.epoch != 0 && h.options.ToolSurface != nil {
				retiredOwner = projectionOwner{kind: projectionSession, sessionID: sdkSessionID, epoch: record.epoch}
				h.options.ToolSurface.retireLiveOwnerAtInboundLock(retiredOwner)
			}
		}
		h.publishActiveSessionsLocked()
		h.mu.Unlock()
		if retiredOwner.epoch != 0 {
			h.options.ToolSurface.cleanupRetiredOwner(retiredOwner)
			h.options.ToolSurface.retireRetainedResultNamespace(retiredOwner)
		}
	}
	var maxBytes *http.MaxBytesError
	if bounded != nil && errors.As(bounded.observed, &maxBytes) {
		// The typed limit error was observed while the delegated handler read
		// the body: the first decisive cause is the admission bound, not the
		// rejected dispatch status it produced.
		rejection = legacyRejection{"request_limits", "request_too_large"}
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			FailureStage: "body_limit", FailureReason: "request_too_large",
		})
	} else {
		obs := observe.HTTPResponseObservation(r.Context())
		if obs.WriteFailure != observe.HTTPWriteNone {
			// Only an actual delegated write failure establishes the delivery
			// stage; observing a normal Write or Flush is not a failure and a
			// successful delivery keeps stage "none".
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				FailureStage: "unavailable", FailureReason: writeFailureReasonFrom(obs.WriteFailure),
			})
		}
	}

	if rehydrated && initializeRehydration && sessionID != "" {
		issuedID := responseObserver.sdkSessionID
		if issuedID == "" {
			issuedID = writer.Header().Get(sessionIDHeader)
		}
		cleanupSDKID := ""
		h.mu.Lock()
		record, exists := h.sessions[sessionID]
		setupOwned := exists && setupFlight != nil && h.sdkFlights[sessionID] == setupFlight &&
			record.ref == setupRef && subtle.ConstantTimeCompare(record.token[:], tokenHash[:]) == 1
		if issuedID != "" && setupOwned {
			record.lastSeen = h.now()
			if record.epoch == 0 && h.options.ToolSurface != nil {
				owner, err := h.options.ToolSurface.newLiveOwner(issuedID)
				if err == nil {
					record.epoch = owner.epoch
				} else {
					cleanupSDKID = issuedID
				}
			}
			if cleanupSDKID == "" {
				h.sessions[sessionID] = record
				h.setSDKSessionLocked(sessionID, issuedID)
			} else {
				delete(h.sessions, sessionID)
				h.deleteSDKSessionLocked(sessionID)
			}
		} else {
			if setupOwned {
				delete(h.sessions, sessionID)
				h.deleteSDKSessionLocked(sessionID)
			}
			if issuedID != "" {
				cleanupSDKID = issuedID
			}
		}
		if setupFlight != nil && h.sdkFlights[sessionID] == setupFlight {
			delete(h.sdkFlights, sessionID)
			close(setupFlight)
		}
		h.publishActiveSessionsLocked()
		h.mu.Unlock()
		if cleanupSDKID != "" {
			remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil).WithContext(r.Context())
			remove.Host = r.Host
			remove.Header.Set(sessionIDHeader, cleanupSDKID)
			remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
			if authorization := r.Header.Get("Authorization"); authorization != "" {
				remove.Header.Set("Authorization", authorization)
			}
			h.next.ServeHTTP(httptest.NewRecorder(), remove)
		}
	}
	issuedID := writer.Header().Get(sessionIDHeader)
	if h.testBlockBEnrollmentGate != nil && issuedID != "" && r.Method != http.MethodDelete &&
		!(rehydrated && initializeRehydration && sessionID != "") {
		h.testBlockBEnrollmentGate(issuedID)
	}
	if issuedID != "" && r.Method != http.MethodDelete &&
		!(rehydrated && initializeRehydration && sessionID != "") {
		h.mu.Lock()
		record, exists := h.sessions[issuedID]
		created := !exists
		var ref string
		refAvailable := true
		now := h.now()
		claims := auth.ClaimsFromContext(r.Context())
		if exists {
			// A response-issued identifier for an already tracked session
			// replaces the record without redrawing its reference or epoch.
			// CR24: an authenticating bearer replaces the binding; a
			// tokenless request preserves claims/expiry/static id/deadline.
			record.token = tokenHash
			record.lastSeen = now
			applyAuthBinding(&record, now, claims, presentedID, hasBearer)
			ref = record.ref
		} else {
			// An admitted live session was created: draw its one independent
			// diagnostic reference and retain it only with this session.
			ref, refAvailable = h.newSessionRef()
			record = sessionRecord{
				token: tokenHash, lastSeen: now, claims: claims, ref: ref,
			}
			applyAuthBinding(&record, now, claims, presentedID, hasBearer)
		}
		if record.epoch == 0 && h.options.ToolSurface != nil {
			owner, err := h.options.ToolSurface.newLiveOwner(issuedID)
			if err != nil {
				panic(err)
			}
			record.epoch = owner.epoch
		}
		h.sessions[issuedID] = record
		h.publishActiveSessionsLocked()
		h.mu.Unlock()
		if created && sessionID == "" {
			// Terminal created evidence; no comparator ran, and the reference
			// is the pseudonym recorded with the new session only.
			if h.metrics != nil {
				// R5/AD12: the emitted created SessionState maps verbatim to
				// the created session event (server-issued new session only).
				h.metrics.RecordSessionEvent(observe.SessionEventCreated)
			}
			observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
				SessionState: "created", BindingRelation: "not_evaluated",
			})
			observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
				RefState: refEvidenceState(ref, refAvailable), Ref: ref,
				State: "created", Binding: "not_evaluated",
			})
		}
	} else if sessionID == "" {
		// The request proceeded without a supplied or issued session.
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{
			SessionState: "not_supplied", BindingRelation: "not_evaluated",
		})
		observe.ContributeSessionEvidence(r.Context(), observe.HTTPSessionEvidence{
			RefState: "not_applicable", State: "not_supplied", Binding: "not_evaluated",
		})
	}

	if r.Method == http.MethodDelete && sessionID != "" {
		h.mu.Lock()
		record, exists := h.sessions[sessionID]
		sdkSessionID := h.sdkSessions[sessionID]
		if sdkSessionID == "" {
			sdkSessionID = sessionID
		}
		delete(h.sessions, sessionID)
		h.deleteSDKSessionLocked(sessionID)
		var retiredOwner projectionOwner
		if exists && record.epoch != 0 && h.options.ToolSurface != nil {
			retiredOwner = projectionOwner{kind: projectionSession, sessionID: sdkSessionID, epoch: record.epoch}
			h.options.ToolSurface.retireLiveOwnerAtInboundLock(retiredOwner)
		}
		h.publishActiveSessionsLocked()
		h.mu.Unlock()
		if retiredOwner.epoch != 0 {
			h.options.ToolSurface.cleanupRetiredOwner(retiredOwner)
			h.options.ToolSurface.retireRetainedResultNamespace(retiredOwner)
		}
		if sdkSessionID != "" {
			remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
			remove.Header.Set(sessionIDHeader, sdkSessionID)
			remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
			h.next.ServeHTTP(httptest.NewRecorder(), remove)
		}
	}
}

// diagnostics returns the shared outer owner when composed, or lazily builds
// the standalone fallback owner once. The fallback reuses the handler's
// logger, clock and generator conventions, never per-request state.
func (h *InboundHandler) diagnostics() *observe.HTTPDiagnostics {
	if h.options.Diagnostics != nil {
		return h.options.Diagnostics
	}
	h.diagOnce.Do(func() {
		h.fallbackDiagnostics = observe.NewHTTPDiagnostics(h.logger, observe.HTTPDiagnosticsOptions{
			Now:   h.options.Now,
			NewID: h.generator,
		})
	})
	return h.fallbackDiagnostics
}

// legacyRejection records the legacy stage/reason of the first decisive
// admission rejection, in the summarised legacy vocabulary.
type legacyRejection struct {
	stage, reason string
}

// diagnosticRefState reports the truthful reference state of a retained
// session record.
func diagnosticRefState(ref string) string {
	if validDiagnosticRefShape(ref) {
		return "available"
	}
	return "unavailable"
}

// refEvidenceState reports the reference state of a newly drawn reference.
func refEvidenceState(ref string, drawn bool) string {
	if drawn && validDiagnosticRefShape(ref) {
		return "available"
	}
	return "unavailable"
}

type inboundResponseObserver struct {
	http.ResponseWriter
	status           int
	body             [64]byte
	bodyLen          int
	overflow         bool
	clientSessionID  string
	rewriteSessionID bool
	sdkSessionID     string
}

func (w *inboundResponseObserver) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		if w.rewriteSessionID {
			w.sdkSessionID = w.ResponseWriter.Header().Get(sessionIDHeader)
			if w.sdkSessionID != "" {
				w.ResponseWriter.Header().Set(sessionIDHeader, w.clientSessionID)
			}
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *inboundResponseObserver) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.status == http.StatusNotFound && !w.overflow {
		n := copy(w.body[w.bodyLen:], body)
		w.bodyLen += n
		if n < len(body) {
			w.overflow = true
		}
	}
	return w.ResponseWriter.Write(body)
}

func (w *inboundResponseObserver) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *inboundResponseObserver) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *inboundResponseObserver) ReadFrom(reader io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{w}, reader)
}

func (w *inboundResponseObserver) missingSession() bool {
	return w.status == http.StatusNotFound && !w.overflow &&
		bytes.Equal(bytes.TrimSpace(w.body[:w.bodyLen]), []byte("session not found"))
}

// legacyClassification computes the summarised legacy stage/reason/operation
// from the owner observation and the recorded decisive rejection, mirroring
// the branch order of the previous inner-only terminal defer.
func (h *InboundHandler) legacyClassification(r *http.Request, obs observe.HTTPObservation, captured *bodyCapture, rejection legacyRejection) (stage, reason, operation string) {
	operation = inboundOperation(r, captured)
	if r.URL.Path != "/mcp" {
		return "http_route", "route_not_found", operation
	}
	if rejection.stage != "" {
		// Legacy precedence: a decisive admission rejection (declared-limit
		// rejection or an observed MaxBytesError) classifies as
		// request_limits/request_too_large even when the write then failed.
		return rejection.stage, rejection.reason, operation
	}
	if obs.WriteFailure != observe.HTTPWriteNone {
		return "response_delivery", writeFailureReasonFrom(obs.WriteFailure), operation
	}
	if obs.Status >= http.StatusBadRequest {
		// The delegated dispatch produced a rejected response; the fact was
		// established at the dispatch boundary.
		return "mcp_dispatch", "none", operation
	}
	return "none", "none", operation
}

// writeFailureReasonFrom maps an owner write-failure class into the finite
// legacy terminal reason vocabulary. Classification is typed only: the raw
// error text is never parsed, retained, or emitted.
func writeFailureReasonFrom(class string) string {
	switch class {
	case observe.HTTPWriteDisconnected:
		return "client_disconnected"
	case observe.HTTPWriteCancelled:
		return "request_cancelled"
	case observe.HTTPWriteDeadline:
		return "deadline_exceeded"
	default:
		return "unknown"
	}
}

// reapExpiredLocked removes sessions whose idle window has elapsed. Caller
// holds h.mu. Sweeps at most once per second to keep the per-request cost
// bounded; the sweep clock is the injected reaping clock.
func (h *InboundHandler) reapExpiredLocked(now time.Time) []projectionOwner {
	idle := h.bounds().SessionIdle
	if idle <= 0 {
		return nil
	}
	if !h.lastSweep.IsZero() && now.Sub(h.lastSweep) < time.Second && len(h.sessions) < 64 {
		return nil
	}
	h.lastSweep = now
	var retired []projectionOwner
	for id, record := range h.sessions {
		if now.Sub(record.lastSeen) > idle {
			delete(h.sessions, id)
			// R5/AD12: idle-expiry removal. The every-sweep idle config read
			// above is not an expiry; this delete site is the expiry producer.
			h.metrics.RecordSessionEvent(observe.SessionEventExpired)
			sdkSessionID := h.sdkSessions[id]
			h.deleteSDKSessionLocked(id)
			if sdkSessionID == "" {
				sdkSessionID = id
			}
			if flight := h.sdkFlights[id]; flight != nil {
				delete(h.sdkFlights, id)
				close(flight)
			}
			owner := projectionOwner{kind: projectionSession, sessionID: sdkSessionID, epoch: record.epoch}
			if record.epoch != 0 && h.options.ToolSurface != nil {
				h.options.ToolSurface.retireLiveOwnerAtInboundLock(owner)
			}
			retired = append(retired, owner)
		}
	}
	if len(retired) > 0 {
		// R6/AC27: idle expiry publishes the authoritative store count.
		h.publishActiveSessionsLocked()
	}
	return retired
}

func (h *InboundHandler) cleanupRetiredOwners(owners []projectionOwner) {
	for _, owner := range owners {
		if owner.epoch != 0 && h.options.ToolSurface != nil {
			h.options.ToolSurface.cleanupRetiredOwner(owner)
			h.options.ToolSurface.retireRetainedResultNamespace(owner)
		}
		remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
		remove.Header.Set(sessionIDHeader, owner.sessionID)
		remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		h.next.ServeHTTP(httptest.NewRecorder(), remove)
	}
}

func removeHeaderCaseInsensitive(header http.Header, name string) {
	for key := range header {
		if strings.EqualFold(key, name) {
			delete(header, key)
		}
	}
}

// limitObserver records the error returned by the bounded request reader so
// the terminal record can classify an over-limit body from its typed error
// without re-reading the stream, copying the body, or parsing error prose.
type limitObserver struct {
	io.ReadCloser
	observed error
}

func (o *limitObserver) Read(p []byte) (int, error) {
	n, err := o.ReadCloser.Read(p)
	if err != nil {
		o.observed = err
	}
	return n, err
}

// methodCaptureLimit bounds how much request body the edge buffers to classify
// the JSON-RPC method for the request metric. A message is far smaller than
// this in practice, and a longer body simply classifies as the aggregate
// "request" operation instead of growing the capture.
const methodCaptureLimit = 4096

// bodyCapture records a bounded prefix of a request body. The streamable
// handler reads the body while the request is being served, and the deferred
// classification reads the capture afterwards, so access is guarded.
type bodyCapture struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (c *bodyCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	if room := c.limit - len(c.buf); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		c.buf = append(c.buf, p[:room]...)
	}
	c.mu.Unlock()
	return len(p), nil
}

func (c *bodyCapture) captured() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.buf...)
}

// requestBody keeps the original body closable while the capture observes what
// the handler reads.
type requestBody struct {
	io.Reader
	io.Closer
}

// captureRequestMethod tees a bounded prefix of a POST body into a capture and
// returns it, or nil when the request carries no message to classify.
func captureRequestMethod(r *http.Request) *bodyCapture {
	if r.Method != http.MethodPost || r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	capture := &bodyCapture{limit: methodCaptureLimit}
	r.Body = requestBody{Reader: io.TeeReader(r.Body, capture), Closer: r.Body}
	return capture
}

// inboundOperation classifies one inbound message into the finite metric
// vocabulary, mapping standard MCP methods to stable operation labels and
// keeping unknown methods in the aggregate "request" operation.
func inboundOperation(r *http.Request, captured *bodyCapture) string {
	if r != nil && r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		return "sse_stream"
	}
	if captured == nil {
		return "request"
	}
	var header struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal(captured.captured(), &header); err != nil {
		return "request"
	}
	switch header.Method {
	case "initialize":
		return "initialize"
	case "notifications/initialized":
		return "initialized"
	case "tools/list":
		return "tools_list"
	case "tools/call":
		return "tools_call"
	case "resources/list":
		return "resources_list"
	case "resources/read":
		return "resources_read"
	case "ping":
		return "ping"
	case "prompts/list":
		return "prompts_list"
	case "prompts/get":
		return "prompts_get"
	}
	return "request"
}

// hostAllowed reports whether the request Host is admitted. An empty allowlist
// disables the check; otherwise the observed Host must match an entry exactly.
func hostAllowed(allowed []string, host string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, entry := range allowed {
		if strings.EqualFold(entry, host) {
			return true
		}
	}
	return false
}

// originAllowed reports whether the request Origin is admitted. An empty
// allowlist disables the check, and a request without an Origin header (a
// non-browser client) is always admitted.
func originAllowed(allowed []string, origin string) bool {
	if len(allowed) == 0 || origin == "" {
		return true
	}
	candidate := strings.TrimSuffix(origin, "/")
	for _, entry := range allowed {
		if strings.EqualFold(strings.TrimSuffix(entry, "/"), candidate) {
			return true
		}
	}
	return false
}

func (h *InboundHandler) authenticate(r *http.Request, pair CredentialPair) ([32]byte, bool) {
	values := r.Header.Values("Authorization")
	if len(values) == 0 {
		// Tokenless leg: the retained record itself authenticates — OAuth
		// by claims-pointer equality, static by a stored credential id.
		claims := auth.ClaimsFromContext(r.Context())
		sessionID := r.Header.Get(sessionIDHeader)
		if sessionID == "" {
			return [32]byte{}, false
		}
		h.mu.Lock()
		bound, exists := h.sessions[sessionID]
		h.mu.Unlock()
		if !exists {
			return [32]byte{}, false
		}
		if bound.claims != nil {
			if claims == nil || bound.claims != claims {
				return [32]byte{}, false
			}
			return bound.token, true
		}
		if bound.staticCredentialID == "" {
			return [32]byte{}, false
		}
		return bound.token, true
	}
	if len(values) != 1 {
		return [32]byte{}, false
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return [32]byte{}, false
	}
	candidate := sha256.Sum256([]byte(parts[1]))
	if claims := auth.ClaimsFromContext(r.Context()); claims != nil {
		return candidate, true
	}
	match := 0
	for _, allowed := range pair.Hashes {
		match |= subtle.ConstantTimeCompare(candidate[:], allowed[:])
	}
	return candidate, match == 1
}
