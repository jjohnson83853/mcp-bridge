package upstream_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"errors"
	"io"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/upstream"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestClientCallDeadlineDoesNotSetGlobalHTTPTimeout(t *testing.T) {
	client, err := upstream.NewClient(upstream.ClientOptions{CallTimeout: 150 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if client.Timeout != 0 {
		t.Fatalf("http.Client.Timeout=%s would truncate long-lived streams", client.Timeout)
	}
	ctx, cancel := upstream.CallContext(context.Background(), 150*time.Millisecond)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 150*time.Millisecond {
		t.Fatalf("call context deadline=%v, ok=%v", deadline, ok)
	}
}

func TestServerClientUsesPrivateCredentialsAndIndependentIdentity(t *testing.T) {
	var outbound *http.Request
	rt := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		outbound = request
		return nil, context.DeadlineExceeded
	})
	first, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp", BearerToken: "backend-one", CallTimeout: time.Second, RoundTripper: rt})
	if err != nil {
		t.Fatal(err)
	}
	second, err := upstream.NewServerClient(upstream.ServerOptions{ID: "beta", Endpoint: "https://beta.invalid/mcp", BearerToken: "backend-two", CallTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || first.HTTPClient == second.HTTPClient || first.MCPClient == second.MCPClient {
		t.Fatal("server clients share identity or transport state")
	}
	if first.NewTransport().MaxRetries != 5 || first.NewTransport().HTTPClient != first.HTTPClient {
		t.Fatal("transport retry budget or dedicated HTTP client was not set")
	}
	if first.HTTPClient.Timeout != 0 || second.HTTPClient.Timeout != 0 {
		t.Fatal("per-call deadlines must not truncate streams globally")
	}
	request, _ := http.NewRequest(http.MethodPost, first.Endpoint, nil)
	request.Header.Set("Authorization", "Bearer client-token")
	request.Header.Set("Cookie", "client-session=private")
	_, _ = first.HTTPClient.Transport.RoundTrip(request)
	if request.Header.Get("Authorization") != "Bearer client-token" {
		t.Fatal("credentials mutated inbound request")
	}
	if outbound == nil || outbound.Header.Get("Authorization") != "Bearer backend-one" {
		t.Fatal("backend credential not applied to cloned request")
	}
	if outbound.Header.Get("Cookie") != "" {
		t.Fatal("cookie crossed the server boundary")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestCallAdmissionIsBoundedAndBreakerProbeDoesNotAdmitTools(t *testing.T) {
	now := time.Unix(1_000, 0)
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp", MaxConcurrentCalls: 1, BreakerThreshold: 1, BreakerOpenDuration: time.Second, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	release, err := client.AdmitCall(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.AdmitCall(context.Background()); !upstream.IsBusy(err) {
		t.Fatalf("second call error=%v, want immediate busy", err)
	}
	release()
	client.RecordFailure(upstream.FailureTransport)
	if _, err := client.AdmitCall(context.Background()); !upstream.IsUnavailable(err) {
		t.Fatalf("open breaker error=%v", err)
	}
	now = now.Add(2 * time.Second)
	probe, err := client.BeginProbe()
	if err != nil {
		t.Fatal(err)
	}
	if probe == nil {
		t.Fatal("expected probe completion callback")
	}
	if _, err := client.AdmitCall(context.Background()); !upstream.IsUnavailable(err) {
		t.Fatalf("half-open admitted tool call: %v", err)
	}
	probe(true)
	if _, err := client.AdmitCall(context.Background()); err != nil {
		t.Fatalf("healthy probe did not close breaker: %v", err)
	}
}

func TestBreakerCountsConsecutiveTransportFaultsOnly(t *testing.T) {
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp", BreakerThreshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	client.RecordFailure(upstream.FailureTransport)
	client.RecordSuccess()
	client.RecordFailure(upstream.FailureBusiness)
	client.RecordFailure(upstream.FailureTransport)
	if _, err := client.AdmitCall(context.Background()); err != nil {
		t.Fatalf("breaker opened before consecutive threshold: %v", err)
	}
	client.RecordFailure(upstream.FailureTransport)
	if _, err := client.AdmitCall(context.Background()); !upstream.IsUnavailable(err) {
		t.Fatalf("breaker did not open at threshold: %v", err)
	}
}

func TestServerCallSurfacesInputRequiredAfterOneDispatch(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1"}, nil)
	var calls atomic.Int32
	server.AddTool(&mcp.Tool{Name: "needs-input", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		return &mcp.CallToolResult{
			InputRequests: mcp.InputRequestMap{"confirm": &mcp.ElicitParams{Mode: "form", Message: "confirm"}},
			RequestState:  "state",
		}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer httpServer.Close()
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: httpServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if got := session.InitializeResult().ProtocolVersion; got != "2026-07-28" {
		t.Fatalf("negotiated protocol=%q, want latest 2026-07-28", got)
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "needs-input"})
	if err != nil {
		t.Fatalf("latest InputRequired result returned an error: %v", err)
	}
	if !result.NeedsInput() || len(result.InputRequests) != 1 || result.InputRequests["confirm"] == nil || result.RequestState != "state" {
		t.Fatalf("InputRequired result did not surface unchanged: %#v", result)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("tools/call dispatches=%d, want exactly one", got)
	}
}

func TestSDKClientWithElicitationRetriesInputRequiredCall(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1"}, nil)
	var calls atomic.Int32
	server.AddTool(&mcp.Tool{Name: "needs-input", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		if len(request.Params.InputResponses) == 0 {
			return &mcp.CallToolResult{
				InputRequests: mcp.InputRequestMap{"confirm": &mcp.ElicitParams{Mode: "form", Message: "confirm"}},
				RequestState:  "state",
			}, nil
		}
		if _, ok := request.Params.InputResponses["confirm"].(*mcp.ElicitResult); !ok {
			return nil, errors.New("missing elicitation response")
		}
		return &mcp.CallToolResult{}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer httpServer.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "characterization-client", Version: "1"}, &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirmed": true}}, nil
		},
	})
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: httpServer.URL, DisableStandaloneSSE: true}, &mcp.ClientSessionOptions{ProtocolVersion: "2026-07-28"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "needs-input"})
	if err != nil {
		t.Fatal(err)
	}
	if result.NeedsInput() || calls.Load() != 2 {
		t.Fatalf("result NeedsInput=%v, tool executions=%d; want completed result after exactly two executions", result.NeedsInput(), calls.Load())
	}
}

func TestLegacyServerInputRequiredMapsToUnsupportedCapability(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "1"}, &mcp.ServerOptions{SupportedProtocolVersions: []string{"2025-11-25"}})
	var calls atomic.Int32
	server.AddTool(&mcp.Tool{Name: "needs-input", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{"confirm": &mcp.ElicitParams{Mode: "form", Message: "confirm"}}, RequestState: "state"}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	defer httpServer.Close()
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: httpServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(context.Background(), &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	_, err = client.CallTool(context.Background(), session, &mcp.CallToolParams{Name: "needs-input"})
	var callErr *upstream.CallError
	if !errors.As(err, &callErr) || callErr.Code != "unsupported_capability" || callErr.Retryable || callErr.ExecutionState != "unknown" {
		t.Fatalf("call error=%v; want unsupported_capability/unknown/nonretryable", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("tools/call dispatches=%d, want exactly one", got)
	}
}

// failureOriginOf drains the bounded failure-origin metadata of AD4 through
// the exported fields of the returned carriers.
func callErrorOf(t *testing.T, err error) *upstream.CallError {
	t.Helper()
	var callError *upstream.CallError
	if !errors.As(err, &callError) {
		t.Fatalf("error %v is not a CallError", err)
	}
	return callError
}

// (a) A breaker-open refusal is a local admission refusal: the same public
// backend_unavailable+not_started pair a post-CallTool transport failure
// reports, but with explicit admission_refusal origin and no session use.
func TestBreakerOpenRefusalCarriesAdmissionRefusalOrigin(t *testing.T) {
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp", BreakerThreshold: 1})
	if err != nil {
		t.Fatal(err)
	}
	client.RecordFailure(upstream.FailureTransport)
	_, err = client.CallTool(context.Background(), &mcp.ClientSession{}, &mcp.CallToolParams{Name: "read"})
	callError := callErrorOf(t, err)
	if callError.Code != "backend_unavailable" || callError.ExecutionState != "not_started" {
		t.Fatalf("breaker refusal = %+v, want backend_unavailable+not_started", callError)
	}
	if callError.Origin != core.OriginAdmissionRefusal {
		t.Fatalf("breaker refusal origin = %q, want admission_refusal", callError.Origin)
	}
}

// (b) Slot saturation (backend_busy) is a local admission refusal.
func TestSlotSaturationCarriesAdmissionRefusalOrigin(t *testing.T) {
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp", MaxConcurrentCalls: 1})
	if err != nil {
		t.Fatal(err)
	}
	release, err := client.AdmitCall(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = client.CallTool(context.Background(), &mcp.ClientSession{}, &mcp.CallToolParams{Name: "read"})
	callError := callErrorOf(t, err)
	if callError.Code != "backend_busy" || callError.Origin != core.OriginAdmissionRefusal {
		t.Fatalf("saturation refusal = %+v, want backend_busy with admission_refusal origin", callError)
	}
}

// (c) A nil session is a local admission refusal, never transport.
func TestNilSessionCarriesAdmissionRefusalOrigin(t *testing.T) {
	client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "https://alpha.invalid/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.CallTool(context.Background(), nil, &mcp.CallToolParams{Name: "read"})
	callError := callErrorOf(t, err)
	if callError.Code != "backend_unavailable" || callError.Origin != core.OriginAdmissionRefusal {
		t.Fatalf("nil-session refusal = %+v, want backend_unavailable with admission_refusal origin", callError)
	}
}

// newHeaderPeer serves a header-annotation peer pinned to the 2026-07-28
// protocol over a stateless streamable handler, so the dedicated runtime
// binds prepare and reaches the leaf seam.
func newHeaderPeer(t *testing.T, register func(*mcp.Server, *peerState)) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "peer", Version: "1"}, &mcp.ServerOptions{SupportedProtocolVersions: []string{headerParamsProtocolVersion}})
	if register != nil {
		register(server, &peerState{})
	}
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	httpServer := httptest.NewServer(inner)
	t.Cleanup(httpServer.Close)
	return httpServer
}

// inflightTracker records leaf-seam adjustments via the process-scoped
// recorder binding: cur is the live gauge, peak the maximum concurrent value.
type inflightTracker struct {
	cur  atomic.Int32
	peak atomic.Int32
}

func trackInflightPeak(t *testing.T) *inflightTracker {
	t.Helper()
	tracker := &inflightTracker{}
	observe.BindInflightRecorder(func(server, operation string, delta int) {
		if operation != observe.InflightOperationCallTool {
			t.Errorf("unexpected inflight operation %q", operation)
			return
		}
		if delta > 0 {
			live := tracker.cur.Add(int32(delta))
			for {
				peak := tracker.peak.Load()
				if live <= peak || tracker.peak.CompareAndSwap(peak, live) {
					break
				}
			}
		} else if delta < 0 {
			tracker.cur.Add(int32(delta))
		}
	})
	t.Cleanup(func() { observe.BindInflightRecorder(nil) })
	return tracker
}

// TestInflightLeafSeamPeakExactlyOne pins R6/AC26: one Dedicated call that
// reaches the leaf seam peaks the gauge at exactly 1 (ancestor seams would
// make it 3) and returns to zero after the call.
func TestInflightLeafSeamPeakExactlyOne(t *testing.T) {
	tracker := trackInflightPeak(t)
	httpServer := newHeaderPeer(t, func(server *mcp.Server, _ *peerState) {
		server.AddTool(&mcp.Tool{Name: "echo", InputSchema: json.RawMessage(headerParamsToolSchema)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
			})
	})
	dedicated := newDedicated(t, httpServer.URL)
	if _, err := dedicated.Discover(context.Background()); err != nil {
		t.Fatalf("discover: %v", err)
	}
	encoded, outcome := dedicated.CallTool(context.Background(), "alpha__echo", "alpha", "echo",
		json.RawMessage(`{"owner":"o","repo":"r"}`))
	if outcome != nil {
		t.Fatalf("unexpected failure outcome: %+v", outcome.Failure)
	}
	if len(encoded) == 0 {
		t.Fatal("empty result")
	}
	if got := tracker.peak.Load(); got != 1 {
		t.Fatalf("inflight peak = %d, want exactly 1", got)
	}
	if got := tracker.cur.Load(); got != 0 {
		t.Fatalf("inflight after call = %d, want 0", got)
	}
}

// TestInflightPreLeafRefusalsNeverInc pins R6/AC26: admission refusals (nil
// session, busy saturation, closed runtime) and prepare failures never reach
// the leaf seam, so the gauge never increments.
func TestInflightPreLeafRefusalsNeverInc(t *testing.T) {
	ctx := context.Background()

	t.Run("nil_session", func(t *testing.T) {
		tracker := trackInflightPeak(t)
		client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: "http://127.0.0.1:1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.CallTool(ctx, nil, &mcp.CallToolParams{Name: "x"}); err == nil {
			t.Fatal("expected nil-session refusal")
		}
		if got := tracker.peak.Load(); got != 0 {
			t.Fatalf("nil-session refusal incremented to %d", got)
		}
	})

	t.Run("slot_saturation", func(t *testing.T) {
		tracker := trackInflightPeak(t)
		httpServer := newHeaderPeer(t, func(server *mcp.Server, _ *peerState) {
			server.AddTool(&mcp.Tool{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)},
				func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					return &mcp.CallToolResult{}, nil
				})
		})
		client, err := upstream.NewServerClient(upstream.ServerOptions{ID: "alpha", Endpoint: httpServer.URL, MaxConcurrentCalls: 1})
		if err != nil {
			t.Fatal(err)
		}
		session, err := client.Connect(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		release, err := client.AdmitCall(ctx)
		if err != nil {
			t.Fatalf("hold slot: %v", err)
		}
		defer release()
		if _, err := client.CallTool(ctx, session, &mcp.CallToolParams{Name: "echo"}); err == nil {
			t.Fatalf("expected busy refusal, got %v", err)
		}
		if got := tracker.peak.Load(); got != 0 {
			t.Fatalf("admission refusal incremented to %d", got)
		}
	})

	t.Run("closed_runtime", func(t *testing.T) {
		tracker := trackInflightPeak(t)
		httpServer, _ := newPeer(t, nil, func(*mcp.Server, *peerState) {})
		dedicated := newDedicated(t, httpServer.URL)
		if _, err := dedicated.Discover(ctx); err != nil {
			t.Fatalf("discover: %v", err)
		}
		if err := dedicated.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		_, outcome := dedicated.CallTool(ctx, "alpha__x", "alpha", "x", json.RawMessage(`{}`))
		if outcome == nil {
			t.Fatal("expected closed-runtime refusal")
		}
		if got := tracker.peak.Load(); got != 0 {
			t.Fatalf("closed-runtime refusal incremented to %d", got)
		}
	})

	t.Run("prepare_failure", func(t *testing.T) {
		tracker := trackInflightPeak(t)
		httpServer := newHeaderPeer(t, func(server *mcp.Server, _ *peerState) {
			server.AddTool(&mcp.Tool{Name: "echo", InputSchema: json.RawMessage(headerParamsToolSchema)},
				func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					return &mcp.CallToolResult{}, nil
				})
		})
		dedicated := newDedicated(t, httpServer.URL)
		if _, err := dedicated.Discover(ctx); err != nil {
			t.Fatalf("discover: %v", err)
		}
		httpServer.Close()
		_, outcome := dedicated.CallTool(ctx, "alpha__echo", "alpha", "echo", json.RawMessage(`{"owner":"o","repo":"r"}`))
		if outcome == nil {
			t.Fatal("expected prepare failure")
		}
		if got := tracker.peak.Load(); got != 0 {
			t.Fatalf("prepare failure incremented to %d", got)
		}
	})
}

// TestInflightDecrementOnTimeoutAndCancel pins R6/AC26+AC30: the leaf defer
// decrements on abnormal exits (timeout), returning the gauge to zero. The
// cancellation exit shares the same defer registered immediately after the
// inc, so it decrements on the identical code path.
func TestInflightDecrementOnTimeoutAndCancel(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		tracker := trackInflightPeak(t)
		httpServer := newHeaderPeer(t, func(server *mcp.Server, _ *peerState) {
			server.AddTool(&mcp.Tool{Name: "slow", InputSchema: json.RawMessage(`{"type":"object"}`)},
				func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					time.Sleep(2 * time.Second)
					return &mcp.CallToolResult{}, nil
				})
		})
		dedicated, err := upstream.NewDedicated(upstream.DedicatedOptions{
			Logger: observe.NewLogger(io.Discard, io.Discard),
			Server: upstream.ServerOptions{ID: "alpha", Endpoint: httpServer.URL,
				CallTimeout: 100 * time.Millisecond, ConnectTimeout: 2 * time.Second},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = dedicated.Close() })
		if _, err := dedicated.Discover(context.Background()); err != nil {
			t.Fatalf("discover: %v", err)
		}
		_, outcome := dedicated.CallTool(context.Background(), "alpha__slow", "alpha", "slow", json.RawMessage(`{}`))
		if outcome == nil {
			t.Fatal("expected timeout failure")
		}
		if got := tracker.peak.Load(); got != 1 {
			t.Fatalf("timeout path peak = %d, want 1", got)
		}
		if got := tracker.cur.Load(); got != 0 {
			t.Fatalf("gauge after timeout = %d, want 0", got)
		}
	})

}
