package search

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestBM25VocabularyTagOnlyQuery pins AC3 (keyword half): a query matching
// only a tag ranks the tagged tool first through the real BM25 index over
// Document.Vocabulary.
func TestBM25VocabularyTagOnlyQuery(t *testing.T) {
	documents := []Document{
		{ServerID: "alpha", RawName: "read", PublicName: "alpha__read", Description: "fetch a file", Vocabulary: []string{"gpucluster"}},
		{ServerID: "beta", RawName: "write", PublicName: "beta__write", Description: "store an object"},
	}
	ranked := newBM25Index(documents, DefaultIndexedTextMaxChars).rank(tokenize("gpucluster"), DefaultBM25K1, DefaultBM25B)
	if len(ranked) == 0 || ranked[0] != 0 {
		t.Fatalf("tag-only BM25 ranking = %v; want tagged document 0 first", ranked)
	}
}

// TestVocabularySurvivesLongDescription pins AC3 second half: the vocabulary
// segment is exempt from the rune budget, so a 100k-rune description cannot
// crowd a tag out of the indexed text or its content hash.
func TestVocabularySurvivesLongDescription(t *testing.T) {
	long := strings.Repeat("word ", 21000) // >100k runes
	document := Document{
		ServerID: "alpha", RawName: "read", PublicName: "alpha__read",
		Description: long, Vocabulary: []string{"gpucluster"},
	}
	text := FormatIndexedTextWithVocabulary(document.RawName, document.Description, nil, document.Vocabulary, DefaultIndexedTextMaxChars)
	if !strings.Contains(text, "gpucluster") {
		t.Fatal("vocabulary segment crowded out by the long description")
	}
	ranked := newBM25Index([]Document{document, {ServerID: "beta", RawName: "write", PublicName: "beta__write", Description: "other"}}, DefaultIndexedTextMaxChars).rank(tokenize("gpucluster"), DefaultBM25K1, DefaultBM25B)
	if len(ranked) == 0 || ranked[0] != 0 {
		t.Fatalf("tag BM25 ranking under long description = %v; want tagged document first", ranked)
	}
	if ContentHashWithVocabulary("read", "desc", nil, []string{"gpucluster"}, 0) ==
		ContentHashWithVocabulary("read", "desc", nil, nil, 0) {
		t.Fatal("content hash ignores vocabulary")
	}
}

// TestVocabularyEmptyKeepsLegacyTextAndHash pins backward compatibility: with
// no vocabulary the formatter and hash are byte-identical to the v2 forms.
func TestVocabularyEmptyKeepsLegacyTextAndHash(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"the path"}}}`)
	if got, want := FormatIndexedTextWithVocabulary("read", "desc", schema, nil, 4096),
		FormatIndexedText("read", "desc", schema, 4096); got != want {
		t.Fatalf("empty-vocabulary text = %q; want legacy %q", got, want)
	}
	if got, want := ContentHashWithVocabulary("read", "desc", schema, nil, 4096),
		ContentHash("read", "desc", schema, 4096); got != want {
		t.Fatalf("empty-vocabulary hash = %q; want legacy %q", got, want)
	}
}
