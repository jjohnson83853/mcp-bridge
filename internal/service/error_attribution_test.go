package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

func TestProjectedResultEncodeFailureAttribution(t *testing.T) {
	previousAllowlist := projectionAllowlist
	projectionAllowlist = append(append([]projectionEntry(nil), projectionAllowlist...), projectionEntry{
		Server: "alpha", Tool: "EndpointList", DefaultFields: []string{"Id", "Name", "Type"},
	})
	t.Cleanup(func() { projectionAllowlist = previousAllowlist })

	client := &toolEdgeClient{rawResult: json.RawMessage(`{"content":[{"type":"text","text":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"}],"structuredContent":{"result":"[{\"Id\":\"i1\",\"Name\":\"primary\",\"Type\":1}]"},"isError":false}`)}
	surface, assembly := newToolEdgeSurface(t, client, core.ToolDefinition{
		RawName: "EndpointList", InputSchema: json.RawMessage(`{"type":"object"}`),
	})
	var stdout, stderr bytes.Buffer
	surface.logger = observe.NewLogger(&stdout, &stderr)
	previousEncoder := projectedResultEncoder
	projectedResultEncoder = func(any) ([]byte, error) { return nil, errors.New("encoder fixture failure") }
	t.Cleanup(func() { projectedResultEncoder = previousEncoder })

	name := core.PublicName("alpha", "EndpointList")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{}}`
	result, err := surface.callTool(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("encode failure structured content has type %T", result.StructuredContent)
	}
	if !result.IsError || payload["tool_name"] != name || payload["server"] != "alpha" || payload["code"] != codeInternalError || payload["execution_state"] != core.ExecutionUnknown {
		t.Fatalf("projected-result encode failure = isError:%v payload:%#v", result.IsError, payload)
	}
	if _, exists := payload["property_path"]; exists {
		t.Fatalf("projected-result encode failure has property_path: %#v", payload)
	}
	if client.calls != 1 {
		t.Fatalf("projected-result encode fixture dispatched %d calls, want one", client.calls)
	}
	if strings.Contains(stdout.String()+stderr.String(), `"event":"mcp_complete"`) {
		t.Fatalf("payload-only projected encode failure emitted mcp_complete: %s%s", stdout.String(), stderr.String())
	}
}

// errorExposition scrapes the private registry and returns the sum of every
// bridge_errors_total series whose labels contain all the given substrings.
func errorExposition(t *testing.T, metrics *observe.Metrics, labels ...string) float64 {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	value := 0.0
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, "bridge_errors_total{") {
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
		if len(fields) == 2 {
			if parsed, err := strconv.ParseFloat(fields[1], 64); err == nil {
				value += parsed
			}
		}
	}
	return value
}

// TestClassifyFailureStageClosedTable pins the deterministic AD4 producer
// mapping table: origin is the primary key, the code refines only
// producer-established subclasses, and every pair outside the closed table —
// including the U1-residual admission_refusal+unknown_tool/catalog_changed
// codes and empty/unknown origins — is refused without a tuple.
func TestClassifyFailureStageClosedTable(t *testing.T) {
	tests := []struct {
		name       string
		origin     core.FailureOrigin
		detail     string
		code       string
		wantStage  string
		wantReason string
		wantOK     bool
	}{
		{"breaker/nil-session/saturation refusal", core.OriginAdmissionRefusal, "", "backend_unavailable", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"slot saturation", core.OriginAdmissionRefusal, "", "backend_busy", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"unknown_tool is a U1-residual BLOCKED", core.OriginAdmissionRefusal, "", "unknown_tool", "", "", false},
		{"catalog_changed is a U1-residual BLOCKED", core.OriginAdmissionRefusal, "", "catalog_changed", "", "", false},
		{"pre-admission cancellation ignores converted code", core.OriginPreAdmissionCancellation, "", "internal_error", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"pre-admission deadline ignores converted code", core.OriginPreAdmissionCancellation, "", "deadline_exceeded", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"connect handshake", core.OriginConnectionHandshake, "", "backend_unavailable", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"invalid arguments decode", core.OriginPreparation, "", "invalid_arguments", observe.ErrorStageSchemaValidation, observe.ErrorReasonInvalidConfiguration, true},
		{"parameter header unsupported", core.OriginPreparation, "", "parameter_header_unsupported", observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true},
		{"warm-prepare cancellation", core.OriginPreparation, core.OriginDetailCancelled, "internal_error", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"internal before-work subclass", core.OriginPreparation, core.OriginDetailBeforeWork, "deadline_exceeded", observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true},
		{"deadline during ListTools", core.OriginPreparation, core.OriginDetailListToolsDeadline, "deadline_exceeded", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"other warm-prepare failure", core.OriginPreparation, core.OriginDetailListToolsFailure, "backend_unavailable", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"post-CallTool transport", core.OriginCallToolExecution, "", "backend_unavailable", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"post-CallTool deadline", core.OriginCallToolExecution, "", "deadline_exceeded", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"protocol error", core.OriginCallToolExecution, "", "upstream_protocol_error", observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true},
		{"nil-result protocol error", core.OriginCallToolExecution, "", "upstream_protocol_error", observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true},
		{"unsupported capability", core.OriginCallToolExecution, "", "unsupported_capability", observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true},
		{"during-CallTool cancellation", core.OriginDuringCallToolCancellation, "", "internal_error", observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true},
		{"empty origin records nothing", "", "", "backend_unavailable", "", "", false},
		{"unknown origin records nothing", core.FailureOrigin("mystery"), "", "backend_busy", "", "", false},
	}
	for _, test := range tests {
		stage, reason, ok := classifyFailureStage(test.origin, test.detail, test.code)
		if ok != test.wantOK || stage != test.wantStage || reason != test.wantReason {
			t.Errorf("%s: classify(%q,%q,%q) = (%q,%q,%v), want (%q,%q,%v)", test.name, test.origin, test.detail, test.code, stage, reason, ok, test.wantStage, test.wantReason, test.wantOK)
		}
	}
}

// TestRecordDispatchErrorBeforeWorkOracleAndRefusals is the service-side
// half of the AC20(l) two-part oracle: the exported failure metadata produced
// at the internal carrier boundary (origin preparation + the before-work
// deadline/canceled subclass) classifies as admission/admission_failed exactly
// once, never upstream_transport; refusals record nothing.
func TestRecordDispatchErrorBeforeWorkOracleAndRefusals(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	admission := []string{`server="alpha"`, `stage="admission"`, `reason="admission_failed"`}
	transport := []string{`server="alpha"`, `stage="upstream_transport"`}

	recordDispatchError(metrics, "alpha", &core.DispatchError{Code: "deadline_exceeded", ExecutionState: core.ExecutionUnknown, Origin: core.OriginPreparation, OriginDetail: core.OriginDetailBeforeWork})
	recordDispatchError(metrics, "alpha", &core.DispatchError{Code: "internal_error", ExecutionState: core.ExecutionUnknown, Origin: core.OriginPreparation, OriginDetail: core.OriginDetailBeforeWork})
	if got := errorExposition(t, metrics, admission...); got != 2 {
		t.Fatalf("before-work subclass admission series = %v, want 2", got)
	}
	if got := errorExposition(t, metrics, transport...); got != 0 {
		t.Fatalf("before-work subclass leaked into transport: %v", got)
	}

	// Untagged raw failure metadata (empty origin) records nothing.
	recordDispatchError(metrics, "alpha", &core.DispatchError{Code: "backend_unavailable", ExecutionState: core.ExecutionNotStarted})
	// U1-residual BLOCKED codes record nothing.
	recordDispatchError(metrics, "alpha", &core.DispatchError{Code: "unknown_tool", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginAdmissionRefusal})
	recordDispatchError(metrics, "alpha", &core.DispatchError{Code: "catalog_changed", ExecutionState: core.ExecutionNotStarted, Origin: core.OriginAdmissionRefusal})
	if got := errorExposition(t, metrics, admission...); got != 2 {
		t.Fatalf("refusals mutated the admission series: %v", got)
	}
	if got := errorExposition(t, metrics, transport...); got != 0 {
		t.Fatalf("refusals created transport series: %v", got)
	}
}

// TestCatalogDispatchErrorRecordsExactlyOnce proves the catalog path records
// one classified failure at its dispatch-error return — attributed to the
// upstream server — without touching the inbound request counter.
func TestCatalogDispatchErrorRecordsExactlyOnce(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	client := &toolEdgeClient{outcome: &core.UpstreamOutcome{Failure: &core.UpstreamFailure{
		Code: "deadline_exceeded", ExecutionState: core.ExecutionUnknown, Origin: core.OriginCallToolExecution,
	}}}
	surface, assembly := newToolEdgeSurface(t, client)
	surface.cfg.Metrics = metrics

	transport := []string{`server="alpha"`, `stage="upstream_transport"`}
	before := errorExposition(t, metrics, transport...)
	requests := scrapeBridgeSeries(t, metrics, "bridge_requests_total")

	name := core.PublicName("alpha", "read")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":1}}`
	result, err := surface.callTool(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatalf("dispatch failure result IsError = false: %#v", result)
	}
	if got := errorExposition(t, metrics, transport...) - before; got != 1 {
		t.Fatalf("catalog dispatch failure recorded %v transport series, want exactly 1", got)
	}
	if after := scrapeBridgeSeries(t, metrics, "bridge_requests_total"); after != requests {
		t.Fatalf("bridge_requests_total moved from %v to %v on a dispatch failure", requests, after)
	}
}

// TestCatalogIsErrorResultRecordsToolIsError proves an upstream isError result
// delivered through the catalog path records tool_is_error exactly once via
// the shared bounded-delivery finalization.
func TestCatalogIsErrorResultRecordsToolIsError(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	client := &toolEdgeClient{rawResult: json.RawMessage(`{"content":[{"type":"text","text":"boom"}],"isError":true}`)}
	surface, assembly := newToolEdgeSurface(t, client)
	surface.cfg.Metrics = metrics

	toolIsError := []string{`server="alpha"`, `stage="tool_is_error"`}
	before := errorExposition(t, metrics, toolIsError...)

	name := core.PublicName("alpha", "read")
	body := `{"tool_name":"` + name + `","catalog_revision":"` + assembly.CatalogRevision() + `","arguments":{"limit":1}}`
	result, err := surface.callTool(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(body)}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatalf("upstream error result IsError = false: %#v", result)
	}
	if got := errorExposition(t, metrics, toolIsError...) - before; got != 1 {
		t.Fatalf("catalog isError result recorded %v tool_is_error series, want exactly 1", got)
	}
}

// scrapeBridgeSeries returns the summed value of one metric family.
func scrapeBridgeSeries(t *testing.T, metrics *observe.Metrics, family string) float64 {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	value := 0.0
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, family+"{") && line != family {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 {
			if parsed, err := strconv.ParseFloat(fields[1], 64); err == nil {
				value += parsed
			}
		}
	}
	return value
}
