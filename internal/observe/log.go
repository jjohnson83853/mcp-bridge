package observe

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Entry struct {
	Level      string
	Event      string
	RequestID  string
	Generation uint64
	Server     string
	Operation  string
	Duration   time.Duration
	Outcome    string
	Error      *ErrorInfo
	Fields     map[string]any
	HTTP       *HTTPDiagnostic
}

type Logger struct {
	mu     sync.Mutex
	stdout io.Writer
	stderr io.Writer
}

var loggingWriteFailedLine = []byte(`{"schema_version":1,"level":"warn","service":"mcp-bridge","event":"logging_write_failed","message":"logging write failed","operation":"logging","outcome":"failure"}` + "\n")

var logViolationCounter atomic.Pointer[func()]

// BindLogOperationViolationCounter installs process-scoped wiring for the
// vocabulary-enforcement boundary. Passing nil clears the binding.
func BindLogOperationViolationCounter(counter func()) {
	if counter == nil {
		logViolationCounter.Store(nil)
		return
	}
	logViolationCounter.Store(&counter)
}

func countLogOperationViolation() {
	if counter := logViolationCounter.Load(); counter != nil {
		(*counter)()
	}
}

func NewLogger(stdout, stderr io.Writer) *Logger {
	return &Logger{stdout: stdout, stderr: stderr}
}

// WriteJSONLine marshals one application record and attempts one newline-
// terminated write. Encoding or sink failures are returned without retry.
func WriteJSONLine(output io.Writer, record any) error {
	if output == nil {
		return errors.New("observe: nil log output")
	}
	encoded, _, err := marshalLogRecord(record)
	if err != nil {
		return err
	}
	written, err := output.Write(encoded)
	if err != nil {
		return err
	}
	if written != len(encoded) {
		return io.ErrShortWrite
	}
	return nil
}

func marshalLogRecord(record any) ([]byte, bool, error) {
	violation := false
	switch value := record.(type) {
	case Envelope:
		if logVocabularyViolation(value.Event, value.Operation) {
			record, violation = vocabularyViolationRecord(), true
		}
	case *Envelope:
		if value != nil && logVocabularyViolation(value.Event, value.Operation) {
			record, violation = vocabularyViolationRecord(), true
		}
	case map[string]any:
		eventValue, hasEvent := value["event"]
		operationValue, hasOperation := value["operation"]
		if hasEvent || hasOperation {
			event, eventOK := eventValue.(string)
			operation, operationOK := operationValue.(string)
			if !eventOK || !operationOK || logVocabularyViolation(event, operation) {
				record, violation = vocabularyViolationRecord(), true
			}
		}
	}
	if violation {
		countLogOperationViolation()
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return nil, violation, err
	}
	return append(encoded, '\n'), violation, nil
}

func logVocabularyViolation(event, operation string) bool {
	return eventMessage(event) == "" || !validOperation(operation)
}

func vocabularyViolationRecord() map[string]any {
	record, _ := buildEnvelope(Entry{
		Level: "warn", Event: "log_vocabulary_violation", Operation: "logging", Outcome: "failure",
	})
	return record
}

func (l *Logger) writeVocabularyViolation() {
	encoded, _, err := marshalLogRecord(vocabularyViolationRecord())
	if err != nil {
		l.logFailure("warn")
		return
	}
	l.write("warn", encoded)
}

// WriteLoggingFailureFallback writes the minimal logging failure record to the
// opposite standard stream from output.
func WriteLoggingFailureFallback(output io.Writer) {
	fallback := os.Stderr
	if output == os.Stderr {
		fallback = os.Stdout
	}
	if fallback != nil {
		_, _ = fallback.Write(loggingWriteFailedLine)
	}
}

func CorrelationID(header string) string {
	if validHexID(header) {
		return header
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(random[:])
}

func (l *Logger) Log(entry Entry) {
	if l == nil {
		return
	}
	if entry.HTTP != nil {
		l.logHTTP(entry)
		return
	}
	if logVocabularyViolation(entry.Event, entry.Operation) {
		countLogOperationViolation()
	}
	record, ok := buildEnvelope(entry)
	if !ok && entry.Event == "result_reused" {
		// Keep the event's sole byte-count field out of the general field whitelist.
		totalBytes, valid := entry.Fields["total_bytes"].(int)
		if valid && totalBytes >= 0 && len(entry.Fields) == 1 {
			entry.Fields = nil
			record, ok = buildEnvelope(entry)
			if ok {
				record["total_bytes"] = totalBytes
			}
		}
	}
	if !ok {
		l.logFailure(entry.Level)
		return
	}
	encoded, violation, err := marshalLogRecord(record)
	if err != nil {
		l.logFailure(entry.Level)
		return
	}
	level := entry.Level
	if event, _ := record["event"].(string); violation || event == "log_vocabulary_violation" {
		level = "warn"
	}
	l.write(level, encoded)
}

// logHTTP encodes the fixed-slot record once and attempts exactly one write.
// Encode and sink failures are surfaced once on the opposite severity lane.
func (l *Logger) logHTTP(entry Entry) {
	if entry.Event != "" && entry.HTTP.Operation != "" && logVocabularyViolation(entry.Event, entry.HTTP.Operation) {
		countLogOperationViolation()
		l.writeVocabularyViolation()
		return
	}
	if entry.Event != "http_complete" {
		return
	}
	encoder := &httpEncoder{}
	if !encoder.build(entry) {
		l.logFailure(entry.Level)
		return
	}
	l.write(entry.Level, encoder.buf.Bytes())
}

func (l *Logger) write(level string, encoded []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	output := l.stdout
	if level == "warn" || level == "error" {
		output = l.stderr
	}
	if output == nil {
		l.writeFailureFallback(level)
		return
	}
	written, err := output.Write(encoded)
	if err != nil || written != len(encoded) {
		l.writeFailureFallback(level)
	}
}

func (l *Logger) logFailure(level string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writeFailureFallback(level)
}

func (l *Logger) writeFailureFallback(level string) {
	output := l.stderr
	if level == "warn" || level == "error" {
		output = l.stdout
	}
	if output != nil {
		_, _ = output.Write(loggingWriteFailedLine)
	}
}

// AuthorizationDenial is one target-policy refusal to be recorded exactly
// once (AC10/AC16). Subject is the OAuth sub or static credential id (empty
// or AuthKind none => "unattributed"); Tool is omitted for prompts_get.
// Callers map their principal onto AuthKind/Subject plain strings so this
// package never imports auth (which imports observe). Admission denials
// must never use this type: they emit no authorization record/metric.
type AuthorizationDenial struct {
	Operation        string // call_tool|describe_tool|expose_tools|prompts_get
	AuthKind         string // oauth|static|none (empty => none)
	Subject          string
	Server           string
	Tool             string
	RequestID        string
	OperationID      string
	CorrelationState string // valid|unavailable; other values omitted
	Duration         time.Duration
}

// AuthorizationDenialRecorder emits the single AC16 log record + metric
// increment per target-policy refusal. For the pinned policy leg T4 calls
// it inside/shared with rejectPinnedCall (superseding that leg's warn);
// every other refusing caller calls it itself before returning.
type AuthorizationDenialRecorder struct {
	logger  *Logger
	metrics *Metrics
}

func NewAuthorizationDenialRecorder(logger *Logger, metrics *Metrics) *AuthorizationDenialRecorder {
	return &AuthorizationDenialRecorder{logger: logger, metrics: metrics}
}

func (r *AuthorizationDenialRecorder) RecordAuthorizationDenial(denial AuthorizationDenial) bool {
	if r == nil {
		return false
	}
	kind := denial.AuthKind
	if kind == "" {
		kind = AuthorizationAuthKindNone
	}
	subject := denial.Subject
	if kind == AuthorizationAuthKindNone {
		subject = "unattributed"
	}
	if !validAuthorizationDenialLabels(denial.Operation, kind) || !validAuthorizationSubject(subject) || denial.Duration < 0 {
		return false
	}
	for _, v := range []string{denial.Tool} {
		for _, ch := range v {
			if ch < 0x20 || ch == 0x7f {
				return false
			}
		}
	}
	fields := map[string]any{
		"stage":     "authorization",
		"subject":   subject,
		"auth_kind": kind,
	}
	if denial.Operation == AuthorizationOperationPromptsGet {
		fields["mcp_method"] = "prompts_get"
	} else {
		fields["mcp_method"] = "tools_call"
		if denial.Tool != "" {
			fields["tool"] = denial.Tool
		}
	}
	if validHexID(denial.OperationID) {
		fields["operation_id"] = denial.OperationID
	}
	if denial.CorrelationState == "valid" || denial.CorrelationState == "unavailable" {
		fields["correlation_state"] = denial.CorrelationState
	}
	if r.metrics != nil {
		r.metrics.RecordAuthorizationDenial(denial.Operation, kind)
	}
	if r.logger != nil {
		r.logger.Log(Entry{
			Level: "warn", Event: "mcp_complete", RequestID: denial.RequestID,
			Server: denial.Server, Operation: denial.Operation, Duration: denial.Duration,
			Outcome: "error", Error: RuntimeErrorInfo("insufficient_scope"), Fields: fields,
		})
	}
	return true
}

// outcomeVocabulary is the closed set of terminal outcomes a record may
// carry; anything else collapses to the leading fallback.
var outcomeVocabulary = []string{"unknown", "success", "failure", "error", "denied", "busy", "timeout", "fallback", "degraded"}

// reasonVocabulary is the closed set of terminal reasons, including the
// tool-admission and tool-reported failure families.
var reasonVocabulary = []string{"none", "unknown", "host_rejected", "origin_rejected", "client_auth_failed", "session_auth_failed", "session_capacity", "request_too_large", "route_not_found", "backend_unavailable", "backend_auth_failed", "backend_busy", "deadline_exceeded", "upstream_protocol_error", "unsupported_capability", "invalid_config", "parameter_header_unsupported", "client_disconnected", "tool_reported_error", "unknown_tool", "invalid_arguments", "catalog_changed", "unsupported_schema", "malformed_request", "invalid_request", "method_not_found", "request_cancelled", "internal_error", "correlation_unavailable", "insufficient_scope", "invalid_filter"}

func finiteOutcome(value string) string {
	return finite(value, "unknown", outcomeVocabulary...)
}

func finiteReason(value string) string {
	return finite(value, "unknown", reasonVocabulary...)
}

func finite(value string, fallback string, allowed ...string) string {
	for _, candidate := range allowed {
		if value == candidate {
			return value
		}
	}
	return fallback
}

// deliveryErrorClass projects an owned http delivery failure reason into the
// canonical nested error class. The mapping is closed: reasons outside it
// carry no error object, and hostile caller fields can never supply one.
func deliveryErrorClass(reason string) string {
	switch reason {
	case "client_disconnected", "unknown":
		return reason
	}
	return ""
}
func safeServer(value string) bool {
	if value == "_bridge" {
		return true
	}
	if len(value) == 0 || len(value) > 32 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, r := range value[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func sensitive(key string) bool {
	key = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
	for _, marker := range []string{"token", "key", "secret", "password", "authorization", "cookie", "session", "argument", "result", "query", "schema", "description", "payload", "url", "endpoint", "header", "stack"} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return false
}

// validHexID reports whether the provided string is a valid 128-bit lowercase hexadecimal identifier.
func validHexID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func eventMessage(event string) string {
	switch event {
	case "http_complete":
		return "http request completed"
	case "mcp_complete":
		return "MCP operation completed"
	case "backend_complete":
		return "upstream tool call completed"
	case "upstream_ephemeral_handshake":
		return "upstream protocol handshake observed"
	case "startup_failed":
		return "bridge startup failed"
	case "cli_usage_failed":
		return "invalid command-line usage"
	case "config_validation_failed":
		return "configuration validation failed"
	case "config_validation_succeeded":
		return "configuration valid"
	case "startup_publication_failed":
		return "startup publication failed"
	case "startup_snapshot_rejected":
		return "startup snapshot unavailable"
	case "snapshot_retention_failed":
		return "quarantine retention failed"
	case "prompt_publication_failed":
		return "prompt publication failed"
	case "config_reload_applied":
		return "configuration reload applied"
	case "reload_rejected", "config_reload_rejected":
		return "configuration reload rejected"
	case "reload_publication_failed":
		return "configuration reload publication failed"
	case "catalog_refresh_started":
		return "catalog refresh started"
	case "catalog_refresh_completed":
		return "catalog refresh completed"
	case "catalog_refresh_failed":
		return "catalog refresh failed"
	case "catalog_server_removed":
		return "catalog server removed"
	case "catalog_server_admitted":
		return "catalog server admitted"
	case "upstream_discovery_failed":
		return "upstream discovery failed"
	case "pin_blocker_detail":
		return "mandatory pin blocks catalog refresh"
	case "logging_write_failed":
		return "logging write failed"
	case "internal_warning":
		return "bridge encountered an internal warning"
	case "binding_reinstated":
		return "configured server binding reinstated"
	case "reload":
		return "configuration reload diagnostic"
	case "result_paged":
		return "tool result retained for paging"
	case "result_reused":
		return "tool result reused"
	case "structured_content_substituted":
		return "bounded structured content substituted"

	case "result_page_served":
		return "retained tool result page served"
	case "result_expired":
		return "retained tool result expired"
	case "result_evicted":
		return "retained tool result evicted"
	case "invalid_handle":
		return "retained tool result handle invalid"
	case "invalid_arguments":
		return "retained tool result arguments invalid"
	case "result_capacity_exceeded":
		return "tool result exceeds retention capacity"
	case "result_aggregate_capacity_exceeded":
		return "aggregate result retention capacity exceeded"
	case "result_namespace_retired":
		return "result retention namespace retired"
	case "result_entropy_unavailable":
		return "result handle entropy unavailable"
	case "result_epoch_unresolved":
		return "result retention epoch unavailable"
	case "projection_skipped":
		return "tool result projection skipped"
	case "projection_rejected":
		return "tool result projection rejected"
	case "log_vocabulary_violation":
		return "log vocabulary violation"
	case "exposure_admission_rejected":
		return "exposure admission rejected"
	case "authorization_reload_ignored":
		return "authorization reload ignored"
	case "authorization_grant_dormant":
		return "authorization grant dormant"
	case "transition_store_degraded":
		return "transition store degraded"
	case "schema_normalization_fallback":
		return "schema normalization fallback"
	default:
		return ""
	}
}
