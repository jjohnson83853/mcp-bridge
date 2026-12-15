package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
)

// TestProductionEmbedderCarriesVocabulary pins AC3's wiring half: the
// provider-backed embedder renders Document.Vocabulary into its input text
// (even under a long description) and stamps the vocabulary-bearing content
// hash that indexedToolRows derives.
func TestProductionEmbedderCarriesVocabulary(t *testing.T) {
	document := search.Document{
		ServerID: "alpha", RawName: "read", PublicName: "alpha__read",
		Description: strings.Repeat("d", 5000),
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Vocabulary:  []string{"gpucluster"},
	}
	provider := &capturingEmbedProvider{vectors: [][]float64{{0.1, 0.2}}}
	fn := embedder(provider, search.ModelIdentity{Provider: "openai-compatible", Model: "m", Dimensions: 2}, config.EmbeddingSettings{Timeout: time.Second, Dimensions: 2}, 256)
	rows, err := fn([]search.Document{document})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(provider.inputs) != 1 {
		t.Fatalf("rows=%d inputs=%d, want 1/1", len(rows), len(provider.inputs))
	}
	if !strings.Contains(provider.inputs[0], "gpucluster") {
		t.Fatal("provider input lost the vocabulary segment")
	}
	want := search.ContentHashWithVocabulary(document.RawName, document.Description, document.InputSchema, document.Vocabulary, 256)
	if rows[0].ContentHash != want {
		t.Fatalf("ContentHash = %q; want vocabulary hash %q", rows[0].ContentHash, want)
	}
}
