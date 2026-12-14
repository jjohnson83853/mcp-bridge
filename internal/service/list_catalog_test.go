package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

const listCatalogConfigText = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: LISTCAT_ALPHA_SECRET}
  - id: zeta
    endpoint: https://zeta.invalid/mcp
    credentials:
      bearer: {env: LISTCAT_ZETA_SECRET}
client_auth:
  bearer_tokens:
    - {env: LISTCAT_CLIENT_TOKEN}
pins:
  - {server: alpha, tool: audit}
`

func listCatalogConfig(t *testing.T) *config.Config {
	t.Helper()
	return listCatalogConfigWithPin(t, "audit")
}

func listCatalogConfigWithPin(t *testing.T, pin string) *config.Config {
	t.Helper()
	t.Setenv("LISTCAT_ALPHA_SECRET", "alpha-secret")
	t.Setenv("LISTCAT_ZETA_SECRET", "zeta-secret")
	t.Setenv("LISTCAT_CLIENT_TOKEN", "client-token")
	text := strings.Replace(listCatalogConfigText, "tool: audit", "tool: "+pin, 1)
	cfg, err := config.Parse([]byte(text), "list-catalog-test.yaml")
	if err != nil {
		t.Fatalf("parse list_catalog test config: %v", err)
	}
	return cfg
}

func listCatalogDeps(defs map[string][]core.ToolDefinition) ReloadDeps {
	return ReloadDeps{
		Discover: func(server config.Server) ([]core.ToolDefinition, error) {
			return defs[server.ID], nil
		},
		NewClient: func(config.Server) (core.Upstream, error) {
			return &progressiveTestUpstream{}, nil
		},
		ModelIdentityDigest: strings.Repeat("a", 64),
		Now:                 func() time.Time { return time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC) },
	}
}

type listCatalogWantEntry struct {
	toolName string
	readOnly any
}

func listCatalogFixtureDefs() map[string][]core.ToolDefinition {
	ann := func(raw string) core.ToolMetadata {
		return core.ToolMetadata{Annotations: json.RawMessage(raw)}
	}
	return map[string][]core.ToolDefinition{
		"alpha": {
			{RawName: "audit", Description: "audit log", InputSchema: json.RawMessage(`{"type":"object"}`)},
			{RawName: "read", Description: "read row", InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: ann(`{"readOnlyHint":true}`)},
			{RawName: "write", Description: "write row", InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: ann(`{"readOnlyHint":false}`)},
		},
		"zeta": {
			{RawName: "fetch", Description: "fetch row", InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: ann(`{}`)},
			{RawName: "purge", Description: "purge row", InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: ann(`{"readOnlyHint":false}`)},
		},
	}
}

func listCatalogWantEntries() []listCatalogWantEntry {
	return []listCatalogWantEntry{
		{"alpha__audit", nil},
		{"alpha__read", true},
		{"alpha__write", false},
		{"zeta__fetch", nil},
		{"zeta__purge", false},
	}
}

// listCatalogOrdered returns the hand-written entries in AD6 order: the
// stable public-name (core.PublicName hash) order Bindings() emits. The
// tri-state expectations stay hand-written per tool name.
func listCatalogOrdered(entries []listCatalogWantEntry) []listCatalogWantEntry {
	ordered := append([]listCatalogWantEntry(nil), entries...)
	sort.SliceStable(ordered, func(i, j int) bool {
		serverI, rawI, _ := strings.Cut(ordered[i].toolName, "__")
		serverJ, rawJ, _ := strings.Cut(ordered[j].toolName, "__")
		return core.PublicName(serverI, rawI) < core.PublicName(serverJ, rawJ)
	})
	return ordered
}

func newListCatalogHarness(t *testing.T, defs map[string][]core.ToolDefinition) *progressiveSessionHarness {
	t.Helper()
	return newProgressiveSessionHarness(t,
		withProgressiveHarnessConfig(listCatalogConfig(t)),
		withProgressiveHarnessDeps(listCatalogDeps(defs)))
}

func callListCatalog(t *testing.T, harness *progressiveSessionHarness, sessionID, arguments string) *mcp.CallToolResult {
	t.Helper()
	response := harness.send(t, http.MethodPost, sessionID, pagingToolCallBody(catalog.ToolListCatalog, arguments), nil)
	return decodePagingToolResult(t, response)
}

func listCatalogPayload(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("list_catalog structuredContent = %T (%v); want an object", result.StructuredContent, result.StructuredContent)
	}
	return payload
}

func listCatalogEntries(t *testing.T, payload map[string]any) []map[string]any {
	t.Helper()
	raw, ok := payload["tools"].([]any)
	if !ok {
		t.Fatalf("tools = %T (%v); want an array", payload["tools"], payload["tools"])
	}
	entries := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("tools entry = %T (%v); want an object", item, item)
		}
		if len(entry) != 2 {
			t.Fatalf("tools entry = %v; want exactly {tool_name, read_only}", entry)
		}
		if _, present := entry["read_only"]; !present {
			t.Fatalf("tools entry %v lacks the read_only key", entry)
		}
		entries = append(entries, entry)
	}
	return entries
}

func assertListCatalogEntries(t *testing.T, got []map[string]any, want []listCatalogWantEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("entries = %v; want %d entries %v", got, len(want), want)
	}
	for i, w := range want {
		if got[i]["tool_name"] != w.toolName {
			t.Errorf("entry %d tool_name = %v; want %q", i, got[i]["tool_name"], w.toolName)
		}
		if got[i]["read_only"] != w.readOnly {
			t.Errorf("entry %d (%s) read_only = %v; want %v", i, w.toolName, got[i]["read_only"], w.readOnly)
		}
	}
}

func TestListCatalogPagesConcatenateFilteredCatalog(t *testing.T) {
	harness := newListCatalogHarness(t, listCatalogFixtureDefs())
	sessionID := harness.initialize(t)
	revision := harness.assembly.CatalogRevision()
	want := listCatalogOrdered(listCatalogWantEntries())

	var joined []map[string]any
	for page, offset := range []int{0, 2, 4} {
		result := callListCatalog(t, harness, sessionID, fmt.Sprintf(`{"catalog_revision":%q,"limit":2,"offset":%d}`, revision, offset))
		if result.IsError {
			t.Fatalf("page %d (offset %d) failed: %v", page, offset, result.StructuredContent)
		}
		payload := listCatalogPayload(t, result)
		if payload["catalog_revision"] != revision {
			t.Errorf("page %d catalog_revision = %v; want %q", page, payload["catalog_revision"], revision)
		}
		if payload["total_count"] != float64(5) {
			t.Errorf("page %d total_count = %v; want 5", page, payload["total_count"])
		}
		if payload["limit"] != float64(2) || payload["offset"] != float64(offset) {
			t.Errorf("page %d limit/offset = %v/%v; want 2/%d", page, payload["limit"], payload["offset"], offset)
		}
		wantMore := page < 2
		if payload["has_more"] != wantMore {
			t.Errorf("page %d has_more = %v; want %v", page, payload["has_more"], wantMore)
		}
		joined = append(joined, listCatalogEntries(t, payload)...)
	}
	assertListCatalogEntries(t, joined, want)

	// Offset past the end: empty non-nil tools with the same total.
	result := callListCatalog(t, harness, sessionID, fmt.Sprintf(`{"limit":2,"offset":5}`))
	if result.IsError {
		t.Fatalf("offset-past-end failed: %v", result.StructuredContent)
	}
	payload := listCatalogPayload(t, result)
	if payload["total_count"] != float64(5) || payload["has_more"] != false {
		t.Errorf("offset-past-end total/has_more = %v/%v; want 5/false", payload["total_count"], payload["has_more"])
	}
	if entries := listCatalogEntries(t, payload); len(entries) != 0 {
		t.Errorf("offset-past-end entries = %v; want empty", entries)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, `"tools":[]`) {
		t.Errorf("offset-past-end text = %s; want tools:[] present", text)
	}
}

func TestListCatalogDefaultsAndServersFilter(t *testing.T) {
	harness := newListCatalogHarness(t, listCatalogFixtureDefs())
	sessionID := harness.initialize(t)

	result := callListCatalog(t, harness, sessionID, `{}`)
	if result.IsError {
		t.Fatalf("defaults call failed: %v", result.StructuredContent)
	}
	payload := listCatalogPayload(t, result)
	if payload["limit"] != float64(50) || payload["offset"] != float64(0) || payload["has_more"] != false {
		t.Errorf("defaults limit/offset/has_more = %v/%v/%v; want 50/0/false", payload["limit"], payload["offset"], payload["has_more"])
	}
	assertListCatalogEntries(t, listCatalogEntries(t, payload), listCatalogOrdered(listCatalogWantEntries()))

	// Empty servers array is absent; a named server filters before paging.
	result = callListCatalog(t, harness, sessionID, `{"servers":[],"limit":100}`)
	if result.IsError {
		t.Fatalf("empty-servers call failed: %v", result.StructuredContent)
	}
	if got := listCatalogPayload(t, result)["total_count"]; got != float64(5) {
		t.Errorf("empty-servers total_count = %v; want 5", got)
	}
	result = callListCatalog(t, harness, sessionID, `{"servers":["zeta"]}`)
	if result.IsError {
		t.Fatalf("servers-filter call failed: %v", result.StructuredContent)
	}
	payload = listCatalogPayload(t, result)
	if payload["total_count"] != float64(2) {
		t.Errorf("servers-filter total_count = %v; want 2", payload["total_count"])
	}
	assertListCatalogEntries(t, listCatalogEntries(t, payload), listCatalogOrdered([]listCatalogWantEntry{{"zeta__fetch", nil}, {"zeta__purge", false}}))
}

func TestListCatalogAdmissionFailures(t *testing.T) {
	harness := newListCatalogHarness(t, listCatalogFixtureDefs())
	sessionID := harness.initialize(t)
	revision := harness.assembly.CatalogRevision()
	stale := strings.Repeat("b", 64)
	if stale == revision {
		stale = strings.Repeat("c", 64)
	}
	cases := []struct {
		name      string
		arguments string
		wantCode  string
	}{
		{"malformed revision", `{"catalog_revision":"not-hex"}`, "invalid_arguments"},
		{"mismatched revision", fmt.Sprintf(`{"catalog_revision":%q}`, stale), "catalog_changed"},
		{"unknown server", `{"servers":["nosuch"]}`, "invalid_filter"},
		{"limit zero", `{"limit":0}`, "invalid_arguments"},
		{"limit too large", `{"limit":101}`, "invalid_arguments"},
		{"negative offset", `{"offset":-1}`, "invalid_arguments"},
		{"unknown field", `{"bogus":1}`, "invalid_arguments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := callListCatalog(t, harness, sessionID, tc.arguments)
			if !result.IsError {
				t.Fatalf("list_catalog accepted %s: %v", tc.name, result.StructuredContent)
			}
			payload := listCatalogPayload(t, result)
			if payload["code"] != tc.wantCode {
				t.Errorf("code = %v; want %q (payload %v)", payload["code"], tc.wantCode, payload)
			}
		})
	}
}

func TestListCatalogPolicySilentFiltering(t *testing.T) {
	h := newAuthzHarness(t)
	result, err := h.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      catalog.ToolListCatalog,
		Arguments: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("list_catalog transport: %v", err)
	}
	if result.IsError {
		t.Fatalf("policy list_catalog failed: %+v", result.StructuredContent)
	}
	payload, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent = %T; want an object", result.StructuredContent)
	}
	// readerPrincipal is granted only alpha/new: no hidden-count leak.
	if payload["total_count"] != float64(1) {
		t.Errorf("total_count = %v; want post-filter 1", payload["total_count"])
	}
	tools, ok := payload["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %v; want exactly the granted tool", payload["tools"])
	}
	entry, ok := tools[0].(map[string]any)
	if !ok || entry["tool_name"] != "alpha__new" {
		t.Fatalf("entry = %v; want alpha__new", tools[0])
	}
	if _, present := entry["read_only"]; !present {
		t.Errorf("entry %v lacks read_only", entry)
	}
	if denials := h.metricCount("list_catalog", "oauth"); denials != 0 {
		t.Errorf("authorization denials = %d; want silent filtering with no denial metric", denials)
	}
}

func TestListCatalogLateOwnerRevalidation(t *testing.T) {
	defs := listCatalogFixtureDefs()
	harness := newListCatalogHarness(t, defs)
	sessionID := harness.initialize(t)
	candidate := listCatalogConfig(t)
	hookCalls := 0
	var interleaveErr string
	harness.surface.testAfterDiscoveryAdmission = func() {
		hookCalls++
		if _, err := harness.surface.runtime.Reload(candidate, listCatalogDeps(defs)); err != nil {
			interleaveErr = err.Error()
		}
	}
	t.Cleanup(func() { harness.surface.testAfterDiscoveryAdmission = nil })

	result := callListCatalog(t, harness, sessionID, `{}`)
	if interleaveErr != "" {
		t.Fatalf("interleaved reload: %s", interleaveErr)
	}
	if hookCalls != 1 {
		t.Fatalf("post-work admission hook calls = %d; want 1", hookCalls)
	}
	if !result.IsError {
		t.Fatalf("list_catalog succeeded after late publication: %v", result.StructuredContent)
	}
	payload := listCatalogPayload(t, result)
	if payload["code"] != "catalog_changed" {
		t.Fatalf("code = %v; want catalog_changed (payload %v)", payload["code"], payload)
	}
}

func TestListCatalogOverCeilingReconstructsViaRetrieveResult(t *testing.T) {
	const count = 30
	defs := map[string][]core.ToolDefinition{}
	want := make([]listCatalogWantEntry, 0, count)
	for i := 1; i <= count; i++ {
		rawName := fmt.Sprintf("tool_%02d_long_name", i)
		var metadata core.ToolMetadata
		var readOnly any
		switch i % 3 {
		case 0:
			metadata = core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":true}`)}
			readOnly = true
		case 1:
			metadata = core.ToolMetadata{Annotations: json.RawMessage(`{"readOnlyHint":false}`)}
			readOnly = false
		default:
			readOnly = nil
		}
		defs["alpha"] = append(defs["alpha"], core.ToolDefinition{
			RawName: rawName, Description: "bulk tool", InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: metadata,
		})
		want = append(want, listCatalogWantEntry{"alpha__" + rawName, readOnly})
	}
	defs["zeta"] = nil
	harness := newProgressiveSessionHarness(t,
		withProgressiveHarnessConfig(listCatalogConfigWithPin(t, "tool_01_long_name")),
		withProgressiveHarnessDeps(listCatalogDeps(defs)))
	configurePagingTestSurface(harness, nil)
	sessionID := harness.initialize(t)
	revision := harness.assembly.CatalogRevision()

	preview := callListCatalog(t, harness, sessionID, `{"limit":100}`)
	if preview.IsError {
		t.Fatalf("over-ceiling list_catalog failed: %v", preview.StructuredContent)
	}
	metadata := pagingMeta(preview)
	if metadata["paging_required"] != true {
		t.Fatalf("preview metadata = %#v; want paging_required (tool must deliver through boundedCallToolResult)", metadata)
	}
	handle, ok := metadata["handle"].(string)
	if !ok || len(handle) != 43 {
		t.Fatalf("preview handle = %#v; want 43 characters", metadata["handle"])
	}

	// Hand-built golden payload in the handler's alphabetical-key JSON.
	var entries strings.Builder
	for i, w := range listCatalogOrdered(want) {
		if i > 0 {
			entries.WriteString(",")
		}
		ro := "null"
		if w.readOnly == true {
			ro = "true"
		} else if w.readOnly == false {
			ro = "false"
		}
		fmt.Fprintf(&entries, `{"read_only":%s,"tool_name":%s}`, ro, strconv.Quote(w.toolName))
	}
	payload := fmt.Sprintf(`{"catalog_revision":%q,"has_more":false,"limit":100,"offset":0,"tools":[%s],"total_count":%d}`, revision, entries.String(), count)
	golden := pagingTextResultGolden(payload)
	if len(golden) <= 1024 {
		t.Fatalf("golden bytes = %d; want more than the 1024-byte test ceiling", len(golden))
	}
	if metadata["total_bytes"] != float64(len(golden)) {
		t.Fatalf("total_bytes = %v; want %d", metadata["total_bytes"], len(golden))
	}

	var joined strings.Builder
	totalPages := 0
	for page := 1; ; page++ {
		result := retrievePagingTestPage(t, harness, sessionID, handle, page)
		meta := pagingMeta(result)
		if page == 1 {
			totalPages = int(meta["total_pages"].(float64))
		}
		joined.WriteString(result.Content[0].(*mcp.TextContent).Text)
		if meta["remaining_pages"] == float64(0) {
			break
		}
	}
	if totalPages < 2 {
		t.Fatalf("total_pages = %d; want multiple", totalPages)
	}
	if joined.String() != golden {
		t.Fatalf("reconstructed bytes differ from golden:\ngot  %q\nwant %q", joined.String(), golden)
	}
}

func listCatalogLogRecords(t *testing.T, out, errOut *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()+errOut.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode log record: %v", err)
		}
		if record["event"] == "mcp_complete" && record["operation"] == "list_catalog" {
			records = append(records, record)
		}
	}
	return records
}

func TestListCatalogLogging(t *testing.T) {
	harness := newListCatalogHarness(t, listCatalogFixtureDefs())
	var out, errOut bytes.Buffer
	harness.surface.logger = observe.NewLogger(&out, &errOut)
	sessionID := harness.initialize(t)

	result := callListCatalog(t, harness, sessionID, `{}`)
	if result.IsError {
		t.Fatalf("logging success call failed: %v", result.StructuredContent)
	}
	records := listCatalogLogRecords(t, &out, &errOut)
	if len(records) != 1 {
		t.Fatalf("success list_catalog mcp_complete records = %d; want exactly 1 (all: %s)", len(records), out.String())
	}
	if records[0]["level"] != "info" || records[0]["outcome"] != "success" {
		t.Errorf("success record level/outcome = %v/%v; want info/success", records[0]["level"], records[0]["outcome"])
	}
	if _, leaked := records[0]["error"]; leaked {
		t.Errorf("success record carries an error: %v", records[0]["error"])
	}

	stale := strings.Repeat("b", 64)
	if stale == harness.assembly.CatalogRevision() {
		stale = strings.Repeat("c", 64)
	}
	cases := []struct {
		arguments string
		wantCode  string
	}{
		{`{"catalog_revision":"not-hex"}`, "invalid_arguments"},
		{fmt.Sprintf(`{"catalog_revision":%q}`, stale), "catalog_changed"},
		{`{"servers":["nosuch"]}`, "invalid_filter"},
		{`{"limit":0}`, "invalid_arguments"},
	}
	for _, tc := range cases {
		out.Reset()
		errOut.Reset()
		result := callListCatalog(t, harness, sessionID, tc.arguments)
		if !result.IsError {
			t.Fatalf("failure call %s unexpectedly succeeded", tc.arguments)
		}
		records := listCatalogLogRecords(t, &out, &errOut)
		if len(records) != 1 {
			t.Fatalf("%s: warn records = %d; want exactly 1 (stdout %q stderr %q)", tc.arguments, len(records), out.String(), errOut.String())
		}
		rec := records[0]
		errObj, ok := rec["error"].(map[string]any)
		if rec["level"] != "warn" || !ok || errObj["code"] != tc.wantCode {
			t.Errorf("%s: record level/error = %v/%v; want warn/%q", tc.arguments, rec["level"], rec["error"], tc.wantCode)
		}
	}
}
