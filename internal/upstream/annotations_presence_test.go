package upstream_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/upstream"
)

// annotationsFixtureCase is one hand-written upstream annotations value.
type annotationsFixtureCase struct {
	tool string
	wire string // raw JSON value of annotations; "" omits the member
	want string // exact stored annotations bytes; "" means annotations absent
}

// annotationsFixtureCases pins the absent-vs-false distinction the SDK decode
// destroys: a wire key that is missing or JSON null must not be stored as the
// synthesized false, while an explicit boolean is stored unchanged.
var annotationsFixtureCases = []annotationsFixtureCase{
	{tool: "empty-object", wire: `{}`, want: `{}`},
	{tool: "explicit-false", wire: `{"readOnlyHint":false}`, want: `{"readOnlyHint":false}`},
	{tool: "wire-null", wire: `{"readOnlyHint":null}`, want: `{}`},
	{tool: "title-only", wire: `{"title":"x"}`, want: `{"title":"x"}`},
	{tool: "absent", wire: "", want: ""},
	{tool: "explicit-true", wire: `{"readOnlyHint":true}`, want: `{"readOnlyHint":true}`},
}

// fixtureDelivery describes how one tools/list response body is delivered.
type fixtureDelivery struct {
	name    string
	framing string
	steps   []int
}

var annotationDeliveries = []fixtureDelivery{
	{name: "json-single", framing: "json"},
	{name: "json-split", framing: "json", steps: []int{1, 3, 2, 5, 4}},
	{name: "sse-single", framing: "sse"},
	{name: "sse-split", framing: "sse", steps: []int{1, 2, 3, 5, 4}},
}

func TestDiscoverRetainsWireAnnotationPresence(t *testing.T) {
	result := annotationsToolsResult(annotationsFixtureCases)
	var baseline map[string]string
	for _, delivery := range annotationDeliveries {
		t.Run(delivery.name, func(t *testing.T) {
			fixture := &mcpFixture{responses: []fixtureResponse{{
				result:  result,
				framing: delivery.framing,
				steps:   delivery.steps,
			}}}
			dedicated := newFixtureDedicated(t, fixture)
			stored := discoverStored(t, dedicated)

			if len(stored) != len(annotationsFixtureCases) {
				t.Fatalf("discovered %d tools; want %d", len(stored), len(annotationsFixtureCases))
			}
			for _, testCase := range annotationsFixtureCases {
				got, ok := stored[testCase.tool]
				if !ok {
					t.Errorf("tool %q missing from discovered definitions", testCase.tool)
					continue
				}
				if got != testCase.want {
					t.Errorf("tool %q stored annotations = %q; want %q (wire %q)", testCase.tool, got, testCase.want, testCase.wire)
				}
			}
			if t.Failed() {
				return
			}
			if baseline == nil {
				baseline = stored
				return
			}
			if !reflect.DeepEqual(baseline, stored) {
				t.Fatalf("split/chunked delivery changed stored annotations:\nbaseline %v\ngot      %v", baseline, stored)
			}
		})
	}
}

func TestDiscoverAnnotationCaptureEpochIsolation(t *testing.T) {
	corrected := annotationsToolsResult([]annotationsFixtureCase{
		{tool: "epoch-null", wire: `{"readOnlyHint":null}`},
		{tool: "epoch-stale", wire: `{"readOnlyHint":true}`},
	})
	missed := annotationsToolsResult([]annotationsFixtureCase{
		{tool: "epoch-null", wire: `{"readOnlyHint":null}`},
		{tool: "epoch-stale", wire: `{"readOnlyHint":null}`},
	})
	fixture := &mcpFixture{responses: []fixtureResponse{
		{result: corrected, framing: "json"},
		// The second attempt's body never reaches EOF, so the capture misses
		// and every tool keeps the legacy SDK-marshaled bytes for that attempt.
		{result: missed, framing: "sse", miss: true},
		{result: corrected, framing: "sse", steps: []int{1, 3, 2, 4}},
	}}
	dedicated := newFixtureDedicated(t, fixture)

	first := discoverStored(t, dedicated)
	if got := first["epoch-null"]; got != `{}` {
		t.Fatalf("first discovery stored wire-null annotations as %q; want {}", got)
	}
	if got := first["epoch-stale"]; got != `{"readOnlyHint":true}` {
		t.Fatalf("first discovery stored explicit true as %q; want {\"readOnlyHint\":true}", got)
	}

	// Sole documented AD5 exception: on a capture miss the legacy bytes carry
	// the SDK-synthesized bare-bool keys, byte-for-byte.
	const legacyBytes = `{"idempotentHint":false,"readOnlyHint":false}`
	second := discoverStored(t, dedicated)
	if got := second["epoch-null"]; got != legacyBytes {
		t.Fatalf("capture-miss stored wire-null annotations as %q; want the legacy bytes %q", got, legacyBytes)
	}
	if got := second["epoch-stale"]; got != legacyBytes {
		t.Fatalf("capture-miss applied a prior-attempt fact: stored %q; want the legacy bytes %q", got, legacyBytes)
	}

	third := discoverStored(t, dedicated)
	if got := third["epoch-null"]; got != `{}` {
		t.Fatalf("next current-epoch discovery stored wire-null annotations as %q; want {}", got)
	}
	if got := third["epoch-stale"]; got != `{"readOnlyHint":true}` {
		t.Fatalf("next current-epoch discovery stored explicit true as %q; want {\"readOnlyHint\":true}", got)
	}
}

func annotationsToolsResult(cases []annotationsFixtureCase) []byte {
	tools := make([]string, 0, len(cases))
	for _, testCase := range cases {
		name, err := json.Marshal(testCase.tool)
		if err != nil {
			panic(err)
		}
		member := ""
		if testCase.wire != "" {
			member = `,"annotations":` + testCase.wire
		}
		tools = append(tools, fmt.Sprintf(
			`{"name":%s,"description":"fixture tool","inputSchema":{"type":"object","properties":{}}%s}`,
			name, member,
		))
	}
	return []byte(`{"tools":[` + strings.Join(tools, ",") + `]}`)
}

func newFixtureDedicated(t *testing.T, fixture *mcpFixture) *upstream.Dedicated {
	t.Helper()
	dedicated, err := upstream.NewDedicated(upstream.DedicatedOptions{
		Stateless: true,
		Logger:    observe.NewLogger(nil, nil),
		Server: upstream.ServerOptions{
			ID:             "annotations-fixture",
			Endpoint:       "https://annotations-fixture.invalid/mcp",
			RoundTripper:   fixture,
			ConnectTimeout: 5 * time.Second,
			CallTimeout:    5 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("NewDedicated: %v", err)
	}
	t.Cleanup(func() { _ = dedicated.Close() })
	return dedicated
}

func discoverStored(t *testing.T, dedicated *upstream.Dedicated) map[string]string {
	t.Helper()
	definitions, err := dedicated.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	stored := make(map[string]string, len(definitions))
	for _, definition := range definitions {
		stored[definition.RawName] = string(definition.Metadata.Annotations)
	}
	return stored
}

// fixtureResponse is one scripted tools/list result and its delivery shape.
type fixtureResponse struct {
	result  []byte
	framing string
	steps   []int
	miss    bool
}

// mcpFixture is a hand-written JSON-RPC peer: it answers the SDK handshake with
// minimal initialize/discover results and scripts each tools/list response.
type mcpFixture struct {
	mu        sync.Mutex
	responses []fixtureResponse
	calls     int
}

func (f *mcpFixture) RoundTrip(request *http.Request) (*http.Response, error) {
	switch request.Method {
	case http.MethodGet:
		return emptyFixtureResponse(http.StatusMethodNotAllowed), nil
	case http.MethodDelete:
		return emptyFixtureResponse(http.StatusOK), nil
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	_ = request.Body.Close()
	var message struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return nil, err
	}
	switch message.Method {
	case "server/discover":
		return fixtureJSONResponse(request, rpcErrorBody(message.ID, -32601, "method not found")), nil
	case "initialize":
		return fixtureJSONResponse(request, rpcResultBody(message.ID)), nil
	case "notifications/initialized":
		return emptyFixtureResponse(http.StatusAccepted), nil
	case "tools/list":
		f.mu.Lock()
		index := f.calls
		f.calls++
		f.mu.Unlock()
		if index >= len(f.responses) {
			return nil, fmt.Errorf("fixture: unexpected tools/list call %d", index+1)
		}
		return fixtureResponseFor(request, message.ID, f.responses[index])
	}
	return fixtureJSONResponse(request, rpcErrorBody(message.ID, -32601, "method not found")), nil
}

var fixtureInitializeResult = []byte(`{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"annotations-fixture","version":"1"}}`)

func rpcResultBody(id json.RawMessage) []byte {
	return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, rawID(id), fixtureInitializeResult))
}

func rpcErrorBody(id json.RawMessage, code int, message string) []byte {
	return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":%q}}`, rawID(id), code, message))
}

func rawID(id json.RawMessage) []byte {
	if len(id) == 0 {
		return []byte("null")
	}
	return id
}

func fixtureJSONResponse(request *http.Request, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Header:        http.Header{"Content-Type": []string{"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       request,
	}
}

func fixtureResponseFor(request *http.Request, id json.RawMessage, response fixtureResponse) (*http.Response, error) {
	payload := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, rawID(id), response.result))
	contentType := "application/json"
	body := payload
	if response.framing == "sse" {
		contentType = "text/event-stream"
		framed := make([]byte, 0, len(payload)+32)
		framed = append(framed, "event: message\ndata: "...)
		framed = append(framed, payload...)
		framed = append(framed, '\n', '\n')
		body = framed
	}
	return &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Header:        http.Header{"Content-Type": []string{contentType}},
		Body:          &splitBody{data: body, steps: response.steps, failAfter: response.miss},
		ContentLength: int64(len(body)),
		Request:       request,
	}, nil
}

func emptyFixtureResponse(status int) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{},
		Body:       http.NoBody,
	}
}

var errFixtureNoEOF = errors.New("fixture: body ended without EOF")

// splitBody delivers its data in scripted chunk sizes, each Read cutting across
// JSON tokens or SSE lines. A miss ends the stream with a non-EOF error after
// the complete event, so the capture never observes EOF while the SDK still
// receives a valid tools/list response.
type splitBody struct {
	data      []byte
	steps     []int
	stepIndex int
	offset    int
	failAfter bool
	failed    bool
}

func (b *splitBody) Read(p []byte) (int, error) {
	if b.offset >= len(b.data) {
		if b.failAfter && !b.failed {
			b.failed = true
			return 0, errFixtureNoEOF
		}
		return 0, io.EOF
	}
	remaining := len(b.data) - b.offset
	n := remaining
	if len(b.steps) > 0 {
		n = b.steps[b.stepIndex%len(b.steps)]
		b.stepIndex++
		if n > remaining {
			n = remaining
		}
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, b.data[b.offset:b.offset+n])
	b.offset += n
	if b.offset == len(b.data) && !b.failAfter {
		return n, io.EOF
	}
	return n, nil
}

func (b *splitBody) Close() error { return nil }
