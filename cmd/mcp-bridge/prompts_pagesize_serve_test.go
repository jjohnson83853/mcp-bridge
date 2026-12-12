package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Deviation from the named harness: startHybridBridge...PageSize uses
// fakeUpstreamReadAndWriteTools, which registers tools only and has no
// prompts, so it cannot publish prompts/list entries. This file therefore
// drives the same real composition root (serveWithToolPageSize, bound 1)
// with the prompts-capable stub pattern from prompts_acceptance_test.go
// (newPromptUpstream) and its session paging loop, via connectBridgePrompts.
//
// AC7 scope (Critic C2): serve.go:185 is the one exempt site, now
// constructing NewMCPServerWithPageSize(pageSize). Every remaining
// NewMCPServer() site delegates to NewMCPServerWithPageSize(0) (T1) and is
// covered by the internal/service + cmd regression runs, not re-asserted
// here; this test only proves the serve seam forwards the bound.
//
// Discriminating assertion (RED): if serve.go still constructed the
// unbounded NewMCPServer(), SDK default page size 1000 would return all
// 3 prompts in one page and the `> 1` page check below would fail.
func TestPromptPageSizeServeBoundOneTraversal(t *testing.T) {
	ctx, httpURL, operationsURL := startPromptPageSizeBridge1(t)

	session := connectBridgePrompts(t, ctx, httpURL+"/mcp", nil)
	defer session.Close()

	rawNames := []string{"page-one", "page-two", "page-three"}
	expected := make(map[string]bool, len(rawNames))
	for _, raw := range rawNames {
		expected[core.PromptPublicName("alpha", raw)] = true
	}

	// Wait until at least one prompt is published (catalog discovery is async).
	waitFor(t, "first prompt to be published", func() bool {
		page, err := session.ListPrompts(ctx, nil)
		return err == nil && len(page.Prompts) == 1
	})

	// AC2: bound 1 — every page <=1, complete duplicate-free union,
	// empty terminal cursor.
	seen := make(map[string]bool, len(expected))
	cursor := ""
	pages := 0
	for {
		var params *mcp.ListPromptsParams
		if cursor != "" {
			params = &mcp.ListPromptsParams{Cursor: cursor}
		}
		page, err := session.ListPrompts(ctx, params)
		if err != nil {
			t.Fatalf("prompts/list page %d: %v", pages+1, err)
		}
		pages++
		if len(page.Prompts) > 1 {
			t.Fatalf("prompts/list page %d returned %d prompts; want at most 1 under serveWithToolPageSize bound 1 (unbounded NewMCPServer would return all %d in one page)", pages, len(page.Prompts), len(expected))
		}
		if pages == 1 && page.NextCursor == "" && len(expected) > 1 {
			t.Fatal("first prompts/list page omitted next cursor with more pages remaining")
		}
		for _, prompt := range page.Prompts {
			if seen[prompt.Name] {
				t.Errorf("prompts/list duplicated %q across pages", prompt.Name)
			}
			seen[prompt.Name] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
		if pages > 10 {
			t.Fatalf("prompts/list traversal did not terminate after %d pages", pages)
		}
	}
	if pages != len(expected) {
		t.Fatalf("prompts/list used %d pages; want %d (one per prompt at bound 1)", pages, len(expected))
	}
	for name := range expected {
		if !seen[name] {
			t.Errorf("prompts/list traversal omitted %q; got %v", name, seen)
		}
	}
	for name := range seen {
		if !expected[name] {
			t.Errorf("prompts/list traversal returned unexpected prompt %q", name)
		}
	}

	// AC6: tools/list custom pagination unchanged under the same bound 1:
	// each page <=1, duplicate-free, complete core set, empty terminal cursor.
	coreTools := []string{
		catalog.ToolSearchTools,
		catalog.ToolDescribeTool,
		catalog.ToolCallTool,
		catalog.ToolRetrieveResult,
		catalog.ToolExposeTools,
	}
	toolSeen := make(map[string]bool, len(coreTools))
	toolCursor := ""
	toolPages := 0
	for {
		var params *mcp.ListToolsParams
		if toolCursor != "" {
			params = &mcp.ListToolsParams{Cursor: toolCursor}
		}
		page, err := session.ListTools(ctx, params)
		if err != nil {
			t.Fatalf("tools/list page %d: %v", toolPages+1, err)
		}
		toolPages++
		if len(page.Tools) > 1 {
			t.Fatalf("tools/list page %d has %d tools; want at most 1", toolPages, len(page.Tools))
		}
		for _, tool := range page.Tools {
			if toolSeen[tool.Name] {
				t.Errorf("tools/list duplicated %q across pages", tool.Name)
			}
			toolSeen[tool.Name] = true
		}
		toolCursor = page.NextCursor
		if toolCursor == "" {
			break
		}
		if toolPages > 20 {
			t.Fatalf("tools/list traversal did not terminate after %d pages", toolPages)
		}
	}
	for _, name := range coreTools {
		if !toolSeen[name] {
			t.Errorf("tools/list traversal omitted core tool %q; got %v", name, toolSeen)
		}
	}
	if toolSeen["alpha__read"] {
		t.Error("tools/list exposed unpinned upstream tool alpha__read without search/expose (progressive reveal regression)")
	}

	// AC8: no new observability surface — existing catalog prompt gauge
	// records 3, and no page-size label/metric or prompt value leaks.
	waitFor(t, "bounded prompt metrics", func() bool {
		status, body, ok := probeBody(t, operationsURL+"/metrics")
		return ok && status == http.StatusOK && strings.Contains(body, "bridge_catalog_prompts 3")
	})
	_, body := getBody(t, operationsURL+"/metrics")
	for _, leak := range append(rawNames, core.PromptPublicName("alpha", rawNames[0]), "page_size", "pagesize") {
		if strings.Contains(body, leak) {
			t.Fatalf("unexpected %q in metrics exposition (new label/value leak): %s", leak, body)
		}
	}
}

// startPromptPageSizeBridge1 starts the real serve composition root with
// pageSize=1, modeled on startHybridBridgeWithProgressiveMetadataOverrides-
// PageSizeAndIdle (serve_hybrid_progressive_reveal_test.go:357) but with a
// prompts-capable upstream and no progressive-reveal pins/overrides.
func startPromptPageSizeBridge1(t *testing.T) (context.Context, string, string) {
	t.Helper()
	t.Setenv("SERVE_CLIENT_TOKEN", serveClientToken)
	t.Setenv("SERVE_EMBEDDING_KEY", serveEmbeddingKey)

	upstream := newPromptUpstream(t, "read", true)
	t.Cleanup(upstream.close)
	upstream.addPrompt("page-one", "first page-size prompt", "one")
	upstream.addPrompt("page-two", "second page-size prompt", "two")
	upstream.addPrompt("page-three", "third page-size prompt", "three")

	embeddings := fakeEmbeddings(t)
	httpAddress, operationsAddress := freeAddress(t), freeAddress(t)
	for attempts := 0; operationsAddress == httpAddress && attempts < 8; attempts++ {
		operationsAddress = freeAddress(t)
	}
	if operationsAddress == httpAddress {
		t.Fatal("could not choose distinct public and operations addresses")
	}

	directory := t.TempDir()
	configPath := filepath.Join(directory, "bridge.yaml")
	writeBridgeConfig(
		t,
		configPath,
		httpAddress,
		operationsAddress,
		filepath.Join(directory, "state"),
		embeddings.URL,
		[]bridgeServerSpec{{id: "alpha", endpoint: upstream.address()}},
	)
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("write bridge config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stdout := &syncWriter{}
	stderr := &syncWriter{}
	done := make(chan error, 1)
	go func() {
		done <- serveWithToolPageSize(ctx, configPath, stdout, stderr, 1)
	}()
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		cancel()
		select {
		case err := <-done:
			stopped = true
			if err != nil {
				t.Fatalf("run error: %v (stderr=%s)", err, stderr.String())
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the process did not shut down after cancellation")
		}
	})
	waitFor(t, "readiness of the configured server", func() bool {
		status, body, ok := probeBody(t, "http://"+operationsAddress+"/readyz")
		return ok && status == http.StatusOK && strings.Contains(body, `"status":"ready"`) && strings.Contains(body, "alpha")
	})
	return ctx, "http://" + httpAddress, "http://" + operationsAddress
}
