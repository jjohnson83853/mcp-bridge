package upstream

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

// annotationsCaptureLimit bounds the buffered bytes of one tools/list response.
// A response larger than this stops being recorded, so its tools fall back to
// the legacy SDK-marshaled annotations for that attempt (never to partial or
// stale facts).
const annotationsCaptureLimit = 32 << 20

// annotationValueKind is the raw wire kind of one bare-bool annotation hint.
// The SDK decodes both an absent key and a JSON null into false, so presence
// and the null kind are captured before the SDK decode can collapse them.
type annotationValueKind uint8

const (
	annotationValueAbsent annotationValueKind = iota
	annotationValueBool
	annotationValueNull
)

// annotationRecord is one tool's raw annotations fact for one discovery epoch.
type annotationRecord struct {
	epoch              uint64
	annotationsPresent bool
	readOnlyKind       annotationValueKind
	idempotentKind     annotationValueKind
}

// annotationsCapture holds the raw annotations facts of the current discovery
// attempt. It lives on the per-server ServerClient, so every Discover attempt
// begins a new epoch and clears prior facts: a prior attempt's record can never
// be applied to current response bytes.
type annotationsCapture struct {
	mu     sync.Mutex
	epoch  uint64
	byTool map[string]annotationRecord
}

func newAnnotationsCapture() *annotationsCapture {
	return &annotationsCapture{}
}

// beginAttempt starts a new epoch and drops every prior fact.
func (c *annotationsCapture) beginAttempt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	c.byTool = nil
}

func (c *annotationsCapture) currentEpoch() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epoch
}

// publish records the tools of one complete response under the epoch the
// response started in. Records from an older epoch stay queryable by name but
// are never consulted by lookup.
func (c *annotationsCapture) publish(epoch uint64, tools []capturedToolAnnotation) {
	if len(tools) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byTool == nil {
		c.byTool = make(map[string]annotationRecord, len(tools))
	}
	for _, tool := range tools {
		if tool.name == "" {
			continue
		}
		record := annotationRecord{
			epoch:              epoch,
			annotationsPresent: tool.annotationsPresent,
			readOnlyKind:       tool.readOnlyKind,
			idempotentKind:     tool.idempotentKind,
		}
		c.byTool[tool.name] = record
	}
}

// lookup returns the tool's fact only when it belongs to the current attempt.
// A record from any other epoch is indistinguishable from a capture miss.
func (c *annotationsCapture) lookup(name string) (annotationRecord, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, ok := c.byTool[name]
	if !ok || record.epoch != c.epoch {
		return annotationRecord{}, false
	}
	return record, true
}

// capturingRoundTripper tees tools/list response bodies into the capture so the
// raw annotation presence survives the SDK decode. Every other exchange is
// passed through untouched.
type capturingRoundTripper struct {
	next    http.RoundTripper
	capture *annotationsCapture
}

func (t capturingRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	toolsList := isToolsListRequest(request)
	var epoch uint64
	if toolsList {
		// Tag the response with the epoch the request was issued in, so a
		// response whose headers arrive after a newer attempt began is still
		// isolated from that attempt's facts.
		epoch = t.capture.currentEpoch()
	}
	response, err := next.RoundTrip(request)
	if err != nil || response == nil || response.Body == nil || !toolsList {
		return response, err
	}
	response.Body = &annotationsBody{source: response.Body, capture: t.capture, epoch: epoch}
	return response, nil
}

// isToolsListRequest reports whether the outbound JSON-RPC message is a
// tools/list request. It inspects a rewindable copy when the request offers one
// (the SDK always does) and otherwise restores the body so the transport still
// sends it.
func isToolsListRequest(request *http.Request) bool {
	if request == nil || request.Body == nil {
		return false
	}
	reader := io.Reader(request.Body)
	if request.GetBody != nil {
		body, err := request.GetBody()
		if err != nil {
			return false
		}
		defer body.Close()
		reader = body
	} else {
		body, readErr := io.ReadAll(request.Body)
		_ = request.Body.Close()
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		if readErr != nil {
			return false
		}
		reader = bytes.NewReader(body)
	}
	var envelope struct {
		Method string `json:"method"`
	}
	if err := json.NewDecoder(reader).Decode(&envelope); err != nil {
		return false
	}
	return envelope.Method == "tools/list"
}

// annotationsBody accumulates one tools/list response and parses the complete
// buffer exactly once, at EOF. Parsing per read chunk would misread bodies split
// across arbitrary reads, so no partial fact is ever published.
type annotationsBody struct {
	mu       sync.Mutex
	source   io.ReadCloser
	capture  *annotationsCapture
	epoch    uint64
	buffer   []byte
	overflow bool
	parsed   bool
}

func (b *annotationsBody) Read(p []byte) (int, error) {
	n, err := b.source.Read(p)
	b.mu.Lock()
	if n > 0 && !b.parsed && !b.overflow {
		if len(b.buffer)+n > annotationsCaptureLimit {
			b.overflow = true
			b.buffer = nil
		} else {
			b.buffer = append(b.buffer, p[:n]...)
		}
	}
	if err == io.EOF {
		b.publishLocked()
	}
	b.mu.Unlock()
	return n, err
}

func (b *annotationsBody) Close() error {
	b.mu.Lock()
	// A body that never reaches EOF publishes no facts; closing ends the
	// response without a parse.
	b.parsed = true
	b.buffer = nil
	b.mu.Unlock()
	return b.source.Close()
}

func (b *annotationsBody) publishLocked() {
	if b.parsed {
		return
	}
	b.parsed = true
	if b.overflow {
		b.buffer = nil
		return
	}
	tools := parseToolAnnotations(b.buffer)
	b.buffer = nil
	b.capture.publish(b.epoch, tools)
}

// capturedToolAnnotation is one tool's raw annotations fact parsed from a wire
// tools/list result.
type capturedToolAnnotation struct {
	name               string
	annotationsPresent bool
	readOnlyKind       annotationValueKind
	idempotentKind     annotationValueKind
}

// parseToolAnnotations reads the complete response buffer in either framing:
// a whole-buffer JSON-RPC message, or the data lines of SSE events.
func parseToolAnnotations(body []byte) []capturedToolAnnotation {
	var tools []capturedToolAnnotation
	for _, message := range jsonRPCMessages(body) {
		var envelope struct {
			Result struct {
				Tools []struct {
					Name        string          `json:"name"`
					Annotations json.RawMessage `json:"annotations"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(message, &envelope); err != nil {
			continue
		}
		for _, tool := range envelope.Result.Tools {
			if tool.Name == "" {
				continue
			}
			record := capturedToolAnnotation{name: tool.Name}
			if members, ok := annotationMembers(tool.Annotations); ok {
				record.annotationsPresent = true
				record.readOnlyKind = annotationKind(members, "readOnlyHint")
				record.idempotentKind = annotationKind(members, "idempotentHint")
			}
			tools = append(tools, record)
		}
	}
	return tools
}

// jsonRPCMessages splits one response body into JSON-RPC message payloads. A
// JSON body is a single message; anything else is parsed as SSE events whose
// data lines join into one message each.
func jsonRPCMessages(body []byte) [][]byte {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '{' {
		return [][]byte{trimmed}
	}
	return sseMessages(body)
}

func sseMessages(body []byte) [][]byte {
	var messages [][]byte
	var data []string
	flush := func() {
		if len(data) == 0 {
			return
		}
		messages = append(messages, []byte(strings.Join(data, "\n")))
		data = nil
	}
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			flush()
			continue
		}
		payload, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		payload = bytes.TrimPrefix(payload, []byte(" "))
		data = append(data, string(payload))
	}
	flush()
	return messages
}

func annotationMembers(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &members); err != nil {
		return nil, false
	}
	if members == nil {
		return nil, false
	}
	return members, true
}

func annotationKind(members map[string]json.RawMessage, key string) annotationValueKind {
	raw, ok := members[key]
	if !ok {
		return annotationValueAbsent
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return annotationValueNull
	}
	var value bool
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return annotationValueAbsent
	}
	return annotationValueBool
}
