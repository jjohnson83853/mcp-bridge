package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// metadataUpstreamServer serves the alpha read tool with the full supported
// upstream metadata set: title, annotations with explicit false pointer hints,
// icons and supported _meta keys.
func metadataUpstreamServer(t *testing.T) *httptest.Server {
	t.Helper()
	destructiveFalse := false
	server := mcp.NewServer(&mcp.Implementation{Name: "alpha", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        "read",
		Description: "Read a file from disk",
		Title:       "Read a file",
		InputSchema: json.RawMessage(readToolSchema),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Read",
			ReadOnlyHint:    true,
			DestructiveHint: &destructiveFalse,
			IdempotentHint:  true,
		},
		Icons: []mcp.Icon{{Source: "https://example.test/read.svg", MIMEType: "image/svg+xml"}},
		Meta:  mcp.Meta{"audience": []any{"user"}},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "ok"}},
		}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true},
	))
	t.Cleanup(httpServer.Close)
	return httpServer
}

// listedTool is the wire shape of one tools/list entry the source roundtrip
// asserts on.
type listedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Title       string          `json:"title"`
	Annotations json.RawMessage `json:"annotations"`
	Icons       json.RawMessage `json:"icons"`
}

// TestServeHybridMetadataSourceRoundTrip verifies on the real /mcp seam that
// the pinned alpha__read tool reaches clients with its full SDK-normalized
// source metadata: tools/list carries annotations, title and icons, and
// describe_tool reports the upstream metadata verbatim.
func TestServeHybridMetadataSourceRoundTrip(t *testing.T) {
	ctx, httpURL, _, _ := startHybridBridgeWithUpstream(t, metadataUpstreamServer(t))
	client := &http.Client{Timeout: 5 * time.Second}

	response, body := mcpSend(t, ctx, client, httpURL, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"metadata-source-client","version":"1"}}}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d; want 200 (body=%s)", response.StatusCode, body)
	}
	session := response.Header.Get("Mcp-Session-Id")
	if session == "" {
		t.Fatal("initialize omitted Mcp-Session-Id")
	}
	response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("initialized notification status = %d; want 202 (body=%s)", response.StatusCode, body)
	}

	response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("tools/list status = %d; want 200 (body=%s)", response.StatusCode, body)
	}
	payload := ssePayload(body)
	var envelope struct {
		Result *struct {
			Tools []listedTool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode tools/list response: %v (%s)", err, payload)
	}
	var preloaded *listedTool
	for index := range envelope.Result.Tools {
		if envelope.Result.Tools[index].Name == "alpha__read" {
			preloaded = &envelope.Result.Tools[index]
			break
		}
	}
	if preloaded == nil {
		t.Fatalf("tools/list omitted the pinned alpha__read tool: %s", payload)
	}
	if preloaded.Title != "Read a file" {
		t.Fatalf("tools/list title for alpha__read = %q; want %q", preloaded.Title, "Read a file")
	}
	if preloaded.Description != "Read a file from disk" {
		t.Fatalf("tools/list description for alpha__read = %q; want %q", preloaded.Description, "Read a file from disk")
	}
	if len(preloaded.Annotations) == 0 {
		t.Fatal("tools/list omitted annotations for alpha__read")
	}
	var annotations struct {
		Title       string `json:"title"`
		ReadOnly    *bool  `json:"readOnlyHint"`
		Destructive *bool  `json:"destructiveHint"`
		Idempotent  *bool  `json:"idempotentHint"`
	}
	if err := json.Unmarshal(preloaded.Annotations, &annotations); err != nil {
		t.Fatalf("decode alpha__read annotations: %v (%s)", err, preloaded.Annotations)
	}
	if annotations.Title != "Read" || annotations.ReadOnly == nil || !*annotations.ReadOnly || annotations.Idempotent == nil || !*annotations.Idempotent {
		t.Fatalf("alpha__read annotations lost the source hints: %s", preloaded.Annotations)
	}
	if annotations.Destructive == nil || *annotations.Destructive {
		t.Fatalf("alpha__read annotations lost the explicit destructiveHint false: %s", preloaded.Annotations)
	}
	if len(preloaded.Icons) == 0 {
		t.Fatal("tools/list omitted icons for alpha__read")
	}

	// Describe must answer with the same source metadata.
	response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_tools","arguments":{"query":"read"}}}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("search_tools status = %d; want 200 (body=%s)", response.StatusCode, body)
	}
	var search struct {
		Result *struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(ssePayload(body), &search); err != nil {
		t.Fatalf("decode search_tools response: %v (%s)", err, body)
	}
	var searchPayload struct {
		CatalogRevision string `json:"catalog_revision"`
		Results         []struct {
			ToolName string `json:"tool_name"`
		} `json:"results"`
	}
	if err := json.Unmarshal(search.Result.StructuredContent, &searchPayload); err != nil {
		t.Fatalf("decode search payload: %v (%s)", err, search.Result.StructuredContent)
	}
	if len(searchPayload.Results) == 0 {
		t.Fatalf("search_tools returned no results: %s", search.Result.StructuredContent)
	}
	revision := searchPayload.CatalogRevision
	toolName := ""
	for _, result := range searchPayload.Results {
		if result.ToolName == "alpha__read" {
			toolName = result.ToolName
			break
		}
	}
	if toolName == "" || len(revision) != 64 {
		t.Fatalf("search_tools did not return alpha__read with a revision: %s", search.Result.StructuredContent)
	}

	describe := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"describe_tool","arguments":{"tool_name":"` + toolName + `","catalog_revision":"` + revision + `"}}}`
	response, body = mcpSend(t, ctx, client, httpURL, session, describe)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("describe_tool status = %d; want 200 (body=%s)", response.StatusCode, body)
	}
	var described struct {
		Result *struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(ssePayload(body), &described); err != nil {
		t.Fatalf("decode describe response: %v (%s)", err, body)
	}
	var describePayload struct {
		Description string `json:"description"`
		Metadata    *struct {
			Title       string          `json:"title"`
			Annotations json.RawMessage `json:"annotations"`
			Icons       json.RawMessage `json:"icons"`
			Meta        json.RawMessage `json:"_meta"`
		} `json:"metadata"`
		UpstreamMetadata *struct {
			Title       string          `json:"title"`
			Annotations json.RawMessage `json:"annotations"`
			Icons       json.RawMessage `json:"icons"`
			Meta        json.RawMessage `json:"_meta"`
		} `json:"upstream_metadata"`
	}
	if err := json.Unmarshal(described.Result.StructuredContent, &describePayload); err != nil {
		t.Fatalf("decode describe payload: %v (%s)", err, described.Result.StructuredContent)
	}
	if describePayload.UpstreamMetadata == nil {
		t.Fatalf("describe omitted upstream_metadata: %s", described.Result.StructuredContent)
	}
	if describePayload.UpstreamMetadata.Title != "Read a file" {
		t.Fatalf("describe upstream_metadata title = %q; want %q", describePayload.UpstreamMetadata.Title, "Read a file")
	}
	if len(describePayload.UpstreamMetadata.Annotations) == 0 || len(describePayload.UpstreamMetadata.Icons) == 0 || len(describePayload.UpstreamMetadata.Meta) == 0 {
		t.Fatalf("describe upstream_metadata lost members: %+v", describePayload.UpstreamMetadata)
	}
	// An uncorrected pin presents the effective (source) metadata in
	// `metadata` with an explicit empty provenance list, and its describe
	// description agrees with the direct descriptor.
	if describePayload.Description != preloaded.Description {
		t.Errorf("describe description = %q; want the tools/list description %q", describePayload.Description, preloaded.Description)
	}
	if !strings.Contains(string(described.Result.StructuredContent), `"metadata_override_fields":[]`) {
		t.Errorf("describe omitted the explicit empty metadata_override_fields for the uncorrected pin: %s", described.Result.StructuredContent)
	}
	if describePayload.Metadata == nil {
		t.Errorf("describe omitted metadata for the uncorrected pin: %s", described.Result.StructuredContent)
	} else {
		if describePayload.Metadata.Title != describePayload.UpstreamMetadata.Title {
			t.Errorf("describe metadata title = %q; want the upstream title %q", describePayload.Metadata.Title, describePayload.UpstreamMetadata.Title)
		}
		var effectiveAnnotations struct {
			Destructive *bool `json:"destructiveHint"`
		}
		if err := json.Unmarshal(describePayload.Metadata.Annotations, &effectiveAnnotations); err != nil {
			t.Fatalf("decode describe metadata annotations: %v (%s)", err, describePayload.Metadata.Annotations)
		}
		if effectiveAnnotations.Destructive == nil || *effectiveAnnotations.Destructive {
			t.Errorf("describe metadata lost the explicit destructiveHint false: %s", describePayload.Metadata.Annotations)
		}
		if string(describePayload.Metadata.Annotations) != string(describePayload.UpstreamMetadata.Annotations) {
			t.Errorf("describe metadata annotations = %s; want the upstream annotations %s", describePayload.Metadata.Annotations, describePayload.UpstreamMetadata.Annotations)
		}
	}
}

// metadataRestartUpstreamServer is metadataUpstreamServer plus a
// repairable output schema, so the restart test can assert the output
// schema field alongside the rest of the supported metadata set.
func metadataRestartUpstreamServer(t *testing.T) *httptest.Server {
	t.Helper()
	destructiveFalse := false
	server := mcp.NewServer(&mcp.Implementation{Name: "alpha", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:         "read",
		Description:  "Read a file from disk",
		Title:        "Read a file",
		InputSchema:  json.RawMessage(readToolSchema),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"content":{"type":"string"}}}`),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Read",
			ReadOnlyHint:    true,
			DestructiveHint: &destructiveFalse,
			IdempotentHint:  true,
		},
		Icons: []mcp.Icon{{Source: "https://example.test/read.svg", MIMEType: "image/svg+xml"}},
		Meta:  mcp.Meta{"audience": []any{"user"}},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "ok"}},
		}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true},
	))
	t.Cleanup(httpServer.Close)
	return httpServer
}

// TestServeHybridMetadataRestartFullFieldPreservation closes
// INV-AC2-RESTART-FULLFIELD: the full supported metadata field set
// (description/title/icons/annotations/_meta/output schema) of the pinned
// alpha__read tool must survive a bridge restart that admits the stored
// snapshot, on both tools/list and describe_tool, with the pinned view.
//
// Lifecycle boundary crossed: phase 1 runs one runContext bridge lifetime
// against a config/state directory, is cancelled and joined to exit 0, then
// phase 2 starts a fresh runContext lifetime against the SAME config path
// and SAME on-disk state directory (new listen addresses only). No
// in-memory assembly, projection, or tool surface is carried across; the
// durable snapshot file and the rewritten config are the only survivors,
// which is the closest restart equivalent this harness supports (an
// in-process runContext restart, not an OS-process restart).
func TestServeHybridMetadataRestartFullFieldPreservation(t *testing.T) {
	t.Setenv("SERVE_CLIENT_TOKEN", serveClientToken)
	t.Setenv("SERVE_EMBEDDING_KEY", serveEmbeddingKey)
	upstream := metadataRestartUpstreamServer(t)
	embeddings := fakeEmbeddings(t)

	directory := t.TempDir()
	configPath := filepath.Join(directory, "bridge.yaml")
	storageDirectory := filepath.Join(directory, "state")
	snapshotPath := filepath.Join(storageDirectory, "snapshot.json")

	writeConfig := func(httpAddress, operationsAddress string) {
		t.Helper()
		writeBridgeConfig(t, configPath, httpAddress, operationsAddress, storageDirectory, embeddings.URL,
			[]bridgeServerSpec{{id: "alpha", endpoint: upstream.URL}})
		config, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatalf("read fixture config: %v", err)
		}
		config = []byte(strings.Replace(string(config), "allowed_origins: []", `allowed_origins: ["https://allowed.example"]`, 1))
		config = []byte(strings.Replace(string(config), "pins: []", "pins:\n  - {server: alpha, tool: read}\n", 1))
		if err := os.WriteFile(configPath, config, 0600); err != nil {
			t.Fatalf("configure fixture origin policy: %v", err)
		}
	}

	type annotationHints struct {
		Title       string `json:"title"`
		ReadOnly    *bool  `json:"readOnlyHint"`
		Destructive *bool  `json:"destructiveHint"`
		Idempotent  *bool  `json:"idempotentHint"`
	}
	assertSourceHints := func(phase, surface string, raw json.RawMessage) {
		t.Helper()
		if len(raw) == 0 {
			t.Fatalf("%s %s omitted annotations", phase, surface)
		}
		var hints annotationHints
		if err := json.Unmarshal(raw, &hints); err != nil {
			t.Fatalf("%s %s decode annotations: %v (%s)", phase, surface, err, raw)
		}
		if hints.Title != "Read" || hints.ReadOnly == nil || !*hints.ReadOnly || hints.Idempotent == nil || !*hints.Idempotent {
			t.Fatalf("%s %s annotations lost the source hints: %s", phase, surface, raw)
		}
		if hints.Destructive == nil || *hints.Destructive {
			t.Fatalf("%s %s annotations lost the explicit destructiveHint false: %s", phase, surface, raw)
		}
	}
	assertSourceMeta := func(phase, surface string, raw json.RawMessage) {
		t.Helper()
		var meta map[string]any
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s %s decode _meta: %v (%s)", phase, surface, err, raw)
		}
		if audience, ok := meta["audience"].([]any); !ok || len(audience) != 1 || audience[0] != "user" {
			t.Fatalf("%s %s _meta lost the source audience: %s", phase, surface, raw)
		}
	}
	assertOutputSchema := func(phase, surface string, raw json.RawMessage) {
		t.Helper()
		var schema struct {
			Type       string `json:"type"`
			Properties struct {
				Content struct {
					Type string `json:"type"`
				} `json:"content"`
			} `json:"properties"`
		}
		if len(raw) == 0 || json.Unmarshal(raw, &schema) != nil || schema.Type != "object" || schema.Properties.Content.Type != "string" {
			t.Fatalf("%s %s lost the source output schema: %s", phase, surface, raw)
		}
	}

	// assertFullField runs initialize/tools/list/search/describe against one
	// bridge lifetime and asserts every supported field against the
	// hand-written source values above.
	assertFullField := func(phase string, ctx context.Context, httpURL string) {
		t.Helper()
		client := &http.Client{Timeout: 5 * time.Second}
		response, body := mcpSend(t, ctx, client, httpURL, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"metadata-restart-client","version":"1"}}}`)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s initialize status = %d; want 200 (body=%s)", phase, response.StatusCode, body)
		}
		session := response.Header.Get("Mcp-Session-Id")
		if session == "" {
			t.Fatalf("%s initialize omitted Mcp-Session-Id", phase)
		}
		response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("%s initialized notification status = %d; want 202 (body=%s)", phase, response.StatusCode, body)
		}

		response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s tools/list status = %d; want 200 (body=%s)", phase, response.StatusCode, body)
		}
		var listed struct {
			Result *struct {
				Tools []struct {
					Name         string          `json:"name"`
					Description  string          `json:"description"`
					Title        string          `json:"title"`
					Annotations  json.RawMessage `json:"annotations"`
					Icons        json.RawMessage `json:"icons"`
					Meta         json.RawMessage `json:"_meta"`
					OutputSchema json.RawMessage `json:"outputSchema"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(ssePayload(body), &listed); err != nil {
			t.Fatalf("%s decode tools/list response: %v (%s)", phase, err, ssePayload(body))
		}
		var pinned *struct {
			Name         string          `json:"name"`
			Description  string          `json:"description"`
			Title        string          `json:"title"`
			Annotations  json.RawMessage `json:"annotations"`
			Icons        json.RawMessage `json:"icons"`
			Meta         json.RawMessage `json:"_meta"`
			OutputSchema json.RawMessage `json:"outputSchema"`
		}
		for index := range listed.Result.Tools {
			if listed.Result.Tools[index].Name == "alpha__read" {
				pinned = &listed.Result.Tools[index]
				break
			}
		}
		if pinned == nil {
			t.Fatalf("%s tools/list omitted the pinned alpha__read tool: %s", phase, ssePayload(body))
		}
		if pinned.Description != "Read a file from disk" || pinned.Title != "Read a file" {
			t.Fatalf("%s tools/list description/title = %q/%q; want the source values", phase, pinned.Description, pinned.Title)
		}
		assertSourceHints(phase, "tools/list", pinned.Annotations)
		if !strings.Contains(string(pinned.Icons), "https://example.test/read.svg") || !strings.Contains(string(pinned.Icons), "image/svg+xml") {
			t.Fatalf("%s tools/list lost the source icons: %s", phase, pinned.Icons)
		}
		assertSourceMeta(phase, "tools/list", pinned.Meta)
		assertOutputSchema(phase, "tools/list", pinned.OutputSchema)

		// Search drives the revision describe is answered from, then
		// describe must present the same full field set through the
		// pinned view (metadata == upstream_metadata, empty provenance).
		response, body = mcpSend(t, ctx, client, httpURL, session, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_tools","arguments":{"query":"read"}}}`)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s search_tools status = %d; want 200 (body=%s)", phase, response.StatusCode, body)
		}
		var search struct {
			Result *struct {
				StructuredContent json.RawMessage `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal(ssePayload(body), &search); err != nil {
			t.Fatalf("%s decode search_tools response: %v (%s)", phase, err, ssePayload(body))
		}
		var searchPayload struct {
			CatalogRevision string `json:"catalog_revision"`
			Results         []struct {
				ToolName string `json:"tool_name"`
			} `json:"results"`
		}
		if err := json.Unmarshal(search.Result.StructuredContent, &searchPayload); err != nil {
			t.Fatalf("%s decode search payload: %v (%s)", phase, err, search.Result.StructuredContent)
		}
		foundRead := false
		for _, result := range searchPayload.Results {
			if result.ToolName == "alpha__read" {
				foundRead = true
				break
			}
		}
		if !foundRead || len(searchPayload.CatalogRevision) != 64 {
			t.Fatalf("%s search_tools did not return alpha__read with a revision: %s", phase, search.Result.StructuredContent)
		}

		describe := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"describe_tool","arguments":{"tool_name":"alpha__read","catalog_revision":"` + searchPayload.CatalogRevision + `"}}}`
		response, body = mcpSend(t, ctx, client, httpURL, session, describe)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s describe_tool status = %d; want 200 (body=%s)", phase, response.StatusCode, body)
		}
		var described struct {
			Result *struct {
				StructuredContent json.RawMessage `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal(ssePayload(body), &described); err != nil {
			t.Fatalf("%s decode describe response: %v (%s)", phase, err, ssePayload(body))
		}
		type metadataView struct {
			Title       string          `json:"title"`
			Annotations json.RawMessage `json:"annotations"`
			Icons       json.RawMessage `json:"icons"`
			Meta        json.RawMessage `json:"_meta"`
		}
		var describePayload struct {
			Description            string          `json:"description"`
			Pinned                 bool            `json:"pinned"`
			Metadata               *metadataView   `json:"metadata"`
			UpstreamMetadata       *metadataView   `json:"upstream_metadata"`
			MetadataOverrideFields json.RawMessage `json:"metadata_override_fields"`
			OutputSchema           json.RawMessage `json:"output_schema"`
		}
		if err := json.Unmarshal(described.Result.StructuredContent, &describePayload); err != nil {
			t.Fatalf("%s decode describe payload: %v (%s)", phase, err, described.Result.StructuredContent)
		}
		if describePayload.Description != "Read a file from disk" {
			t.Fatalf("%s describe description = %q; want the source description (%s)", phase, describePayload.Description, described.Result.StructuredContent)
		}
		if !describePayload.Pinned {
			t.Fatalf("%s describe pinned = false; want the pinned view (%s)", phase, described.Result.StructuredContent)
		}
		if string(describePayload.MetadataOverrideFields) != "[]" {
			t.Fatalf("%s describe metadata_override_fields = %s; want the explicit empty pinned provenance", phase, describePayload.MetadataOverrideFields)
		}
		if describePayload.Metadata == nil || describePayload.UpstreamMetadata == nil {
			t.Fatalf("%s describe omitted a metadata view: %s", phase, described.Result.StructuredContent)
		}
		for surface, view := range map[string]*metadataView{"metadata": describePayload.Metadata, "upstream_metadata": describePayload.UpstreamMetadata} {
			if view.Title != "Read a file" {
				t.Fatalf("%s describe %s title = %q; want %q", phase, surface, view.Title, "Read a file")
			}
			assertSourceHints(phase, "describe "+surface, view.Annotations)
			if !strings.Contains(string(view.Icons), "https://example.test/read.svg") || !strings.Contains(string(view.Icons), "image/svg+xml") {
				t.Fatalf("%s describe %s lost the source icons: %s", phase, surface, view.Icons)
			}
			assertSourceMeta(phase, "describe "+surface, view.Meta)
		}
		if string(describePayload.Metadata.Annotations) != string(describePayload.UpstreamMetadata.Annotations) {
			t.Fatalf("%s describe metadata annotations = %s; want the upstream annotations %s", phase, describePayload.Metadata.Annotations, describePayload.UpstreamMetadata.Annotations)
		}
		assertOutputSchema(phase, "describe", describePayload.OutputSchema)
	}

	runBridge := func(httpAddress, operationsAddress string) (context.Context, context.CancelFunc, chan int, *syncWriter) {
		t.Helper()
		writeConfig(httpAddress, operationsAddress)
		ctx, cancel := context.WithCancel(context.Background())
		stderr := &syncWriter{}
		done := make(chan int, 1)
		go func() { done <- runContext(ctx, []string{"--config", configPath}, &syncWriter{}, stderr) }()
		waitFor(t, "readiness of the configured server", func() bool {
			status, body, ok := probeBody(t, "http://"+operationsAddress+"/readyz")
			return ok && status == http.StatusOK && strings.Contains(body, `"status":"ready"`) && strings.Contains(body, "alpha")
		})
		return ctx, cancel, done, stderr
	}
	stopBridge := func(cancel context.CancelFunc, done chan int, stderr *syncWriter) {
		t.Helper()
		cancel()
		select {
		case status := <-done:
			if status != 0 {
				t.Fatalf("run status = %d; want 0 (stderr=%s)", status, stderr.String())
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the process did not shut down after cancellation")
		}
	}

	// Phase 1: first bridge lifetime discovers alpha__read and persists
	// the snapshot the restart must admit.
	httpAddress1, operationsAddress1 := freeAddress(t), freeAddress(t)
	ctx1, cancel1, done1, stderr1 := runBridge(httpAddress1, operationsAddress1)
	assertFullField("phase-1", ctx1, "http://"+httpAddress1)
	waitFor(t, "the durable snapshot to exist", func() bool {
		info, err := os.Stat(snapshotPath)
		return err == nil && info.Size() > 0
	})
	stopBridge(cancel1, done1, stderr1)

	// Phase 2: a fresh bridge lifetime over the same state directory
	// admits the stored snapshot at startup; every field must present
	// exactly as in phase 1.
	httpAddress2, operationsAddress2 := freeAddress(t), freeAddress(t)
	ctx2, cancel2, done2, stderr2 := runBridge(httpAddress2, operationsAddress2)
	defer stopBridge(cancel2, done2, stderr2)
	assertFullField("post-restart", ctx2, "http://"+httpAddress2)
}

// ssePayload extracts the first SSE data line of a response body, or returns
// the body unchanged when it is plain JSON.
func ssePayload(body []byte) []byte {
	payload := body
	if index := bytes.Index(payload, []byte("data: ")); index >= 0 {
		payload = payload[index+len("data: "):]
		if end := bytes.IndexByte(payload, '\n'); end >= 0 {
			payload = payload[:end]
		}
	}
	return payload
}
