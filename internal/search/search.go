// Package search implements the bridge's global hybrid tool search: BM25 over
// the formatter-v2 tool text, exact normalised cosine over current embeddings,
// and reciprocal-rank fusion of the two rankings (plan §4.8).
package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

// Bounds and defaults pinned by the plan (§4.2, §4.8). The embedding width is
// not one of them: it is the operator's configured model identity, bounded to
// 1..4096 by the configuration layer and carried on every Snapshot, so a
// vector is only ever validated against the width it was produced at.
const (
	// FormatVersion tags the formatter-v2 content identity.
	FormatVersion = "v2"

	DefaultTopK          = 10
	DefaultTopKMax       = 50
	IndexTopKDefault     = 3
	IndexTopKMax         = 4
	DefaultKeywordWeight = 0.5
	DefaultVectorWeight  = 0.5
	DefaultRRFConstant   = 60.0
	DefaultBM25K1        = 1.2
	DefaultBM25B         = 0.75
	DefaultCacheEntries  = 256
	DefaultCacheTTL      = 5 * time.Minute
	DefaultEmbedTimeout  = 10 * time.Second
	DefaultMaxQueryRunes = 2048

	// Indexed-text budget bounds (discovery enrichment). The default is the
	// rendering budget when no operator value is configured; admission via
	// Config.validate is stricter than the rendering rule below.
	DefaultIndexedTextMaxChars = 4096
	MinIndexedTextMaxChars     = 256
	MaxIndexedTextMaxChars     = 16384
	// MaxIndexedSchemaBytes caps the input schema the formatter will decode;
	// larger schemas render name+description only, without any decoding.
	MaxIndexedSchemaBytes = 262144
)

// EffectiveIndexedTextMaxChars is the single rendering rule for the indexed
// text budget: raw <= 0 renders at the default, 1..255 at the minimum,
// in-range values unchanged, and larger values at the maximum.
func EffectiveIndexedTextMaxChars(raw int) int {
	switch {
	case raw <= 0:
		return DefaultIndexedTextMaxChars
	case raw < MinIndexedTextMaxChars:
		return MinIndexedTextMaxChars
	case raw > MaxIndexedTextMaxChars:
		return MaxIndexedTextMaxChars
	default:
		return raw
	}
}

// Failure is a safe, payload-free search failure the tool layer maps to an
// invalid-params style error.
type Failure struct {
	Code    string
	Message string
}

func (f *Failure) Error() string { return f.Code + ": " + f.Message }

// Tool-layer error codes.
const (
	CodeInvalidArguments = "invalid_arguments"
	CodeInvalidFilter    = "invalid_filter"
)

// Catalog entry kinds. An empty Document.Kind reads as KindTool.
const (
	KindTool     = "tool"
	KindPrompt   = "prompt"
	KindResource = "resource"
)

func validKindValue(kind string) bool {
	return kind == KindTool || kind == KindPrompt || kind == KindResource
}

func effectiveKind(kind string) string {
	if kind == "" {
		return KindTool
	}
	return kind
}

func serversOverlap(servers, exclude []string) bool {
	if len(servers) == 0 || len(exclude) == 0 {
		return false
	}
	excluded := make(map[string]bool, len(exclude))
	for _, server := range exclude {
		excluded[server] = true
	}
	for _, server := range servers {
		if excluded[server] {
			return true
		}
	}
	return false
}

// Config is the search admission configuration.
type Config struct {
	TopKDefault    int
	TopKMax        int
	KeywordWeight  float64
	VectorWeight   float64
	RRFConstant    float64
	BM25K1         float64
	BM25B          float64
	CacheEntries   int
	CacheTTL       time.Duration
	EmbedTimeout   time.Duration
	MaxQueryLength int
	// IndexedTextMaxChars is the raw indexed-text budget; 0 means default.
	IndexedTextMaxChars int
	// Metrics is the optional observe surface receiving one truthful
	// bridge_search_duration_seconds observation per admitted search call
	// (R2/AD2). Nil-safe: a nil Metrics records nothing.
	Metrics *observe.Metrics
}

func (c Config) withDefaults() Config {
	if c.TopKDefault == 0 {
		c.TopKDefault = DefaultTopK
	}
	if c.TopKMax == 0 {
		c.TopKMax = DefaultTopKMax
	}

	if c.TopKDefault > IndexTopKDefault {
		c.TopKDefault = IndexTopKDefault
	}
	if c.TopKMax > IndexTopKMax {
		c.TopKMax = IndexTopKMax
	}
	if c.KeywordWeight == 0 {
		c.KeywordWeight = DefaultKeywordWeight
	}
	if c.VectorWeight == 0 {
		c.VectorWeight = DefaultVectorWeight
	}
	if c.RRFConstant == 0 {
		c.RRFConstant = DefaultRRFConstant
	}
	if c.BM25K1 == 0 {
		c.BM25K1 = DefaultBM25K1
	}
	if c.BM25B == 0 {
		c.BM25B = DefaultBM25B
	}
	if c.CacheEntries == 0 {
		c.CacheEntries = DefaultCacheEntries
	}
	if c.CacheTTL == 0 {
		c.CacheTTL = DefaultCacheTTL
	}
	if c.EmbedTimeout == 0 {
		c.EmbedTimeout = DefaultEmbedTimeout
	}
	if c.MaxQueryLength == 0 {
		c.MaxQueryLength = DefaultMaxQueryRunes
	}
	if c.IndexedTextMaxChars == 0 {
		c.IndexedTextMaxChars = DefaultIndexedTextMaxChars
	}
	return c
}

// EffectiveBounds returns the default and maximum top_k values after applying
// the compact-index caps.
func (c Config) EffectiveBounds() (topKDefault, topKMax int) {
	c = c.withDefaults()
	return c.TopKDefault, c.TopKMax
}

// EffectiveIndexedTextBudget returns the effective indexed-text budget after
// defaults and the single rendering rule, observable outside this package.
func (c Config) EffectiveIndexedTextBudget() int {
	return EffectiveIndexedTextMaxChars(c.withDefaults().IndexedTextMaxChars)
}

func (c Config) validate() error {
	switch {
	case c.TopKDefault < 1:
		return errors.New("search: TopKDefault must be positive")
	case c.TopKMax < c.TopKDefault:
		return errors.New("search: TopKMax must be at least TopKDefault")
	case c.KeywordWeight < 0 || c.VectorWeight < 0:
		return errors.New("search: weights must be non-negative")
	case c.KeywordWeight+c.VectorWeight <= 0:
		return errors.New("search: at least one weight must be positive")
	case c.RRFConstant <= 0:
		return errors.New("search: RRFConstant must be positive")
	case c.BM25K1 <= 0 || c.BM25B < 0 || c.BM25B > 1:
		return errors.New("search: BM25 parameters out of range")
	case c.CacheEntries < 1:
		return errors.New("search: CacheEntries must be positive")
	case c.CacheTTL <= 0:
		return errors.New("search: CacheTTL must be positive")
	case c.EmbedTimeout <= 0:
		return errors.New("search: EmbedTimeout must be positive")
	case c.MaxQueryLength < 1:
		return errors.New("search: MaxQueryLength must be positive")
	case c.IndexedTextMaxChars < MinIndexedTextMaxChars || c.IndexedTextMaxChars > MaxIndexedTextMaxChars:
		return errors.New("search: IndexedTextMaxChars out of range")
	}
	return nil
}

// Request is one search admission: query text, result bound and optional
// configured-server and read-only filters. There is deliberately no
// namespace selector. ReadOnly tri-state: nil means unfiltered, otherwise
// only documents whose effective ReadOnly equals the pointed value match
// (null documents match neither true nor false).
type Request struct {
	Query          string
	TopK           int
	Servers        []string
	ReadOnly       *bool
	ReadOnlyOnly   *bool
	ExcludeServers []string
	Kinds          []string
	// IncludeServers is a presentation flag: Search itself ignores it; the
	// tool layer renders root server diagnostics only when it is true.
	IncludeServers bool
}

// DecodeRequest strictly decodes the search_tools arguments: unknown fields
// (including any legacy namespace selector) are rejected, and every bound is
// rejected rather than clamped.
func DecodeRequest(raw json.RawMessage, cfg Config) (Request, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return Request{}, err
	}
	var wire struct {
		Query          *string   `json:"query"`
		TopK           *int      `json:"top_k"`
		Servers        *[]string `json:"servers"`
		ReadOnly       *bool     `json:"read_only"`
		ReadOnlyOnly   *bool     `json:"read_only_only"`
		ExcludeServers *[]string `json:"exclude_servers"`
		Kind           *[]string `json:"kind"`
		IncludeServers *bool     `json:"include_servers"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Request{}, invalidArguments("arguments are not a valid search request")
	}
	request := Request{}
	if wire.Query != nil {
		request.Query = *wire.Query
	}
	if strings.TrimSpace(request.Query) == "" {
		return Request{}, invalidArguments("query must not be empty")
	}
	if len([]rune(request.Query)) > cfg.MaxQueryLength {
		return Request{}, invalidArguments("query exceeds the configured length bound")
	}
	request.TopK = cfg.TopKDefault
	if wire.TopK != nil {
		if *wire.TopK < 1 || *wire.TopK > cfg.TopKMax {
			return Request{}, invalidArguments("top_k is outside the configured bounds")
		}
		request.TopK = *wire.TopK
	}
	if wire.Servers != nil {
		if len(*wire.Servers) == 0 {
			request.Servers = nil
		} else if len(*wire.Servers) > 32 {
			return Request{}, invalidArguments("servers exceeds maximum of 32 entries")
		} else {
			request.Servers = append([]string(nil), (*wire.Servers)...)
		}
	}
	if wire.ExcludeServers != nil {
		if len(*wire.ExcludeServers) == 0 {
			request.ExcludeServers = nil
		} else if len(*wire.ExcludeServers) > 32 {
			return Request{}, invalidArguments("exclude_servers exceeds maximum of 32 entries")
		} else {
			request.ExcludeServers = append([]string(nil), (*wire.ExcludeServers)...)
		}
	}
	if wire.Kind != nil {
		if len(*wire.Kind) == 0 {
			request.Kinds = nil
		} else if len(*wire.Kind) > 32 {
			return Request{}, invalidArguments("kind exceeds maximum of 32 entries")
		} else {
			request.Kinds = append([]string(nil), (*wire.Kind)...)
		}
	}
	for _, kind := range request.Kinds {
		if !validKindValue(kind) {
			return Request{}, invalidArguments("kind must be one of tool, prompt, resource")
		}
	}
	if serversOverlap(request.Servers, request.ExcludeServers) {
		return Request{}, invalidArguments("servers and exclude_servers must not overlap")
	}
	// JSON null and absent both decode to nil: unfiltered.
	request.ReadOnly = wire.ReadOnly
	request.ReadOnlyOnly = wire.ReadOnlyOnly
	// JSON null and absent both decode to nil: omitted from the response.
	request.IncludeServers = wire.IncludeServers != nil && *wire.IncludeServers
	return request, nil
}

func invalidArguments(message string) error {
	return &Failure{Code: CodeInvalidArguments, Message: message}
}

// ModelIdentity is the non-secret embedding model identity. Credentials are
// never part of it, so credential rotation alone reuses cached vectors.
type ModelIdentity struct {
	Provider      string
	BaseURL       string
	Model         string
	Revision      string
	Dimensions    int
	FormatVersion string
}

// Digest is the stable, secret-free identity digest used in cache keys and
// embedding records.
func (m ModelIdentity) Digest() string {
	payload := strings.Join([]string{
		m.Provider, m.BaseURL, m.Model, m.Revision,
		strings.TrimSpace(strings.Join([]string{itoa(m.Dimensions), m.FormatVersion}, ":")),
	}, "\n")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// ContentHash is the content identity of one tool: the format version plus
// the formatter-rendered indexed text. The exact definition hash is separate
// (plan §4.8, §4.9).
func ContentHash(rawName, description string, inputSchema json.RawMessage, maxChars int) string {
	return ContentHashWithVocabulary(rawName, description, inputSchema, nil, maxChars)
}

// ContentHashWithVocabulary is ContentHash over the vocabulary-bearing
// indexed text, so a vocabulary change moves the content identity (and
// therefore re-embeds) exactly the tools whose effective vocabulary changed.
func ContentHashWithVocabulary(rawName, description string, inputSchema json.RawMessage, vocabulary []string, maxChars int) string {
	sum := sha256.Sum256([]byte(FormatVersion + "\n" + FormatIndexedTextWithVocabulary(rawName, description, inputSchema, vocabulary, maxChars)))
	return hex.EncodeToString(sum[:])
}

// runeBudgetWriter appends text through a strings.Builder only while the
// rune budget lasts, so rendering stops at the effective budget without
// materialising the untruncated text.
type runeBudgetWriter struct {
	builder   strings.Builder
	remaining int
}

// write appends s rune by rune until the budget is exhausted and reports
// whether further output can still be written. Bytes are copied verbatim, so
// no rune is ever split.
func (w *runeBudgetWriter) write(s string) bool {
	for len(s) > 0 {
		if w.remaining <= 0 {
			return false
		}
		_, size := utf8.DecodeRuneInString(s)
		if size > len(s) {
			size = len(s)
		}
		w.builder.WriteString(s[:size])
		w.remaining--
		s = s[size:]
	}
	return w.remaining > 0
}

// FormatIndexedText renders the search-only indexed text of one tool:
// segments joined by "\n" — the raw name, the description when non-empty,
// then one line per top-level input-schema property (names sorted ascending
// byte-wise), each line carrying the property name, its string description
// when present, and one scalar per enum value in schema order. The result is
// a rune prefix truncated to EffectiveIndexedTextMaxChars(maxChars) with no
// marker added.
//
// A schema longer than MaxIndexedSchemaBytes is not decoded at all. Decoding
// failures degrade per level: a bad root or non-object properties value
// yields no schema surface, and a non-object property value contributes its
// name only. Number enum literals are copied byte-for-byte from the raw
// schema and never decoded through float64.
func FormatIndexedText(rawName, description string, inputSchema json.RawMessage, maxChars int) string {
	return formatIndexedText(rawName, description, inputSchema, nil, maxChars)
}

// FormatIndexedTextWithVocabulary renders the indexed text with the
// vocabulary segment (the tool server's effective tags/aliases) inserted
// after the raw name and exempt from the maxChars rune budget, so a
// validated vocabulary entry is never crowded out by a long description.
// With no vocabulary the result is byte-identical to FormatIndexedText.
func FormatIndexedTextWithVocabulary(rawName, description string, inputSchema json.RawMessage, vocabulary []string, maxChars int) string {
	return formatIndexedText(rawName, description, inputSchema, vocabulary, maxChars)
}

func formatIndexedText(rawName, description string, inputSchema json.RawMessage, vocabulary []string, maxChars int) string {
	w := &runeBudgetWriter{remaining: EffectiveIndexedTextMaxChars(maxChars)}
	first := true
	segment := func(s string) bool {
		if w.remaining <= 0 {
			return false
		}
		if !first {
			if !w.write("\n") {
				return false
			}
		}
		first = false
		return w.write(s)
	}
	if !segment(rawName) {
		return w.builder.String()
	}
	if len(vocabulary) > 0 {
		// Exempt from the rune budget (bounded by validation): written
		// directly, ahead of the description and schema segments, so it
		// is never crowded out by them.
		if !first {
			w.builder.WriteString("\n")
		}
		first = false
		w.builder.WriteString(strings.Join(vocabulary, " "))
	}
	if description != "" {
		if !segment(description) {
			return w.builder.String()
		}
	}
	if len(inputSchema) == 0 || len(inputSchema) > MaxIndexedSchemaBytes {
		return w.builder.String()
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(inputSchema, &root) != nil {
		return w.builder.String()
	}
	propertiesRaw, ok := root["properties"]
	if !ok {
		return w.builder.String()
	}
	var properties map[string]json.RawMessage
	if json.Unmarshal(propertiesRaw, &properties) != nil {
		return w.builder.String()
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !segment(name) {
			break
		}
		var property map[string]json.RawMessage
		if json.Unmarshal(properties[name], &property) != nil {
			continue
		}
		if raw, ok := property["description"]; ok {
			var text string
			if json.Unmarshal(raw, &text) == nil {
				if !w.write(" " + text) {
					break
				}
			}
		}
		if raw, ok := property["enum"]; ok {
			var values []json.RawMessage
			if json.Unmarshal(raw, &values) == nil {
				exhausted := false
				for _, value := range values {
					scalar, ok := enumScalar(value)
					if !ok {
						continue
					}
					if !w.write(" " + scalar) {
						exhausted = true
						break
					}
				}
				if exhausted {
					break
				}
			}
		}
	}
	return w.builder.String()
}

// enumScalar renders one enum entry: strings unquoted, number literals
// byte-for-byte as they appear in the raw schema, booleans as true/false.
// Null, object and array entries are skipped.
func enumScalar(raw json.RawMessage) (string, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "", false
	}
	switch trimmed[0] {
	case '"':
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return "", false
		}
		return text, true
	case 't':
		if trimmed == "true" {
			return "true", true
		}
	case 'f':
		if trimmed == "false" {
			return "false", true
		}
	default:
		// Number literal: copied byte-for-byte, never via float64.
		// Null, object and array entries also land here only when they are
		// not numbers; guard on the number-leading characters.
		c := trimmed[0]
		if c == '-' || (c >= '0' && c <= '9') {
			return trimmed, true
		}
	}
	return "", false
}

// Document is one searchable tool with its current embedding vector.
type Document struct {
	ServerID    string
	RawName     string
	PublicName  string
	Description string
	// InputSchema is the upstream input schema feeding the indexed-text
	// formatter; Description stays the upstream descriptor verbatim.
	InputSchema json.RawMessage
	// Vocabulary is the effective normalized tags/aliases of this tool's
	// server (patch-resolved). It feeds only the indexed text (BM25,
	// embedding input, and content hash); it is never part of any
	// client-facing descriptor or payload.
	Vocabulary []string
	Pinned     bool
	// ReadOnly is the tri-state effective readOnlyHint: nil when absent/null.
	ReadOnly *bool
	// Kind is the catalog kind; "" reads as KindTool.
	Kind   string
	Vector []float64
}

// Backend is one configured server's health and provenance. Tools is the
// per-server published-document count, populated once in NewSearcher.
type Backend struct {
	Server        string
	Status        string
	Availability  string
	Reason        string
	Revision      string
	LastSuccessAt time.Time
	Tools         int
}

// Snapshot is the immutable aggregate a search reads: the current revision, the
// live model identity, the indexed tools and the backend health rows.
type Snapshot struct {
	Revision  string
	Model     ModelIdentity
	Documents []Document
	Backends  []Backend
}

// Provider embeds a bounded batch of inputs. Unknown providers are rejected by
// the adapter layer, never assumed (plan §4.8).
type Provider interface {
	Embed(ctx context.Context, inputs []string) ([][]float64, error)
}

// Result is one ranked match with its provenance.
type Result struct {
	ToolName        string
	Server          string
	UpstreamName    string
	Description     string
	Score           float64
	CatalogRevision string
	CatalogStatus   string
	Availability    string
	LastSuccessAt   time.Time
	Pinned          bool
	ReadOnly        *bool
	Kind            string
	// AlreadyExposed reports whether a tool-kind entry is in the requesting
	// session's current visibility (pinned or progressively revealed).
	// Prompt/resource entries always carry false (DC-18/DC-30).
	AlreadyExposed bool
}

// Response is the search_tools structured result.
type Response struct {
	CatalogRevision string
	Mode            string
	DegradedReasons []string
	MatchCount      int
	Results         []Result
	Backends        []Backend
	// SessionBoosted / SessionDemoted report whether any returned entry was
	// adjusted by the session option, for the bounded adjustment metric.
	SessionBoosted bool
	SessionDemoted bool
}

// Search modes (plan §4.4). A degraded mode always carries a
// finite-prefix-plus-bounded-server reason: the embed/vector reasons are
// finite literals, and upstream entries are a finite prefix plus the bounded
// (configured) serverID.
const (
	ModeHybrid        = "hybrid"
	ModeHybridPartial = "hybrid_partial"
	ModeKeyword       = "keyword"

	// StatusNone is the cold local-admission backend status (never contacted
	// in this process), tied to the storage snapshot status vocabulary by
	// semantics; search production code compares only this named constant.
	StatusNone = "none"

	reasonEmbedUnavailable          = "embed_provider_unavailable"
	reasonVectorsAbsent             = "vectors_absent"
	reasonUpstreamUnavailablePrefix = "upstream_unavailable:"
)

// Option customises a Searcher.
type Option func(*Searcher)

// SearchOption customises one Search call.
type SearchOption func(*searchCallOptions)

type searchCallOptions struct {
	allow func(serverID, rawName, kind string) bool

	hasSessionAdjustments bool
	sessionPrev           string
	sessionTransitions    map[string]int
	sessionExposed        func(kind, serverID, rawName string) bool
}

// WithSessionAdjustments supplies the per-session ranking inputs: the last
// successful tool's canonical public name, the acked transition counts out
// of it (next public name -> count), and the kind-gated exposure predicate
// (kind, serverID, rawName). A nil/absent input set reproduces the plain
// fused ordering exactly. The transitions handed in must be the acked
// snapshot only; uncertain candidates are suppressed by the store (DC-54).
func WithSessionAdjustments(prev string, transitions map[string]int, exposed func(kind, serverID, rawName string) bool) SearchOption {
	return func(o *searchCallOptions) {
		o.hasSessionAdjustments = true
		o.sessionPrev = prev
		o.sessionTransitions = transitions
		o.sessionExposed = exposed
	}
}

// WithEligibleFilter restricts eligibility to documents the predicate
// allows. The predicate receives the document's effective kind (tool for
// an empty Kind, otherwise its stamped kind), so kind-specific
// get-ability rules can apply. A nil predicate is ignored.
func WithEligibleFilter(allow func(serverID, rawName, kind string) bool) SearchOption {
	return func(o *searchCallOptions) {
		if allow != nil {
			o.allow = allow
		}
	}
}

// WithClock injects the clock used for cache TTL evaluation.
func WithClock(clock func() time.Time) Option {
	return func(s *Searcher) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// Searcher answers global searches against one immutable snapshot.
type Searcher struct {
	snapshot Snapshot
	provider Provider
	cfg      Config
	clock    func() time.Time

	index   *bm25Index
	cache   *vectorCache
	servers map[string]Backend
}

// NewSearcher validates the snapshot and configuration and builds the index.
func NewSearcher(snapshot Snapshot, provider Provider, cfg Config, opts ...Option) (*Searcher, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if snapshot.Revision == "" {
		return nil, errors.New("search: snapshot revision is required")
	}
	if snapshot.Model.Dimensions <= 0 {
		return nil, errors.New("search: model dimensions must be positive")
	}
	for _, document := range snapshot.Documents {
		if document.PublicName == "" || document.ServerID == "" {
			return nil, errors.New("search: every document needs a server and public name")
		}
		if document.Kind != "" && !validKindValue(document.Kind) {
			return nil, errors.New("search: document kind must be one of tool, prompt, resource")
		}
		if document.Vector != nil && len(document.Vector) != snapshot.Model.Dimensions {
			return nil, errors.New("search: document vector does not match the model dimensions")
		}
	}
	// Group per-server tool counts once over the full snapshot documents and
	// carry them on the Backend rows (copy the slice so the caller's rows are
	// not mutated).
	toolCounts := make(map[string]int, len(snapshot.Backends))
	for _, document := range snapshot.Documents {
		toolCounts[document.ServerID]++
	}
	backends := make([]Backend, len(snapshot.Backends))
	for i, backend := range snapshot.Backends {
		backend.Tools = toolCounts[backend.Server]
		backends[i] = backend
	}
	snapshot.Backends = backends
	searcher := &Searcher{
		snapshot: snapshot,
		provider: provider,
		cfg:      cfg,
		clock:    time.Now,
		index:    newBM25Index(snapshot.Documents, cfg.IndexedTextMaxChars),
		cache:    newVectorCache(cfg.CacheEntries, cfg.CacheTTL),
		servers:  make(map[string]Backend, len(snapshot.Backends)),
	}
	for _, backend := range snapshot.Backends {
		searcher.servers[backend.Server] = backend
	}
	for _, option := range opts {
		option(searcher)
	}
	return searcher, nil
}

// Search answers one query. It is deterministic: at the lexical, vector,
// and fusion levels alike, entries order by score descending, then by
// each entry's own public/wire name ascending byte-wise, with no kind
// precedence (a p_ prompt name therefore precedes a t_ tool name, while
// against a semantic server__raw tool name the byte order of the two
// names decides). Unmatched documents are omitted.
func (s *Searcher) Search(ctx context.Context, request Request, opts ...SearchOption) (Response, error) {
	if err := s.admit(&request); err != nil {
		return Response{}, err
	}
	// Timing begins after admission succeeds: requests rejected before search
	// begins record nothing (AC9). One observation is recorded on every exit
	// past this point, including degraded embed failures.
	started := time.Now()
	cacheHit := false
	semanticFused := false
	defer func() {
		if s.cfg.Metrics == nil {
			return
		}
		mode := observe.SearchModeBM25Fallback
		switch {
		case cacheHit:
			mode = observe.SearchModeCacheHit
		case semanticFused:
			mode = observe.SearchModeHybrid
		}
		s.cfg.Metrics.RecordSearchDuration(mode, time.Since(started).Seconds())
	}()

	var call searchCallOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&call)
		}
	}
	eligible, backends, globalToEligible := s.eligible(request, call.allow)
	response := Response{
		CatalogRevision: s.snapshot.Revision,
		Mode:            ModeHybrid,
		Results:         []Result{},
		Backends:        backends,
	}

	lists := make([][]int, 0, 2)
	weights := make([]float64, 0, 2)

	rawLexical := s.index.rank(tokenize(request.Query), s.cfg.BM25K1, s.cfg.BM25B)
	lexical := make([]int, 0, len(rawLexical))
	for _, g := range rawLexical {
		if e := globalToEligible[g]; e != -1 {
			lexical = append(lexical, e)
		}
	}
	lists = append(lists, lexical)
	weights = append(weights, s.cfg.KeywordWeight)

	vectorizable := 0
	withVector := make([]int, 0, len(eligible))
	for index, document := range eligible {
		if validVector(document.Vector, s.snapshot.Model.Dimensions) {
			vectorizable++
			withVector = append(withVector, index)
		}
	}

	switch {
	case s.provider == nil:
		response.Mode = ModeKeyword
		response.DegradedReasons = append(response.DegradedReasons, reasonEmbedUnavailable)
	case vectorizable == 0:
		response.Mode = ModeKeyword
		response.DegradedReasons = append(response.DegradedReasons, reasonVectorsAbsent)
	default:
		queryVector, cached, err := s.queryVector(ctx, request)
		cacheHit = cached
		if err != nil {
			response.Mode = ModeKeyword
			response.DegradedReasons = append(response.DegradedReasons, reasonEmbedUnavailable)
			break
		}
		if vectorizable < len(eligible) {
			response.Mode = ModeHybridPartial
		}
		semantic := s.rankVectors(queryVector, eligible, withVector)
		if len(semantic) > 0 {
			lists = append(lists, semantic)
			weights = append(weights, s.cfg.VectorWeight)
			semanticFused = true
		}
	}

	// Upstream absence is evaluated over the eligible() backends returned for
	// this request (never the full snapshot set): a configured server with
	// zero published tools after attempted admission (status != StatusNone)
	// is named, sorted by serverID (eligible rows are sorted), after the
	// embed/vector reasons and without changing Mode. The token denotes zero
	// published tools; it does not encode why.
	for _, backend := range backends {
		if backend.Tools == 0 && backend.Status != StatusNone {
			response.DegradedReasons = append(response.DegradedReasons, reasonUpstreamUnavailablePrefix+backend.Server)
		}
	}

	fused := fuse(eligible, lists, weights, s.cfg.RRFConstant)
	if call.hasSessionAdjustments {
		applySessionAdjustments(eligible, fused, call)
	}
	response.MatchCount = len(fused)
	limit := request.TopK
	if limit > len(fused) {
		limit = len(fused)
	}
	for _, match := range fused[:limit] {
		document := eligible[match.document]
		result := s.result(document, match.score)
		result.AlreadyExposed = match.exposed
		response.Results = append(response.Results, result)
		if match.boosted {
			response.SessionBoosted = true
		}
		if match.demoted {
			response.SessionDemoted = true
		}
	}
	return response, nil
}

// applySessionAdjustments applies the gh17 boost first and the gh18
// demotion second, measured on post-boost scores, over the full fused list
// before truncation (DC-13/DC-20). The per-entry net offset is clamped to
// [-CAP, +CAP] with CAP = 20% of the top fused score; ordering is adjusted
// score desc, then unexposed before exposed, then public name ascending.
// Reported scores remain the unadjusted fused scores.
func applySessionAdjustments(documents []Document, fused []match, call searchCallOptions) {
	if len(fused) == 0 {
		return
	}
	capValue := 0.20 * fused[0].score
	for index := range fused {
		document := documents[fused[index].document]
		kind := effectiveKind(document.Kind)
		exposed := kind == KindTool && call.sessionExposed != nil &&
			call.sessionExposed(kind, document.ServerID, document.RawName)
		boost := 0.0
		if call.sessionPrev != "" && document.PublicName != call.sessionPrev {
			if count := call.sessionTransitions[document.PublicName]; count >= 1 {
				if count > 10 {
					count = 10
				}
				boost = capValue * float64(count) / 10
			}
		}
		demotion := 0.0
		if exposed {
			demotion = capValue
		}
		adj := boost - demotion
		if adj > capValue {
			adj = capValue
		} else if adj < -capValue {
			adj = -capValue
		}
		fused[index].adjusted = fused[index].score + adj
		fused[index].exposed = exposed
		fused[index].boosted = boost > 0
		fused[index].demoted = demotion > 0
	}
	sort.SliceStable(fused, func(i, j int) bool {
		if fused[i].adjusted != fused[j].adjusted {
			return fused[i].adjusted > fused[j].adjusted
		}
		if fused[i].exposed != fused[j].exposed {
			return !fused[i].exposed && fused[j].exposed
		}
		return documents[fused[i].document].PublicName < documents[fused[j].document].PublicName
	})
}

func (s *Searcher) admit(request *Request) error {
	if strings.TrimSpace(request.Query) == "" {
		return invalidArguments("query must not be empty")
	}
	if len([]rune(request.Query)) > s.cfg.MaxQueryLength {
		return invalidArguments("query exceeds the configured length bound")
	}
	if request.TopK == 0 {
		request.TopK = s.cfg.TopKDefault
	}
	if request.TopK < 1 || request.TopK > s.cfg.TopKMax {
		return invalidArguments("top_k is outside the configured bounds")
	}
	if request.Servers != nil && len(request.Servers) == 0 {
		return &Failure{Code: CodeInvalidFilter, Message: "servers must not be empty when provided"}
	}
	if request.ExcludeServers != nil && len(request.ExcludeServers) == 0 {
		return &Failure{Code: CodeInvalidFilter, Message: "exclude_servers must not be empty when provided"}
	}
	if request.Kinds != nil && len(request.Kinds) == 0 {
		return &Failure{Code: CodeInvalidFilter, Message: "kind must not be empty when provided"}
	}
	for _, kind := range request.Kinds {
		if !validKindValue(kind) {
			return invalidArguments("kind must be one of tool, prompt, resource")
		}
	}
	if serversOverlap(request.Servers, request.ExcludeServers) {
		return invalidArguments("servers and exclude_servers must not overlap")
	}
	for _, server := range request.Servers {
		if _, ok := s.servers[server]; !ok {
			return &Failure{Code: CodeInvalidFilter, Message: "servers must name configured servers"}
		}
	}
	for _, server := range request.ExcludeServers {
		if _, ok := s.servers[server]; !ok {
			return &Failure{Code: CodeInvalidFilter, Message: "exclude_servers must name configured servers"}
		}
	}
	return nil
}

// eligible filters documents by one conjunction before any scoring, and
// returns the matching backend rows sorted by server, plus a mapping from
// every global document index to its index in the returned eligible slice
// (-1 when filtered out). The lexical rank list is global-indexed, so this
// map is what keeps a filtered corpus from indexing past the eligible slice.
// A nil readOnly leaves documents unfiltered by the hint; a non-nil one
// admits only documents whose ReadOnly is non-nil and equal (null documents
// match neither true nor false). read_only_only:true additionally requires
// a non-nil true ReadOnly; false/nil imposes no restriction. Backend rows
// are the servers selected by Servers (when given) minus ExcludeServers.
func (s *Searcher) eligible(request Request, allow func(serverID, rawName, kind string) bool) ([]Document, []Backend, []int) {
	globalToEligible := make([]int, len(s.snapshot.Documents))
	for i := range globalToEligible {
		globalToEligible[i] = -1
	}
	var selected map[string]bool
	if request.Servers != nil {
		selected = make(map[string]bool, len(request.Servers))
		for _, server := range request.Servers {
			selected[server] = true
		}
	}
	var excluded map[string]bool
	if request.ExcludeServers != nil {
		excluded = make(map[string]bool, len(request.ExcludeServers))
		for _, server := range request.ExcludeServers {
			excluded[server] = true
		}
	}
	var kinds map[string]bool
	if request.Kinds != nil {
		kinds = make(map[string]bool, len(request.Kinds))
		for _, kind := range request.Kinds {
			kinds[kind] = true
		}
	}
	documents := make([]Document, 0, len(s.snapshot.Documents))
	for globalIdx, document := range s.snapshot.Documents {
		if selected != nil && !selected[document.ServerID] {
			continue
		}
		if excluded != nil && excluded[document.ServerID] {
			continue
		}
		if request.ReadOnly != nil && (document.ReadOnly == nil || *document.ReadOnly != *request.ReadOnly) {
			continue
		}
		if request.ReadOnlyOnly != nil && *request.ReadOnlyOnly &&
			(document.ReadOnly == nil || !*document.ReadOnly) {
			continue
		}
		if kinds != nil && !kinds[effectiveKind(document.Kind)] {
			continue
		}
		if allow != nil && !allow(document.ServerID, document.RawName, effectiveKind(document.Kind)) {
			continue
		}
		documents = append(documents, document)
		globalToEligible[globalIdx] = len(documents) - 1
	}
	backends := make([]Backend, 0, len(s.snapshot.Backends))
	for _, backend := range s.snapshot.Backends {
		if selected != nil && !selected[backend.Server] {
			continue
		}
		if excluded != nil && excluded[backend.Server] {
			continue
		}
		backends = append(backends, backend)
	}
	sort.Slice(backends, func(i, j int) bool { return backends[i].Server < backends[j].Server })
	return documents, backends, globalToEligible
}

func (s *Searcher) queryVector(ctx context.Context, request Request) ([]float64, bool, error) {
	servers := normalizeServers(request.Servers)
	// Query attribution follows AD1: a search targeting exactly one server is
	// attributable to it; anything else records the aggregate.
	server := observe.BridgeServerID
	if len(servers) == 1 {
		server = servers[0]
	}
	record := func(outcome string) {
		if s.cfg.Metrics != nil {
			s.cfg.Metrics.RecordEmbeddingRequest(server, observe.EmbeddingKindQuery, outcome)
		}
	}
	key := cacheKey{
		query:    request.Query,
		servers:  strings.Join(servers, ","),
		revision: s.snapshot.Revision,
		model:    s.snapshot.Model.Digest(),
	}
	if vector, ok := s.cache.get(key, s.clock()); ok {
		// A cache-served query makes no provider call: it records ONLY the
		// cache_hit outcome and never recomputes or moves coverage (CR7-5).
		record(observe.EmbeddingOutcomeCacheHit)
		return vector, true, nil
	}
	embedCtx, cancel := context.WithTimeout(ctx, s.cfg.EmbedTimeout)
	defer cancel()
	vectors, err := s.provider.Embed(embedCtx, []string{request.Query})
	if err != nil {
		record(observe.EmbeddingOutcomeFailure)
		return nil, false, err
	}
	if len(vectors) != 1 || !validVector(vectors[0], s.snapshot.Model.Dimensions) {
		record(observe.EmbeddingOutcomeFailure)
		return nil, false, errors.New("search: provider returned an unusable query embedding")
	}
	record(observe.EmbeddingOutcomeSuccess)
	vector := append([]float64(nil), vectors[0]...)
	s.cache.put(key, vector, s.clock())
	return vector, false, nil
}

func (s *Searcher) rankVectors(query []float64, documents []Document, candidates []int) []int {
	type scored struct {
		index      int
		similarity float64
	}
	ranked := make([]scored, 0, len(candidates))
	for _, index := range candidates {
		similarity, ok := cosine(query, documents[index].Vector)
		if !ok || similarity <= 0 {
			continue
		}
		ranked = append(ranked, scored{index: index, similarity: similarity})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].similarity != ranked[j].similarity {
			return ranked[i].similarity > ranked[j].similarity
		}
		return documents[ranked[i].index].PublicName < documents[ranked[j].index].PublicName
	})
	order := make([]int, len(ranked))
	for i, entry := range ranked {
		order[i] = entry.index
	}
	return order
}

func (s *Searcher) result(document Document, score float64) Result {
	backend := s.servers[document.ServerID]
	return Result{
		ToolName:        document.PublicName,
		Server:          document.ServerID,
		UpstreamName:    document.RawName,
		Description:     document.Description,
		Score:           score,
		CatalogRevision: s.snapshot.Revision,
		CatalogStatus:   backend.Status,
		Availability:    backend.Availability,
		LastSuccessAt:   backend.LastSuccessAt,
		Pinned:          document.Pinned,
		ReadOnly:        document.ReadOnly,
		Kind:            effectiveKind(document.Kind),
	}
}

// match is one fused document index with its RRF score.
type match struct {
	document int
	score    float64
	// adjusted is the session-adjusted ordering key (score + clamped net
	// offset); it equals score when no session adjustment applies.
	adjusted float64
	exposed  bool
	boosted  bool
	demoted  bool
}

// fuse applies reciprocal-rank fusion: every list contributes
// weight/(constant+rank) for the documents it ranks, and documents absent from
// every list are omitted. Equal fused scores order by score descending,
// then each entry's own public/wire name ascending byte-wise, the same
// single key the lexical and vector rankings use, with no kind precedence.
func fuse(documents []Document, lists [][]int, weights []float64, constant float64) []match {
	scores := make([]float64, len(documents))
	for listIndex, list := range lists {
		weight := weights[listIndex]
		if weight == 0 {
			continue
		}
		for rank, document := range list {
			scores[document] += weight / (constant + float64(rank+1))
		}
	}
	fused := make([]match, 0, len(documents))
	for index, score := range scores {
		if score > 0 {
			fused = append(fused, match{document: index, score: score, adjusted: score})
		}
	}
	sort.SliceStable(fused, func(i, j int) bool {
		if fused[i].score != fused[j].score {
			return fused[i].score > fused[j].score
		}
		return documents[fused[i].document].PublicName < documents[fused[j].document].PublicName
	})
	return fused
}

// tokenize casefolds and splits on non-alphanumeric runes.
func tokenize(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func normalizeServers(servers []string) []string {
	if len(servers) == 0 {
		return nil
	}
	unique := make(map[string]bool, len(servers))
	for _, server := range servers {
		unique[server] = true
	}
	normalized := make([]string, 0, len(unique))
	for server := range unique {
		normalized = append(normalized, server)
	}
	sort.Strings(normalized)
	return normalized
}
