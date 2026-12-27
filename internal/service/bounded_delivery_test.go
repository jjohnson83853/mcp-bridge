package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

func newDeliveryOracle(t *testing.T) (*resultStore, resultNamespace, resultOwnerResolver, config.RetainedResultBounds) {
	t.Helper()
	bounds := resultStoreBounds()
	bounds.DeliveryCeilingBytes = 512
	bounds.PreviewCeilingBytes = 361
	bounds.MaxRetainedResultBytes = 1 << 20
	bounds.MaxBytesPerNamespace = 1 << 20
	bounds.MaxBytesAggregate = 1 << 20
	bounds.MaxEntriesPerNamespace = 16
	bounds.MaxUpstreamCodeBytes = 24
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	store := newResultStore(bounds, observe.NewLogger(nil, nil), observe.NewMetrics(nil), func() time.Time { return now }, nil)
	owner := resultNamespace{publisher: true}
	resolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, requested == owner }
	return store, owner, resolve, bounds
}
func deliverBuiltinBoundedResult(store *resultStore, result *mcp.CallToolResult, owner resultNamespace, resolve resultOwnerResolver, upstreamCode string, projection ...projectionDecision) *mcp.CallToolResult {
	return deliverBoundedResult(store, result, owner, resolve, upstreamCode, errorAttribution{}, emptyContract(), projection...)
}

func deliverBuiltinBoundedResultWithIdentity(store *resultStore, result *mcp.CallToolResult, owner resultNamespace, resolve resultOwnerResolver, upstreamCode string, identity *resultInvocationIdentity, projection ...projectionDecision) *mcp.CallToolResult {
	return deliverBoundedResultWithIdentity(store, result, owner, resolve, upstreamCode, identity, errorAttribution{}, emptyContract(), projection...)
}

func deliveryFixture(text string, isError bool, upstreamCode string) *mcp.CallToolResult {
	metadata := map[string]any{"fixture": strings.Repeat("duplicate", 4)}
	if upstreamCode != "" {
		metadata["code"] = upstreamCode
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: text}},
		StructuredContent: metadata,
		IsError:           isError,
	}
}

func structuredResult(result *mcp.CallToolResult) map[string]any {
	value, _ := result.StructuredContent.(map[string]any)
	return value
}
func pagingMeta(result *mcp.CallToolResult) map[string]any {
	if result == nil || result.Meta == nil {
		return nil
	}
	metadata, _ := result.Meta["mcp-bridge/paging"].(map[string]any)
	return metadata
}

func newSchemaDeliveryOracle(t *testing.T, previewCeiling uint64) (*resultStore, resultNamespace, resultOwnerResolver, config.RetainedResultBounds) {
	t.Helper()
	store, owner, resolve, bounds := newDeliveryOracle(t)
	bounds.DeliveryCeilingBytes = 8192
	bounds.PreviewCeilingBytes = previewCeiling
	bounds.MaxRetainedResultBytes = 1 << 20
	bounds.MaxBytesPerNamespace = 1 << 20
	bounds.MaxBytesAggregate = 1 << 20
	store.bounds = bounds
	return store, owner, resolve, bounds
}

func assertPagingKeys(t *testing.T, result *mcp.CallToolResult, keys ...string) map[string]any {
	t.Helper()
	metadata := pagingMeta(result)
	if len(metadata) != len(keys) {
		t.Fatalf("paging metadata keys = %#v, want %v", metadata, keys)
	}
	for _, key := range keys {
		if _, ok := metadata[key]; !ok {
			t.Fatalf("paging metadata %#v is missing %q", metadata, key)
		}
	}
	return metadata
}

func assertStructuredContentAbsent(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	encoded := mustJSONResult(t, result)
	if bytes.Contains(encoded, []byte(`"structuredContent"`)) {
		t.Fatalf("omitted structuredContent is present on the wire: %s", encoded)
	}
}

func resultAtSerializedSize(t *testing.T, size int, structured any) *mcp.CallToolResult {
	t.Helper()
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{}},
		StructuredContent: structured,
	}
	textSize := size - len(mustJSONResult(t, result))
	if textSize < 0 {
		t.Fatalf("serialized result base exceeds target size %d", size)
	}
	result.Content = []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", textSize)}}
	if got := len(mustJSONResult(t, result)); got != size {
		t.Fatalf("result serialized size = %d, want %d", got, size)
	}
	return result
}

func equalCallToolResults(a, b *mcp.CallToolResult) bool {
	if a == nil || b == nil {
		return a == b
	}
	return reflect.DeepEqual(a, b)
}

func TestBoundedFrameHardFailsOnlyWhenEmpty(t *testing.T) {
	entry := &resultEntry{
		payload:              []byte("payload"),
		deliveryCeilingBytes: 1,
		maxUpstreamCodeBytes: 24,
	}
	if uint64(len(entry.payload)) <= entry.deliveryCeilingBytes {
		t.Fatal("fixture payload does not exceed the delivery ceiling")
	}

	metadata := previewSizingMetadata(entry)
	measured, err := measureResult(resultMeasurementBase(nil, metadata, entry.isError))
	if err != nil {
		t.Fatalf("measure empty-reference frame base: %v", err)
	}
	codeWidth := escapedJSONLength(entry.upstreamCode)
	if codeWidth > entry.maxUpstreamCodeBytes {
		t.Fatalf("fixture upstream code width %d exceeds limit %d", codeWidth, entry.maxUpstreamCodeBytes)
	}
	baseBytes := uint64(measured) + entry.maxUpstreamCodeBytes - codeWidth
	entry.previewCeilingBytes = baseBytes
	emptyPrefix := boundedResultPrefix(entry.payload, entry.previewCeilingBytes, previewSizingMetadata(entry), entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.reference, entry.isError)
	if emptyPrefix != "" {
		t.Fatalf("fixture prefix = %q, want empty", emptyPrefix)
	}

	gotEmpty := renderResultPreview(entry, errorAttribution{})
	if !gotEmpty.IsError {
		t.Fatal("empty bounded frame was returned as success")
	}
	if code := structuredResult(gotEmpty)["code"]; code != codeInternalError {
		t.Fatalf("empty bounded frame error code = %#v, want %q", code, codeInternalError)
	}

	entry.previewCeilingBytes = baseBytes + 1
	nonEmptyPrefix := boundedResultPrefix(entry.payload, entry.previewCeilingBytes, previewSizingMetadata(entry), entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.reference, entry.isError)
	if nonEmptyPrefix == "" {
		t.Fatal("counter-case prefix is empty")
	}
	gotNonEmpty := renderResultPreview(entry, errorAttribution{})
	if gotNonEmpty.IsError || gotNonEmpty.StructuredContent != nil {
		t.Fatalf("non-empty bounded frame = %#v, want success with omitted structured content", gotNonEmpty)
	}
	if len(gotNonEmpty.Content) != 1 {
		t.Fatalf("non-empty bounded frame content length = %d, want 1", len(gotNonEmpty.Content))
	}
	text, ok := gotNonEmpty.Content[0].(*mcp.TextContent)
	if !ok || text.Text == "" {
		t.Fatalf("non-empty bounded frame content = %#v, want non-empty text", gotNonEmpty.Content[0])
	}
}

func TestPreviewBoundedAndMetadata(t *testing.T) {
	store, owner, resolve, bounds := newDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("a", 3000), true, "upstream")
	preview := deliverBuiltinBoundedResult(store, original, owner, resolve, "upstream")
	if preview == original {
		t.Fatal("over-ceiling result passed through")
	}
	measured, err := measureResult(preview)
	if err != nil || uint64(measured) > bounds.PreviewCeilingBytes {
		t.Fatalf("preview serialized bytes = %d, err=%v; ceiling=%d", measured, err, bounds.PreviewCeilingBytes)
	}
	metadata := pagingMeta(preview)
	if len(metadata) != 5 || metadata["paging_required"] != true || metadata["total_bytes"] == nil || metadata["is_error"] != true || metadata["upstream_code"] != "upstream" {
		t.Fatalf("preview metadata = %#v", metadata)
	}
	if _, ok := metadata["handle"].(string); !ok {
		t.Fatalf("preview handle = %#v", metadata["handle"])
	}
	content := preview.Content[0].(*mcp.TextContent).Text
	if content == "" || !utf8.ValidString(content) {
		t.Fatalf("preview content is empty or invalid UTF-8: %q", content)
	}
}

func TestBoundedFramesStructuredContentSchemaCompatible(t *testing.T) {
	schema := json.RawMessage(`{"required":["relative_path","content"]}`)
	contract := outputSchemaContract("fixture-server", "fixture-tool", schema)
	reference := map[string]any{
		"relative_path": "./fixture",
		"content":       strings.Repeat("c", 32),
		"is_error":      false,
	}
	assertFrame := func(t *testing.T, result *mcp.CallToolResult, want any, ceiling uint64, keys ...string) {
		t.Helper()
		if !reflect.DeepEqual(result.StructuredContent, want) {
			t.Fatalf("structuredContent = %#v, want %#v", result.StructuredContent, want)
		}
		assertPagingKeys(t, result, keys...)
		if measured := mustMeasuredResult(t, result); uint64(measured) > ceiling {
			t.Fatalf("bounded frame serialized bytes = %d, ceiling = %d", measured, ceiling)
		}
		if want == nil {
			assertStructuredContentAbsent(t, result)
		}
	}
	makeResult := func() *mcp.CallToolResult {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: reference,
		}
	}

	t.Run("preview_preserves_reference", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 8192)
		preview := deliverBoundedResult(store, makeResult(), owner, resolve, "", errorAttribution{}, contract)
		metadata := assertPagingKeys(t, preview, "paging_required", "handle", "total_bytes", "is_error")
		if metadata["paging_required"] != true || metadata["is_error"] != false {
			t.Fatalf("preview paging envelope = %#v", metadata)
		}
		assertFrame(t, preview, reference, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error")
	})

	t.Run("terminal_preserves_reference", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 8192)
		store.bounds.MaxRetainedResultBytes = 1
		terminal := deliverBoundedResult(store, makeResult(), owner, resolve, "", errorAttribution{}, contract)
		metadata := assertPagingKeys(t, terminal, "retention", "execution_state", "total_bytes", "is_error")
		if metadata["execution_state"] != "executed" {
			t.Fatalf("terminal paging envelope = %#v", metadata)
		}
		assertFrame(t, terminal, reference, bounds.PreviewCeilingBytes, "retention", "execution_state", "total_bytes", "is_error")
	})

	t.Run("duplicate_preserves_reference", func(t *testing.T) {
		store, _, _, bounds := newSchemaDeliveryOracle(t, 8192)
		owner := resultNamespace{sessionID: "schema-session", epoch: "1"}
		resolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, requested == owner }
		original := makeResult()
		identity := deliveryIdentityFor(t, original)
		first := deliverBoundedResultWithIdentity(store, original, owner, resolve, "", identity, errorAttribution{}, contract)
		duplicate := deliverBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original), errorAttribution{}, contract)
		if _, ok := pagingMeta(first)["handle"]; !ok {
			t.Fatalf("first result did not retain a preview: %#v", pagingMeta(first))
		}
		metadata := assertPagingKeys(t, duplicate, "already_delivered", "paging_required", "handle", "total_bytes", "is_error")
		if metadata["already_delivered"] != true {
			t.Fatalf("duplicate paging envelope = %#v", metadata)
		}
		assertFrame(t, duplicate, reference, bounds.PreviewCeilingBytes, "already_delivered", "paging_required", "handle", "total_bytes", "is_error")
	})

	t.Run("duplicate_object_budget_boundaries", func(t *testing.T) {
		for _, size := range []int{8191, 8192, 8193} {
			t.Run(fmt.Sprint(size), func(t *testing.T) {
				store, _, _, bounds := newSchemaDeliveryOracle(t, 8192)
				owner := resultNamespace{sessionID: "boundary-session", epoch: "1"}
				resolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, requested == owner }
				original := resultAtSerializedSize(t, size, reference)
				identity := deliveryIdentityFor(t, original)
				first := deliverBoundedResultWithIdentity(store, original, owner, resolve, "", identity, errorAttribution{}, contract)
				if size <= 8192 && first != original {
					t.Fatalf("%d-byte result did not pass through on first delivery", size)
				}
				duplicate := deliverBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original), errorAttribution{}, contract)
				assertFrame(t, duplicate, reference, bounds.PreviewCeilingBytes, "already_delivered", "paging_required", "handle", "total_bytes", "is_error")
			})
		}
	})

	t.Run("built_in_payload_is_not_rewritten", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 8192)
		outer := map[string]any{
			"server":     "fixture-server",
			"tool_name":  "call_tool",
			"request_id": "request-1",
			"upstream_result": map[string]any{
				"structuredContent": reference,
			},
		}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: outer,
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, emptyContract())
		assertFrame(t, preview, outer, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error")
	})

	t.Run("applied_projection_omits_mutated_object", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 32768)
		items := []any{map[string]any{"Id": "ep-1", "Name": strings.Repeat("n", 9000), "Type": 1, "Hidden": true}}
		listJSON, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(listJSON)}},
			StructuredContent: map[string]any{"result": string(listJSON)},
		}
		decision := applyDirectProjection(original, "portainer", "EndpointList", json.RawMessage(`{}`), projectionTestBudget)
		if !decision.Applied || !decision.Mutated {
			t.Fatalf("applied projection decision = %#v", decision)
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract, decision)
		assertFrame(t, preview, nil, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error", "projection")
		handle := pagingMeta(preview)["handle"].(string)
		if entry := store.entries[handle]; entry == nil || entry.reference != nil {
			t.Fatalf("mutated projection reference was retained: %#v", entry)
		}
	})

	t.Run("not_mirrorable_extension_omits_mutated_object", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 32768)
		items := []any{map[string]any{"Id": "ep-1", "Name": strings.Repeat("n", 9000), "Type": 1}}
		listJSON, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(listJSON)}},
			StructuredContent: map[string]any{"result": "not-the-content"},
		}
		decision := applyDirectProjection(original, "portainer", "EndpointList", json.RawMessage(`{}`), projectionTestBudget)
		if decision.Applied || decision.Reason != projectionReasonStructuredContentNotMirrorable || !decision.Mutated {
			t.Fatalf("non-mirrorable projection decision = %#v", decision)
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract, decision)
		assertFrame(t, preview, nil, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error", "projection")
		handle := pagingMeta(preview)["handle"].(string)
		if entry := store.entries[handle]; entry == nil || entry.reference != nil {
			t.Fatalf("mutated projection reference was retained: %#v", entry)
		}
	})

	t.Run("applied_collision_preserves_reference", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 32768)
		items := []any{map[string]any{"Id": "ep-1", "Name": strings.Repeat("n", 9000), "Type": 1}}
		listJSON, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		forged := map[string]any{"applied": true, "entry": "upstream"}
		pristine := map[string]any{"result": string(listJSON), directProjectionMember: forged}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(listJSON)}},
			StructuredContent: pristine,
		}
		decision := applyDirectProjection(original, "portainer", "EndpointList", json.RawMessage(`{}`), projectionTestBudget)
		if decision.Reason != projectionReasonDisclosureKeyCollision || decision.Mutated || !reflect.DeepEqual(original.StructuredContent, pristine) {
			t.Fatalf("applied collision changed reference: decision=%#v structured=%#v", decision, original.StructuredContent)
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract, decision)
		assertFrame(t, preview, pristine, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error", "projection")
	})

	t.Run("unapplied_collision_preserves_reference", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 8192)
		pristine := map[string]any{directProjectionMember: map[string]any{"applied": true}, "keep": "unchanged"}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: pristine,
		}
		decision := applyDirectProjection(original, "portainer", "EndpointList", json.RawMessage(`{}`), projectionTestBudget)
		if decision.Applied || decision.Mutated || !reflect.DeepEqual(original.StructuredContent, pristine) {
			t.Fatalf("unapplied collision changed reference: decision=%#v structured=%#v", decision, original.StructuredContent)
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract, decision)
		assertFrame(t, preview, pristine, bounds.PreviewCeilingBytes, "paging_required", "handle", "total_bytes", "is_error", "projection")
	})
}
func TestDirectBoundaryFidelityUnchanged(t *testing.T) {
	store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 8192)
	contract := outputSchemaContract("fixture-server", "fixture-tool", json.RawMessage(`{"required":["relative_path","content"]}`))
	reference := map[string]any{"relative_path": "./fixture", "content": "exact boundary"}

	atCeiling := resultAtSerializedSize(t, int(bounds.DeliveryCeilingBytes), reference)
	want := mustJSONResult(t, atCeiling)
	passed := deliverBoundedResult(store, atCeiling, owner, resolve, "", errorAttribution{}, contract)
	if passed != atCeiling || passed.Meta != nil || !bytes.Equal(mustJSONResult(t, passed), want) {
		t.Fatal("exact-ceiling direct result did not pass through byte-identically")
	}

	overCeiling := resultAtSerializedSize(t, int(bounds.DeliveryCeilingBytes)+1, reference)
	bounded := deliverBoundedResult(store, overCeiling, owner, resolve, "", errorAttribution{}, contract)
	if bounded == overCeiling {
		t.Fatal("result one byte above the delivery ceiling passed through")
	}
	assertPagingKeys(t, bounded, "paging_required", "handle", "total_bytes", "is_error")
	if !reflect.DeepEqual(bounded.StructuredContent, reference) || uint64(mustMeasuredResult(t, bounded)) > bounds.PreviewCeilingBytes {
		t.Fatalf("bounded direct result = %#v", bounded)
	}
}

func TestBoundedPreviewDeliversUpstreamStructured(t *testing.T) {
	contract := outputSchemaContract("fixture-server", "fixture-tool", json.RawMessage(`{"required":["relative_path","content"]}`))
	t.Run("reference_fits_preview", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 512)
		reference := map[string]any{"relative_path": "./fixture", "content": strings.Repeat("c", 32)}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: reference,
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract)
		if !reflect.DeepEqual(preview.StructuredContent, reference) || preview.StructuredContent.(map[string]any)["relative_path"] == nil || preview.StructuredContent.(map[string]any)["content"] == nil {
			t.Fatalf("preview structuredContent = %#v, want required upstream properties %#v", preview.StructuredContent, reference)
		}
		assertPagingKeys(t, preview, "paging_required", "handle", "total_bytes", "is_error")
		if uint64(mustMeasuredResult(t, preview)) > bounds.PreviewCeilingBytes {
			t.Fatalf("preview exceeds ceiling: %d > %d", mustMeasuredResult(t, preview), bounds.PreviewCeilingBytes)
		}
	})

	t.Run("reference_too_large_is_wire_omitted", func(t *testing.T) {
		store, owner, resolve, bounds := newSchemaDeliveryOracle(t, 512)
		reference := map[string]any{"relative_path": "./fixture", "content": strings.Repeat("c", 2048)}
		original := &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: reference,
		}
		preview := deliverBoundedResult(store, original, owner, resolve, "", errorAttribution{}, contract)
		if preview.StructuredContent != nil {
			t.Fatalf("oversized upstream object was delivered: %#v", preview.StructuredContent)
		}
		assertPagingKeys(t, preview, "paging_required", "handle", "total_bytes", "is_error")
		assertStructuredContentAbsent(t, preview)
		if uint64(mustMeasuredResult(t, preview)) > bounds.PreviewCeilingBytes {
			t.Fatalf("omitted preview exceeds ceiling: %d > %d", mustMeasuredResult(t, preview), bounds.PreviewCeilingBytes)
		}
	})
}

func TestPagesConcatenateToOriginal(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("page-data-", 500), false, "")
	encoded, err := measureResult(original)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) != encoded {
		t.Fatalf("fixture marshal length=%d, measured=%d", len(payload), encoded)
	}
	preview := deliverBuiltinBoundedResult(store, original, owner, resolve, "")
	metadata := pagingMeta(preview)
	handle := metadata["handle"].(string)
	entry := store.lookup(handle, owner, resolve, 1).entry
	if entry == nil {
		t.Fatal("retained entry missing")
	}
	var joined strings.Builder
	for page := 1; ; page++ {
		result := renderResultPage(entry, page)
		joined.WriteString(result.Content[0].(*mcp.TextContent).Text)
		pageMetadata := pagingMeta(result)
		if pageMetadata["page"] != page {
			t.Fatalf("page metadata = %#v", pageMetadata)
		}
		if pageMetadata["remaining_pages"] == 0 {
			break
		}
	}
	if joined.String() != string(payload) {
		t.Fatal("concatenated pages differ from the original serialized result")
	}
}

func TestExecutionFactsPreserved(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("x", 4000), true, "upstream-code")
	preview := deliverBuiltinBoundedResult(store, original, owner, resolve, "upstream-code")
	if !preview.IsError || pagingMeta(preview)["is_error"] != true || pagingMeta(preview)["upstream_code"] != "upstream-code" {
		t.Fatalf("preview execution facts = %#v / isError=%v", pagingMeta(preview), preview.IsError)
	}
	entry := store.lookup(pagingMeta(preview)["handle"].(string), owner, resolve, 1).entry
	page := renderResultPage(entry, 1)
	if !page.IsError || pagingMeta(page)["is_error"] != true || pagingMeta(page)["upstream_code"] != "upstream-code" {
		t.Fatalf("page execution facts = %#v / isError=%v", pagingMeta(page), page.IsError)
	}
	store.bounds.MaxRetainedResultBytes = 1
	terminal := deliverBuiltinBoundedResult(store, original, owner, resolve, "upstream-code")
	if !terminal.IsError || pagingMeta(terminal)["is_error"] != true || pagingMeta(terminal)["upstream_code"] != "upstream-code" {
		t.Fatalf("terminal execution facts = %#v / isError=%v", pagingMeta(terminal), terminal.IsError)
	}
}

func TestUpstreamCodePinned(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("z", 3000), true, "")
	preview := deliverBuiltinBoundedResult(store, original, owner, resolve, strings.Repeat("x", 80))
	metadata := pagingMeta(preview)
	if metadata["upstream_code"] != "xxxxxxxxxxxxx[truncated]" {
		t.Fatalf("pinned upstream code = %#v", metadata["upstream_code"])
	}
	entry := store.lookup(metadata["handle"].(string), owner, resolve, 1).entry
	before := renderResultPage(entry, 1)
	store.bounds.MaxUpstreamCodeBytes = 1000
	store.bounds.DeliveryCeilingBytes = 10000
	store.bounds.PreviewCeilingBytes = 5000
	after := renderResultPage(entry, 1)
	if !equalCallToolResults(before, after) {
		t.Fatal("page changed after retention ceilings or upstream-code limit changed")
	}
}

func TestTerminalPreviewsBounded(t *testing.T) {
	causes := []struct {
		name string
		set  func(*resultStore)
		want string
	}{
		{name: "entry cap", set: func(store *resultStore) { store.bounds.MaxRetainedResultBytes = 1 }, want: "result_capacity_exceeded"},
		{name: "aggregate cap", set: func(store *resultStore) { store.bounds.MaxBytesAggregate = 1 }, want: "result_aggregate_capacity_exceeded"},
		{name: "epoch unresolved", set: func(store *resultStore) { store.bounds.MaxRetainedResultBytes = 1 << 20 }, want: "result_epoch_unresolved"},
	}
	for _, tc := range causes {
		t.Run(tc.name, func(t *testing.T) {
			store, owner, resolve, bounds := newDeliveryOracle(t)
			tc.set(store)
			result := deliveryFixture(strings.Repeat("terminal", 300), true, "fact")
			if tc.want == "result_epoch_unresolved" {
				owner = resultNamespace{sessionID: "session"}
				resolve = func(requested resultNamespace) (resultNamespace, bool) { return requested, false }
			}
			terminal := deliverBuiltinBoundedResult(store, result, owner, resolve, "fact")
			metadata := pagingMeta(terminal)
			if metadata["retention"] != tc.want || metadata["execution_state"] != "executed" || metadata["handle"] != nil || !terminal.IsError {
				t.Fatalf("terminal = %#v / isError=%v, want %s", metadata, terminal.IsError, tc.want)
			}
			measured, err := measureResult(terminal)
			if err != nil || uint64(measured) > bounds.PreviewCeilingBytes {
				t.Fatalf("terminal serialized bytes=%d err=%v ceiling=%d", measured, err, bounds.PreviewCeilingBytes)
			}
			if terminal.Content[0].(*mcp.TextContent).Text == "" {
				t.Fatal("terminal content is empty")
			}
		})
	}
}

func TestAggregateAdmissionHard(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	store.bounds.MaxBytesAggregate = 1500
	first := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("1", 500), false, ""), owner, resolve, "")
	if pagingMeta(first)["handle"] == nil {
		t.Fatalf("first result unexpectedly refused: %#v", pagingMeta(first))
	}
	second := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("2", 1000), true, "code"), owner, resolve, "code")
	if pagingMeta(second)["retention"] != "result_aggregate_capacity_exceeded" || pagingMeta(second)["handle"] != nil {
		t.Fatalf("aggregate refusal = %#v", pagingMeta(second))
	}
	if !second.IsError || pagingMeta(second)["is_error"] != true || pagingMeta(second)["upstream_code"] != "code" {
		t.Fatalf("aggregate refusal lost execution facts: %#v", pagingMeta(second))
	}
}

func TestPageRuneAlignment(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	fixture := strings.Repeat("界", 1000)
	preview := deliverBuiltinBoundedResult(store, deliveryFixture(fixture, false, ""), owner, resolve, "")
	entry := store.lookup(pagingMeta(preview)["handle"].(string), owner, resolve, 1).entry
	var joined strings.Builder
	for page := 1; ; page++ {
		result := renderResultPage(entry, page)
		text := result.Content[0].(*mcp.TextContent).Text
		if !utf8.ValidString(text) {
			t.Fatalf("page %d contains invalid UTF-8", page)
		}
		joined.WriteString(text)
		if pagingMeta(result)["remaining_pages"] == 0 {
			break
		}
	}
	if joined.Len() == 0 {
		t.Fatal("no page content returned")
	}
}

func TestEscapingHeavyPagesWithinCeiling(t *testing.T) {
	store, owner, resolve, bounds := newDeliveryOracle(t)
	fixture := strings.Repeat("\\\"\n\t<>&", 500)
	preview := deliverBuiltinBoundedResult(store, deliveryFixture(fixture, false, ""), owner, resolve, "")
	entry := store.lookup(pagingMeta(preview)["handle"].(string), owner, resolve, 1).entry
	var joined strings.Builder
	for page := 1; ; page++ {
		result := renderResultPage(entry, page)
		measured, err := measureResult(result)
		if err != nil || uint64(measured) > bounds.DeliveryCeilingBytes {
			t.Fatalf("page %d serialized bytes=%d err=%v ceiling=%d", page, measured, err, bounds.DeliveryCeilingBytes)
		}
		joined.WriteString(result.Content[0].(*mcp.TextContent).Text)
		if pagingMeta(result)["remaining_pages"] == 0 {
			break
		}
	}
	payload, _ := json.Marshal(deliveryFixture(fixture, false, ""))
	if joined.String() != string(payload) {
		t.Fatal("escaping-heavy pages do not reconstruct the serialized result")
	}
}

func TestCeilingPlusOneBoundary(t *testing.T) {
	store, owner, resolve, bounds := newDeliveryOracle(t)
	result := deliveryFixture(strings.Repeat("x", 3000), false, "")
	store.bounds.DeliveryCeilingBytes = 1
	store.bounds.MaxRetainedResultBytes = uint64(mustMeasuredResult(t, result)) + 1
	store.bounds.MaxBytesPerNamespace = store.bounds.MaxRetainedResultBytes
	store.bounds.MaxBytesAggregate = store.bounds.MaxRetainedResultBytes + resultRecordCharge
	paged := deliverBuiltinBoundedResult(store, result, owner, resolve, "")
	if pagingMeta(paged)["handle"] == nil {
		t.Fatalf("result one byte above the delivery ceiling did not page: %#v", pagingMeta(paged))
	}
	if bounds.DeliveryCeilingBytes == 0 {
		t.Fatal("invalid test ceiling")
	}
}

func TestPreviewRuneStraddle(t *testing.T) {
	store, owner, resolve, bounds := newDeliveryOracle(t)
	result := deliveryFixture(strings.Repeat("\\", 1000), false, "")
	preview := deliverBuiltinBoundedResult(store, result, owner, resolve, "")
	text := preview.Content[0].(*mcp.TextContent).Text
	if text == "" || !utf8.ValidString(text) {
		t.Fatalf("rune-straddling preview = %q", text)
	}
	measured, err := measureResult(preview)
	if err != nil || uint64(measured) > bounds.PreviewCeilingBytes {
		t.Fatalf("preview bytes=%d err=%v ceiling=%d", measured, err, bounds.PreviewCeilingBytes)
	}
}

func TestCeilingsPinnedAcrossReload(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	result := deliveryFixture(strings.Repeat("reload", 400), false, "")
	preview := deliverBuiltinBoundedResult(store, result, owner, resolve, "")
	entry := store.lookup(pagingMeta(preview)["handle"].(string), owner, resolve, 1).entry
	before := renderResultPage(entry, 1)
	store.bounds.DeliveryCeilingBytes /= 2
	store.bounds.PreviewCeilingBytes /= 2
	store.bounds.MaxUpstreamCodeBytes /= 2
	after := renderResultPage(entry, 1)
	if !equalCallToolResults(before, after) {
		t.Fatal("retained page changed after delivery ceilings were reloaded")
	}
}

func TestRetrievalEvictionAtomicity(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	result := deliveryFixture(strings.Repeat("race", 500), false, "")
	preview := deliverBuiltinBoundedResult(store, result, owner, resolve, "")
	handle := pagingMeta(preview)["handle"].(string)
	entry := store.lookup(handle, owner, resolve, 1).entry
	if entry == nil {
		t.Fatal("entry missing before page retrieval")
	}
	page := renderResultPage(entry, 1)
	if page == nil || len(page.Content) != 1 {
		t.Fatal("retrieval returned a partial page")
	}
	store.retire(owner)
	if lookup := store.lookup(handle, owner, resolve, 1); lookup.code != "invalid_handle" {
		t.Fatalf("retired lookup code=%q, want invalid_handle", lookup.code)
	}
}

func TestEpochUnresolvedNoHandle(t *testing.T) {
	store, _, _, _ := newDeliveryOracle(t)
	owner := resultNamespace{sessionID: "session-1"}
	resolve := func(resultNamespace) (resultNamespace, bool) { return resultNamespace{}, false }
	terminal := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("x", 3000), false, ""), owner, resolve, "")
	if got := pagingMeta(terminal)["retention"]; got != "result_epoch_unresolved" {
		t.Fatalf("retention=%v, want result_epoch_unresolved", got)
	}
	if pagingMeta(terminal)["handle"] != nil || store.stats().entries != 0 {
		t.Fatal("unresolved epoch issued or retained a handle")
	}
}

func TestTerminalFieldSemantics(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	store.bounds.MaxRetainedResultBytes = 1
	result := deliveryFixture(strings.Repeat("terminal", 300), true, "code")
	terminal := deliverBuiltinBoundedResult(store, result, owner, resolve, "code")
	metadata := pagingMeta(terminal)
	if len(metadata) != 5 || metadata["retention"] != "result_capacity_exceeded" || metadata["execution_state"] != "executed" || metadata["total_bytes"] == nil || metadata["is_error"] != true || metadata["upstream_code"] != "code" {
		t.Fatalf("terminal fields=%#v", metadata)
	}
	if len(terminal.Content) != 1 || terminal.Content[0].(*mcp.TextContent).Text == "" {
		t.Fatal("terminal content missing")
	}
}

func TestExecutionStateRegistry(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	codes := []string{"result_capacity_exceeded", "result_aggregate_capacity_exceeded", "result_namespace_retired", "result_entropy_unavailable", "result_epoch_unresolved"}
	for _, code := range codes {
		result := terminalResult("sample", false, 2000, code, "", nil)
		if got := pagingMeta(result)["execution_state"]; got != "executed" {
			t.Fatalf("terminal %s execution_state=%v", code, got)
		}
	}
	if result := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("x", 3000), false, ""), owner, resolve, ""); pagingMeta(result)["handle"] == nil {
		t.Fatal("fixture did not exercise retained-result path")
	}
}

func TestInboundRetirementHooks(t *testing.T) {
	for _, trigger := range []string{"idle-reap", "missing-session", "delete"} {
		t.Run(trigger, func(t *testing.T) {
			now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
			bounds := resultStoreBounds()
			bounds.DeliveryCeilingBytes = 512
			bounds.PreviewCeilingBytes = 324
			bounds.MaxRetainedResultBytes = 1 << 20
			bounds.MaxBytesPerNamespace = 1 << 20
			bounds.MaxBytesAggregate = 1 << 20
			bounds.MaxEntriesPerNamespace = 16
			bounds.HandleTTL = time.Hour
			bounds.TombstoneTTL = 15 * time.Minute
			store := newResultStore(bounds, observe.NewLogger(nil, nil), observe.NewMetrics(nil), func() time.Time { return now }, nil)
			surface := &ToolSurface{runtime: NewRuntime(), results: store}
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if trigger == "missing-session" && r.Method == http.MethodGet {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("session not found"))
					return
				}
				w.WriteHeader(http.StatusOK)
			})
			inbound := testInbound(inner, InboundOptions{
				ToolSurface: surface,
				Now:         func() time.Time { return now },
				SessionIdle: time.Minute,
			})

			owner, resolve := enrollInboundRetirementOwner(t, inbound, surface, "client-live")
			original := deliveryFixture(strings.Repeat("x", 3000), false, "")
			payload, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			preview := deliverBuiltinBoundedResult(store, original, owner, resolve, "")
			handle, ok := pagingMeta(preview)["handle"].(string)
			if !ok || handle == "" {
				t.Fatal("fixture did not commit a live retained result")
			}
			before := store.stats()
			if before.entries != 1 || before.tombstones != 0 {
				t.Fatalf("before retirement = %#v, want one live entry", before)
			}

			fireInboundRetirementTrigger(t, trigger, inbound, "client-live", &now)
			after := store.stats()
			if after.entries != 0 || after.tombstones != 1 || after.markers != 0 {
				t.Fatalf("after retirement = %#v, want no entry and one tombstone", after)
			}
			if after.aggregateBytes > before.aggregateBytes || before.aggregateBytes-after.aggregateBytes != uint64(len(payload)) {
				t.Fatalf("retirement aggregate before=%d after=%d; want exact release of payload bytes %d and no increase", before.aggregateBytes, after.aggregateBytes, len(payload))
			}
			if got := store.lookup(handle, owner, resolve, 1).code; got != "invalid_handle" {
				t.Fatalf("retired handle lookup = %q, want invalid_handle", got)
			}
			assertRetiredInboundCommit(t, store, owner, resolve)

			emptyOwner, _ := enrollInboundRetirementOwner(t, inbound, surface, "client-empty")
			store.mu.Lock()
			emptyState := store.namespaces[emptyOwner]
			store.mu.Unlock()
			if emptyState != nil {
				t.Fatalf("empty namespace already has store state: %#v", emptyState)
			}
			beforeEmpty := store.stats()
			fireInboundRetirementTrigger(t, trigger, inbound, "client-empty", &now)
			afterEmpty := store.stats()
			if afterEmpty.entries != beforeEmpty.entries || afterEmpty.tombstones != beforeEmpty.tombstones ||
				afterEmpty.markers != beforeEmpty.markers || afterEmpty.aggregateBytes != beforeEmpty.aggregateBytes {
				t.Fatalf("zero-effect retirement changed store: before=%#v after=%#v", beforeEmpty, afterEmpty)
			}
			store.mu.Lock()
			emptyState = store.namespaces[emptyOwner]
			store.mu.Unlock()
			if emptyState != nil {
				t.Fatalf("zero-effect retirement persisted namespace state: %#v", emptyState)
			}

			now = now.Add(bounds.TombstoneTTL)
			store.sweep()
			cleared := store.stats()
			if cleared.tombstones != 0 || cleared.aggregateBytes != after.aggregateBytes-resultRecordCharge {
				t.Fatalf("tombstone clearing state = %#v; after retirement = %#v", cleared, after)
			}
			assertRetiredInboundCommit(t, store, owner, resolve)
		})
	}
}

func enrollInboundRetirementOwner(t *testing.T, inbound *InboundHandler, surface *ToolSurface, clientSessionID string) (resultNamespace, resultOwnerResolver) {
	t.Helper()
	response := serve(inbound, requestFor(http.MethodPost, clientSessionID, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	if response.Code != http.StatusOK {
		t.Fatalf("session enrollment status = %d, want %d", response.Code, http.StatusOK)
	}
	inbound.mu.Lock()
	record, exists := inbound.sessions[clientSessionID]
	sdkSessionID := inbound.sdkSessions[clientSessionID]
	inbound.mu.Unlock()
	if !exists || record.epoch == 0 || sdkSessionID == "" || sdkSessionID == clientSessionID {
		t.Fatalf("enrolled session exists=%t epoch=%d SDK session=%q; want a mapped, nonzero-epoch owner", exists, record.epoch, sdkSessionID)
	}

	epoch := strconv.FormatUint(record.epoch, 10)
	headers := make(http.Header)
	headers.Set(sessionIDHeader, sdkSessionID)
	headers.Set(exposureEpochHeaderName, epoch)
	request := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: headers}}
	owner, resolve := surface.resultOwner(request, true)
	if want := (resultNamespace{sessionID: sdkSessionID, epoch: epoch}); owner != want {
		t.Fatalf("result owner = %#v, want %#v", owner, want)
	}
	return owner, resolve
}

func fireInboundRetirementTrigger(t *testing.T, trigger string, inbound *InboundHandler, clientSessionID string, now *time.Time) {
	t.Helper()
	switch trigger {
	case "idle-reap":
		*now = now.Add(2 * time.Minute)
		_ = serve(inbound, requestFor(http.MethodGet, clientSessionID, ""))
	case "missing-session":
		_ = serve(inbound, requestFor(http.MethodGet, clientSessionID, ""))
	case "delete":
		_ = serve(inbound, requestFor(http.MethodDelete, clientSessionID, ""))
	default:
		t.Fatalf("unknown retirement trigger %q", trigger)
	}
}

func assertRetiredInboundCommit(t *testing.T, store *resultStore, owner resultNamespace, resolve resultOwnerResolver) {
	t.Helper()
	before := store.stats()
	terminal := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("late", 1000), false, ""), owner, resolve, "")
	metadata := pagingMeta(terminal)
	if metadata["retention"] != "result_namespace_retired" || metadata["handle"] != nil {
		t.Fatalf("late commit metadata = %#v, want retired terminal without handle", metadata)
	}
	if after := store.stats(); after != before {
		t.Fatalf("late retired commit changed store: before=%#v after=%#v", before, after)
	}
}

func mustMeasuredResult(t *testing.T, result *mcp.CallToolResult) int {
	t.Helper()
	measured, err := measureResult(result)
	if err != nil {
		t.Fatal(err)
	}
	return measured
}
func TestSmallResultPassThroughByteIdentical(t *testing.T) {
	fixtures := []struct {
		surface string
		golden  string
		length  int
	}{
		{
			surface: "call_tool",
			golden:  `{"content":[{"type":"text","text":"call_tool"}],"structuredContent":{"surface":"call_tool"}}`,
			length:  92,
		},
		{
			surface: "direct_invocation",
			golden:  `{"content":[{"type":"text","text":"direct"}],"structuredContent":{"surface":"direct_invocation"}}`,
			length:  97,
		},
		{
			surface: "search_tools",
			golden:  `{"content":[{"type":"text","text":"{\"source\":\"search_tools\"}"}],"structuredContent":{"surface":"search_tools"}}`,
			length:  115,
		},
		{
			surface: "describe_tool",
			golden:  `{"content":[{"type":"text","text":"{\"source\":\"describe_tool\"}"}],"structuredContent":{"surface":"describe_tool"}}`,
			length:  117,
		},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.surface, func(t *testing.T) {
			if len(fixture.golden) != fixture.length {
				t.Fatalf("literal golden length = %d, want %d", len(fixture.golden), fixture.length)
			}
			store, owner, resolve, bounds := newDeliveryOracle(t)
			bounds.DeliveryCeilingBytes = 8192
			store.bounds = bounds
			var original mcp.CallToolResult
			if err := json.Unmarshal([]byte(fixture.golden), &original); err != nil {
				t.Fatalf("decode literal result: %v", err)
			}
			delivered := deliverBuiltinBoundedResult(store, &original, owner, resolve, "")
			if delivered != &original {
				t.Fatal("small result was not passed through unchanged")
			}
			encoded, err := json.Marshal(delivered)
			if err != nil {
				t.Fatalf("marshal delivered small result: %v", err)
			}
			if string(encoded) != fixture.golden {
				t.Fatalf("small result bytes changed:\n got %s\nwant %s", encoded, fixture.golden)
			}

			prefix := `{"content":[{"type":"text","text":"`
			suffix := fmt.Sprintf(`"}],"structuredContent":{"surface":%q}}`, fixture.surface)
			atCeilingGolden := prefix + strings.Repeat("x", 8192-len(prefix)-len(suffix)) + suffix
			if len(atCeilingGolden) != 8192 {
				t.Fatalf("exact-ceiling literal length = %d, want 8192", len(atCeilingGolden))
			}
			var atCeiling mcp.CallToolResult
			if err := json.Unmarshal([]byte(atCeilingGolden), &atCeiling); err != nil {
				t.Fatalf("decode exact-ceiling result: %v", err)
			}
			atCeilingDelivered := deliverBuiltinBoundedResult(store, &atCeiling, owner, resolve, "")
			if atCeilingDelivered != &atCeiling {
				t.Fatal("exact-ceiling result was not passed through unchanged")
			}
			encoded, err = json.Marshal(atCeilingDelivered)
			if err != nil {
				t.Fatalf("marshal exact-ceiling result: %v", err)
			}
			if string(encoded) != atCeilingGolden {
				t.Fatal("exact-ceiling result bytes changed")
			}
		})
	}
}

func TestLogLabelProducers(t *testing.T) {
	for _, surfaceName := range []string{"call_tool", "direct_invocation", "search_tools", "describe_tool"} {
		t.Run(surfaceName, func(t *testing.T) {
			var logs bytes.Buffer
			logger := observe.NewLogger(&logs, &logs)
			logPagingEvent(logger, "info", "result_paged", "call_tool", "success", nil)
			logPagingEvent(logger, "info", "result_page_served", "retrieve_result", "success", nil)

			labels := map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
				var record struct {
					Event     string `json:"event"`
					Operation string `json:"operation"`
				}
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatalf("decode paging label record %q: %v", line, err)
				}
				labels[record.Event] = record.Operation
			}
			if labels["result_paged"] != "call_tool" {
				t.Fatalf("paging label = (%q,result_paged), want (call_tool,result_paged)", labels["result_paged"])
			}
			if labels["result_page_served"] != "retrieve_result" {
				t.Fatalf("retrieval label = (%q,result_page_served), want (retrieve_result,result_page_served)", labels["result_page_served"])
			}
		})
	}
}

func TestPagingMetricsDeltas(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	observe.BindLogOperationViolationCounter(metrics.RecordLogOperationViolation)
	defer observe.BindLogOperationViolationCounter(nil)

	counterSeries := []string{
		"bridge_results_paged_total",
		"bridge_result_pages_served_total",
		`bridge_retention_rejections_total{retention="result_capacity_exceeded"}`,
		`bridge_retention_rejections_total{retention="result_aggregate_capacity_exceeded"}`,
		`bridge_retention_rejections_total{retention="result_namespace_retired"}`,
		`bridge_retention_rejections_total{retention="result_entropy_unavailable"}`,
		`bridge_retention_rejections_total{retention="result_epoch_unresolved"}`,
		"bridge_retention_evictions_total",
		"bridge_log_operation_violations_total",
	}
	scrape := func() map[string]float64 {
		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("metrics scrape status = %d, want %d", recorder.Code, http.StatusOK)
		}
		values := make(map[string]float64, len(counterSeries))
		for _, series := range counterSeries {
			values[series] = 0
		}
		for _, line := range strings.Split(recorder.Body.String(), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			if _, tracked := values[fields[0]]; !tracked {
				continue
			}
			value, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				t.Fatalf("parse counter sample %q: %v", line, err)
			}
			values[fields[0]] = value
		}
		return values
	}
	assertDeltas := func(before, after map[string]float64, expected map[string]float64) {
		t.Helper()
		for _, series := range counterSeries {
			want := before[series] + expected[series]
			if got := after[series]; got != want {
				t.Errorf("counter %s = %v after delta, want %v", series, got, want)
			}
		}
	}

	store, owner, resolve, _ := newDeliveryOracle(t)
	store.metrics = metrics
	before := scrape()
	preview := deliverBuiltinBoundedResult(store, deliveryFixture(strings.Repeat("page", 300), false, ""), owner, resolve, "")
	handle, ok := pagingMeta(preview)["handle"].(string)
	if !ok || handle == "" {
		t.Fatalf("over-ceiling delivery did not issue a handle: %#v", pagingMeta(preview))
	}
	after := scrape()
	assertDeltas(before, after, map[string]float64{"bridge_results_paged_total": 1})

	surface := &ToolSurface{results: store, cfg: ToolSurfaceConfig{Metrics: metrics}}
	before = scrape()
	page := retrieveForOracle(t, surface, `{"handle":"`+handle+`","page":1}`)
	if page.IsError || pagingMeta(page)["page"] != 1 {
		t.Fatalf("page retrieval = %#v, want successful page 1", page)
	}
	after = scrape()
	assertDeltas(before, after, map[string]float64{"bridge_result_pages_served_total": 1})

	refusalStore, refusalOwner, refusalResolve, refusalBounds := newDeliveryOracle(t)
	refusalStore.metrics = metrics
	refusalBounds.MaxRetainedResultBytes = 1
	refusalStore.bounds = refusalBounds
	before = scrape()
	terminal := deliverBuiltinBoundedResult(refusalStore, deliveryFixture(strings.Repeat("refusal", 300), true, "code"), refusalOwner, refusalResolve, "code")
	if pagingMeta(terminal)["retention"] != "result_capacity_exceeded" {
		t.Fatalf("retention terminal = %#v, want result_capacity_exceeded", pagingMeta(terminal))
	}
	after = scrape()
	assertDeltas(before, after, map[string]float64{`bridge_retention_rejections_total{retention="result_capacity_exceeded"}`: 1})

	evictionStore, evictionOwner, evictionResolve, evictionBounds := newDeliveryOracle(t)
	evictionStore.metrics = metrics
	evictionBounds.MaxEntriesPerNamespace = 1
	evictionStore.bounds = evictionBounds
	before = scrape()
	first := deliverBuiltinBoundedResult(evictionStore, deliveryFixture(strings.Repeat("first", 150), false, ""), evictionOwner, evictionResolve, "")
	if pagingMeta(first)["handle"] == nil {
		t.Fatalf("first FIFO fixture was not retained: %#v", pagingMeta(first))
	}
	after = scrape()
	assertDeltas(before, after, map[string]float64{"bridge_results_paged_total": 1})
	before = scrape()
	second := deliverBuiltinBoundedResult(evictionStore, deliveryFixture(strings.Repeat("second", 150), false, ""), evictionOwner, evictionResolve, "")
	if pagingMeta(second)["handle"] == nil {
		t.Fatalf("second FIFO fixture was not retained: %#v", pagingMeta(second))
	}
	after = scrape()
	assertDeltas(before, after, map[string]float64{
		"bridge_results_paged_total":       1,
		"bridge_retention_evictions_total": 1,
	})

	logger := observe.NewLogger(io.Discard, io.Discard)
	logBefore := scrape()
	logger.Log(observe.Entry{Level: "info", Event: "result_paged", Operation: "unlisted_operation", Outcome: "success"})
	after = scrape()
	assertDeltas(logBefore, after, map[string]float64{"bridge_log_operation_violations_total": 1})

	before = scrape()
	if err := observe.WriteJSONLine(io.Discard, observe.NewEnvelope("info", "result_paged", "ignored", "unlisted_operation", "success")); err != nil {
		t.Fatalf("write rejected log record: %v", err)
	}
	after = scrape()
	assertDeltas(before, after, map[string]float64{"bridge_log_operation_violations_total": 1})
	assertDeltas(logBefore, after, map[string]float64{"bridge_log_operation_violations_total": 2})

	before = scrape()
	logger.Log(observe.Entry{Level: "info", Event: "result_paged", Operation: "call_tool", Outcome: "success"})
	after = scrape()
	assertDeltas(before, after, map[string]float64{})
}

func TestReuseMetricsAndLogEvent(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	var logs bytes.Buffer
	logger := observe.NewLogger(&logs, &logs)
	store, owner, resolve, _ := newSessionDeliveryOracle(t)
	store.metrics = metrics
	store.logger = logger

	counterSeries := []string{
		`bridge_result_reuse_total{outcome="hit"}`,
		`bridge_result_reuse_total{outcome="miss"}`,
		"bridge_small_results_retained_total",
	}
	scrape := func() map[string]float64 {
		t.Helper()
		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("metrics scrape status = %d, want %d", recorder.Code, http.StatusOK)
		}
		values := make(map[string]float64, len(counterSeries))
		for _, series := range counterSeries {
			values[series] = 0
		}
		for _, line := range strings.Split(recorder.Body.String(), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			if _, tracked := values[fields[0]]; !tracked {
				continue
			}
			value, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				t.Fatalf("parse counter sample %q: %v", line, err)
			}
			values[fields[0]] = value
		}
		return values
	}
	assertDeltas := func(before, after map[string]float64, expected map[string]float64) {
		t.Helper()
		for _, series := range counterSeries {
			if got, want := after[series], before[series]+expected[series]; got != want {
				t.Errorf("counter %s = %v after delta, want %v", series, got, want)
			}
		}
	}
	if metrics.RecordResultReuse("unbounded-outcome") {
		t.Fatal("unregistered reuse outcome was accepted")
	}

	firstResult := deliveryFixture(strings.Repeat("retained-", 12), false, "")
	before := scrape()
	first := deliverBuiltinBoundedResultWithIdentity(store, firstResult, owner, resolve, "", deliveryIdentityFor(t, firstResult))
	if first != firstResult {
		t.Fatal("first under-ceiling delivery changed the result")
	}
	after := scrape()
	assertDeltas(before, after, map[string]float64{
		`bridge_result_reuse_total{outcome="miss"}`: 1,
		"bridge_small_results_retained_total":       1,
	})
	if logs.Len() != 0 {
		t.Fatalf("identity miss emitted a log record: %s", logs.String())
	}

	before = scrape()
	duplicate := deliverBuiltinBoundedResultWithIdentity(store, firstResult, owner, resolve, "", deliveryIdentityFor(t, firstResult))
	after = scrape()
	assertDeltas(before, after, map[string]float64{
		`bridge_result_reuse_total{outcome="hit"}`: 1,
	})
	entry := store.lookupIdentity(owner, resolve, deliveryIdentityFor(t, firstResult))
	if entry == nil {
		t.Fatal("retained identity entry disappeared")
	}
	assertDuplicateReference(t, duplicate, entry, "")

	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("reuse hit emitted %d log lines, want one: %q", len(lines), logs.String())
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatalf("decode reuse log record %q: %v", lines[0], err)
	}
	for field, want := range map[string]string{
		"level": "info", "event": "result_reused", "operation": "call_tool", "outcome": "success",
	} {
		var got string
		if err := json.Unmarshal(record[field], &got); err != nil || got != want {
			t.Errorf("reuse log field %q = %q, want %q (decode error %v)", field, got, want, err)
		}
	}
	allowedFields := map[string]struct{}{
		"schema_version": {}, "level": {}, "service": {}, "event": {}, "message": {},
		"operation": {}, "outcome": {}, "total_bytes": {},
	}
	for field := range record {
		if _, ok := allowedFields[field]; !ok {
			t.Errorf("reuse log exposed unexpected field %q", field)
		}
	}
	if len(record) != len(allowedFields) {
		t.Errorf("reuse log fields = %v, want fixed envelope plus only total_bytes", record)
	}
	var totalBytes int
	if err := json.Unmarshal(record["total_bytes"], &totalBytes); err != nil || totalBytes != len(entry.payload) {
		t.Errorf("reuse log total_bytes = %d, want %d (decode error %v)", totalBytes, len(entry.payload), err)
	}

	logs.Reset()
	missResult := deliveryFixture(strings.Repeat("other-result-", 8), false, "")
	before = scrape()
	deliverBuiltinBoundedResultWithIdentity(store, missResult, owner, resolve, "", deliveryIdentityFor(t, missResult))
	after = scrape()
	assertDeltas(before, after, map[string]float64{
		`bridge_result_reuse_total{outcome="miss"}`: 1,
		"bridge_small_results_retained_total":       1,
	})
	if logs.Len() != 0 {
		t.Fatalf("identity miss emitted a log record: %s", logs.String())
	}

	refusalStore, refusalOwner, refusalResolve, bounds := newSessionDeliveryOracle(t)
	bounds.MaxRetainedResultBytes = 1
	refusalStore.bounds = bounds
	refusalStore.metrics = metrics
	refusalStore.logger = logger
	refusedResult := deliveryFixture("small but not retainable", false, "")
	before = scrape()
	deliverBuiltinBoundedResultWithIdentity(refusalStore, refusedResult, refusalOwner, refusalResolve, "", deliveryIdentityFor(t, refusedResult))
	after = scrape()
	assertDeltas(before, after, map[string]float64{
		`bridge_result_reuse_total{outcome="miss"}`: 1,
	})
	if logs.Len() != 0 {
		t.Fatalf("refused identity miss emitted a log record: %s", logs.String())
	}
}

func newSessionDeliveryOracle(t *testing.T) (*resultStore, resultNamespace, resultOwnerResolver, config.RetainedResultBounds) {
	t.Helper()
	store, _, _, bounds := newDeliveryOracle(t)
	owner := resultNamespace{sessionID: "duplicate-session", epoch: "1"}
	resolve := func(requested resultNamespace) (resultNamespace, bool) {
		return requested, requested == owner
	}
	return store, owner, resolve, bounds
}

func deliveryIdentityFor(t *testing.T, result *mcp.CallToolResult) *resultInvocationIdentity {
	t.Helper()
	resultBytes, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal invocation result: %v", err)
	}
	return &resultInvocationIdentity{
		serverID:        "delivery-test-server",
		toolName:        "delivery-test-tool",
		catalogRevision: "delivery-test-revision",
		arguments:       []byte(`{"arg":1}`),
		result:          resultBytes,
	}
}

func duplicateText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) != 1 {
		t.Fatalf("duplicate content count = %d, want 1", len(result.Content))
	}
	content, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("duplicate content = %T, want text", result.Content[0])
	}
	return content.Text
}

func assertDuplicateReference(t *testing.T, result *mcp.CallToolResult, entry *resultEntry, upstreamCode string) {
	t.Helper()
	metadata := pagingMeta(result)
	expected := map[string]any{
		"already_delivered": true,
		"paging_required":   true,
		"handle":            entry.handle,
		"total_bytes":       uint64(len(entry.payload)),
		"is_error":          entry.isError,
	}
	if upstreamCode != "" {
		expected["upstream_code"] = upstreamCode
	}
	if !reflect.DeepEqual(metadata, expected) {
		t.Fatalf("duplicate metadata = %#v, want %#v", metadata, expected)
	}
	if result.IsError != entry.isError {
		t.Fatalf("duplicate IsError = %v, want %v", result.IsError, entry.isError)
	}
	text := duplicateText(t, result)
	if text == "" || !utf8.ValidString(text) || !strings.HasPrefix(string(entry.payload), text) {
		t.Fatalf("duplicate preview is not a non-empty UTF-8 payload prefix: %q", text)
	}
	if uint64(mustMeasuredResult(t, result)) > entry.previewCeilingBytes {
		t.Fatalf("duplicate envelope exceeds pinned preview ceiling: %d > %d", mustMeasuredResult(t, result), entry.previewCeilingBytes)
	}
	if len(text) < len(entry.payload) {
		nextRune, _ := utf8.DecodeRune(entry.payload[len(text):])
		extended := *result
		extended.Content = []mcp.Content{&mcp.TextContent{Text: text + string(nextRune)}}
		if uint64(mustMeasuredResult(t, &extended)) <= entry.previewCeilingBytes {
			t.Fatal("duplicate preview is not the longest rune-aligned prefix that fits")
		}
	}
}

func assertFullDeliveryWithoutReference(t *testing.T, got, original *mcp.CallToolResult) {
	t.Helper()
	if got != original || !equalCallToolResults(got, original) {
		t.Fatalf("refused under-ceiling delivery changed: got %#v, original %#v", got, original)
	}
	for _, key := range []string{"handle", "already_delivered", "paging_required", "retention", "execution_state", "total_bytes"} {
		if _, ok := structuredResult(got)[key]; ok {
			t.Fatalf("full refusal delivery contains %q: %#v", key, structuredResult(got))
		}
	}
}

func TestDuplicateReferenceDelivery(t *testing.T) {
	t.Run("under_ceiling", func(t *testing.T) {
		store, owner, resolve, _ := newSessionDeliveryOracle(t)
		original := deliveryFixture(strings.Repeat("under🙂-", 16), true, "under-code")
		originalBytes, err := json.Marshal(original)
		if err != nil {
			t.Fatal(err)
		}
		first := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "under-code", deliveryIdentityFor(t, original))
		firstBytes, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		if first != original || !bytes.Equal(firstBytes, originalBytes) {
			t.Fatal("identity-bearing first under-ceiling delivery was not byte-identical")
		}
		second := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "under-code", deliveryIdentityFor(t, original))
		identity := deliveryIdentityFor(t, original)
		entry := store.lookupIdentity(owner, resolve, identity)
		if entry == nil {
			t.Fatal("under-ceiling identity entry was not retained")
		}
		assertDuplicateReference(t, second, entry, "under-code")
	})

	t.Run("over_ceiling", func(t *testing.T) {
		store, owner, resolve, _ := newSessionDeliveryOracle(t)
		original := deliveryFixture(strings.Repeat("over🦋-", 180), false, "over-code")
		identity := deliveryIdentityFor(t, original)
		first := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "over-code", identity)
		firstHandle, ok := pagingMeta(first)["handle"].(string)
		if !ok || firstHandle == "" {
			t.Fatalf("first over-ceiling entry has no preview handle: %#v", pagingMeta(first))
		}
		second := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "over-code", deliveryIdentityFor(t, original))
		entry := store.entries[firstHandle]
		if entry == nil {
			t.Fatal("first over-ceiling entry was not retained")
		}
		assertDuplicateReference(t, second, entry, "over-code")
		if got := pagingMeta(second)["handle"]; got != firstHandle {
			t.Fatalf("duplicate handle = %v, want original preview handle %s", got, firstHandle)
		}
	})

	t.Run("floor_ceiling_omits_upstream_code", func(t *testing.T) {
		measurementStore, measurementOwner, measurementResolve, measurementBounds := newSessionDeliveryOracle(t)
		measurementBounds.MaxUpstreamCodeBytes = 64
		measurementStore.bounds = measurementBounds
		original := deliveryFixture(strings.Repeat("floor", 180), false, strings.Repeat("c", 40))
		measurementFirst := deliverBuiltinBoundedResultWithIdentity(measurementStore, original, measurementOwner, measurementResolve, strings.Repeat("c", 40), deliveryIdentityFor(t, original))
		measurementHandle, ok := pagingMeta(measurementFirst)["handle"].(string)
		if !ok || measurementHandle == "" {
			t.Fatalf("measurement delivery has no preview handle: %#v", pagingMeta(measurementFirst))
		}
		measurementEntry := measurementStore.entries[measurementHandle]
		if measurementEntry == nil {
			t.Fatal("measurement result was not retained")
		}
		withoutCodeEntry := *measurementEntry
		withoutCodeEntry.upstreamCode = ""
		withoutCodeEntry.previewCeilingBytes = ^uint64(0)
		zeroContentDuplicateWithoutCode := renderDuplicateReference(&withoutCodeEntry, errorAttribution{})
		zeroContentDuplicateWithoutCode.Content = []mcp.Content{&mcp.TextContent{}}
		m := uint64(mustMeasuredResult(t, zeroContentDuplicateWithoutCode))
		ceiling := m + 40
		t.Logf("measured zero-content duplicate envelope M=%d; selected preview ceiling C=%d", m, ceiling)

		store, owner, resolve, bounds := newSessionDeliveryOracle(t)
		bounds.PreviewCeilingBytes = ceiling
		bounds.MaxUpstreamCodeBytes = 64
		store.bounds = bounds
		first := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, strings.Repeat("c", 40), deliveryIdentityFor(t, original))
		handle := pagingMeta(first)["handle"].(string)
		entry := store.entries[handle]
		second := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, strings.Repeat("c", 40), deliveryIdentityFor(t, original))
		metadata := pagingMeta(second)
		if _, present := metadata["upstream_code"]; present {
			t.Fatalf("upstream_code was not degraded: %#v", metadata)
		}
		assertDuplicateReference(t, second, entry, "")
		withoutCode := *second
		withoutCode.Content = []mcp.Content{&mcp.TextContent{}}
		if uint64(mustMeasuredResult(t, &withoutCode)) > entry.previewCeilingBytes {
			t.Fatal("zero-content duplicate base without upstream_code does not fit")
		}
		withCodeMetadata := make(map[string]any, len(metadata)+1)
		for key, value := range metadata {
			withCodeMetadata[key] = value
		}
		withCodeMetadata["upstream_code"] = strings.Repeat("c", 40)
		withCode := *second
		withCode.Content = []mcp.Content{&mcp.TextContent{}}
		withCode.Meta = pagingMetaMap(withCodeMetadata)
		if uint64(mustMeasuredResult(t, &withCode)) <= entry.previewCeilingBytes {
			t.Fatal("upstream_code was omitted even though its zero-content envelope fit")
		}
	})
}

func TestDuplicateRetentionRefusalDeliversFull(t *testing.T) {
	t.Run("aggregate_capacity", func(t *testing.T) {
		store, owner, _, bounds := newSessionDeliveryOracle(t)
		foreign := resultNamespace{sessionID: "foreign-session", epoch: "1"}
		bounds.MaxBytesAggregate = 300
		store.bounds = bounds
		resolve := func(requested resultNamespace) (resultNamespace, bool) {
			return requested, requested == owner || requested == foreign
		}
		if commit := store.commit(foreign, resolve, []byte("foreign"), "", false, nil, emptyContract()); commit.handle == "" {
			t.Fatalf("foreign capacity fixture was not retained: %#v", commit)
		}
		original := deliveryFixture(strings.Repeat("full-result-", 8), false, "")
		identity := deliveryIdentityFor(t, original)
		for attempt := 0; attempt < 2; attempt++ {
			got := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original))
			assertFullDeliveryWithoutReference(t, got, original)
		}
		if store.lookupIdentity(owner, resolve, identity) != nil {
			t.Fatal("aggregate refusal recorded an identity without retention")
		}
	})

	t.Run("retired_namespace", func(t *testing.T) {
		store, owner, resolve, _ := newSessionDeliveryOracle(t)
		if commit := store.commit(owner, resolve, []byte("seed"), "", false, nil, emptyContract()); commit.handle == "" {
			t.Fatalf("retirement seed was not retained: %#v", commit)
		}
		store.retire(owner)
		original := deliveryFixture(strings.Repeat("retired-result-", 8), false, "")
		for attempt := 0; attempt < 2; attempt++ {
			got := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original))
			assertFullDeliveryWithoutReference(t, got, original)
		}
	})
}

func TestDuplicateUnderCeilingFirstDeliveryByteIdentical(t *testing.T) {
	original := deliveryFixture(strings.Repeat("identity-first-", 4), false, "")
	expected, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	plainStore, plainOwner, plainResolve, _ := newSessionDeliveryOracle(t)
	plain := deliverBuiltinBoundedResultWithIdentity(plainStore, original, plainOwner, plainResolve, "", nil)
	identityStore, identityOwner, identityResolve, _ := newSessionDeliveryOracle(t)
	identityBearing := deliverBuiltinBoundedResultWithIdentity(identityStore, original, identityOwner, identityResolve, "", deliveryIdentityFor(t, original))
	for name, result := range map[string]*mcp.CallToolResult{"plain": plain, "identity": identityBearing} {
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("marshal %s first delivery: %v", name, err)
		}
		if result != original || !bytes.Equal(encoded, expected) {
			t.Fatalf("%s first delivery changed the original envelope", name)
		}
	}
	if !bytes.Equal(mustJSONResult(t, plain), mustJSONResult(t, identityBearing)) {
		t.Fatal("identity-bearing first delivery differs from nil-identity delivery")
	}

	t.Run("epoch_unresolved", func(t *testing.T) {
		store, _, _, _ := newDeliveryOracle(t)
		owner := resultNamespace{sessionID: "unresolved-session"}
		resolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, requested == owner }
		got := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", nil)
		if got != original || !bytes.Equal(mustJSONResult(t, got), expected) || store.stats().entries != 0 {
			t.Fatal("epoch-unresolved first delivery was not unchanged and unretained")
		}
	})
}

func mustJSONResult(t *testing.T, result *mcp.CallToolResult) []byte {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal tool result: %v", err)
	}
	return encoded
}

func TestSessionlessPublisherNoDuplicateReuse(t *testing.T) {
	store, owner, resolve, _ := newDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("publisher-result-", 5), false, "")
	before := store.stats()
	first := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original))
	second := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original))
	assertFullDeliveryWithoutReference(t, first, original)
	assertFullDeliveryWithoutReference(t, second, original)
	if after := store.stats(); after != before {
		t.Fatalf("sessionless delivery changed store stats: before=%#v after=%#v", before, after)
	}
}

func TestDuplicateNonNestingWithPaging(t *testing.T) {
	store, owner, resolve, _ := newSessionDeliveryOracle(t)
	original := deliveryFixture(strings.Repeat("page-data-", 600), false, "")
	identity := deliveryIdentityFor(t, original)
	first := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", identity)
	handle := pagingMeta(first)["handle"].(string)
	entry := store.entries[handle]
	if entry == nil {
		t.Fatal("first paged result was not retained")
	}
	before := store.stats()
	second := deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "", deliveryIdentityFor(t, original))
	assertDuplicateReference(t, second, entry, "")
	if got := pagingMeta(second)["handle"]; got != handle {
		t.Fatalf("duplicate handle = %v, want retained handle %s", got, handle)
	}
	if after := store.stats(); after != before {
		t.Fatalf("duplicate changed retained store stats: before=%#v after=%#v", before, after)
	}
	var joined strings.Builder
	for page := 1; page <= resultPageCount(entry); page++ {
		lookup := store.lookup(handle, owner, resolve, page)
		if lookup.entry != entry {
			t.Fatalf("page %d did not resolve to the original entry: %#v", page, lookup)
		}
		joined.WriteString(renderResultPage(entry, page).Content[0].(*mcp.TextContent).Text)
	}
	if joined.String() != string(entry.payload) {
		t.Fatal("pages did not reconstruct the payload behind the duplicate handle")
	}
}

func TestDuplicateProjectionGating(t *testing.T) {
	store, owner, resolve, _ := newSessionDeliveryOracle(t)
	projected := deliveryFixture(strings.Repeat("projected-result-", 120), false, "")
	identity := deliveryIdentityFor(t, projected)
	decision := projectionDecision{Applied: true, Entry: "fixture.tool", Mode: "fields", Fields: []string{"name"}}
	first := deliverBuiltinBoundedResultWithIdentity(store, projected, owner, resolve, "", identity, decision)
	firstEntry := store.entries[pagingMeta(first)["handle"].(string)]
	if firstEntry == nil || firstEntry.identity != "" || firstEntry.projection == nil {
		t.Fatalf("projected entry was not retained without identity: %#v", firstEntry)
	}
	second := deliverBuiltinBoundedResultWithIdentity(store, projected, owner, resolve, "", deliveryIdentityFor(t, projected))
	if _, reused := pagingMeta(second)["already_delivered"]; reused {
		t.Fatalf("plain delivery reused a projected identity entry: %#v", pagingMeta(second))
	}
	secondEntry := store.entries[pagingMeta(second)["handle"].(string)]
	if secondEntry == nil || secondEntry.identity == "" {
		t.Fatalf("plain delivery did not create its own identity entry: %#v", secondEntry)
	}
	duplicate := deliverBuiltinBoundedResultWithIdentity(store, projected, owner, resolve, "", deliveryIdentityFor(t, projected))
	assertDuplicateReference(t, duplicate, secondEntry, "")
	if _, present := pagingMeta(duplicate)["projection"]; present {
		t.Fatalf("duplicate reference disclosed projection metadata: %#v", pagingMeta(duplicate))
	}
}

func TestSubstitutionLogFields(t *testing.T) {
	contract := outputSchemaContract("fixture-server", "fixture-tool", json.RawMessage(`{"required":["relative_path","content"]}`))
	makeResult := func(structured any) *mcp.CallToolResult {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 8500)}},
			StructuredContent: structured,
		}
	}
	tests := []struct {
		name          string
		structured    any
		projection    []projectionDecision
		terminal      bool
		frameKind     string
		omission      string
		missing       []any
		wantDelivered any
	}{
		{name: "absent upstream object", structured: nil, frameKind: "preview", omission: "upstream", missing: []any{"content", "relative_path"}},
		{name: "non-object upstream value", structured: []any{"not-an-object"}, frameKind: "preview", omission: "upstream", missing: []any{"content", "relative_path"}},
		{name: "verbatim object missing required key", structured: map[string]any{"relative_path": "./fixture"}, frameKind: "preview", omission: "upstream", missing: []any{"content"}, wantDelivered: map[string]any{"relative_path": "./fixture"}},
		{name: "fit omission", structured: map[string]any{"relative_path": "./fixture", "content": strings.Repeat("c", 2048)}, frameKind: "preview", omission: "budget", missing: []any{"content", "relative_path"}},
		{name: "projection mutation", structured: map[string]any{"relative_path": "./fixture", "content": "value"}, projection: []projectionDecision{{Mutated: true}}, frameKind: "preview", omission: "projection", missing: []any{"content", "relative_path"}},
		{name: "terminal delivery-time contract", structured: map[string]any{"relative_path": "./fixture"}, terminal: true, frameKind: "terminal", omission: "upstream", missing: []any{"content"}, wantDelivered: map[string]any{"relative_path": "./fixture"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, owner, resolve, _ := newSchemaDeliveryOracle(t, 512)
			if test.terminal {
				store.bounds.MaxRetainedResultBytes = 1
			}
			var stdout, stderr substitutionEventCapture
			store.logger = observe.NewLogger(&stdout, &stderr)
			frame := deliverBoundedResult(store, makeResult(test.structured), owner, resolve, "", errorAttribution{}, contract, test.projection...)
			if test.wantDelivered != nil && !reflect.DeepEqual(frame.StructuredContent, test.wantDelivered) {
				t.Fatalf("verbatim structuredContent = %#v, want %#v", frame.StructuredContent, test.wantDelivered)
			}
			if test.wantDelivered == nil {
				assertStructuredContentAbsent(t, frame)
			}
			assertSubstitutionLogRecord(t, &stdout, &stderr, contract.tool, test.frameKind, test.omission, test.missing)
			assertSubstitutionMetricCount(t, store.metrics, test.frameKind, 1)
		})
	}

	t.Run("schema-less built-in is quiet", func(t *testing.T) {
		store, owner, resolve, _ := newSchemaDeliveryOracle(t, 512)
		var stdout, stderr substitutionEventCapture
		store.logger = observe.NewLogger(&stdout, &stderr)
		deliverBuiltinBoundedResult(store, makeResult(nil), owner, resolve, "")
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("schema-less built-in emitted substitution log: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		assertSubstitutionMetricCount(t, store.metrics, "", 0)
	})

	t.Run("fully satisfied schema is quiet", func(t *testing.T) {
		store, owner, resolve, _ := newSchemaDeliveryOracle(t, 512)
		var stdout, stderr substitutionEventCapture
		store.logger = observe.NewLogger(&stdout, &stderr)
		result := makeResult(map[string]any{"relative_path": "./fixture", "content": "value"})
		deliverBoundedResult(store, result, owner, resolve, "", errorAttribution{}, contract)
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("satisfied schema emitted substitution log: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		assertSubstitutionMetricCount(t, store.metrics, "", 0)
	})
}

func TestSubstitutionDuplicateUsesPersistedContract(t *testing.T) {
	store, _, _, _ := newSchemaDeliveryOracle(t, 8192)
	owner := resultNamespace{sessionID: "substitution-session", epoch: "1"}
	resolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, requested == owner }
	contract := outputSchemaContract("fixture-server", "fixture-tool", json.RawMessage(`{"required":["relative_path","content"]}`))
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: "small payload"}},
		StructuredContent: map[string]any{"relative_path": "./fixture"},
	}
	identity := deliveryIdentityFor(t, result)
	var stdout, stderr substitutionEventCapture
	store.logger = observe.NewLogger(&stdout, &stderr)
	if first := deliverBoundedResultWithIdentity(store, result, owner, resolve, "", identity, errorAttribution{}, contract); first != result {
		t.Fatal("first under-ceiling delivery did not pass through")
	}
	duplicate := deliverBoundedResultWithIdentity(store, result, owner, resolve, "", deliveryIdentityFor(t, result), errorAttribution{}, emptyContract())
	assertSubstitutionLogRecord(t, &stdout, &stderr, contract.tool, "duplicate", "upstream", []any{"content"})
	assertSubstitutionMetricCount(t, store.metrics, "duplicate", 1)
	if duplicate.StructuredContent == nil {
		t.Fatal("duplicate should deliver the verbatim object despite its missing required property")
	}
}

type substitutionEventCapture struct {
	bytes.Buffer
}

func (capture *substitutionEventCapture) Write(data []byte) (int, error) {
	if bytes.Contains(data, []byte(`"event":"structured_content_substituted"`)) {
		return capture.Buffer.Write(data)
	}
	return len(data), nil
}

func assertSubstitutionLogRecord(t *testing.T, stdout, stderr *substitutionEventCapture, tool, frameKind, omission string, missing []any) {
	t.Helper()
	if stdout.Len() != 0 || strings.Count(stderr.String(), "\n") != 1 {
		t.Fatalf("substitution log stdout=%q stderr=%q; want exactly one warn line on stderr", stdout.String(), stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &record); err != nil {
		t.Fatalf("decode substitution log: %v: %q", err, stderr.String())
	}
	if record["event"] != "structured_content_substituted" || record["level"] != "warn" ||
		record["server"] != "fixture-server" || record["tool"] != tool ||
		record["frame_kind"] != frameKind || record["omission_reason"] != omission ||
		!reflect.DeepEqual(record["missing_properties"], missing) {
		t.Fatalf("substitution log = %#v; want tool=%q frame=%q reason=%q missing=%#v", record, tool, frameKind, omission, missing)
	}
}

func assertSubstitutionMetricCount(t *testing.T, metrics *observe.Metrics, frameKind string, count int) {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	exposition := recorder.Body.String()
	const metric = "bridge_structured_content_substitutions_total"
	if got := strings.Count(exposition, metric+"{frame_kind="); got != count {
		t.Fatalf("substitution metric sample count = %d, want %d: %s", got, count, exposition)
	}
	if count > 0 {
		want := fmt.Sprintf(`%s{frame_kind=%q} %d`, metric, frameKind, count)
		if !strings.Contains(exposition, want) {
			t.Fatalf("missing substitution metric sample %q: %s", want, exposition)
		}
	}
}

func errorStageCount(t *testing.T, metrics *observe.Metrics, labels ...string) float64 {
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

// TestBoundedDeliveryIsErrorRecordedExactlyOnce pins the shared
// finalization's exactly-once semantics across the small-payload early
// returns (identity-nil/publisher at the first guard), the over-ceiling
// commit, and the duplicate-hit render return.
func TestBoundedDeliveryIsErrorRecordedExactlyOnce(t *testing.T) {
	t.Run("small_payload_publisher_early_return", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		store, owner, resolve, _ := newDeliveryOracle(t)
		store.metrics = metrics
		before := errorStageCount(t, metrics, `stage="tool_is_error"`)
		deliverBuiltinBoundedResult(store, deliveryFixture("small", true, "code"), owner, resolve, "code")
		if got := errorStageCount(t, metrics, `stage="tool_is_error"`) - before; got != 1 {
			t.Fatalf("small-payload publisher isError recorded %v series, want exactly 1", got)
		}
		if got := errorStageCount(t, metrics, `stage="storage"`); got != 0 {
			t.Fatalf("small-payload publisher isError created storage series: %v", got)
		}
	})

	t.Run("over_ceiling_commit", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		store, owner, resolve, _ := newSessionDeliveryOracle(t)
		store.metrics = metrics
		result := deliveryFixture(strings.Repeat("over🦋-", 180), true, "over-code")
		before := errorStageCount(t, metrics, `stage="tool_is_error"`)
		deliverBuiltinBoundedResultWithIdentity(store, result, owner, resolve, "over-code", deliveryIdentityFor(t, result))
		if got := errorStageCount(t, metrics, `stage="tool_is_error"`) - before; got != 1 {
			t.Fatalf("over-ceiling isError recorded %v series, want exactly 1", got)
		}
	})

	t.Run("duplicate_hit_is_error", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		store, owner, resolve, _ := newSessionDeliveryOracle(t)
		store.metrics = metrics
		original := deliveryFixture(strings.Repeat("under🙂-", 16), true, "under-code")
		deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "under-code", deliveryIdentityFor(t, original))
		before := errorStageCount(t, metrics, `stage="tool_is_error"`)
		deliverBuiltinBoundedResultWithIdentity(store, original, owner, resolve, "under-code", deliveryIdentityFor(t, original))
		if got := errorStageCount(t, metrics, `stage="tool_is_error"`) - before; got != 1 {
			t.Fatalf("duplicate-hit isError recorded %v series, want exactly 1", got)
		}
	})

	t.Run("retention_refusal_precedence", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		store, _, _, bounds := newSessionDeliveryOracle(t)
		store.metrics = metrics
		bounds.MaxRetainedResultBytes = 1
		store.bounds = bounds
		result := deliveryFixture(strings.Repeat("over🦋-", 180), true, "over-code")
		retiredOwner := resultNamespace{sessionID: "retired-session", epoch: "1"}
		retiredResolve := func(requested resultNamespace) (resultNamespace, bool) { return requested, false }
		beforeStorage := errorStageCount(t, metrics, `stage="storage"`)
		beforeToolIsError := errorStageCount(t, metrics, `stage="tool_is_error"`)
		deliverBoundedResultWithIdentity(store, result, retiredOwner, retiredResolve, "over-code", nil, errorAttribution{}, emptyContract())
		if got := errorStageCount(t, metrics, `stage="storage"`) - beforeStorage; got != 1 {
			t.Fatalf("retention refusal recorded %v storage series, want exactly 1", got)
		}
		if got := errorStageCount(t, metrics, `stage="tool_is_error"`) - beforeToolIsError; got != 0 {
			t.Fatalf("retention refusal leaked %v into tool_is_error, want 0", got)
		}
	})

	t.Run("marshal_error_records_nothing", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		store, owner, resolve, _ := newDeliveryOracle(t)
		store.metrics = metrics
		before := errorStageCount(t, metrics)
		unmarshalable := &mcp.CallToolResult{StructuredContent: map[string]any{"bad": math.NaN()}, IsError: true}
		deliverBuiltinBoundedResult(store, unmarshalable, owner, resolve, "code")
		unmarshalableFalse := &mcp.CallToolResult{StructuredContent: map[string]any{"bad": math.NaN()}, IsError: false}
		deliverBuiltinBoundedResult(store, unmarshalableFalse, owner, resolve, "code")
		if got := errorStageCount(t, metrics) - before; got != 0 {
			t.Fatalf("marshal-error return recorded %v bridge_errors_total series, want 0 regardless of input IsError", got)
		}
	})
}

// TestBoundedDeliveryWrapperAndAttribution pins the no-retained-store wrapper
// return (records tool_is_error on its own early return) and the server
// attribution: the attributable upstream server when known, the aggregate
// otherwise.
func TestBoundedDeliveryWrapperAndAttribution(t *testing.T) {
	metrics := observe.NewMetrics([]string{"alpha"})
	surface := &ToolSurface{cfg: ToolSurfaceConfig{Metrics: metrics}}
	before := errorStageCount(t, metrics, `stage="tool_is_error"`)
	surface.boundedCallToolResult(&mcp.ListToolsRequest{}, deliveryFixture("small", true, "code"), "code", errorAttribution{server: "alpha"}, emptyContract())
	if got := errorStageCount(t, metrics, `server="alpha"`, `stage="tool_is_error"`) - before; got != 1 {
		t.Fatalf("nil-retained-store wrapper isError recorded %v alpha series, want exactly 1", got)
	}
	if got := errorStageCount(t, metrics, `server="_bridge"`, `stage="tool_is_error"`); got != 0 {
		t.Fatalf("attributable isError created an aggregate series: %v", got)
	}

	aggregate := observe.NewMetrics(nil)
	surface = &ToolSurface{cfg: ToolSurfaceConfig{Metrics: aggregate}}
	before = errorStageCount(t, aggregate, `stage="tool_is_error"`)
	surface.boundedCallToolResult(&mcp.ListToolsRequest{}, deliveryFixture("small", true, "code"), "code", errorAttribution{}, emptyContract())
	if got := errorStageCount(t, aggregate, `server="_bridge"`, `stage="tool_is_error"`) - before; got != 1 {
		t.Fatalf("unattributable isError recorded %v aggregate series, want exactly 1", got)
	}
}
