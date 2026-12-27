package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFailureOutcomeClassifiesExecutionErrors(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		code  string
		state string
	}{
		{"known before execution", &CallError{Code: "invalid_arguments", ExecutionState: core.ExecutionNotStarted}, "invalid_arguments", core.ExecutionNotStarted},
		{"known after admission", &CallError{Code: "upstream_protocol_error", ExecutionState: "completed"}, "upstream_protocol_error", core.ExecutionUnknown},
		{"busy", errBusy, "backend_busy", core.ExecutionNotStarted},
		{"unavailable", errUnavailable, "backend_unavailable", core.ExecutionNotStarted},
		{"deadline", context.DeadlineExceeded, "deadline_exceeded", core.ExecutionUnknown},
		{"canceled", context.Canceled, "internal_error", core.ExecutionUnknown},
		{"unknown", errors.New("transport failed"), "backend_unavailable", core.ExecutionNotStarted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := failureOutcome(tt.err)
			if got.Code != tt.code || got.ExecutionState != tt.state {
				t.Fatalf("failureOutcome(%v) = %+v", tt.err, got)
			}
		})
	}
}

func TestDedicatedAccessorsAndDiscoveryProtocolFailures(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		contentType string
		body        string
	}{
		{"non-200", http.StatusBadGateway, "application/json", "{}"},
		{"wrong content type", http.StatusOK, "text/plain", "{}"},
		{"malformed body", http.StatusOK, "application/json", "not-json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer peer.Close()
			options := ServerOptions{ID: "catalog", Endpoint: peer.URL}
			assertDedicatedRequiresLogger(t, options)
			d, err := NewDedicated(DedicatedOptions{Logger: observe.NewLogger(nil, nil), Server: options})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			if d.ID() != "catalog" || d.Endpoint() != peer.URL || d.Client() == nil {
				t.Fatalf("unexpected runtime identity: %q %q", d.ID(), d.Endpoint())
			}
			defs, err := d.Discover(context.Background())
			if err == nil || defs != nil {
				t.Fatalf("Discover() = (%v, %v), want error and no partial catalog", defs, err)
			}
		})
	}
}

func TestDedicatedRejectsMismatchedIdentityBeforeConnect(t *testing.T) {
	options := ServerOptions{ID: "actual", Endpoint: "http://127.0.0.1:1"}
	assertDedicatedRequiresLogger(t, options)
	d, err := NewDedicated(DedicatedOptions{Logger: observe.NewLogger(nil, nil), Server: options})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	result, outcome := d.CallTool(context.Background(), "", "other", "tool", nil)
	if result != nil || outcome == nil || outcome.Failure == nil || outcome.Failure.Code != "unknown_tool" || outcome.Failure.ExecutionState != core.ExecutionNotStarted {
		t.Fatalf("CallTool() = (%s, %+v)", result, outcome)
	}
}
func assertDedicatedRequiresLogger(t *testing.T, options ServerOptions) {
	t.Helper()
	dedicated, err := NewDedicated(DedicatedOptions{Server: options})
	if err == nil || dedicated != nil {
		t.Fatalf("NewDedicated without logger = (%v, %v); want nil and an error", dedicated, err)
	}
}
func TestDedicatedHandshakeOmitsHostileProtocolVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	dedicated, err := NewDedicated(DedicatedOptions{
		Logger: observe.NewLogger(&stdout, &stderr),
		Server: ServerOptions{ID: "alpha", Endpoint: "http://127.0.0.1:1"},
	})
	if err != nil {
		t.Fatalf("NewDedicated: %v", err)
	}
	defer dedicated.Close()
	dedicated.logEphemeralHandshake(time.Now().Add(-time.Second), "9.9.9-evil")

	if stderr.Len() != 0 || bytes.Count(stdout.Bytes(), []byte{'\n'}) != 1 {
		t.Fatalf("handshake streams stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(stdout.Bytes(), &record); err != nil {
		t.Fatalf("decode handshake envelope: %v: %q", err, stdout.String())
	}
	wantKeys := map[string]struct{}{
		"schema_version": {}, "level": {}, "service": {}, "event": {}, "message": {},
		"operation": {}, "outcome": {}, "backend_id": {}, "duration_ms": {},
	}
	if len(record) != len(wantKeys) {
		t.Fatalf("handshake keys=%v; want exactly %v", record, wantKeys)
	}
	for key := range record {
		if _, ok := wantKeys[key]; !ok {
			t.Errorf("unexpected handshake field %q", key)
		}
	}
	for key, want := range map[string]string{
		"schema_version": "1", "level": `"info"`, "service": `"mcp-bridge"`,
		"event": `"upstream_ephemeral_handshake"`, "message": `"upstream protocol handshake observed"`,
		"operation": `"handshake"`, "outcome": `"success"`, "backend_id": `"alpha"`,
	} {
		if string(record[key]) != want {
			t.Errorf("handshake %s = %s; want %s", key, record[key], want)
		}
	}
	if _, present := record["protocol_version"]; present || bytes.Contains(stdout.Bytes(), []byte("9.9.9-evil")) {
		t.Errorf("hostile protocol_version was emitted: %s", stdout.String())
	}
}

// newWarmPreparePeer serves a real MCP peer whose tools/list behavior is
// intercepted so warm-preparation outcomes are deterministic.
func newWarmPreparePeer(t *testing.T, toolsList func(http.ResponseWriter)) (*httptest.Server, *Dedicated) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "peer", Version: "1"}, nil)
	executions := &atomic.Int32{}
	server.AddTool(&mcp.Tool{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			executions.Add(1)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
		})
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read peer request: %v", err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"method":"tools/list"`)) {
			toolsList(w)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	t.Cleanup(httpServer.CloseClientConnections)
	dedicated, err := NewDedicated(DedicatedOptions{Logger: observe.NewLogger(io.Discard, io.Discard), Server: ServerOptions{
		ID: "alpha", Endpoint: httpServer.URL, CallTimeout: 300 * time.Millisecond, ConnectTimeout: 2 * time.Second, TransportMaxRetries: 1,
	}})
	if err != nil {
		t.Fatalf("NewDedicated: %v", err)
	}
	t.Cleanup(func() { _ = dedicated.Close() })
	// Header-bound registration makes the warm prepare closure construct.
	dedicated.headerAnnotations = map[string]struct{}{"read": {}}
	return httpServer, dedicated
}

func warmFailureOf(t *testing.T, outcome *core.UpstreamOutcome) *core.UpstreamFailure {
	t.Helper()
	if outcome == nil || outcome.Failure == nil {
		t.Fatalf("outcome %+v carries no failure", outcome)
	}
	return outcome.Failure
}

// (k) A deadline reached DURING the invoked upstream ListTools records as
// upstream communication: public deadline_exceeded+unknown preserved, origin
// preparation with the list_tools_deadline detail (classifier maps it to
// upstream_transport), CallTool never invoked, admission untouched.
func TestWarmPrepareDeadlineDuringListToolsCarriesPreparationOrigin(t *testing.T) {
	_, dedicated := newWarmPreparePeer(t, func(w http.ResponseWriter) {
		time.Sleep(2 * time.Second) // outlasts the per-server call timeout
	})
	failure := warmPrepareCall(t, dedicated, context.Background())
	if failure.Code != "deadline_exceeded" || failure.ExecutionState != core.ExecutionUnknown {
		t.Fatalf("deadline during ListTools = %+v, want deadline_exceeded+unknown", failure)
	}
	if failure.Origin != core.OriginPreparation || failure.OriginDetail != core.OriginDetailListToolsDeadline {
		t.Fatalf("deadline during ListTools origin = %q/%q, want preparation/list_tools_deadline", failure.Origin, failure.OriginDetail)
	}
}

// (h) Warm-prepare cancellation is production-reachable: ListTools may be
// invoked, CallTool never is; the public internal_error+unknown pair is
// preserved through the carrier with origin preparation/cancelled (classifier
// maps it to admission).
func TestWarmPrepareCancellationCarriesCancelledDetail(t *testing.T) {
	_, dedicated := newWarmPreparePeer(t, func(w http.ResponseWriter) {
		time.Sleep(2 * time.Second)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *core.UpstreamFailure, 1)
	go func() { done <- warmPrepareCall(t, dedicated, ctx) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case failure := <-done:
		if failure.Code != "internal_error" || failure.ExecutionState != core.ExecutionUnknown {
			t.Fatalf("warm-prepare cancellation = %+v, want internal_error+unknown", failure)
		}
		if failure.Origin != core.OriginPreparation || failure.OriginDetail != core.OriginDetailCancelled {
			t.Fatalf("warm-prepare cancellation origin = %q/%q, want preparation/cancelled", failure.Origin, failure.OriginDetail)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("warm-prepare cancellation did not return")
	}
	cancel()
}

// (j) A non-cancel, non-deadline warm-prepare failure (ListTools error and the
// empty tools page variant) reaches the failureOutcome fallback, which must
// copy — never drop — the preparation origin (CR-R13-2): public
// backend_unavailable+not_started unchanged.
func TestWarmPrepareFailureFallbackPreservesPreparationOrigin(t *testing.T) {
	_, dedicated := newWarmPreparePeer(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	failure := warmPrepareCall(t, dedicated, context.Background())
	if failure.Code != "backend_unavailable" || failure.ExecutionState != core.ExecutionNotStarted {
		t.Fatalf("warm-prepare failure = %+v, want backend_unavailable+not_started (public bytes unchanged)", failure)
	}
	if failure.Origin != core.OriginPreparation || failure.OriginDetail != core.OriginDetailListToolsFailure {
		t.Fatalf("warm-prepare failure origin = %q/%q, want preparation/list_tools_failure", failure.Origin, failure.OriginDetail)
	}
}

// (l-a) Internal carrier/classifier-only oracle: the before-work subclass is
// NOT production-reachable on the warm path (the production prepare
// unconditionally invokes ListTools; no pre-prepare ctx.Err short-circuit
// exists). Unwrap preserves errors.Is deadline/canceled so every public
// mapping stays byte-identical.
func TestWarmPrepareCarrierBeforeWorkOracle(t *testing.T) {
	deadline := &warmPrepareError{phase: warmPrepareBeforeWork, cause: context.DeadlineExceeded}
	if !errors.Is(deadline, context.DeadlineExceeded) || errors.Is(deadline, context.Canceled) {
		t.Fatalf("carrier Unwrap lost deadline identity: %v", deadline)
	}
	failure := failureOutcome(deadline)
	if failure.Code != "deadline_exceeded" || failure.ExecutionState != core.ExecutionUnknown {
		t.Fatalf("before-work deadline outcome = %+v, want deadline_exceeded+unknown", failure)
	}
	if failure.Origin != core.OriginPreparation || failure.OriginDetail != core.OriginDetailBeforeWork {
		t.Fatalf("before-work deadline origin = %q/%q, want preparation/before_work", failure.Origin, failure.OriginDetail)
	}

	canceled := &warmPrepareError{phase: warmPrepareBeforeWork, cause: context.Canceled}
	if !errors.Is(canceled, context.Canceled) || errors.Is(canceled, context.DeadlineExceeded) {
		t.Fatalf("carrier Unwrap lost canceled identity: %v", canceled)
	}
	failure = failureOutcome(canceled)
	if failure.Code != "internal_error" || failure.ExecutionState != core.ExecutionUnknown {
		t.Fatalf("before-work canceled outcome = %+v, want internal_error+unknown", failure)
	}
	if failure.Origin != core.OriginPreparation || failure.OriginDetail != core.OriginDetailBeforeWork {
		t.Fatalf("before-work canceled origin = %q/%q, want preparation/before_work", failure.Origin, failure.OriginDetail)
	}

	// Untagged raw errors keep empty origin: the classifier records nothing.
	if origin, detail := failureOriginOf(errors.New("raw")); origin != "" || detail != "" {
		t.Fatalf("untagged raw error origin = %q/%q, want empty", origin, detail)
	}
}

// warmPrepareCall drives the production warm-preparation seam directly: the
// session is opened via sessionFor and the exact production prepare closure
// runs inside callToolPrepared's per-server timed context. Only the header
// gate (a separate production branch) is bypassed — SDK negotiation cannot be
// pinned to >= 2026-07-28 in these fixtures — the carrier, the wrapping at the
// prepare boundary, the failureOutcome carriage, and the ListTools invocation
// pattern are all production code.
func warmPrepareCall(t *testing.T, dedicated *Dedicated, ctx context.Context) *core.UpstreamFailure {
	t.Helper()
	session, err := dedicated.sessionFor(ctx)
	if err != nil {
		t.Fatalf("sessionFor: %v", err)
	}
	prepare := func(callCtx context.Context) error {
		return warmDefinitionCache(callCtx, session, "read")
	}
	if _, err := dedicated.client.callToolPrepared(ctx, session, &mcp.CallToolParams{Name: "read", Arguments: json.RawMessage(`{}`)}, prepare); err == nil {
		t.Fatal("warm-prepare call unexpectedly succeeded")
		return failureOutcome(nil)
	} else {
		return failureOutcome(err)
	}
}
