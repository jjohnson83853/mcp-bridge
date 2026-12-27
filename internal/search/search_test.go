package search_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	// T-06 search RED gate (r8 plan §4.8/§4.4): compile-RED against the
	// missing internal/search package. `go test ./internal/search` fails with
	// "no required module provides package .../internal/search" until the
	// searcher lands GREEN.
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

const dimensions = 1024

// countingProvider is the deterministic embedding double (U-04 is unresolved,
// so no real provider contract is fabricated). Its vectors alternate sign along
// the dimensions, so they are dissimilar to the corpus fixtures' monotone
// vectors: the double never fabricates semantic matches, only lexical ones.
type countingProvider struct {
	calls   int
	batches []int
	fail    bool
}

func (p *countingProvider) Embed(_ context.Context, inputs []string) ([][]float64, error) {
	p.calls++
	p.batches = append(p.batches, len(inputs))
	if p.fail {
		return nil, errors.New("embedding provider unavailable")
	}
	vectors := make([][]float64, len(inputs))
	for i, input := range inputs {
		vector := make([]float64, dimensions)
		for d := range vector {
			magnitude := float64(len(input)+d) / 10
			if d%2 == 0 {
				vector[d] = magnitude
				continue
			}
			vector[d] = -magnitude
		}
		vectors[i] = vector
	}
	return vectors, nil
}

func testConfig() search.Config {
	return search.Config{
		TopKDefault:    3,
		TopKMax:        4,
		KeywordWeight:  0.5,
		VectorWeight:   0.5,
		RRFConstant:    60,
		BM25K1:         1.2,
		BM25B:          0.75,
		CacheEntries:   8,
		CacheTTL:       time.Minute,
		EmbedTimeout:   time.Second,
		MaxQueryLength: 2048,
	}
}

func TestConfigEffectiveBoundsCaps(t *testing.T) {
	tests := []struct {
		name        string
		config      search.Config
		wantDefault int
		wantMaximum int
	}{
		{name: "zero", config: search.Config{}, wantDefault: 3, wantMaximum: 4},
		{name: "operator values 10/50", config: search.Config{TopKDefault: 10, TopKMax: 50}, wantDefault: 3, wantMaximum: 4},
		{name: "valid pair at one", config: search.Config{TopKDefault: 1, TopKMax: 1}, wantDefault: 1, wantMaximum: 1},
		{name: "operator values 5/20", config: search.Config{TopKDefault: 5, TopKMax: 20}, wantDefault: 3, wantMaximum: 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			topKDefault, topKMaximum := tc.config.EffectiveBounds()
			if topKDefault != tc.wantDefault || topKMaximum != tc.wantMaximum {
				t.Fatalf("EffectiveBounds() = (%d, %d); want (%d, %d)", topKDefault, topKMaximum, tc.wantDefault, tc.wantMaximum)
			}
			if topKDefault > topKMaximum {
				t.Fatalf("EffectiveBounds() = (%d, %d); default exceeds maximum for a valid config", topKDefault, topKMaximum)
			}
		})
	}
}

func TestSearchResponseMatchCountPrecedesClip(t *testing.T) {
	for _, tc := range []struct {
		population  int
		wantResults int
	}{
		{population: 6, wantResults: 4},
		{population: 2, wantResults: 2},
	} {
		t.Run(fmt.Sprintf("population_%d", tc.population), func(t *testing.T) {
			documents := make([]search.Document, tc.population)
			for i := range documents {
				name := fmt.Sprintf("tool_%d", i)
				documents[i] = search.Document{
					ServerID:    "server",
					RawName:     name,
					PublicName:  name,
					Description: "populationmatch",
				}
			}
			searcher := newSearcher(t, search.Snapshot{
				Revision:  strings.Repeat("a", 64),
				Model:     model(),
				Documents: documents,
				Backends:  []search.Backend{{Server: "server"}},
			}, nil, testConfig())
			response, err := searcher.Search(context.Background(), search.Request{Query: "populationmatch", TopK: 4})
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if response.MatchCount != tc.population {
				t.Fatalf("MatchCount = %d; want %d", response.MatchCount, tc.population)
			}
			if len(response.Results) != tc.wantResults {
				t.Fatalf("results = %d; want %d", len(response.Results), tc.wantResults)
			}
		})
	}
}

func model() search.ModelIdentity {
	return search.ModelIdentity{
		Provider:      "openai-compatible",
		BaseURL:       "https://embed.example/v1",
		Model:         "text-embedding-test",
		Revision:      "2026-01",
		Dimensions:    dimensions,
		FormatVersion: search.FormatVersion,
	}
}

func corpus() search.Snapshot {
	return search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{
				ServerID:    "portainer",
				RawName:     "list_containers",
				PublicName:  "t_" + strings.Repeat("a", 52),
				Description: "list running containers on the endpoint",
				Vector:      vector(dimensions, 1),
			},
			{
				ServerID:    "developer",
				RawName:     "list_containers",
				PublicName:  "t_" + strings.Repeat("b", 52),
				Description: "list developer containers",
				Vector:      vector(dimensions, 2),
			},
			{
				ServerID:    "developer",
				RawName:     "restart_service",
				PublicName:  "t_" + strings.Repeat("c", 52),
				Description: "restart a compose service",
				Vector:      vector(dimensions, 3),
			},
		},
		Backends: []search.Backend{
			{Server: "portainer", Status: "fresh", Availability: "available", Revision: strings.Repeat("a", 64), LastSuccessAt: time.Unix(1, 0).UTC()},
			{Server: "developer", Status: "stale", Availability: "unavailable", Reason: "connect_failed", Revision: strings.Repeat("a", 64), LastSuccessAt: time.Unix(2, 0).UTC()},
		},
	}
}

func vector(dimensions int, seed float64) []float64 {
	vector := make([]float64, dimensions)
	for i := range vector {
		vector[i] = seed + float64(i)/1000
	}
	return vector
}

func newSearcher(t *testing.T, snapshot search.Snapshot, provider search.Provider, cfg search.Config) *search.Searcher {
	t.Helper()
	searcher, err := search.NewSearcher(snapshot, provider, cfg, search.WithClock(func() time.Time { return time.Unix(100, 0).UTC() }))
	if err != nil {
		t.Fatalf("NewSearcher: %v", err)
	}
	return searcher
}

// omittedfilterfailsdiscoveroneserver: an omitted servers filter must search
// EVERY configured server, not only the first (r8 §4.8, AC-09).
func TestOmittedFilterSearchesEveryConfiguredServer(t *testing.T) {
	provider := &countingProvider{}
	searcher := newSearcher(t, corpus(), provider, testConfig())
	response, err := searcher.Search(context.Background(), search.Request{Query: "list containers"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	servers := map[string]bool{}
	for _, result := range response.Results {
		servers[result.Server] = true
		if len(result.ToolName) != 54 || !strings.HasPrefix(result.ToolName, "t_") {
			t.Fatalf("result tool_name %q is not a stable public name", result.ToolName)
		}
		if result.CatalogRevision != corpus().Revision {
			t.Fatalf("result catalog_revision %q does not match the global revision", result.CatalogRevision)
		}
	}
	if !servers["portainer"] || !servers["developer"] {
		t.Fatalf("omitted filter searched %v; want both configured servers", servers)
	}
	if response.CatalogRevision != corpus().Revision {
		t.Fatalf("response catalog_revision %q", response.CatalogRevision)
	}
}

// filternarrows: an explicit servers filter returns only the selected server
// and rejects servers that are not configured (r8 §4.8, AC-09).
func TestServerFilterNarrowsAndRejectsUnknown(t *testing.T) {
	searcher := newSearcher(t, corpus(), &countingProvider{}, testConfig())
	response, err := searcher.Search(context.Background(), search.Request{Query: "list containers", Servers: []string{"developer"}})
	if err != nil {
		t.Fatalf("filtered search: %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatal("filtered search returned no results")
	}
	for _, result := range response.Results {
		if result.Server != "developer" {
			t.Fatalf("filter returned unselected server %q", result.Server)
		}
	}

	_, err = searcher.Search(context.Background(), search.Request{Query: "list", Servers: []string{"not-configured"}})
	var failures *search.Failure
	if !errors.As(err, &failures) || failures.Code != "invalid_filter" {
		t.Fatalf("unknown server filter error = %v; want invalid_filter", err)
	}
}

// namespacefieldrejected: there is no namespace parameter; a request carrying
// one is invalid-params, never a compatibility selector (r8 §4.3/§4.4).
func TestDecodeRequestRejectsNamespaceAndUnknownFields(t *testing.T) {
	cfg := testConfig()
	if _, err := search.DecodeRequest(json.RawMessage(`{"query":"x","namespace":"portainer"}`), cfg); err == nil {
		t.Fatal("namespace field accepted; want rejection")
	}
	if _, err := search.DecodeRequest(json.RawMessage(`{"query":"x","servers":["developer"]}`), cfg); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}

func TestDecodeRequestIncludeServers(t *testing.T) {
	cfg := testConfig()
	cases := []struct {
		raw  string
		want bool
	}{
		{raw: `{"query":"x"}`, want: false},
		{raw: `{"query":"x","include_servers":false}`, want: false},
		{raw: `{"query":"x","include_servers":null}`, want: false},
		{raw: `{"query":"x","include_servers":true}`, want: true},
	}
	for _, tc := range cases {
		request, err := search.DecodeRequest(json.RawMessage(tc.raw), cfg)
		if err != nil {
			t.Fatalf("DecodeRequest(%s) error = %v; want success", tc.raw, err)
		}
		if request.IncludeServers != tc.want {
			t.Fatalf("DecodeRequest(%s).IncludeServers = %v; want %v", tc.raw, request.IncludeServers, tc.want)
		}
	}
	for _, raw := range []string{
		`{"query":"x","include_servers":"true"}`,
		`{"query":"x","include_servers":1}`,
		`{"query":"x","include_servers":{}}`,
		`{"query":"x","include_servers":[]}`,
		`{"query":"x","include_servers":"false"}`,
	} {
		_, err := search.DecodeRequest(json.RawMessage(raw), cfg)
		failure, ok := err.(*search.Failure)
		if !ok || failure.Code != search.CodeInvalidArguments {
			t.Fatalf("DecodeRequest(%s) error = %v; want invalid_arguments", raw, err)
		}
	}
	if _, err := search.DecodeRequest(json.RawMessage(`{"query":"x","include_servers":true,"unknown":1}`), cfg); err == nil {
		t.Fatal("unknown field with include_servers accepted; want rejection")
	}
	request, err := search.DecodeRequest(json.RawMessage(`{"query":"x","include_servers":true,"servers":["developer"]}`), cfg)
	if err != nil {
		t.Fatalf("include_servers with servers filter rejected: %v", err)
	}
	if !request.IncludeServers || len(request.Servers) != 1 || request.Servers[0] != "developer" {
		t.Fatalf("decoded request = %+v; want include_servers true and servers [developer]", request)
	}
}

func TestDecodeRequestServerBounds(t *testing.T) {
	cfg := testConfig()
	request, err := search.DecodeRequest(json.RawMessage(`{"query":"x","servers":[]}`), cfg)
	if err != nil {
		t.Fatalf("empty servers rejected: %v", err)
	}
	if request.Servers != nil {
		t.Fatalf("empty servers = %v; want nil", request.Servers)
	}

	servers := strings.TrimSuffix(strings.Repeat(`"developer",`, 32), ",")
	raw := json.RawMessage(`{"query":"x","servers":[` + servers + `]}`)
	if _, err := search.DecodeRequest(raw, cfg); err != nil {
		t.Fatalf("32 servers rejected: %v", err)
	}

	servers = strings.TrimSuffix(strings.Repeat(`"developer",`, 33), ",")
	raw = json.RawMessage(`{"query":"x","servers":[` + servers + `]}`)
	_, err = search.DecodeRequest(raw, cfg)
	failure, ok := err.(*search.Failure)
	if !ok || failure.Code != search.CodeInvalidArguments ||
		failure.Message != "servers exceeds maximum of 32 entries" {
		t.Fatalf("33 servers error = %v; want invalid_arguments with maximum message", err)
	}
}

// overlimit: bounds are rejected, never clamped, and an empty query can never
// degrade into a full-catalog response (r8 §4.2/§4.8).
func TestBoundsRejectedWithoutClamping(t *testing.T) {
	cfg := testConfig()
	if request, err := search.DecodeRequest(json.RawMessage(`{"query":"x"}`), cfg); err != nil || request.TopK != cfg.TopKDefault {
		t.Fatalf("omitted top_k = (%d, %v); want default %d", request.TopK, err, cfg.TopKDefault)
	}
	for _, raw := range []string{
		`{"query":"x","top_k":51}`,
		`{"query":"x","top_k":0}`,
		`{"query":"x","top_k":-1}`,
		`{"query":""}`,
		`{"query":"   "}`,
		`{"query":"` + strings.Repeat("q", 2049) + `"}`,
	} {
		if _, err := search.DecodeRequest(json.RawMessage(raw), cfg); err == nil {
			t.Fatalf("request %s accepted; want rejection without clamping", raw)
		}
	}

	searcher := newSearcher(t, corpus(), &countingProvider{}, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "containers", TopK: 1})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(response.Results) != 1 {
		t.Fatalf("top_k=1 returned %d results", len(response.Results))
	}
}

// semanticonly: a vector match with no lexical overlap is reachable in hybrid
// mode but not in keyword mode (r8 §4.8).
func TestSemanticOnlyMatchRequiresVectors(t *testing.T) {
	snapshot := corpus()
	snapshot.Documents[2].Description = "unrelated wording entirely"
	searcher := newSearcher(t, snapshot, &countingProvider{}, testConfig())

	hybrid, err := searcher.Search(context.Background(), search.Request{Query: "zzz-quasar"})
	if err != nil {
		t.Fatalf("hybrid search: %v", err)
	}
	if hybrid.Mode != "hybrid" {
		t.Fatalf("mode = %q; want hybrid", hybrid.Mode)
	}
	if len(hybrid.Results) != 0 {
		t.Fatalf("non-matching query returned %d results", len(hybrid.Results))
	}

	vectorOnly := newSearcherWithVectors(t, snapshot)
	matched, err := vectorOnly.Search(context.Background(), search.Request{Query: "zzz-quasar"})
	if err != nil {
		t.Fatalf("vector search: %v", err)
	}
	if len(matched.Results) == 0 {
		t.Fatal("semantic-only fixture produced no vector match; fixture is not exercising embeddings")
	}
}

func newSearcherWithVectors(t *testing.T, snapshot search.Snapshot) *search.Searcher {
	t.Helper()
	// A provider whose vectors point at the third document's vector direction,
	// so the query has a semantic match without any lexical overlap.
	provider := &fixedProvider{vectors: [][]float64{snapshot.Documents[2].Vector}}
	searcher, err := search.NewSearcher(snapshot, provider, testConfig())
	if err != nil {
		t.Fatalf("NewSearcher: %v", err)
	}
	return searcher
}

type fixedProvider struct{ vectors [][]float64 }

func (p *fixedProvider) Embed(context.Context, []string) ([][]float64, error) { return p.vectors, nil }

// providerfailure: a failing provider degrades to keyword mode with a finite
// reason and never exposes the full catalog (r8 §4.8, R-14, AC-12).
func TestProviderFailureDegradesToKeyword(t *testing.T) {
	searcher := newSearcher(t, corpus(), &countingProvider{fail: true}, testConfig())
	response, err := searcher.Search(context.Background(), search.Request{Query: "list containers"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if response.Mode != "keyword" {
		t.Fatalf("mode = %q; want keyword after provider failure", response.Mode)
	}
	if len(response.DegradedReasons) == 0 {
		t.Fatal("keyword fallback reported no degraded reason")
	}
	if len(response.Results) == 0 || len(response.Results) > testConfig().TopKDefault {
		t.Fatalf("keyword fallback returned %d results; want bounded lexical matches", len(response.Results))
	}
	if len(response.Results) >= len(corpus().Documents) {
		t.Fatal("keyword fallback exposed the full catalog")
	}
}

// partialvectors: when only some eligible documents have current vectors the
// response reports hybrid_partial rather than claiming full hybrid (r8 §4.8).
func TestPartialVectorsReportHybridPartial(t *testing.T) {
	snapshot := corpus()
	snapshot.Documents[1].Vector = nil
	searcher := newSearcher(t, snapshot, &countingProvider{}, testConfig())
	response, err := searcher.Search(context.Background(), search.Request{Query: "list containers"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if response.Mode != "hybrid_partial" {
		t.Fatalf("mode = %q; want hybrid_partial", response.Mode)
	}
}

// semanticabsent: when no eligible document carries a usable vector the
// searcher reports keyword mode with the finite vectors-absent reason, never
// fabricates a semantic match, and never asks the provider to embed (r8 §4.8,
// T-06 RED "semanticabsent").
func TestAbsentVectorsNeverMatchSemantically(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(*search.Document)
	}{
		{name: "missing", spoil: func(document *search.Document) { document.Vector = nil }},
		{name: "nonfinite", spoil: func(document *search.Document) {
			document.Vector = vector(dimensions, 1)
			document.Vector[0] = math.NaN()
		}},
		{name: "allzero", spoil: func(document *search.Document) {
			document.Vector = make([]float64, dimensions)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := corpus()
			for index := range snapshot.Documents {
				tc.spoil(&snapshot.Documents[index])
			}
			// The provider would answer a semantic query, so only the absence
			// of usable document vectors can keep the match out of the results.
			provider := &countingProvider{}
			searcher := newSearcher(t, snapshot, provider, testConfig())

			response, err := searcher.Search(context.Background(), search.Request{Query: "zzz-quasar"})
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if response.Mode != search.ModeKeyword {
				t.Fatalf("mode = %q; want %q without usable vectors", response.Mode, search.ModeKeyword)
			}
			if !slices.Contains(response.DegradedReasons, "vectors_absent") {
				t.Fatalf("degraded reasons = %v; want vectors_absent", response.DegradedReasons)
			}
			if len(response.Results) != 0 {
				t.Fatalf("results = %d; want no semantic match without usable vectors", len(response.Results))
			}
			if provider.calls != 0 {
				t.Fatalf("provider calls = %d; want none when no document has a usable vector", provider.calls)
			}
		})
	}
}

// A vector of the wrong dimensionality is a corrupt snapshot, not a degraded
// search: constructing the searcher fails closed instead of scoring it.
func TestSearcherRejectsDimensionMismatchedVectors(t *testing.T) {
	snapshot := corpus()
	snapshot.Documents[0].Vector = vector(dimensions-1, 1)
	if _, err := search.NewSearcher(snapshot, &countingProvider{}, testConfig()); err == nil {
		t.Fatal("NewSearcher accepted a vector that does not match the model dimensions")
	}
}

// ranking: RRF combines the keyword and vector rankings with the pinned
// constant, ties break on the stable public name, and results carry
// provenance (r8 §4.8).
func TestRRFRankingTieBreakAndProvenance(t *testing.T) {
	snapshot := search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{
				ServerID: "portainer", RawName: "read_c", PublicName: "t_" + strings.Repeat("b", 52),
				Description: "read one container", Vector: vector(dimensions, 1),
			},
			{
				ServerID: "portainer", RawName: "read_d", PublicName: "t_" + strings.Repeat("a", 52),
				Description: "read one container", Vector: vector(dimensions, 1),
			},
		},
		Backends: []search.Backend{
			{Server: "portainer", Status: "fresh", Availability: "available", LastSuccessAt: time.Unix(7, 0).UTC(), Revision: strings.Repeat("a", 64)},
		},
	}
	cfg := testConfig()
	// The query vector equals the fixture direction, so both documents rank in
	// the vector list; identical text ties in the lexical list. Both lists
	// therefore rank the same document first and the second document second.
	provider := &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}
	searcher := newSearcher(t, snapshot, provider, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "read one container"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(response.Results) != 2 {
		t.Fatalf("results = %d; want both tied documents", len(response.Results))
	}
	want := []struct {
		name string
		rank float64
	}{
		{name: "t_" + strings.Repeat("a", 52), rank: 1},
		{name: "t_" + strings.Repeat("b", 52), rank: 2},
	}
	for i, expectation := range want {
		result := response.Results[i]
		if result.ToolName != expectation.name {
			t.Fatalf("rank %d = %q; want the stable public name %q", i+1, result.ToolName, expectation.name)
		}
		wantScore := cfg.KeywordWeight/(cfg.RRFConstant+expectation.rank) + cfg.VectorWeight/(cfg.RRFConstant+expectation.rank)
		if math.Abs(result.Score-wantScore) > 1e-9 {
			t.Fatalf("score %v is not the pinned RRF combination (want %v)", result.Score, wantScore)
		}
		if result.Server != "portainer" || result.UpstreamName == "" || result.Description == "" {
			t.Fatalf("result provenance incomplete: %+v", result)
		}
		if result.CatalogStatus != "fresh" || result.Availability != "available" {
			t.Fatalf("result backend provenance missing: %+v", result)
		}
		if result.LastSuccessAt.IsZero() {
			t.Fatalf("result last_success_at missing: %+v", result)
		}
	}
}

// cache: identical requests reuse one cache entry, while a catalog revision or
// model identity change invalidates it (r8 §4.8 cache key).
func TestCacheKeyCoversRevisionAndModel(t *testing.T) {
	provider := &countingProvider{}
	cfg := testConfig()
	searcher := newSearcher(t, corpus(), provider, cfg)
	request := search.Request{Query: "list containers"}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("first search: %v", err)
	}
	afterFirst := provider.calls
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("cached search: %v", err)
	}
	if provider.calls != afterFirst {
		t.Fatalf("cache miss on identical request: provider calls %d -> %d", afterFirst, provider.calls)
	}

	changed := corpus()
	changed.Revision = strings.Repeat("f", 64)
	refreshed := newSearcher(t, changed, provider, cfg)
	if _, err := refreshed.Search(context.Background(), request); err != nil {
		t.Fatalf("revision-changed search: %v", err)
	}
	if provider.calls == afterFirst {
		t.Fatal("catalog revision change reused stale vectors")
	}

	remodeled := corpus()
	remodeled.Model = search.ModelIdentity{
		Provider: "openai-compatible", BaseURL: "https://embed.example/v1",
		Model: "text-embedding-other", Revision: "2026-02",
		Dimensions: dimensions, FormatVersion: search.FormatVersion,
	}
	other := newSearcher(t, remodeled, provider, cfg)
	if _, err := other.Search(context.Background(), request); err != nil {
		t.Fatalf("model-changed search: %v", err)
	}
	if provider.calls == afterFirst+1 {
		t.Fatal("model identity change reused stale vectors")
	}
}

// cachelru: the cache is bounded, so a query evicted by newer entries is
// re-embedded rather than served from a stale entry (r8 §4.8).
func TestCacheIsBounded(t *testing.T) {
	provider := &countingProvider{}
	cfg := testConfig()
	cfg.CacheEntries = 2
	searcher := newSearcher(t, corpus(), provider, cfg)
	for _, query := range []string{"one", "two", "three", "four"} {
		if _, err := searcher.Search(context.Background(), search.Request{Query: query}); err != nil {
			t.Fatalf("search %q: %v", query, err)
		}
	}
	before := provider.calls
	if _, err := searcher.Search(context.Background(), search.Request{Query: "one"}); err != nil {
		t.Fatalf("re-search: %v", err)
	}
	if provider.calls != before+1 {
		t.Fatalf("bounded cache served an evicted entry: provider calls %d -> %d", before, provider.calls)
	}
}

// cachettl: entries expire with the configured TTL (r8 §4.8).
func TestCacheExpiresAtTTL(t *testing.T) {
	provider := &countingProvider{}
	cfg := testConfig()
	now := time.Unix(100, 0).UTC()
	searcher, err := search.NewSearcher(corpus(), provider, cfg, search.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewSearcher: %v", err)
	}
	request := search.Request{Query: "list containers"}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("first search: %v", err)
	}
	before := provider.calls
	now = now.Add(cfg.CacheTTL)
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("expired search: %v", err)
	}
	if provider.calls != before+1 {
		t.Fatalf("expired entry was reused: provider calls %d -> %d", before, provider.calls)
	}
}

// serverfilterpanicwhenlargercorpus: when the corpus is larger than the
// eligible set after a server filter, the lexical rank indices (global) must
// be translated to eligible indices before use, or a raw global index used
// against the smaller eligible slice panics (r8 §4.8).
func TestServerFilterPanicWhenCorpusLargerThanEligible(t *testing.T) {
	// Arrange: 30 documents, 25 on "other" and 5 on "target".
	documents := make([]search.Document, 0, 30)
	for i := range 25 {
		documents = append(documents, search.Document{
			ServerID:    "other",
			RawName:     fmt.Sprintf("other_tool_%d", i),
			PublicName:  fmt.Sprintf("t_other_%d", i),
			Description: "list running containers on the endpoint",
			Vector:      vector(dimensions, float64(i+1)),
		})
	}
	for i := range 5 {
		documents = append(documents, search.Document{
			ServerID:    "target",
			RawName:     fmt.Sprintf("target_tool_%d", i),
			PublicName:  fmt.Sprintf("t_target_%d", i),
			Description: "list running containers on the target server",
			Vector:      vector(dimensions, float64(i+26)),
		})
	}

	snapshot := search.Snapshot{
		Revision:  strings.Repeat("a", 64),
		Model:     model(),
		Documents: documents,
		Backends: []search.Backend{
			{Server: "other", Status: "fresh", Availability: "available", Revision: strings.Repeat("a", 64), LastSuccessAt: time.Unix(1, 0).UTC()},
			{Server: "target", Status: "fresh", Availability: "available", Revision: strings.Repeat("a", 64), LastSuccessAt: time.Unix(2, 0).UTC()},
		},
	}

	searcher := newSearcher(t, snapshot, &countingProvider{}, testConfig())

	// Act: query matches "other" terms but filter to "target" only.
	response, err := searcher.Search(context.Background(), search.Request{
		Query:   "list running containers",
		Servers: []string{"target"},
	})

	// Assert: must not panic; filtered results carry "target" provenance.
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(response.Results) == 0 {
		t.Fatal("expected at least one result")
	}
	for _, result := range response.Results {
		if result.Server != "target" {
			t.Errorf("expected result.Server = %q, got %q", "target", result.Server)
		}
	}
}

// upstreamunavailable: a configured server with zero published tools after
// attempted admission (status != none) is named upstream_unavailable:<id>,
// sorted, after embed/vector reasons, without changing mode; its Backend row
// carries Tools==0 and (for fresh-empty) an empty row reason. A status-none
// cold server and a stale-retained server (tools>0) emit nothing, and reasons
// are scoped to the eligible() set for the request.
func TestUpstreamUnavailableDegradedReasons(t *testing.T) {
	if search.StatusNone != storage.StatusNone {
		t.Fatalf("search.StatusNone = %q; want storage.StatusNone %q", search.StatusNone, storage.StatusNone)
	}
	alphaDoc := search.Document{ServerID: "alpha", RawName: "list_containers", PublicName: "t_" + strings.Repeat("a", 52), Description: "list running containers", Vector: vector(dimensions, 1)}
	snapshotWith := func(backends []search.Backend, docs []search.Document) search.Snapshot {
		return search.Snapshot{Revision: strings.Repeat("a", 64), Model: model(), Documents: docs, Backends: backends}
	}
	backendTools := func(t *testing.T, response search.Response, server string) search.Backend {
		t.Helper()
		for _, b := range response.Backends {
			if b.Server == server {
				return b
			}
		}
		t.Fatalf("response backends %v missing %q", response.Backends, server)
		return search.Backend{}
	}
	upstream := func(response search.Response) []string {
		var out []string
		for _, r := range response.DegradedReasons {
			if strings.HasPrefix(r, "upstream_unavailable:") {
				out = append(out, r)
			}
		}
		return out
	}

	t.Run("stale and fresh absent sorted, counts populated, mode unchanged", func(t *testing.T) {
		snap := snapshotWith([]search.Backend{
			{Server: "gamma", Status: "fresh", Availability: "available"},
			{Server: "beta", Status: "stale", Availability: "unavailable", Reason: "connect_failed"},
			{Server: "alpha", Status: "fresh", Availability: "available"},
		}, []search.Document{alphaDoc})
		searcher := newSearcher(t, snap, &countingProvider{}, testConfig())
		resp, err := searcher.Search(context.Background(), search.Request{Query: "list containers"})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		if resp.Mode != search.ModeHybrid {
			t.Fatalf("mode = %q; want hybrid (upstream reasons must not change mode)", resp.Mode)
		}
		want := []string{"upstream_unavailable:beta", "upstream_unavailable:gamma"}
		if got := upstream(resp); !slices.Equal(got, want) {
			t.Fatalf("upstream reasons = %v; want sorted %v (all reasons %v)", got, want, resp.DegradedReasons)
		}
		if b := backendTools(t, resp, "alpha"); b.Tools != 1 {
			t.Fatalf("alpha Tools = %d; want 1", b.Tools)
		}
		if b := backendTools(t, resp, "beta"); b.Tools != 0 {
			t.Fatalf("beta Tools = %d; want 0", b.Tools)
		}
		// Fresh-empty: degraded token emitted while the Backend row reason stays empty.
		if b := backendTools(t, resp, "gamma"); b.Tools != 0 || b.Reason != "" {
			t.Fatalf("gamma Tools/Reason = %d/%q; want 0/empty", b.Tools, b.Reason)
		}
	})

	t.Run("stale retained tools emits no upstream reason", func(t *testing.T) {
		retained := alphaDoc
		retained.ServerID = "beta"
		snap := snapshotWith([]search.Backend{
			{Server: "alpha", Status: "fresh", Availability: "available"},
			{Server: "beta", Status: "stale", Availability: "unavailable", Reason: "upstream_unavailable"},
		}, []search.Document{alphaDoc, retained})
		resp, err := newSearcher(t, snap, &countingProvider{}, testConfig()).Search(context.Background(), search.Request{Query: "list containers"})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		if got := upstream(resp); len(got) != 0 {
			t.Fatalf("upstream reasons = %v; want none for stale-retained tools>0", got)
		}
		if b := backendTools(t, resp, "beta"); b.Tools != 1 {
			t.Fatalf("beta Tools = %d; want 1", b.Tools)
		}
	})

	t.Run("none status zero tools emits no upstream reason", func(t *testing.T) {
		snap := snapshotWith([]search.Backend{
			{Server: "alpha", Status: "fresh", Availability: "available"},
			{Server: "beta", Status: search.StatusNone},
		}, []search.Document{alphaDoc})
		resp, err := newSearcher(t, snap, &countingProvider{}, testConfig()).Search(context.Background(), search.Request{Query: "list containers"})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		if got := upstream(resp); len(got) != 0 {
			t.Fatalf("upstream reasons = %v; want none for status-none cold server", got)
		}
		if b := backendTools(t, resp, "beta"); b.Tools != 0 {
			t.Fatalf("beta Tools = %d; want 0", b.Tools)
		}
	})

	t.Run("server filter scopes upstream reasons and backends", func(t *testing.T) {
		snap := snapshotWith([]search.Backend{
			{Server: "alpha", Status: "fresh", Availability: "available"},
			{Server: "beta", Status: "stale", Availability: "unavailable", Reason: "connect_failed"},
		}, []search.Document{alphaDoc})
		searcher := newSearcher(t, snap, &countingProvider{}, testConfig())

		resp, err := searcher.Search(context.Background(), search.Request{Query: "list containers", Servers: []string{"alpha"}})
		if err != nil {
			t.Fatalf("search alpha: %v", err)
		}
		if got := upstream(resp); len(got) != 0 {
			t.Fatalf("alpha-filter upstream reasons = %v; want none (beta not eligible)", got)
		}
		for _, b := range resp.Backends {
			if b.Server == "beta" {
				t.Fatalf("alpha-filter backends include beta: %v", resp.Backends)
			}
		}

		resp, err = searcher.Search(context.Background(), search.Request{Query: "list containers", Servers: []string{"beta"}})
		if err != nil {
			t.Fatalf("search beta: %v", err)
		}
		// vectors_absent may precede; upstream token must be present for beta.
		want := []string{"upstream_unavailable:beta"}
		if got := upstream(resp); !slices.Equal(got, want) {
			t.Fatalf("beta-filter upstream reasons = %v; want %v (all %v)", got, want, resp.DegradedReasons)
		}
		if len(resp.Backends) != 1 || resp.Backends[0].Server != "beta" {
			t.Fatalf("beta-filter backends = %v; want only beta", resp.Backends)
		}
	})
}

func readonlyBool(v bool) *bool { return &v }

func readonlyCorpus() search.Snapshot {
	// All documents share the query token and token-count shape, so BM25
	// scores tie and ordering falls to the stable public name: the
	// non-readonly hits a..d rank above the readonly hits e..g.
	doc := func(server, raw, public string, ro *bool) search.Document {
		return search.Document{
			ServerID: server, RawName: raw, PublicName: public,
			Description: "apple", ReadOnly: ro,
		}
	}
	return search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			doc("s1", "tool_a", "a_false", readonlyBool(false)),
			doc("s1", "tool_b", "b_false", readonlyBool(false)),
			doc("s1", "tool_c", "c_null", nil),
			doc("s2", "tool_d", "d_null", nil),
			doc("s1", "tool_e", "e_true", readonlyBool(true)),
			doc("s2", "tool_f", "f_true", readonlyBool(true)),
			doc("s1", "tool_g", "g_true", readonlyBool(true)),
		},
		Backends: []search.Backend{{Server: "s1"}, {Server: "s2"}},
	}
}

func resultNames(results []search.Result) []string {
	names := make([]string, len(results))
	for i, r := range results {
		names[i] = r.ToolName
	}
	return names
}

// AC5/AC4: the read_only filter applies before ranking/limiting, so readonly
// hits ranked below the unfiltered top_k cut still fill the filtered page,
// and match_count is the post-filter total (null docs match neither true
// nor false). A post-limit filter would return zero readonly hits here.
func TestReadOnlyFilterBeforeLimitAndMatchCount(t *testing.T) {
	searcher := newSearcher(t, readonlyCorpus(), nil, testConfig())
	ctx := context.Background()

	unfiltered, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 2})
	if err != nil {
		t.Fatalf("unfiltered: %v", err)
	}
	if unfiltered.MatchCount != 7 || !slices.Equal(resultNames(unfiltered.Results), []string{"a_false", "b_false"}) {
		t.Fatalf("unfiltered oracle = count %d, results %v; want 7, [a_false b_false] (readonly hits below cut)",
			unfiltered.MatchCount, resultNames(unfiltered.Results))
	}
	if unfiltered.Results[0].ReadOnly == nil || *unfiltered.Results[0].ReadOnly {
		t.Fatalf("a_false ReadOnly = %v; want pointer to false", unfiltered.Results[0].ReadOnly)
	}

	for _, tc := range []struct {
		name        string
		readOnly    *bool
		servers     []string
		topK        int
		wantCount   int
		wantResults []string
	}{
		{"true page clips at top_k", readonlyBool(true), nil, 2, 3, []string{"e_true", "f_true"}},
		{"true full page", readonlyBool(true), nil, 4, 3, []string{"e_true", "f_true", "g_true"}},
		{"false excludes null", readonlyBool(false), nil, 4, 2, []string{"a_false", "b_false"}},
		{"absent is unfiltered", nil, nil, 4, 7, []string{"a_false", "b_false", "c_null", "d_null"}},
		{"servers intersection s2", readonlyBool(true), []string{"s2"}, 4, 1, []string{"f_true"}},
		{"servers intersection s1", readonlyBool(true), []string{"s1"}, 4, 2, []string{"e_true", "g_true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: tc.topK, Servers: tc.servers, ReadOnly: tc.readOnly})
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if resp.MatchCount != tc.wantCount {
				t.Fatalf("MatchCount = %d; want post-filter %d", resp.MatchCount, tc.wantCount)
			}
			if !slices.Equal(resultNames(resp.Results), tc.wantResults) {
				t.Fatalf("results = %v; want %v", resultNames(resp.Results), tc.wantResults)
			}
			for _, r := range resp.Results {
				if tc.readOnly != nil && (r.ReadOnly == nil || *r.ReadOnly != *tc.readOnly) {
					t.Fatalf("%s ReadOnly = %v; want filtered value %v", r.ToolName, r.ReadOnly, *tc.readOnly)
				}
			}
		})
	}

	// Tri-state retention on unfiltered results: null docs carry nil.
	resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 4})
	if err != nil {
		t.Fatalf("unfiltered search: %v", err)
	}
	if resp.Results[2].ToolName != "c_null" || resp.Results[2].ReadOnly != nil {
		t.Fatalf("c_null ReadOnly = %v; want nil (null tri-state)", resp.Results[2].ReadOnly)
	}
}

// AC4/AC11: absent and explicit null decode to nil (unfiltered), booleans
// decode to pointers, and a string value rejects invalid_arguments.
func TestDecodeRequestReadOnly(t *testing.T) {
	cfg := testConfig()
	for _, tc := range []struct {
		raw  string
		want *bool
	}{
		{`{"query":"x"}`, nil},
		{`{"query":"x","read_only":null}`, nil},
		{`{"query":"x","read_only":true}`, readonlyBool(true)},
		{`{"query":"x","read_only":false}`, readonlyBool(false)},
	} {
		req, err := search.DecodeRequest(json.RawMessage(tc.raw), cfg)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if (req.ReadOnly == nil) != (tc.want == nil) || (req.ReadOnly != nil && *req.ReadOnly != *tc.want) {
			t.Fatalf("%s ReadOnly = %v; want %v", tc.raw, req.ReadOnly, tc.want)
		}
	}
	_, err := search.DecodeRequest(json.RawMessage(`{"query":"x","read_only":"true"}`), cfg)
	var failure *search.Failure
	if !errors.As(err, &failure) || failure.Code != search.CodeInvalidArguments {
		t.Fatalf("string read_only err = %v; want invalid_arguments", err)
	}
}

// formatter: the content identity is formatter-versioned and changes with the
// indexed text (r8 §4.8).
func TestContentHashFormatterV1(t *testing.T) {
	base := search.ContentHash("read", "read one container", nil, search.DefaultIndexedTextMaxChars)
	if base != search.ContentHash("read", "read one container", nil, search.DefaultIndexedTextMaxChars) {
		t.Fatal("content hash is not stable for identical input")
	}
	if base == search.ContentHash("read", "read another container", nil, search.DefaultIndexedTextMaxChars) {
		t.Fatal("content hash ignores the description")
	}
	if base == search.ContentHash("read_two", "read one container", nil, search.DefaultIndexedTextMaxChars) {
		t.Fatal("content hash ignores the raw name")
	}
	raw := sha256.Sum256([]byte("read\nread one container"))
	if base == hex.EncodeToString(raw[:]) {
		t.Fatal("content hash does not carry the format version")
	}
}

func checkFailure(t *testing.T, err error, code, message string) {
	t.Helper()
	var failure *search.Failure
	if !errors.As(err, &failure) || failure.Code != code || failure.Message != message {
		t.Fatalf("err = %v; want %s / %s", err, code, message)
	}
}

func boolPtrValue(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestDecodeRequestDiscoveryFilters(t *testing.T) {
	cfg := testConfig()

	// Absent and explicit null decode to nil pointer-style filters.
	for _, raw := range []string{
		`{"query":"x"}`,
		`{"query":"x","read_only_only":null,"exclude_servers":null,"kind":null}`,
		`{"query":"x","exclude_servers":[],"kind":[]}`,
	} {
		req, err := search.DecodeRequest(json.RawMessage(raw), cfg)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if req.ReadOnlyOnly != nil || req.ExcludeServers != nil || req.Kinds != nil {
			t.Fatalf("%s decoded to ReadOnlyOnly=%v ExcludeServers=%v Kinds=%v; want all nil",
				raw, boolPtrValue(req.ReadOnlyOnly), req.ExcludeServers, req.Kinds)
		}
	}

	// read_only_only absent/null/false/true.
	for _, tc := range []struct {
		raw  string
		want *bool
	}{
		{`{"query":"x","read_only_only":false}`, readonlyBool(false)},
		{`{"query":"x","read_only_only":true}`, readonlyBool(true)},
	} {
		req, err := search.DecodeRequest(json.RawMessage(tc.raw), cfg)
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if req.ReadOnlyOnly == nil || *req.ReadOnlyOnly != *tc.want {
			t.Fatalf("%s ReadOnlyOnly = %v; want %v", tc.raw, boolPtrValue(req.ReadOnlyOnly), *tc.want)
		}
	}

	// Valid list values, duplicates tolerated.
	req, err := search.DecodeRequest(json.RawMessage(`{"query":"x","exclude_servers":["alpha","alpha"],"kind":["tool","prompt","tool"]}`), cfg)
	if err != nil {
		t.Fatalf("valid lists rejected: %v", err)
	}
	if !slices.Contains(req.ExcludeServers, "alpha") || len(req.Kinds) != 3 {
		t.Fatalf("decoded ExcludeServers=%v Kinds=%v", req.ExcludeServers, req.Kinds)
	}

	// 32 accepted / 33 rejected with pinned messages for both lists.
	repeatList := func(field, value string, n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = `"` + value + `"`
		}
		return fmt.Sprintf(`{"query":"x","%s":[%s]}`, field, strings.Join(parts, ","))
	}
	for _, tc := range []struct{ field, value, wantMsg string }{
		{"exclude_servers", "alpha", "exclude_servers exceeds maximum of 32 entries"},
		{"kind", "tool", "kind exceeds maximum of 32 entries"},
	} {
		if _, err := search.DecodeRequest(json.RawMessage(repeatList(tc.field, tc.value, 32)), cfg); err != nil {
			t.Fatalf("%s 32 entries rejected: %v", tc.field, err)
		}
		_, err := search.DecodeRequest(json.RawMessage(repeatList(tc.field, tc.value, 33)), cfg)
		checkFailure(t, err, search.CodeInvalidArguments, tc.wantMsg)
	}

	// Kind value rejection (case-sensitive, empty rejected).
	for _, raw := range []string{
		`{"query":"x","kind":["bogus"]}`,
		`{"query":"x","kind":[""]}`,
		`{"query":"x","kind":["Tool"]}`,
		`{"query":"x","kind":["tool","bogus"]}`,
	} {
		_, err := search.DecodeRequest(json.RawMessage(raw), cfg)
		checkFailure(t, err, search.CodeInvalidArguments, "kind must be one of tool, prompt, resource")
	}

	// Wrong-type rejections: exact valid-JSON payloads, generic message.
	// Includes scalar kind (never coerced).
	for _, raw := range []string{
		`{"query":"x","read_only_only":"true"}`,
		`{"query":"x","exclude_servers":"alpha"}`,
		`{"query":"x","exclude_servers":[1]}`,
		`{"query":"x","kind":["tool",1]}`,
		`{"query":"x","kind":"tool"}`,
	} {
		_, err := search.DecodeRequest(json.RawMessage(raw), cfg)
		checkFailure(t, err, search.CodeInvalidArguments, "arguments are not a valid search request")
	}
}

func TestReadOnlyOnlyFilterExcludesDestructiveAndNull(t *testing.T) {
	searcher := newSearcher(t, readonlyCorpus(), nil, testConfig())
	ctx := context.Background()

	resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 4, ReadOnlyOnly: readonlyBool(true)})
	if err != nil {
		t.Fatalf("read_only_only:true: %v", err)
	}
	if resp.MatchCount != 3 || !slices.Equal(resultNames(resp.Results), []string{"e_true", "f_true", "g_true"}) {
		t.Fatalf("read_only_only:true = count %d results %v; want 3 [e_true f_true g_true]", resp.MatchCount, resultNames(resp.Results))
	}
	for _, r := range resp.Results {
		if r.ReadOnly == nil || !*r.ReadOnly {
			t.Fatalf("%s ReadOnly = %v; want true", r.ToolName, r.ReadOnly)
		}
	}

	for _, tc := range []struct {
		name string
		req  search.Request
	}{
		{"false admits all", search.Request{Query: "apple", TopK: 4, ReadOnlyOnly: readonlyBool(false)}},
		{"absent admits all", search.Request{Query: "apple", TopK: 4}},
	} {
		resp, err := searcher.Search(ctx, tc.req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if resp.MatchCount != 7 || len(resp.Results) != 4 {
			t.Fatalf("%s = count %d results %v; want 7/4", tc.name, resp.MatchCount, resultNames(resp.Results))
		}
	}

	// true ANDs with read_only:false -> successful empty.
	resp, err = searcher.Search(ctx, search.Request{Query: "apple", TopK: 4, ReadOnlyOnly: readonlyBool(true), ReadOnly: readonlyBool(false)})
	if err != nil {
		t.Fatalf("read_only_only:true+read_only:false: %v", err)
	}
	if resp.MatchCount != 0 || len(resp.Results) != 0 {
		t.Fatalf("contradictory read filters = count %d results %v; want empty success", resp.MatchCount, resultNames(resp.Results))
	}
}

func TestExcludeServersFilterAndContradiction(t *testing.T) {
	searcher := newSearcher(t, readonlyCorpus(), nil, testConfig())
	ctx := context.Background()

	resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 4, ExcludeServers: []string{"s1"}})
	if err != nil {
		t.Fatalf("exclude s1: %v", err)
	}
	if resp.MatchCount != 2 || !slices.Equal(resultNames(resp.Results), []string{"d_null", "f_true"}) {
		t.Fatalf("exclude s1 = count %d results %v; want 2 [d_null f_true]", resp.MatchCount, resultNames(resp.Results))
	}
	for _, b := range resp.Backends {
		if b.Server == "s1" {
			t.Fatalf("excluded server in backends: %v", resp.Backends)
		}
	}
	if len(resp.Backends) != 1 || resp.Backends[0].Server != "s2" {
		t.Fatalf("backends after exclude = %v; want only s2", resp.Backends)
	}

	// Disjoint allowlist + exclusion succeeds by conjunction.
	resp, err = searcher.Search(ctx, search.Request{Query: "apple", TopK: 4, Servers: []string{"s2"}, ExcludeServers: []string{"s1"}})
	if err != nil || resp.MatchCount != 2 {
		t.Fatalf("allowlist s2 + exclude s1 = count %d err %v; want 2/nil", resp.MatchCount, err)
	}

	// Wire overlap.
	_, err = search.DecodeRequest(json.RawMessage(`{"query":"x","servers":["s1"],"exclude_servers":["s1"]}`), testConfig())
	checkFailure(t, err, search.CodeInvalidArguments, "servers and exclude_servers must not overlap")

	// Direct-Go overlap.
	_, err = searcher.Search(ctx, search.Request{Query: "apple", Servers: []string{"s1"}, ExcludeServers: []string{"s1"}})
	checkFailure(t, err, search.CodeInvalidArguments, "servers and exclude_servers must not overlap")

	// Unconfigured excluded name.
	_, err = searcher.Search(ctx, search.Request{Query: "apple", ExcludeServers: []string{"not-configured"}})
	checkFailure(t, err, search.CodeInvalidFilter, "exclude_servers must name configured servers")

	// Excluded server absent from upstream_unavailable reasons.
	alphaDoc := search.Document{ServerID: "alpha", RawName: "list_containers", PublicName: "t_" + strings.Repeat("a", 52), Description: "list running containers", Vector: vector(dimensions, 1)}
	snap := search.Snapshot{
		Revision:  strings.Repeat("a", 64),
		Model:     model(),
		Documents: []search.Document{alphaDoc},
		Backends: []search.Backend{
			{Server: "alpha", Status: "fresh", Availability: "available"},
			{Server: "beta", Status: "stale", Availability: "unavailable", Reason: "connect_failed"},
		},
	}
	s2 := newSearcher(t, snap, &countingProvider{}, testConfig())
	resp, err = s2.Search(ctx, search.Request{Query: "list containers", ExcludeServers: []string{"beta"}})
	if err != nil {
		t.Fatalf("exclude beta: %v", err)
	}
	for _, reason := range resp.DegradedReasons {
		if reason == "upstream_unavailable:beta" {
			t.Fatalf("excluded beta in reasons: %v", resp.DegradedReasons)
		}
	}
	for _, b := range resp.Backends {
		if b.Server == "beta" {
			t.Fatalf("excluded beta in backends: %v", resp.Backends)
		}
	}
}

func kindCorpus() search.Snapshot {
	doc := func(raw, public, kind string) search.Document {
		return search.Document{ServerID: "s1", RawName: raw, PublicName: public, Description: "apple", Kind: kind}
	}
	return search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			doc("tool_a", "a_tool", search.KindTool),
			doc("tool_b", "b_prompt", search.KindPrompt),
			doc("tool_c", "c_resource", search.KindResource),
			doc("tool_d", "d_plain", ""),
		},
		Backends: []search.Backend{{Server: "s1"}},
	}
}

func resultKinds(results []search.Result) []string {
	kinds := make([]string, len(results))
	for i, r := range results {
		kinds[i] = r.Kind
	}
	return kinds
}

func TestKindFilterAndResultKind(t *testing.T) {
	searcher := newSearcher(t, kindCorpus(), nil, testConfig())
	ctx := context.Background()

	resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 4})
	if err != nil {
		t.Fatalf("unfiltered kind: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"a_tool", "b_prompt", "c_resource", "d_plain"}) ||
		!slices.Equal(resultKinds(resp.Results), []string{"tool", "prompt", "resource", "tool"}) {
		t.Fatalf("unfiltered = %v kinds %v; want names/kinds in order, empty Kind reads as tool", resultNames(resp.Results), resultKinds(resp.Results))
	}

	for _, tc := range []struct {
		kinds []string
		want  []string
		wantK []string
	}{
		{[]string{"prompt"}, []string{"b_prompt"}, []string{"prompt"}},
		{[]string{"prompt", "resource"}, []string{"b_prompt", "c_resource"}, []string{"prompt", "resource"}},
		{[]string{"tool"}, []string{"a_tool", "d_plain"}, []string{"tool", "tool"}},
		{[]string{"resource"}, []string{"c_resource"}, []string{"resource"}},
	} {
		resp, err := searcher.Search(ctx, search.Request{Query: "apple", TopK: 4, Kinds: tc.kinds})
		if err != nil {
			t.Fatalf("kinds %v: %v", tc.kinds, err)
		}
		if !slices.Equal(resultNames(resp.Results), tc.want) || !slices.Equal(resultKinds(resp.Results), tc.wantK) || resp.MatchCount != len(tc.want) {
			t.Fatalf("kinds %v = %v kinds %v count %d; want %v %v", tc.kinds, resultNames(resp.Results), resultKinds(resp.Results), resp.MatchCount, tc.want, tc.wantK)
		}
	}

	// Absent kind on a tool-only index is a successful empty result.
	toolOnly := newSearcher(t, readonlyCorpus(), nil, testConfig())
	resp, err = toolOnly.Search(ctx, search.Request{Query: "apple", TopK: 4, Kinds: []string{"prompt"}})
	if err != nil {
		t.Fatalf("absent prompt kind: %v", err)
	}
	if resp.MatchCount != 0 || len(resp.Results) != 0 {
		t.Fatalf("prompt on tool-only = count %d results %v; want empty success", resp.MatchCount, resultNames(resp.Results))
	}
	// Existing fixtures (Kind "") all report tool.
	resp, err = toolOnly.Search(ctx, search.Request{Query: "apple", TopK: 4})
	if err != nil {
		t.Fatalf("tool-only unfiltered: %v", err)
	}
	for _, k := range resultKinds(resp.Results) {
		if k != "tool" {
			t.Fatalf("tool-only result kind = %q; want tool", k)
		}
	}

	// Unknown document kind fails searcher construction.
	bad := kindCorpus()
	bad.Documents[0].Kind = "bogus"
	if _, err := search.NewSearcher(bad, nil, testConfig()); err == nil {
		t.Fatal("NewSearcher accepted bogus document kind; want construction failure")
	}
}

func TestDiscoveryFiltersBeforeTopKFullPage(t *testing.T) {
	ctx := context.Background()

	// read_only_only: readonly hits rank below the unfiltered cut.
	s := newSearcher(t, readonlyCorpus(), nil, testConfig())
	resp, err := s.Search(ctx, search.Request{Query: "apple", TopK: 2, ReadOnlyOnly: readonlyBool(true)})
	if err != nil {
		t.Fatalf("read_only_only full page: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"e_true", "f_true"}) || resp.MatchCount != 3 {
		t.Fatalf("read_only_only page = %v count %d; want full [e_true f_true] count 3", resultNames(resp.Results), resp.MatchCount)
	}

	// exclude_servers: s2 hits rank below s1 hits in the unfiltered order.
	resp, err = s.Search(ctx, search.Request{Query: "apple", TopK: 2, ExcludeServers: []string{"s1"}})
	if err != nil {
		t.Fatalf("exclude full page: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"d_null", "f_true"}) || resp.MatchCount != 2 {
		t.Fatalf("exclude page = %v count %d; want full [d_null f_true] count 2", resultNames(resp.Results), resp.MatchCount)
	}

	// kind: prompt hits rank below tool hits.
	kindDoc := func(raw, public, kind string) search.Document {
		return search.Document{ServerID: "s1", RawName: raw, PublicName: public, Description: "apple", Kind: kind}
	}
	ks := newSearcher(t, search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			kindDoc("tool_a", "a_tool", search.KindTool),
			kindDoc("tool_b", "b_tool", search.KindTool),
			kindDoc("tool_c", "c_prompt", search.KindPrompt),
			kindDoc("tool_d", "d_prompt", search.KindPrompt),
			kindDoc("tool_e", "e_prompt", search.KindPrompt),
		},
		Backends: []search.Backend{{Server: "s1"}},
	}, nil, testConfig())
	resp, err = ks.Search(ctx, search.Request{Query: "apple", TopK: 2, Kinds: []string{"prompt"}})
	if err != nil {
		t.Fatalf("kind full page: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"c_prompt", "d_prompt"}) || resp.MatchCount != 3 {
		t.Fatalf("kind page = %v count %d; want full [c_prompt d_prompt] count 3", resultNames(resp.Results), resp.MatchCount)
	}

	// Eligible allow predicate: only s2 docs survive, still a full page;
	// a nil predicate is ignored.
	resp, err = s.Search(ctx, search.Request{Query: "apple", TopK: 2}, search.WithEligibleFilter(func(serverID, rawName, kind string) bool {
		return serverID == "s2" && kind == search.KindTool
	}))
	if err != nil {
		t.Fatalf("allow predicate page: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"d_null", "f_true"}) || resp.MatchCount != 2 {
		t.Fatalf("allow predicate page = %v count %d; want [d_null f_true] count 2", resultNames(resp.Results), resp.MatchCount)
	}
	resp, err = s.Search(ctx, search.Request{Query: "apple", TopK: 2}, search.WithEligibleFilter(nil))
	if err != nil {
		t.Fatalf("nil allow predicate: %v", err)
	}
	if resp.MatchCount != 7 {
		t.Fatalf("nil allow predicate count = %d; want 7 (ignored)", resp.MatchCount)
	}
}

// AC5: equal scores order by each entry's own public/wire name ascending
// byte-wise at lexical, vector, and fusion levels, with no kind precedence:
// a semantic tool name sorts before a p_ prompt when its bytes do
// (alpha__) and after it when they do not (zeta__), and repeated queries
// are byte-identical.
func TestEqualScorePromptToolTieBreak(t *testing.T) {
	ctx := context.Background()
	promptDoc := search.Document{
		ServerID: "s1", RawName: "greet", PublicName: "p_prompt",
		Description: "apple", Kind: search.KindPrompt,
	}
	toolDoc := func(public string) search.Document {
		return search.Document{
			ServerID: "s1", RawName: "x", PublicName: public,
			Description: "apple", Kind: search.KindTool,
		}
	}
	cases := []struct {
		name     string
		toolName string
		want     []string
	}{
		{name: "semantic tool before prompt", toolName: "alpha__x", want: []string{"alpha__x", "p_prompt"}},
		{name: "semantic tool after prompt", toolName: "zeta__x", want: []string{"p_prompt", "zeta__x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := search.Snapshot{
				Revision: strings.Repeat("a", 64),
				Model:    model(),
				Documents: []search.Document{
					// Prompt first in the snapshot: document order must not win.
					promptDoc,
					toolDoc(tc.toolName),
				},
				Backends: []search.Backend{{Server: "s1"}},
			}
			// Lexical level: identical text, equal BM25, keyword mode.
			keyword := newSearcher(t, snapshot, nil, testConfig())
			resp, err := keyword.Search(ctx, search.Request{Query: "apple", TopK: 2})
			if err != nil {
				t.Fatalf("lexical search: %v", err)
			}
			if !slices.Equal(resultNames(resp.Results), tc.want) {
				t.Fatalf("lexical order = %v; want %v", resultNames(resp.Results), tc.want)
			}
			// Fusion level: the prompt matches only lexically and the tool
			// only semantically, so with equal list weights both fuse to
			// weight/(constant+1) and the name key decides.
			vec := vector(dimensions, 7)
			fusedDocs := []search.Document{
				promptDoc,
				{ServerID: "s1", RawName: "x", PublicName: tc.toolName, Description: "banana", Kind: search.KindTool, Vector: vec},
			}
			fusedSnapshot := snapshot
			fusedSnapshot.Documents = fusedDocs
			fused := newSearcher(t, fusedSnapshot, &fixedProvider{vectors: [][]float64{vec}}, testConfig())
			first, err := fused.Search(ctx, search.Request{Query: "apple", TopK: 2})
			if err != nil {
				t.Fatalf("fusion search: %v", err)
			}
			if !slices.Equal(resultNames(first.Results), tc.want) {
				t.Fatalf("fusion order = %v; want %v", resultNames(first.Results), tc.want)
			}
			if len(first.Results) != 2 || first.Results[0].Score != first.Results[1].Score {
				t.Fatalf("fusion scores = %+v; want two equal fused scores", first.Results)
			}
			second, err := fused.Search(ctx, search.Request{Query: "apple", TopK: 2})
			if err != nil {
				t.Fatalf("repeated fusion search: %v", err)
			}
			if !slices.Equal(resultNames(second.Results), resultNames(first.Results)) ||
				len(second.Results) != len(first.Results) ||
				second.Results[0].Score != first.Results[0].Score ||
				second.Results[1].Score != first.Results[1].Score {
				t.Fatalf("repeated query differs: %+v vs %+v", second.Results, first.Results)
			}
			// Vector level: no lexical overlap, identical vectors, equal
			// cosine; the vector ranking tie-break is the same name key.
			vectorDocs := []search.Document{
				{ServerID: "s1", RawName: "greet", PublicName: "p_prompt", Description: "pear", Kind: search.KindPrompt, Vector: vec},
				{ServerID: "s1", RawName: "x", PublicName: tc.toolName, Description: "plum", Kind: search.KindTool, Vector: vec},
			}
			vectorSnapshot := snapshot
			vectorSnapshot.Documents = vectorDocs
			vectorSearcher := newSearcher(t, vectorSnapshot, &fixedProvider{vectors: [][]float64{vec}}, testConfig())
			resp, err = vectorSearcher.Search(ctx, search.Request{Query: "quasar", TopK: 2})
			if err != nil {
				t.Fatalf("vector search: %v", err)
			}
			if !slices.Equal(resultNames(resp.Results), tc.want) {
				t.Fatalf("vector order = %v; want %v", resultNames(resp.Results), tc.want)
			}
		})
	}
}

// AC1 (BM25 level): a term occurring only in a prompt argument description,
// carried through the synthesized properties schema, matches the prompt.
func TestPromptArgumentDescriptionBM25(t *testing.T) {
	snapshot := search.Snapshot{
		Revision: strings.Repeat("a", 64),
		Model:    model(),
		Documents: []search.Document{
			{ServerID: "s1", RawName: "read", PublicName: "alpha__read", Description: "read rows", Kind: search.KindTool},
			{
				ServerID: "s1", RawName: "greet", PublicName: "p_prompt", Description: "friendly opener",
				InputSchema: json.RawMessage(`{"properties":{"topic":{"description":"zephyrquill subject"}}}`),
				Kind:        search.KindPrompt,
			},
		},
		Backends: []search.Backend{{Server: "s1"}},
	}
	s := newSearcher(t, snapshot, nil, testConfig())
	resp, err := s.Search(context.Background(), search.Request{Query: "zephyrquill", TopK: 2})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !slices.Equal(resultNames(resp.Results), []string{"p_prompt"}) || resp.Results[0].Kind != search.KindPrompt {
		t.Fatalf("results = %+v; want only the prompt matched by its argument description", resp.Results)
	}
}

func TestAdmitRejectsNonNilEmptyKinds(t *testing.T) {
	searcher := newSearcher(t, readonlyCorpus(), nil, testConfig())
	ctx := context.Background()

	_, err := searcher.Search(ctx, search.Request{Query: "apple", Kinds: []string{}})
	checkFailure(t, err, search.CodeInvalidFilter, "kind must not be empty when provided")

	_, err = searcher.Search(ctx, search.Request{Query: "apple", ExcludeServers: []string{}})
	checkFailure(t, err, search.CodeInvalidFilter, "exclude_servers must not be empty when provided")

	// Nil for each admits.
	if _, err := searcher.Search(ctx, search.Request{Query: "apple", Kinds: nil, ExcludeServers: nil}); err != nil {
		t.Fatalf("nil kinds/exclude rejected: %v", err)
	}
}

func TestCompoundInvalidDiscoveryFilterPrecedence(t *testing.T) {
	cfg := testConfig()
	ctx := context.Background()
	searcher := newSearcher(t, readonlyCorpus(), nil, cfg)

	listJSON := func(values ...string) string {
		quoted := make([]string, len(values))
		for i, v := range values {
			quoted[i] = `"` + v + `"`
		}
		return "[" + strings.Join(quoted, ",") + "]"
	}
	repeat := func(value string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = value
		}
		return out
	}

	// Decoder: over-bound exclude_servers + overlap -> bound error.
	overExclude := append([]string{"s1"}, repeat("other", 32)...)
	raw := `{"query":"x","servers":["s1"],"exclude_servers":` + listJSON(overExclude...) + `}`
	_, err := search.DecodeRequest(json.RawMessage(raw), cfg)
	checkFailure(t, err, search.CodeInvalidArguments, "exclude_servers exceeds maximum of 32 entries")

	// Decoder: over-bound servers + invalid kind -> servers bound error.
	raw = `{"query":"x","servers":` + listJSON(repeat("s1", 33)...) + `,"kind":["bogus"]}`
	_, err = search.DecodeRequest(json.RawMessage(raw), cfg)
	checkFailure(t, err, search.CodeInvalidArguments, "servers exceeds maximum of 32 entries")

	// Decoder: invalid kind + overlap -> kind value error.
	raw = `{"query":"x","servers":["s1"],"exclude_servers":["s1"],"kind":["bogus"]}`
	_, err = search.DecodeRequest(json.RawMessage(raw), cfg)
	checkFailure(t, err, search.CodeInvalidArguments, "kind must be one of tool, prompt, resource")

	// Admit: non-nil-empty Kinds + overlap -> kind-empty error.
	_, err = searcher.Search(ctx, search.Request{Query: "apple", Servers: []string{"s1"}, ExcludeServers: []string{"s1"}, Kinds: []string{}})
	checkFailure(t, err, search.CodeInvalidFilter, "kind must not be empty when provided")

	// Admit: overlap + unconfigured excluded name -> overlap error.
	_, err = searcher.Search(ctx, search.Request{Query: "apple", Servers: []string{"s1"}, ExcludeServers: []string{"s1", "not-configured"}})
	checkFailure(t, err, search.CodeInvalidArguments, "servers and exclude_servers must not overlap")

	// Admit: invalid kind value + overlap -> kind value error.
	_, err = searcher.Search(ctx, search.Request{Query: "apple", Servers: []string{"s1"}, ExcludeServers: []string{"s1"}, Kinds: []string{"bogus"}})
	checkFailure(t, err, search.CodeInvalidArguments, "kind must be one of tool, prompt, resource")
}

// --- Session adjustments (T2: boost + already-exposed demotion) ---

func adjustmentVector(k float64) []float64 {
	v := make([]float64, dimensions)
	v[0] = 1
	v[1] = k
	return v
}

type adjustmentProvider struct{}

func (adjustmentProvider) Embed(_ context.Context, _ []string) ([][]float64, error) {
	v := make([]float64, dimensions)
	v[0] = 1
	return [][]float64{v}, nil
}

// rankedAdjustmentSearcher builds one exposed-candidate document plus
// filler documents that consume lexical/vector ranks without entering the
// fused top ranks: lexFillers carry only the query term, vecFillers only a
// vector. lexReps/vecK of the target documents place them at exact ranks.
func rankedAdjustmentDocs(targetName string, targetLexReps int, targetVecK float64, fillers int) []search.Document {
	docs := []search.Document{{
		ServerID: "alpha", RawName: targetName, PublicName: "alpha__" + targetName,
		Description: strings.Repeat("stream ", targetLexReps),
		Vector:      adjustmentVector(targetVecK),
	}}
	for i := 0; i < fillers; i++ {
		lexName := fmt.Sprintf("lex%02d", i)
		docs = append(docs, search.Document{
			ServerID: "alpha", RawName: lexName, PublicName: "alpha__" + lexName,
			Description: strings.Repeat("stream ", 30-i),
		})
		vecName := fmt.Sprintf("vec%02d", i)
		docs = append(docs, search.Document{
			ServerID: "alpha", RawName: vecName, PublicName: "alpha__" + vecName,
			Description: "unrelated words",
			Vector:      adjustmentVector(float64(i) + 1),
		})
	}
	return docs
}

func adjustmentSearcher(t *testing.T, docs []search.Document) *search.Searcher {
	t.Helper()
	snapshot := search.Snapshot{
		Revision:  strings.Repeat("a", 64),
		Model:     model(),
		Documents: docs,
		Backends:  []search.Backend{{Server: "alpha", Status: "fresh", Availability: "available", Revision: strings.Repeat("a", 64), LastSuccessAt: time.Unix(1, 0).UTC()}},
	}
	return newSearcher(t, snapshot, adjustmentProvider{}, testConfig())
}

func resultIndex(t *testing.T, response search.Response, toolName string) int {
	t.Helper()
	for i, result := range response.Results {
		if result.ToolName == toolName {
			return i
		}
	}
	t.Fatalf("results = %v; want %q present", response.Results, toolName)
	return -1
}

func TestSessionAdjustmentBoostEntersFromTopKPlusOne(t *testing.T) {
	docs := []search.Document{
		{ServerID: "alpha", RawName: "first", PublicName: "alpha__first", Description: strings.Repeat("stream ", 30)},
		{ServerID: "alpha", RawName: "second", PublicName: "alpha__second", Description: strings.Repeat("stream ", 10)},
		{ServerID: "alpha", RawName: "third", PublicName: "alpha__third", Description: strings.Repeat("stream ", 1)},
	}
	searcher := adjustmentSearcher(t, docs)
	searcher2 := searcher
	_ = searcher2
	base, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Results) != 1 || base.Results[0].ToolName != "alpha__first" {
		t.Fatalf("base top1 = %v; want alpha__first", base.Results)
	}
	boosted, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 1},
		search.WithSessionAdjustments("alpha__prev", map[string]int{"alpha__second": 10}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(boosted.Results) != 1 || boosted.Results[0].ToolName != "alpha__second" {
		t.Fatalf("boosted top1 = %v; want rank-2 follow-up alpha__second (top_k+1)", boosted.Results)
	}
	if boosted.MatchCount != 3 {
		t.Fatalf("match count = %d; want 3", boosted.MatchCount)
	}
	if !boosted.SessionBoosted || boosted.SessionDemoted {
		t.Fatalf("adjustment flags boosted=%v demoted=%v; want boosted only", boosted.SessionBoosted, boosted.SessionDemoted)
	}
	if boosted.Results[0].AlreadyExposed {
		t.Fatal("follow-up without exposure state must report already_exposed=false")
	}
	// Reported score is the unadjusted fused score: the boosted winner
	// keeps the score it had at rank 2 without the adjustment.
	unadjusted, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 3})
	if err != nil {
		t.Fatal(err)
	}
	if boosted.Results[0].Score != unadjusted.Results[1].Score {
		t.Fatalf("boosted score = %v; want unadjusted rank-2 score %v", boosted.Results[0].Score, unadjusted.Results[1].Score)
	}
}

func exposedOnly(serverID, rawName string) func(kind, serverIDArg, rawNameArg string) bool {
	return func(kind, s, r string) bool {
		return kind == search.KindTool && s == serverID && r == rawName
	}
}

func TestSessionAdjustmentDemotesComparableExposed(t *testing.T) {
	docs := []search.Document{
		{ServerID: "alpha", RawName: "target", PublicName: "alpha__target", Description: strings.Repeat("stream ", 40), Vector: adjustmentVector(0)},
		{ServerID: "alpha", RawName: "other", PublicName: "alpha__other", Description: strings.Repeat("stream ", 39), Vector: adjustmentVector(0.5)},
	}
	searcher := adjustmentSearcher(t, docs)
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 2},
		search.WithSessionAdjustments("", nil, exposedOnly("alpha", "target")))
	if err != nil {
		t.Fatal(err)
	}
	if got := resultIndex(t, response, "alpha__other"); got != 0 {
		t.Fatalf("comparable unexposed must precede demoted exposed; results = %v", response.Results)
	}
	if !response.Results[1].AlreadyExposed || response.Results[0].AlreadyExposed {
		t.Fatalf("already_exposed flags = %v; want other=false target=true", response.Results)
	}
	if !response.SessionDemoted {
		t.Fatal("demotion must be reported for the session-adjustment metric")
	}
}

func TestSessionAdjustmentStrongerExposedStaysAbove(t *testing.T) {
	docs := rankedAdjustmentDocs("target", 40, 0, 18)
	docs = append(docs, search.Document{
		ServerID: "alpha", RawName: "weak", PublicName: "alpha__weak",
		Description: "stream", Vector: adjustmentVector(19),
	})
	searcher := adjustmentSearcher(t, docs)
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 4},
		search.WithSessionAdjustments("", nil, exposedOnly("alpha", "target")))
	if err != nil {
		t.Fatal(err)
	}
	targetAt := resultIndex(t, response, "alpha__target")
	weakAt := resultIndex(t, response, "alpha__weak")
	if targetAt > weakAt {
		t.Fatalf("exposed entry stronger by more than CAP must not fall below weak: results = %v", response.Results)
	}
}

func TestSessionAdjustmentTwoCapSwingDC20(t *testing.T) {
	docs := rankedAdjustmentDocs("target", 40, 0, 25)
	docs = append(docs, search.Document{
		ServerID: "alpha", RawName: "followup", PublicName: "alpha__followup",
		Description: "stream", Vector: adjustmentVector(26),
	})
	searcher := adjustmentSearcher(t, docs)
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 4},
		search.WithSessionAdjustments("alpha__prev", map[string]int{"alpha__followup": 10}, exposedOnly("alpha", "target")))
	if err != nil {
		t.Fatal(err)
	}
	followAt := resultIndex(t, response, "alpha__followup")
	targetAt := resultIndex(t, response, "alpha__target")
	if followAt > targetAt {
		t.Fatalf("DC-20: boosted unexposed up to 2CAP weaker post-boost must precede exposed: results = %v", response.Results)
	}
}

func TestSessionAdjustmentBoostAloneCannotBeatStrongerByOverCap(t *testing.T) {
	docs := rankedAdjustmentDocs("strong", 40, 0, 18)
	docs = append(docs, search.Document{
		ServerID: "alpha", RawName: "followup", PublicName: "alpha__followup",
		Description: "stream", Vector: adjustmentVector(19),
	})
	searcher := adjustmentSearcher(t, docs)
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 4},
		search.WithSessionAdjustments("alpha__prev", map[string]int{"alpha__followup": 100}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := resultIndex(t, response, "alpha__strong"); got != 0 {
		t.Fatalf("boost alone must not outrank a match stronger by more than CAP: results = %v", response.Results)
	}
	if !response.SessionBoosted {
		t.Fatal("boosted follow-up must be reported for the session-adjustment metric")
	}
}

func TestSessionAdjustmentColdAndAllExposedEquivalence(t *testing.T) {
	docs := []search.Document{
		{ServerID: "alpha", RawName: "one", PublicName: "alpha__one", Description: strings.Repeat("stream ", 30)},
		{ServerID: "alpha", RawName: "two", PublicName: "alpha__two", Description: strings.Repeat("stream ", 20)},
		{ServerID: "alpha", RawName: "three", PublicName: "alpha__three", Description: strings.Repeat("stream ", 10)},
	}
	searcher := adjustmentSearcher(t, docs)
	base, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 3})
	if err != nil {
		t.Fatal(err)
	}
	variants := map[string][]search.SearchOption{
		"empty option":        {search.WithSessionAdjustments("", nil, nil)},
		"all exposed":         {search.WithSessionAdjustments("", nil, func(string, string, string) bool { return true })},
		"prev no transitions": {search.WithSessionAdjustments("alpha__x", map[string]int{}, func(string, string, string) bool { return false })},
	}
	for name, opts := range variants {
		got, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 3}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Results) != len(base.Results) {
			t.Fatalf("%s: %d results; want %d", name, len(got.Results), len(base.Results))
		}
		for i := range base.Results {
			if got.Results[i].ToolName != base.Results[i].ToolName || got.Results[i].Score != base.Results[i].Score {
				t.Fatalf("%s: result %d = %+v; want exact normal order %+v", name, i, got.Results[i], base.Results[i])
			}
		}
	}
}

func TestSessionAdjustmentKindGateAndExposedKey(t *testing.T) {
	docs := []search.Document{
		{ServerID: "alpha", RawName: "target", PublicName: "alpha__target", Description: strings.Repeat("stream ", 30)},
		{ServerID: "alpha", RawName: "target", PublicName: "p__target", Description: strings.Repeat("stream ", 20), Kind: search.KindPrompt},
		{ServerID: "alpha", RawName: "res", PublicName: "r__res", Description: strings.Repeat("stream ", 10), Kind: search.KindResource},
	}
	searcher := adjustmentSearcher(t, docs)
	// Even a predicate answering true for every kind must not expose or
	// demote prompt/resource entries (DC-18 kind gate).
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 3},
		search.WithSessionAdjustments("", nil, func(string, string, string) bool { return true }))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]search.Result{}
	for _, result := range response.Results {
		byName[result.ToolName] = result
	}
	if !byName["alpha__target"].AlreadyExposed {
		t.Fatalf("tool entry already_exposed = false; want true: %v", response.Results)
	}
	if byName["p__target"].AlreadyExposed || byName["r__res"].AlreadyExposed {
		t.Fatalf("prompt/resource entries must always carry already_exposed=false: %v", response.Results)
	}
	if resultIndex(t, response, "p__target") > resultIndex(t, response, "alpha__target") {
		t.Fatalf("demoted tool must fall below the comparable prompt: %v", response.Results)
	}
}

func TestSessionAdjustmentBoostedExposedPrecedence(t *testing.T) {
	docs := rankedAdjustmentDocs("target", 40, 0, 18)
	docs = append(docs, search.Document{
		ServerID: "alpha", RawName: "followup", PublicName: "alpha__followup",
		Description: "stream", Vector: adjustmentVector(19),
	})
	searcher := adjustmentSearcher(t, docs)
	// Equal boosts: comparability is the raw band. The exposed entry is
	// stronger by more than CAP raw, so equal boosts keep it first.
	response, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 4},
		search.WithSessionAdjustments("alpha__prev",
			map[string]int{"alpha__target": 10, "alpha__followup": 10},
			exposedOnly("alpha", "target")))
	if err != nil {
		t.Fatal(err)
	}
	if got := resultIndex(t, response, "alpha__target"); got != 0 {
		t.Fatalf("equal-boost stronger exposed must stay first: %v", response.Results)
	}
}

// TestSessionAdjustmentJointBoostAndDemoteOracle is the T4 joint AC9+AC14
// oracle: in ONE pre-truncation adjustment pass, the acked follow-up enters
// from beyond top_k (AC9), a comparable exposed entry is demoted below a
// comparable unexposed entry (AC14), and an exposed entry stronger than
// post-CAP never falls below a clearly weaker unexposed entry (AC14).
func TestSessionAdjustmentJointBoostAndDemoteOracle(t *testing.T) {
	docs := rankedAdjustmentDocs("strongexposed", 40, 0, 18)
	docs = append(docs,
		search.Document{
			ServerID: "alpha", RawName: "comparableexposed", PublicName: "alpha__comparableexposed",
			Description: strings.Repeat("stream ", 20), Vector: adjustmentVector(10),
		},
		search.Document{
			ServerID: "alpha", RawName: "weakunexposed", PublicName: "alpha__weakunexposed",
			Description: "stream", Vector: adjustmentVector(19),
		},
		search.Document{
			ServerID: "alpha", RawName: "followup", PublicName: "alpha__followup",
			Description: "stream", Vector: adjustmentVector(26),
		},
	)
	searcher := adjustmentSearcher(t, docs)
	exposed := func(kind, _, rawName string) bool {
		return kind == search.KindTool && (rawName == "strongexposed" || rawName == "comparableexposed")
	}
	adjust := search.WithSessionAdjustments("alpha__prev",
		map[string]int{"alpha__followup": 10}, exposed)

	base, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Results) != 1 || base.Results[0].ToolName != "alpha__strongexposed" {
		t.Fatalf("unadjusted top1 = %v; want alpha__strongexposed", base.Results)
	}

	// AC9 half: with TopK=1 the boosted follow-up enters from beyond the
	// unadjusted top_k, and its reported score stays the unadjusted fused
	// score it held at its unadjusted rank.
	boosted, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 1}, adjust)
	if err != nil {
		t.Fatal(err)
	}
	if len(boosted.Results) != 1 || boosted.Results[0].ToolName != "alpha__followup" {
		t.Fatalf("jointly adjusted top1 = %v; want alpha__followup entering from beyond top_k", boosted.Results)
	}
	// Reported scores stay unadjusted: the boosted winner's fused score
	// remains below the unadjusted top score it overtook.
	if boosted.Results[0].Score >= base.Results[0].Score {
		t.Fatalf("boosted score = %v; want unadjusted fused score below unadjusted top %v",
			boosted.Results[0].Score, base.Results[0].Score)
	}
	if !boosted.SessionBoosted {
		t.Fatalf("flags boosted=%v demoted=%v; want boosted in the joint pass", boosted.SessionBoosted, boosted.SessionDemoted)
	}

	// AC14 half in the same pass: comparable exposed falls below the
	// comparable unexposed, while the clearly stronger exposed entry stays
	// above the clearly weaker unexposed entry.
	full, err := searcher.Search(context.Background(), search.Request{Query: "stream", TopK: 4}, adjust)
	if err != nil {
		t.Fatal(err)
	}
	if got := resultIndex(t, full, "alpha__followup"); got != 0 {
		t.Fatalf("followup must lead the joint pass: %v", full.Results)
	}
	if resultIndex(t, full, "alpha__weakunexposed") > resultIndex(t, full, "alpha__comparableexposed") {
		t.Fatalf("comparable exposed must be demoted below comparable unexposed: %v", full.Results)
	}
	if resultIndex(t, full, "alpha__strongexposed") > resultIndex(t, full, "alpha__weakunexposed") {
		t.Fatalf("clearly stronger exposed must not fall below clearly weaker unexposed: %v", full.Results)
	}
	if !full.SessionBoosted || !full.SessionDemoted {
		t.Fatalf("flags boosted=%v demoted=%v; want both reported in the joint pass", full.SessionBoosted, full.SessionDemoted)
	}
	if !full.Results[resultIndex(t, full, "alpha__comparableexposed")].AlreadyExposed {
		t.Fatalf("comparableexposed must report already_exposed=true: %v", full.Results)
	}
}

// searchModeCount reads one mode's observation count from a metrics
// exposition; a missing count line means zero observations.
func searchModeCount(t *testing.T, exp, mode string) float64 {
	t.Helper()
	prefix := `bridge_search_duration_seconds_count{mode="` + mode + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable count line %q: %v", line, err)
			}
			return value
		}
	}
	return 0
}

func searchExposition(t *testing.T, metrics *observe.Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return recorder.Body.String()
}

// TestSearchDurationClassifiesPositiveContributionHybrid pins AC7: a
// successful embed whose semantic ranked list is non-empty and actually fused
// records exactly one hybrid observation.
func TestSearchDurationClassifiesPositiveContributionHybrid(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	provider := &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}
	searcher := newSearcher(t, corpus(), provider, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "containers", TopK: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if response.Mode != search.ModeHybrid {
		t.Fatalf("Mode = %q; want hybrid", response.Mode)
	}
	count := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeHybrid)
	if count != 1 {
		t.Fatalf("hybrid count = %v; want exactly 1", count)
	}
	if other := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeBM25Fallback) + searchModeCount(t, searchExposition(t, metrics), observe.SearchModeCacheHit); other != 0 {
		t.Fatalf("unexpected non-hybrid observations: %v", other)
	}
}

// TestSearchDurationEmbedFailureRecordsBM25Fallback pins AC7/AC10: a forced
// embedding-provider failure classifies lexical-only, never hybrid.
func TestSearchDurationEmbedFailureRecordsBM25Fallback(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	provider := &countingProvider{fail: true}
	searcher := newSearcher(t, corpus(), provider, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "containers", TopK: 3})
	if err != nil {
		t.Fatalf("Search with failed embed must degrade, not fail: %v", err)
	}
	if response.Mode != search.ModeKeyword {
		t.Fatalf("Mode = %q; want keyword", response.Mode)
	}
	if count := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeBM25Fallback); count != 1 {
		t.Fatalf("bm25_fallback count = %v; want exactly 1", count)
	}
	if count := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeHybrid); count != 0 {
		t.Fatalf("provider failure must never record hybrid, got %v", count)
	}
}

// TestSearchDurationNonpositiveSimilarityRecordsBM25Fallback pins AC10's
// deterministic nonpositive-similarity fixture: a successful embedding whose
// every cosine similarity is discarded (<= 0) leaves an empty semantic list
// despite the internal hybrid_partial mode, and must classify bm25_fallback.
func TestSearchDurationNonpositiveSimilarityRecordsBM25Fallback(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	opposite := make([]float64, dimensions)
	for i := range opposite {
		opposite[i] = -(1 + float64(i)/1000)
	}
	provider := &fixedProvider{vectors: [][]float64{opposite}}
	snapshot := corpus()
	// One vector-less document makes vectorizable < len(eligible), so the
	// internal input mode is hybrid_partial while the opposite query vector
	// makes every cosine similarity <= 0 and the semantic list empty.
	snapshot.Documents[2].Vector = nil
	searcher := newSearcher(t, snapshot, provider, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "containers", TopK: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if response.Mode != search.ModeHybridPartial {
		t.Fatalf("Mode = %q; want hybrid_partial (internal input mode)", response.Mode)
	}
	if count := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeBM25Fallback); count != 1 {
		t.Fatalf("bm25_fallback count = %v; want exactly 1 despite successful embed", count)
	}
	if count := searchModeCount(t, searchExposition(t, metrics), observe.SearchModeHybrid); count != 0 {
		t.Fatalf("empty semantic list must never record hybrid, got %v", count)
	}
}

// TestSearchDurationCacheHitPrecedence pins AC8: the second identical query is
// served from the vector cache and classifies cache_hit, overriding the
// participation classification; the cache-populating first call is hybrid,
// never cache_hit.
func TestSearchDurationCacheHitPrecedence(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	provider := &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}
	searcher := newSearcher(t, corpus(), provider, cfg)
	request := search.Request{Query: "containers", TopK: 3}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("first Search: %v", err)
	}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("second Search: %v", err)
	}
	exp := searchExposition(t, metrics)
	if count := searchModeCount(t, exp, observe.SearchModeCacheHit); count != 1 {
		t.Fatalf("cache_hit count = %v; want exactly 1", count)
	}
	if count := searchModeCount(t, exp, observe.SearchModeHybrid); count != 1 {
		t.Fatalf("hybrid count = %v; want exactly 1 (cache-populating call is never cache_hit)", count)
	}
	if count := searchModeCount(t, exp, observe.SearchModeBM25Fallback); count != 0 {
		t.Fatalf("unexpected bm25_fallback count %v", count)
	}
}

// TestSearchDurationNoObservationBeforeSearch pins AC9's pre-search boundary
// inside the searcher: a query refused at admission records nothing.
func TestSearchDurationNoObservationBeforeSearch(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	searcher := newSearcher(t, corpus(), &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}, cfg)
	if _, err := searcher.Search(context.Background(), search.Request{Query: "", TopK: 3}); err == nil {
		t.Fatal("expected admission refusal for an empty query")
	}
	exp := searchExposition(t, metrics)
	for _, mode := range []string{observe.SearchModeHybrid, observe.SearchModeBM25Fallback, observe.SearchModeCacheHit} {
		if count := searchModeCount(t, exp, mode); count != 0 {
			t.Fatalf("pre-search refusal recorded %s=%v; want none", mode, count)
		}
	}
}

// embeddingOutcomeCount reads one bridge_embedding_requests_total series
// count from the exposition; a missing line means zero observations.
func embeddingOutcomeCount(t *testing.T, exp, server, kind, outcome string) float64 {
	t.Helper()
	prefix := `bridge_embedding_requests_total{kind="` + kind + `",outcome="` + outcome + `",server="` + server + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable count line %q: %v", line, err)
			}
			return value
		}
	}
	return 0
}

// coverageRatio reads one bridge_embedding_coverage_ratio value; -1 marks an
// absent series.
func coverageRatio(t *testing.T, exp, server string) float64 {
	t.Helper()
	prefix := `bridge_embedding_coverage_ratio{server="` + server + `"} `
	for _, line := range strings.Split(exp, "\n") {
		if strings.HasPrefix(line, prefix) {
			value, err := strconv.ParseFloat(strings.TrimPrefix(line, prefix), 64)
			if err != nil {
				t.Fatalf("unparsable gauge line %q: %v", line, err)
			}
			return value
		}
	}
	return -1
}

// TestQueryEmbeddingRecordsQueryOutcomes pins R8/AC36+AC39 at the query seam:
// the cache-populating provider call records exactly one query success, the
// cache-served repeat records ONLY query cache_hit, search never records a
// document observation, and the coverage gauge is untouched by search.
func TestQueryEmbeddingRecordsQueryOutcomes(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	if !metrics.SetEmbeddingCoverage("_bridge", 0.5) {
		t.Fatal("seed coverage gauge")
	}
	cfg := testConfig()
	cfg.Metrics = metrics
	provider := &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}
	searcher := newSearcher(t, corpus(), provider, cfg)
	request := search.Request{Query: "containers", TopK: 3}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("first Search: %v", err)
	}
	exp := searchExposition(t, metrics)
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeSuccess); count != 1 {
		t.Fatalf("query success count = %v; want exactly 1", count)
	}
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeCacheHit); count != 0 {
		t.Fatalf("cache-populating call must never be cache_hit, got %v", count)
	}
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindDocument, observe.EmbeddingOutcomeSuccess); count != 0 {
		t.Fatalf("search must never record document observations, got %v", count)
	}
	if got := coverageRatio(t, exp, "_bridge"); got != 0.5 {
		t.Fatalf("coverage after query success = %v; want unchanged 0.5", got)
	}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("second Search: %v", err)
	}
	exp = searchExposition(t, metrics)
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeCacheHit); count != 1 {
		t.Fatalf("cache_hit count = %v; want exactly 1", count)
	}
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeSuccess); count != 1 {
		t.Fatalf("cache hit must not add a success observation, success = %v", count)
	}
	if got := coverageRatio(t, exp, "_bridge"); got != 0.5 {
		t.Fatalf("coverage after cache hit = %v; want unchanged 0.5 (CR7-5)", got)
	}
}

// TestQueryEmbeddingAttributesSingleServerQuery pins AD1's query attribution:
// a query targeting exactly one server records that server; the aggregate is
// used only when the search is not attributable to one server.
func TestQueryEmbeddingAttributesSingleServerQuery(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	provider := &fixedProvider{vectors: [][]float64{vector(dimensions, 1)}}
	searcher := newSearcher(t, corpus(), provider, cfg)
	request := search.Request{Query: "containers", TopK: 3, Servers: []string{"portainer"}}
	if _, err := searcher.Search(context.Background(), request); err != nil {
		t.Fatalf("Search: %v", err)
	}
	exp := searchExposition(t, metrics)
	if count := embeddingOutcomeCount(t, exp, "portainer", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeSuccess); count != 1 {
		t.Fatalf("single-server query success count = %v; want exactly 1 under server=portainer", count)
	}
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeSuccess); count != 0 {
		t.Fatalf("single-server query must not use the aggregate, got %v", count)
	}
}

// TestQueryEmbeddingFailureRecordsQueryFailure pins R8/AC36+AC39: a failed
// query-vector provider call records exactly one query failure and no
// success or cache_hit observation.
func TestQueryEmbeddingFailureRecordsQueryFailure(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	cfg := testConfig()
	cfg.Metrics = metrics
	searcher := newSearcher(t, corpus(), &countingProvider{fail: true}, cfg)
	response, err := searcher.Search(context.Background(), search.Request{Query: "containers", TopK: 3})
	if err != nil {
		t.Fatalf("Search with failed embed must degrade, not fail: %v", err)
	}
	if response.Mode != search.ModeKeyword {
		t.Fatalf("Mode = %q; want keyword after provider failure", response.Mode)
	}
	exp := searchExposition(t, metrics)
	if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, observe.EmbeddingOutcomeFailure); count != 1 {
		t.Fatalf("query failure count = %v; want exactly 1", count)
	}
	for _, outcome := range []string{observe.EmbeddingOutcomeSuccess, observe.EmbeddingOutcomeCacheHit} {
		if count := embeddingOutcomeCount(t, exp, "_bridge", observe.EmbeddingKindQuery, outcome); count != 0 {
			t.Fatalf("unexpected query %s count %v", outcome, count)
		}
	}
}
