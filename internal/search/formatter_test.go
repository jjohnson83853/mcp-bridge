package search_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jjohnson83853/mcp-bridge/internal/search"
)

func TestFormatIndexedTextIncludesSchemaSurface(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"type":{"enum":["fast","slow"]},"logql":{"description":"log query language","enum":[9007199254740993,true]},"region":{"description":"deployment region"}}}`)
	got := search.FormatIndexedText("query_logs", "query the log store", schema, 4096)
	want := "query_logs\nquery the log store\nlogql log query language 9007199254740993 true\nregion deployment region\ntype fast slow"
	if got != want {
		t.Fatalf("FormatIndexedText = %q\nwant %q", got, want)
	}
	// Empty description segment is skipped, not a blank line.
	got = search.FormatIndexedText("bare_tool", "", json.RawMessage(`{"properties":{"alpha":{"description":"first prop"}}}`), 4096)
	if want := "bare_tool\nalpha first prop"; got != want {
		t.Fatalf("empty-description rendering = %q; want %q", got, want)
	}
	// No schema at all renders name+description only.
	got = search.FormatIndexedText("bare_tool", "some description", nil, 4096)
	if got != "bare_tool\nsome description" {
		t.Fatalf("nil-schema rendering = %q; want %q", got, "bare_tool\nsome description")
	}
}

func TestFormatIndexedTextRespectsCharacterBudget(t *testing.T) {
	// Schema larger than both budgets, with multibyte runes to pin rune cuts.
	props := make(map[string]any, 40)
	for i := range 40 {
		props[fmt.Sprintf("prop%02d", i)] = map[string]any{
			"description": "café☃ fillerword " + strings.Repeat("longtoken ", 4),
		}
	}
	schemaBytes, err := json.Marshal(map[string]any{"properties": props})
	if err != nil {
		t.Fatal(err)
	}
	schema := json.RawMessage(schemaBytes)
	full := search.FormatIndexedText("budget_tool", "budget description", schema, 4096)
	truncated := search.FormatIndexedText("budget_tool", "budget description", schema, 256)
	if n := utf8.RuneCountInString(full); n > 4096 {
		t.Fatalf("4096-budget runes = %d; want <= 4096", n)
	}
	if n := utf8.RuneCountInString(truncated); n > 256 {
		t.Fatalf("256-budget runes = %d; want <= 256", n)
	}
	if len([]rune(full)) <= 256 {
		t.Fatalf("fixture unexpectedly fits in 256 runes (%d runes)", len([]rune(full)))
	}
	runes256 := []rune(truncated)
	runesFull := []rune(full)
	if string(runes256) != "" && string(runesFull[:len(runes256)]) != truncated {
		t.Fatalf("256 output is not a rune prefix of 4096 output")
	}
	if !utf8.ValidString(truncated) {
		t.Fatal("256 output is not valid UTF-8 (split rune)")
	}
	if strings.HasSuffix(truncated, "…") || strings.Contains(truncated, "...") && strings.HasSuffix(truncated, "...") {
		t.Fatalf("truncated output carries a marker: %q", truncated)
	}
}

func TestEffectiveIndexedTextMaxChars(t *testing.T) {
	cases := []struct{ raw, want int }{
		{-1, 4096}, {0, 4096}, {1, 256}, {255, 256}, {256, 256},
		{4096, 4096}, {16384, 16384}, {16385, 16384}, {99999, 16384},
	}
	for _, tc := range cases {
		if got := search.EffectiveIndexedTextMaxChars(tc.raw); got != tc.want {
			t.Errorf("EffectiveIndexedTextMaxChars(%d) = %d; want %d", tc.raw, got, tc.want)
		}
	}
	if got := (search.Config{}).EffectiveIndexedTextBudget(); got != 4096 {
		t.Errorf("Config{}.EffectiveIndexedTextBudget() = %d; want 4096", got)
	}
	if got := (search.Config{IndexedTextMaxChars: 1024}).EffectiveIndexedTextBudget(); got != 1024 {
		t.Errorf("Config{IndexedTextMaxChars:1024}.EffectiveIndexedTextBudget() = %d; want 1024", got)
	}
	// Admission is stricter than rendering normalization.
	for _, raw := range []int{255, 16385} {
		cfg := testConfig()
		cfg.IndexedTextMaxChars = raw
		snapshot := search.Snapshot{
			Revision: strings.Repeat("a", 64),
			Model:    model(),
			Documents: []search.Document{
				{ServerID: "s", RawName: "alpha", PublicName: "t_alpha", Description: "alpha tool"},
			},
			Backends: []search.Backend{{Server: "s"}},
		}
		if _, err := search.NewSearcher(snapshot, nil, cfg); err == nil {
			t.Errorf("NewSearcher with IndexedTextMaxChars=%d accepted; want validate error", raw)
		}
	}
}

func TestFormatIndexedTextPathologicalSchemasBounded(t *testing.T) {
	budget := 4096
	nameDesc := "toolx\ndesc x"
	check := func(t *testing.T, schema json.RawMessage, want string) {
		t.Helper()
		got := search.FormatIndexedText("toolx", "desc x", schema, budget)
		if n := utf8.RuneCountInString(got); n > budget {
			t.Fatalf("runes = %d; want <= %d (output %q)", n, budget, got)
		}
		if want != "" && got != want {
			t.Fatalf("rendering = %q; want %q", got, want)
		}
	}
	t.Run("invalid json", func(t *testing.T) {
		check(t, json.RawMessage(`{not json`), nameDesc)
	})
	t.Run("non-object root", func(t *testing.T) {
		check(t, json.RawMessage(`["array"]`), nameDesc)
	})
	t.Run("non-object properties", func(t *testing.T) {
		check(t, json.RawMessage(`{"properties":"nope"}`), nameDesc)
	})
	t.Run("non-object property values", func(t *testing.T) {
		check(t, json.RawMessage(`{"properties":{"flag":true,"count":42}}`), "toolx\ndesc x\ncount\nflag")
	})
	t.Run("enum entry kinds", func(t *testing.T) {
		check(t, json.RawMessage(`{"properties":{"mode":{"enum":[1,"two",true,false,null,{"a":1},[1,2],3.14]}}}`),
			"toolx\ndesc x\nmode 1 two true false 3.14")
	})
	t.Run("deep nesting", func(t *testing.T) {
		deep := strings.Repeat(`{"a":`, 10000) + `"nestedonlytoken"` + strings.Repeat("}", 10000)
		schema := json.RawMessage(`{"properties":{"deep":{"nested":` + deep + `}}}`)
		got := search.FormatIndexedText("toolx", "desc x", schema, budget)
		if n := utf8.RuneCountInString(got); n > budget {
			t.Fatalf("deep-nesting runes = %d; want <= %d", n, budget)
		}
		if strings.Contains(got, "nestedonlytoken") {
			t.Fatalf("nested-only token leaked into rendering: %q", got)
		}
	})
	t.Run("huge enum", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"properties":{"big":{"enum":[`)
		for i := range 100000 {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%d", i)
		}
		b.WriteString(`]}}}`)
		got := search.FormatIndexedText("toolx", "desc x", json.RawMessage(b.String()), budget)
		if n := utf8.RuneCountInString(got); n > budget {
			t.Fatalf("huge-enum runes = %d; want <= %d", n, budget)
		}
	})
	t.Run("oversized schema", func(t *testing.T) {
		bigDesc := strings.Repeat("a", search.MaxIndexedSchemaBytes) + "oversizedtokenzz"
		schemaBytes, err := json.Marshal(map[string]any{
			"properties": map[string]any{"bigprop": map[string]any{"description": bigDesc}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(schemaBytes) <= search.MaxIndexedSchemaBytes {
			t.Fatalf("fixture schema %d bytes not over cap %d", len(schemaBytes), search.MaxIndexedSchemaBytes)
		}
		got := search.FormatIndexedText("toolx", "desc x", json.RawMessage(schemaBytes), budget)
		if got != nameDesc {
			t.Fatalf("oversized-schema rendering = %q; want name+description only %q", got, nameDesc)
		}
		if strings.Contains(got, "oversizedtokenzz") {
			t.Fatal("oversized schema token rendered despite pre-decode cap")
		}
	})
}

func budgetSnapshot(t *testing.T) (search.Snapshot, search.Document) {
	t.Helper()
	description := "earlytoken tool description"
	schema := json.RawMessage(fmt.Sprintf(
		`{"properties":{"aaa":{"description":%q},"zzlatezz":{}}}`,
		strings.Repeat("filler ", 60)))
	doc := search.Document{
		ServerID: "s", RawName: "filler_tool", PublicName: "t_filler",
		Description: description, InputSchema: schema,
	}
	// Fixture sanity: the late token must sit after rune 256 in full rendering.
	rendered := search.FormatIndexedText(doc.RawName, doc.Description, doc.InputSchema, 4096)
	idx := strings.Index(rendered, "zzlatezz")
	if idx < 0 || utf8.RuneCountInString(rendered[:idx]) < 256 {
		t.Fatalf("fixture late token rune offset < 256 (byte %d of %q)", idx, rendered)
	}
	snapshot := search.Snapshot{
		Revision:  strings.Repeat("a", 64),
		Model:     model(),
		Documents: []search.Document{doc},
		Backends:  []search.Backend{{Server: "s"}},
	}
	return snapshot, doc
}

func TestSearchRespectsIndexedTextBudgetV2At256(t *testing.T) {
	snapshot, doc := budgetSnapshot(t)
	for _, tc := range []struct {
		budget int
		query  string
		found  bool
	}{
		{256, "zzlatezz", false},
		{4096, "zzlatezz", true},
		{256, "earlytoken", true},
		{4096, "earlytoken", true},
	} {
		cfg := testConfig()
		cfg.IndexedTextMaxChars = tc.budget
		searcher := newSearcher(t, snapshot, nil, cfg)
		resp, err := searcher.Search(context.Background(), search.Request{Query: tc.query, TopK: 4})
		if err != nil {
			t.Fatalf("budget %d query %q: %v", tc.budget, tc.query, err)
		}
		found := false
		for _, r := range resp.Results {
			if r.UpstreamName == doc.RawName {
				found = true
			}
		}
		if found != tc.found {
			t.Fatalf("budget %d query %q found=%v want %v (results=%v)", tc.budget, tc.query, found, tc.found, resp.Results)
		}
	}
}

func TestSearchByPropertyNameOnlyV2(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"logql":{"description":"query syntax"}}}`)
	snapshot := search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{ServerID: "s", RawName: "query_logs", PublicName: "t_query_logs", Description: "shared description words", InputSchema: schema},
			{ServerID: "s", RawName: "query_metrics", PublicName: "t_query_metrics", Description: "shared description words"},
		},
		Backends: []search.Backend{{Server: "s"}},
	}
	searcher := newSearcher(t, snapshot, nil, testConfig())
	resp, err := searcher.Search(context.Background(), search.Request{Query: "logql", TopK: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) == 0 || resp.Results[0].UpstreamName != "query_logs" {
		t.Fatalf("logql search results = %v; want query_logs first", resp.Results)
	}
}

func TestSearchByEnumValueOnlyV2(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"level":{"enum":["zxqwobble"]}}}`)
	snapshot := search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{ServerID: "s", RawName: "set_level", PublicName: "t_set_level", Description: "set the level", InputSchema: schema},
			{ServerID: "s", RawName: "set_mode", PublicName: "t_set_mode", Description: "set the level"},
		},
		Backends: []search.Backend{{Server: "s"}},
	}
	searcher := newSearcher(t, snapshot, nil, testConfig())
	resp, err := searcher.Search(context.Background(), search.Request{Query: "zxqwobble", TopK: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) == 0 || resp.Results[0].UpstreamName != "set_level" {
		t.Fatalf("enum search results = %v; want set_level first", resp.Results)
	}
}

func TestSearchResultDescriptorNotGrownV2(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"logql":{"enum":["zxqwobble"]}}}`)
	const upstreamDesc = "query the log store"
	snapshot := search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{ServerID: "s", RawName: "query_logs", PublicName: "t_query_logs", Description: upstreamDesc, InputSchema: schema},
		},
		Backends: []search.Backend{{Server: "s"}},
	}
	searcher := newSearcher(t, snapshot, nil, testConfig())
	resp, err := searcher.Search(context.Background(), search.Request{Query: "logql", TopK: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("results = %v; want the enriched tool", resp.Results)
	}
	got := resp.Results[0].Description
	if got != upstreamDesc {
		t.Fatalf("Result.Description = %q; want upstream verbatim %q", got, upstreamDesc)
	}
	if strings.Contains(got, "logql") || strings.Contains(got, "zxqwobble") {
		t.Fatalf("Result.Description grew schema tokens: %q", got)
	}
}
