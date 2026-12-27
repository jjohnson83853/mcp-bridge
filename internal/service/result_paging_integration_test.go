package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
)

func TestReadmeInventoryAndPromise(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("read README.md from repository root: %v", err)
	}

	for _, heading := range []string{
		"## Tool surface",
		"### Progressive metadata reveal and session projections",
	} {
		section := readmeAnchorSection(t, string(readme), heading)
		assertReadmeInventoryAndPromise(t, heading, section)
	}
}

func TestReadmeDuplicateReuseDocumented(t *testing.T) {
	readmeBytes, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatalf("read README.md from repository root: %v", err)
	}
	readme := string(readmeBytes)
	toolSurface := readmeAnchorSection(t, readme, "## Tool surface")
	progressive := readmeAnchorSection(t, readme, "### Progressive metadata reveal and session projections")

	for _, tool := range []string{"search_tools", "describe_tool", "call_tool", "retrieve_result"} {
		if !strings.Contains(toolSurface, "`"+tool+"`") {
			t.Errorf("README tool-surface anchor does not contain %q", tool)
		}
	}

	progressiveLower := strings.ToLower(progressive)
	for _, phrase := range []string{
		"duplicate reuse",
		"byte-identical",
		"already_delivered",
		"bounded preview",
		"session-scoped",
		"execution is never skipped",
		"reference expires with its retained result",
	} {
		if !strings.Contains(progressiveLower, phrase) {
			t.Errorf("README progressive-metadata anchor does not document %q", phrase)
		}
	}

	for _, anchor := range []struct {
		name    string
		section string
	}{
		{name: "## Tool surface", section: toolSurface},
		{name: "### Progressive metadata reveal and session projections", section: progressive},
	} {
		plain := strings.ToLower(strings.ReplaceAll(anchor.section, "`", ""))
		for _, forbidden := range []string{"complete upstream result", "complete original calltoolresult"} {
			if strings.Contains(plain, forbidden) {
				t.Errorf("README anchor %q contains unqualified promise %q", anchor.name, forbidden)
			}
		}
	}
}

func readmeAnchorSection(t *testing.T, readme, heading string) string {
	t.Helper()
	if strings.Count(readme, heading) != 1 {
		t.Fatalf("README anchor %q occurs %d times, want exactly once", heading, strings.Count(readme, heading))
	}
	start := strings.Index(readme, heading) + len(heading)
	remainder := readme[start:]
	end := strings.Index(remainder, "\n## ")
	if end < 0 {
		t.Fatalf("README anchor %q has no following section boundary", heading)
	}
	return remainder[:end]
}

func assertReadmeInventoryAndPromise(t *testing.T, heading, section string) {
	t.Helper()
	for _, tool := range []string{"search_tools", "describe_tool", "call_tool", "retrieve_result"} {
		if !strings.Contains(section, "`"+tool+"`") {
			t.Errorf("README anchor %q does not positively name %q", heading, tool)
		}
	}

	lower := strings.ToLower(section)
	for _, term := range []string{"handle", "page", "total_pages", "bounded preview"} {
		if !strings.Contains(lower, term) {
			t.Errorf("README anchor %q does not assert %q", heading, term)
		}
	}
	if !strings.Contains(lower, "byte-exact") && !strings.Contains(lower, "byte-for-byte") {
		t.Errorf("README anchor %q does not assert byte-exact reconstruction", heading)
	}
	if !strings.Contains(lower, "reconstruct") && !strings.Contains(lower, "reconstruction") {
		t.Errorf("README anchor %q does not describe page reconstruction", heading)
	}

	plain := strings.ToLower(strings.ReplaceAll(section, "`", ""))
	for _, forbidden := range []string{"complete upstream result", "complete original calltoolresult"} {
		if strings.Contains(plain, forbidden) {
			t.Errorf("README anchor %q contains unqualified promise %q", heading, forbidden)
		}
	}
}

func TestRetainedResultPagingExpiryMidSequence(t *testing.T) {
	harness, sessionID, upstream, now, handleTTL, assembly := newCountedPagingHarness(t)
	preview := invokeCountedCallTool(t, harness, sessionID, assembly)
	metadata := pagingMeta(preview)
	handle, ok := metadata["handle"].(string)
	if !ok || handle == "" {
		t.Fatalf("over-ceiling result handle = %#v", metadata["handle"])
	}

	firstPage := retrievePagingTestPage(t, harness, sessionID, handle, 1)
	assertPagingExecutionFacts(t, "call_tool", firstPage)
	pageMetadata := pagingMeta(firstPage)
	totalPages, ok := pageMetadata["total_pages"].(float64)
	if !ok || totalPages < 3 {
		t.Fatalf("first page total_pages = %#v, want at least three pages", pageMetadata["total_pages"])
	}
	firstBytes := marshalPagingResult(t, firstPage)
	repeatedPage := retrievePagingTestPage(t, harness, sessionID, handle, 1)
	assertPagingExecutionFacts(t, "call_tool", repeatedPage)
	if repeatedBytes := marshalPagingResult(t, repeatedPage); !bytes.Equal(firstBytes, repeatedBytes) {
		t.Fatalf("re-retrieved page 1 changed bytes:\n got %s\nwant %s", repeatedBytes, firstBytes)
	}
	assertUpstreamInvocationCount(t, upstream, 1)

	*now = now.Add(handleTTL + time.Nanosecond)
	expired := retrievePagingTestPage(t, harness, sessionID, handle, 2)
	assertExpiredRetrievalShape(t, expired)
	assertUpstreamInvocationCount(t, upstream, 1)
}

func TestPerSurfaceHandleRetrievalRoundTrip(t *testing.T) {
	for _, surfaceName := range []string{"call_tool", "direct_invocation", "search_tools", "describe_tool"} {
		t.Run(surfaceName, func(t *testing.T) {
			harness, sessionID, preview, golden := newPagingTestObservation(t, surfaceName, nil)
			if preview == nil || golden == "" {
				t.Fatalf("paging fixture returned preview=%#v and golden length=%d", preview, len(golden))
			}
			handle, ok := pagingMeta(preview)["handle"].(string)
			if !ok || handle == "" {
				t.Fatalf("%s preview handle = %#v", surfaceName, pagingMeta(preview)["handle"])
			}

			var joined strings.Builder
			var firstPageBytes []byte
			totalPages := 0
			for page := 1; ; page++ {
				result := retrievePagingTestPage(t, harness, sessionID, handle, page)
				assertPagingExecutionFacts(t, surfaceName, result)
				pageMetadata := pagingMeta(result)
				if got := pageMetadata["page"]; got != float64(page) {
					t.Fatalf("%s page metadata page=%#v, want %d", surfaceName, got, page)
				}
				if page == 1 {
					totalPageValue, ok := pageMetadata["total_pages"].(float64)
					if !ok {
						t.Fatalf("%s page 1 total_pages = %#v", surfaceName, pageMetadata["total_pages"])
					}
					totalPages = int(totalPageValue)
					firstPageBytes = marshalPagingResult(t, result)
				}
				joined.WriteString(pagingTextContent(t, result))
				if pageMetadata["remaining_pages"] == float64(0) {
					if page != totalPages {
						t.Fatalf("%s completed on page %d, total_pages=%d", surfaceName, page, totalPages)
					}
					break
				}
			}
			if totalPages < 2 {
				t.Fatalf("%s total_pages=%d, want multiple pages", surfaceName, totalPages)
			}
			if got := joined.String(); got != golden {
				t.Fatalf("%s page bytes do not reconstruct its independent golden result", surfaceName)
			}

			repeatedPage := retrievePagingTestPage(t, harness, sessionID, handle, 1)
			assertPagingExecutionFacts(t, surfaceName, repeatedPage)
			if repeatedBytes := marshalPagingResult(t, repeatedPage); !bytes.Equal(firstPageBytes, repeatedBytes) {
				t.Fatalf("%s re-retrieved page 1 changed bytes:\n got %s\nwant %s", surfaceName, repeatedBytes, firstPageBytes)
			}
		})
	}
}

func TestSingleExecutionAcrossFullAndExpiredRetrieval(t *testing.T) {
	t.Run("full multi-page retrieval", func(t *testing.T) {
		harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
		preview := invokeCountedCallTool(t, harness, sessionID, assembly)
		handle, ok := pagingMeta(preview)["handle"].(string)
		if !ok || handle == "" {
			t.Fatalf("over-ceiling result handle = %#v", pagingMeta(preview)["handle"])
		}

		var firstPageBytes []byte
		for page := 1; ; page++ {
			result := retrievePagingTestPage(t, harness, sessionID, handle, page)
			assertPagingExecutionFacts(t, "call_tool", result)
			pageMetadata := pagingMeta(result)
			if page == 1 {
				firstPageBytes = marshalPagingResult(t, result)
				if totalPages, ok := pageMetadata["total_pages"].(float64); !ok || totalPages < 3 {
					t.Fatalf("page 1 total_pages = %#v, want at least three pages", pageMetadata["total_pages"])
				}
			}
			assertUpstreamInvocationCount(t, upstream, 1)
			if pageMetadata["remaining_pages"] == float64(0) {
				break
			}
		}

		repeated := retrievePagingTestPage(t, harness, sessionID, handle, 1)
		assertPagingExecutionFacts(t, "call_tool", repeated)
		if repeatedBytes := marshalPagingResult(t, repeated); !bytes.Equal(firstPageBytes, repeatedBytes) {
			t.Fatalf("re-retrieved page 1 changed bytes:\n got %s\nwant %s", repeatedBytes, firstPageBytes)
		}
		assertUpstreamInvocationCount(t, upstream, 1)
	})

	t.Run("expiry mid-sequence", func(t *testing.T) {
		harness, sessionID, upstream, now, handleTTL, assembly := newCountedPagingHarness(t)
		preview := invokeCountedCallTool(t, harness, sessionID, assembly)
		handle, ok := pagingMeta(preview)["handle"].(string)
		if !ok || handle == "" {
			t.Fatalf("over-ceiling result handle = %#v", pagingMeta(preview)["handle"])
		}
		first := retrievePagingTestPage(t, harness, sessionID, handle, 1)
		assertPagingExecutionFacts(t, "call_tool", first)
		if totalPages, ok := pagingMeta(first)["total_pages"].(float64); !ok || totalPages < 3 {
			t.Fatalf("page 1 total_pages = %#v, want at least three pages", pagingMeta(first)["total_pages"])
		}
		assertUpstreamInvocationCount(t, upstream, 1)

		*now = now.Add(handleTTL + time.Nanosecond)
		assertExpiredRetrievalShape(t, retrievePagingTestPage(t, harness, sessionID, handle, 2))
		assertUpstreamInvocationCount(t, upstream, 1)
	})
}

func assertPagingExecutionFacts(t *testing.T, surfaceName string, result *mcp.CallToolResult) {
	t.Helper()
	assertPagingStructuredContentAbsent(t, result)
	wantError := surfaceName == "call_tool" || surfaceName == "direct_invocation"
	metadata := pagingMeta(result)
	if result.IsError != wantError || metadata["is_error"] != wantError {
		t.Fatalf("%s page execution facts = isError:%v metadata:%#v, want is_error=%v", surfaceName, result.IsError, metadata, wantError)
	}
	if wantError {
		if metadata["upstream_code"] != "upstream-code" {
			t.Fatalf("%s page upstream_code = %#v, want upstream-code", surfaceName, metadata["upstream_code"])
		}
	} else if _, exists := metadata["upstream_code"]; exists {
		t.Fatalf("%s bridge-generated page unexpectedly includes upstream_code: %#v", surfaceName, metadata)
	}
}

func newCountedPagingHarness(t *testing.T) (*progressiveSessionHarness, string, *directExecutionUpstream, *time.Time, time.Duration, *Assembly) {
	t.Helper()
	text := strings.Repeat("x", 30000)
	upstream := &directExecutionUpstream{
		calls:  make(chan directExecutionCall, 4),
		result: json.RawMessage(fmt.Sprintf(`{"content":[{"type":"text","text":%q}],"structuredContent":{"code":"upstream-code"},"isError":true}`, text)),
	}
	harness, sessionID, _, _, _, assembly := newDirectExecutionFixture(t, upstream)
	configurePagingTestSurface(harness, nil)
	bounds := harness.surface.cfg.RetainedResults()
	now := harness.base
	harness.surface.results = newResultStore(bounds, nil, nil, func() time.Time { return now }, nil)
	return harness, sessionID, upstream, &now, bounds.HandleTTL, assembly
}

func invokeCountedCallTool(t *testing.T, harness *progressiveSessionHarness, sessionID string, assembly *Assembly) *mcp.CallToolResult {
	t.Helper()
	arguments := fmt.Sprintf(`{"tool_name":"alpha__old","catalog_revision":%q,"arguments":{}}`, assembly.CatalogRevision())
	response := harness.send(t, http.MethodPost, sessionID, pagingToolCallBody(catalog.ToolCallTool, arguments), nil)
	return decodePagingToolResult(t, response)
}

func marshalPagingResult(t *testing.T, result *mcp.CallToolResult) []byte {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal tool result: %v", err)
	}
	return encoded
}

func assertPagingStructuredContentAbsent(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	if result.StructuredContent != nil {
		t.Fatalf("page structured content = %#v, want absent", result.StructuredContent)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(marshalPagingResult(t, result), &wire); err != nil {
		t.Fatalf("decode marshaled page result: %v", err)
	}
	if _, exists := wire["structuredContent"]; exists {
		t.Fatalf("page wire result includes structuredContent: %s", marshalPagingResult(t, result))
	}
}

func pagingTextContent(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) != 1 {
		t.Fatalf("page content blocks = %d, want one", len(result.Content))
	}
	block, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("page content type = %T, want TextContent", result.Content[0])
	}
	return block.Text
}

func assertExpiredRetrievalShape(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	if result == nil || !result.IsError {
		t.Fatalf("expired retrieval = %#v, want an error tool result", result)
	}
	if got := assertFailureTextMatchesStructured(t, result)["message"]; got != "result handle expired" {
		t.Fatalf("expired retrieval message = %v, want fixed expiry message", got)
	}
	metadata := structuredResult(result)
	if len(metadata) != 4 || metadata["code"] != "result_expired" {
		t.Fatalf("expired retrieval structured content = %#v, want only the typed bridge error fields", metadata)
	}
	for _, field := range []string{"handle", "page", "total_pages", "remaining_pages", "remaining_bytes", "is_error", "upstream_code", "paging_required", "total_bytes"} {
		if _, exists := metadata[field]; exists {
			t.Fatalf("expired retrieval unexpectedly includes paging metadata %q: %#v", field, metadata)
		}
	}
}

func assertUpstreamInvocationCount(t *testing.T, upstream *directExecutionUpstream, want int) {
	t.Helper()
	if got := len(upstream.calls); got != want {
		t.Fatalf("upstream invocation count = %d, want %d", got, want)
	}
}

func TestDuplicateIdentityIgnoresBridgeDecoration(t *testing.T) {
	harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
	first := invokeCountedCallTool(t, harness, sessionID, assembly)
	second := invokeCountedCallTool(t, harness, sessionID, assembly)

	assertUpstreamInvocationCount(t, upstream, 2)
	firstHandle, ok := pagingMeta(first)["handle"].(string)
	if !ok || firstHandle == "" {
		t.Fatalf("first delivery handle = %#v, want retained handle", pagingMeta(first)["handle"])
	}
	if got := duplicateReferenceHandle(t, second); got != firstHandle {
		t.Fatalf("duplicate handle = %q, want original handle %q", got, firstHandle)
	}
}

func TestDuplicateExecutionCountAndMutation(t *testing.T) {
	t.Run("deterministic result still executes twice", func(t *testing.T) {
		harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
		invokeCountedCallTool(t, harness, sessionID, assembly)
		second := invokeCountedCallTool(t, harness, sessionID, assembly)

		assertUpstreamInvocationCount(t, upstream, 2)
		duplicateReferenceHandle(t, second)
	})

	t.Run("mutated result is delivered fresh", func(t *testing.T) {
		harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
		upstream.result = json.RawMessage(`{"content":[{"type":"text","text":"ordinal-1"}],"isError":true}`)
		first := invokeCountedCallTool(t, harness, sessionID, assembly)
		if got := pagingTextContent(t, first); !strings.Contains(got, "ordinal-1") {
			t.Fatalf("first result text = %q, want ordinal-1", got)
		}

		upstream.result = json.RawMessage(`{"content":[{"type":"text","text":"ordinal-2"}],"isError":true}`)
		second := invokeCountedCallTool(t, harness, sessionID, assembly)
		assertUpstreamInvocationCount(t, upstream, 2)
		assertNotDuplicateReference(t, second)
		if got := pagingTextContent(t, second); !strings.Contains(got, "ordinal-2") {
			t.Fatalf("second result text = %q, want ordinal-2", got)
		}
	})

	t.Run("direct invocation reuses only after execution", func(t *testing.T) {
		harness, sessionID, upstream, _, _, _ := newCountedPagingHarness(t)
		owner := harness.owner(t, sessionID)
		projection := harness.projection(owner)
		if projection == nil || len(projection.tools) == 0 {
			t.Fatal("session projection has no direct tool")
		}
		invoke := func() *mcp.CallToolResult {
			response := harness.send(t, http.MethodPost, sessionID, directCallBody(projection.tools[0].Name, `{}`), nil)
			return decodePagingToolResult(t, response)
		}
		invoke()
		second := invoke()

		assertUpstreamInvocationCount(t, upstream, 2)
		duplicateReferenceHandle(t, second)
	})
}

func TestDuplicateChangedResultDeliversFreshHarness(t *testing.T) {
	harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
	upstream.result = json.RawMessage(`{"content":[{"type":"text","text":"result-one"}],"isError":true}`)
	invokeCountedCallTool(t, harness, sessionID, assembly)

	upstream.result = json.RawMessage(`{"content":[{"type":"text","text":"result-two"}],"isError":true}`)
	second := invokeCountedCallTool(t, harness, sessionID, assembly)
	assertUpstreamInvocationCount(t, upstream, 2)
	assertNotDuplicateReference(t, second)
	if got := pagingTextContent(t, second); got != "result-two" {
		t.Fatalf("second result text = %q, want fresh result-two", got)
	}
}

func TestDuplicateCrossSessionRejection(t *testing.T) {
	harness, sessionA, upstream, _, _, assembly := newCountedPagingHarness(t)
	first := invokeCountedCallTool(t, harness, sessionA, assembly)
	handle, ok := pagingMeta(first)["handle"].(string)
	if !ok || handle == "" {
		t.Fatalf("session A handle = %#v, want retained handle", pagingMeta(first)["handle"])
	}

	sessionB := harness.initialize(t)
	fresh := invokeCountedCallTool(t, harness, sessionB, assembly)
	assertNotDuplicateReference(t, fresh)
	assertUpstreamInvocationCount(t, upstream, 2)

	rejected := retrievePagingTestPage(t, harness, sessionB, handle, 1)
	if got := structuredResult(rejected)["code"]; got != "invalid_handle" {
		t.Fatalf("cross-session retrieval code = %#v, want invalid_handle", got)
	}
	unknownHandle := strings.Repeat("A", 43)
	if unknownHandle == handle {
		unknownHandle = strings.Repeat("B", 43)
	}
	baseline := retrievePagingTestPage(t, harness, sessionB, unknownHandle, 1)
	if got, want := marshalPagingResult(t, rejected), marshalPagingResult(t, baseline); !bytes.Equal(got, want) {
		t.Fatalf("cross-session rejection differs from invalid_handle baseline:\n got %s\nwant %s", got, want)
	}
}

func TestDuplicateReferenceRoundTripRetrieval(t *testing.T) {
	harness, sessionID, _, _, _, assembly := newCountedPagingHarness(t)
	invokeCountedCallTool(t, harness, sessionID, assembly)
	duplicate := invokeCountedCallTool(t, harness, sessionID, assembly)
	handle := duplicateReferenceHandle(t, duplicate)
	payload := retainedPagingPayload(t, harness, handle)

	var reconstructed strings.Builder
	for page := 1; ; page++ {
		result := retrievePagingTestPage(t, harness, sessionID, handle, page)
		assertStructuredContentAbsent(t, result)
		metadata := pagingMeta(result)
		remaining, ok := metadata["remaining_pages"].(float64)
		if !ok {
			t.Fatalf("page %d remaining_pages = %#v", page, metadata["remaining_pages"])
		}
		reconstructed.WriteString(pagingTextContent(t, result))
		if remaining == 0 {
			break
		}
		if page >= 128 {
			t.Fatalf("retrieval exceeded 128 pages, remaining_pages=%v", remaining)
		}
	}
	if got := []byte(reconstructed.String()); !bytes.Equal(got, payload) {
		t.Fatalf("duplicate handle pages do not reconstruct retained envelope (%d bytes vs %d)", len(got), len(payload))
	}
}

func TestDuplicateExpiryAndFreshFallback(t *testing.T) {
	harness, sessionID, upstream, now, handleTTL, assembly := newCountedPagingHarness(t)
	first := invokeCountedCallTool(t, harness, sessionID, assembly)
	oldHandle, ok := pagingMeta(first)["handle"].(string)
	if !ok || oldHandle == "" {
		t.Fatalf("first delivery handle = %#v, want retained handle", pagingMeta(first)["handle"])
	}

	*now = now.Add(handleTTL + time.Nanosecond)
	fresh := invokeCountedCallTool(t, harness, sessionID, assembly)
	assertNotDuplicateReference(t, fresh)
	newHandle, ok := pagingMeta(fresh)["handle"].(string)
	if !ok || newHandle == "" || newHandle == oldHandle {
		t.Fatalf("expired repeat handle = %#v, want a fresh handle distinct from %q", pagingMeta(fresh)["handle"], oldHandle)
	}

	third := invokeCountedCallTool(t, harness, sessionID, assembly)
	if got := duplicateReferenceHandle(t, third); got != newHandle {
		t.Fatalf("third repeat handle = %q, want new retained handle %q", got, newHandle)
	}
	assertExpiredRetrievalShape(t, retrievePagingTestPage(t, harness, sessionID, oldHandle, 1))
	assertUpstreamInvocationCount(t, upstream, 3)
}

func TestDuplicateBridgeGeneratedSurfaceReuse(t *testing.T) {
	assertFullPayload := func(t *testing.T, surface string, result *mcp.CallToolResult, requiredField string) {
		t.Helper()
		if result == nil || result.IsError {
			t.Fatalf("%s result = %#v, want full successful discovery payload", surface, result)
		}
		metadata := structuredResult(result)
		if _, exists := metadata["already_delivered"]; exists {
			t.Fatalf("%s returned duplicate reference: %#v", surface, metadata)
		}
		if revision, ok := metadata["catalog_revision"].(string); !ok || revision == "" {
			t.Fatalf("%s catalog_revision = %#v, want full payload revision", surface, metadata["catalog_revision"])
		}
		if _, exists := metadata[requiredField]; !exists {
			t.Fatalf("%s full payload omitted %q: %#v", surface, requiredField, metadata)
		}
	}

	t.Run("search_tools", func(t *testing.T) {
		harness, sessionID, _, _, _, _ := newCountedPagingHarness(t)
		invoke := func() *mcp.CallToolResult {
			response := harness.send(t, http.MethodPost, sessionID,
				pagingToolCallBody(catalog.ToolSearchTools, `{"query":"old","top_k":4,"include_servers":true}`), nil)
			return decodePagingToolResult(t, response)
		}
		first := invoke()
		assertFullPayload(t, "search_tools", first, "results")
		if _, exists := structuredResult(first)["servers"]; !exists {
			t.Fatalf("opt-in search full payload omitted servers: %#v", structuredResult(first))
		}
		assertFullPayload(t, "search_tools", invoke(), "servers")
	})

	t.Run("describe_tool", func(t *testing.T) {
		harness, sessionID, _, _, _, assembly := newCountedPagingHarness(t)
		arguments := fmt.Sprintf(`{"tool_name":"alpha__old","catalog_revision":%q}`, assembly.CatalogRevision())
		invoke := func() *mcp.CallToolResult {
			response := harness.send(t, http.MethodPost, sessionID,
				pagingToolCallBody(catalog.ToolDescribeTool, arguments), nil)
			return decodePagingToolResult(t, response)
		}
		assertFullPayload(t, "describe_tool", invoke(), "tool_name")
		assertFullPayload(t, "describe_tool", invoke(), "tool_name")
	})

	t.Run("expose_tools", func(t *testing.T) {
		harness, sessionID, _, _, _, assembly := newCountedPagingHarness(t)
		arguments := fmt.Sprintf(`{"tool_names":["alpha__old"],"catalog_revision":%q}`, assembly.CatalogRevision())
		invoke := func() *mcp.CallToolResult {
			response := harness.send(t, http.MethodPost, sessionID,
				pagingToolCallBody(catalog.ToolExposeTools, arguments), nil)
			return decodePagingToolResult(t, response)
		}
		assertFullPayload(t, "expose_tools", invoke(), "declared")
		assertFullPayload(t, "expose_tools", invoke(), "declared")
	})
}

func TestDuplicateProjectionGatingHarness(t *testing.T) {
	newHarness := func() (*progressiveSessionHarness, string, *Assembly) {
		harness, sessionID, _, _, _, assembly := newCountedPagingHarness(t)
		return harness, sessionID, assembly
	}
	invokeProjected := func(t *testing.T, harness *progressiveSessionHarness, sessionID string, assembly *Assembly) *mcp.CallToolResult {
		arguments := fmt.Sprintf(`{"tool_name":"alpha__old","catalog_revision":%q,"arguments":{},"projection":{"full":true}}`, assembly.CatalogRevision())
		response := harness.send(t, http.MethodPost, sessionID, pagingToolCallBody(catalog.ToolCallTool, arguments), nil)
		return decodePagingToolResult(t, response)
	}

	t.Run("projected repeats stay full", func(t *testing.T) {
		harness, sessionID, assembly := newHarness()
		invokeProjected(t, harness, sessionID, assembly)
		second := invokeProjected(t, harness, sessionID, assembly)
		assertNotDuplicateReference(t, second)
		if _, exists := pagingMeta(second)["projection"]; !exists {
			t.Fatalf("projected repeat omitted its current projection disclosure: %#v", pagingMeta(second))
		}
	})

	t.Run("projected delivery does not match plain repeat", func(t *testing.T) {
		harness, sessionID, assembly := newHarness()
		invokeProjected(t, harness, sessionID, assembly)
		plain := invokeCountedCallTool(t, harness, sessionID, assembly)
		assertNotDuplicateReference(t, plain)
	})

	t.Run("plain delivery does not match projected repeat", func(t *testing.T) {
		harness, sessionID, assembly := newHarness()
		invokeCountedCallTool(t, harness, sessionID, assembly)
		projected := invokeProjected(t, harness, sessionID, assembly)
		assertNotDuplicateReference(t, projected)
	})

	t.Run("plain repeats reuse", func(t *testing.T) {
		harness, sessionID, assembly := newHarness()
		invokeCountedCallTool(t, harness, sessionID, assembly)
		duplicateReferenceHandle(t, invokeCountedCallTool(t, harness, sessionID, assembly))
	})
}

func TestDuplicateEpochBumpIsolationHarness(t *testing.T) {
	harness, sessionID, upstream, _, _, assembly := newCountedPagingHarness(t)
	oldOwner := harness.owner(t, sessionID)
	first := invokeCountedCallTool(t, harness, sessionID, assembly)
	oldHandle, ok := pagingMeta(first)["handle"].(string)
	if !ok || oldHandle == "" {
		t.Fatalf("first delivery handle = %#v, want retained handle", pagingMeta(first)["handle"])
	}

	newOwner := oldOwner
	newOwner.epoch++
	harness.inbound.mu.Lock()
	record, exists := harness.inbound.sessions[sessionID]
	if !exists || record.epoch != oldOwner.epoch {
		harness.inbound.mu.Unlock()
		t.Fatalf("inbound session epoch = %d, want %d", record.epoch, oldOwner.epoch)
	}
	record.epoch = newOwner.epoch
	harness.inbound.sessions[sessionID] = record
	harness.inbound.mu.Unlock()

	coordinator := harness.surface.projectionCoordinator()
	coordinator.barrier.Lock()
	projection := coordinator.projections[oldOwner]
	if projection == nil {
		coordinator.barrier.Unlock()
		t.Fatal("old epoch projection is missing")
	}
	delete(coordinator.projections, oldOwner)
	delete(coordinator.liveOwners, oldOwner)
	coordinator.projections[newOwner] = projection
	coordinator.liveOwners[newOwner] = struct{}{}
	coordinator.barrier.Unlock()

	fresh := invokeCountedCallTool(t, harness, sessionID, assembly)
	assertNotDuplicateReference(t, fresh)
	newHandle, ok := pagingMeta(fresh)["handle"].(string)
	if !ok || newHandle == "" || newHandle == oldHandle {
		t.Fatalf("new epoch handle = %#v, want fresh handle distinct from %q", pagingMeta(fresh)["handle"], oldHandle)
	}
	if got := duplicateReferenceHandle(t, invokeCountedCallTool(t, harness, sessionID, assembly)); got != newHandle {
		t.Fatalf("new epoch repeat handle = %q, want %q", got, newHandle)
	}
	assertUpstreamInvocationCount(t, upstream, 3)
}

func duplicateReferenceHandle(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	metadata := pagingMeta(result)
	if metadata["already_delivered"] != true || metadata["paging_required"] != true {
		t.Fatalf("duplicate metadata = %#v, want already_delivered and paging_required", metadata)
	}
	handle, ok := metadata["handle"].(string)
	if !ok || len(handle) != 43 {
		t.Fatalf("duplicate handle = %#v, want a 43-character handle", metadata["handle"])
	}
	content := pagingTextContent(t, result)
	if content == "" || !utf8.ValidString(content) {
		t.Fatalf("duplicate preview length=%d valid_utf8=%v, want non-empty valid UTF-8", len(content), utf8.ValidString(content))
	}
	return handle
}

func assertNotDuplicateReference(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	if _, exists := pagingMeta(result)["already_delivered"]; exists {
		t.Fatalf("result unexpectedly became a duplicate reference: %#v", pagingMeta(result))
	}
}

func retainedPagingPayload(t *testing.T, harness *progressiveSessionHarness, handle string) []byte {
	t.Helper()
	store := harness.surface.results
	store.mu.Lock()
	entry := store.entries[handle]
	var payload []byte
	if entry != nil {
		payload = append([]byte(nil), entry.payload...)
	}
	store.mu.Unlock()
	if entry == nil {
		t.Fatalf("retained entry %q is missing", handle)
	}
	return payload
}
