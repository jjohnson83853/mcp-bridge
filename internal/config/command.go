package config

import (
	"fmt"
	"time"
)

// Command is the run-loop view of one validated configuration document: the
// bind addresses, storage location, catalog schedule, and upstream defaults the
// process needs (plan §4.2/§4.6/§4.7). Every value is required except the
// host/origin lists; a document that omits a required one is rejected by name
// rather than run with a zero value.
type Command struct {
	HTTPListen           string
	OperationsListen     string
	MaxRequestBytes      int64
	RequestsPerSecond    float64
	Burst                int
	MaxSessions          int
	SessionIdle          time.Duration
	OpsRequestsPerSecond float64
	OpsBurst             int

	StorageDirectory string
	MaxSnapshotBytes int64

	RefreshInterval time.Duration
	StaleAfter      time.Duration

	// MaxResourcePages and MaxResourcesPerServer bound per-server resource
	// discovery (optional catalog settings). A zero value means the operator
	// did not configure the cap; discovery applies the upstream defaults
	// (1000 pages, 1000 resources).
	MaxResourcePages      int
	MaxResourcesPerServer int

	ConnectTimeout      time.Duration
	CallTimeout         time.Duration
	RefreshTimeout      time.Duration
	MaxConcurrentCalls  int
	BreakerThreshold    int
	BreakerOpenDuration time.Duration
	MaxEventBytes       int64
	MaxResponseBytes    int64

	Search    SearchSettings
	Embedding EmbeddingSettings

	// AllowedHosts are the request Host values the inbound listener accepts; an
	// empty list disables the host check (plan §4.5/§4.6).
	AllowedHosts []string
	// AllowedOrigins are the request Origin values the inbound listener accepts;
	// an empty list disables the origin check.
	AllowedOrigins []string
}

// SearchSettings is the hybrid-search configuration the tool surface needs.
type SearchSettings struct {
	DefaultTopK         int
	MaxTopK             int
	Timeout             time.Duration
	QueryCacheEntries   int
	QueryCacheTTL       time.Duration
	KeywordWeight       float64
	EmbeddingWeight     float64
	RRFConstant         int
	IndexedTextMaxChars int
}

// EmbeddingSettings is the operator-selected embedding model identity. The
// credential is deliberately absent: only the client that performs embedding
// requests resolves it.
type EmbeddingSettings struct {
	Provider         string
	Model            string
	ModelRevision    string
	BaseURL          string
	Dimensions       int
	Timeout          time.Duration
	MaxConcurrency   int
	BatchSize        int
	MaxResponseBytes int64
}

// Command resolves the run-loop settings, failing closed on the first missing or
// mistyped value instead of defaulting it.
func (c Config) Command() (Command, error) {
	var settings Command
	var err error
	read := func(section, key string, target any) {
		if err != nil {
			return
		}
		err = readSetting(c, section, key, target)
	}

	read("http", "listen", &settings.HTTPListen)
	read("operations", "listen", &settings.OperationsListen)
	read("http", "max_request_bytes", &settings.MaxRequestBytes)
	read("http", "requests_per_second", &settings.RequestsPerSecond)
	read("http", "burst", &settings.Burst)
	read("http", "max_sessions", &settings.MaxSessions)
	read("http", "session_idle_timeout", &settings.SessionIdle)
	read("operations", "requests_per_second", &settings.OpsRequestsPerSecond)
	read("operations", "burst", &settings.OpsBurst)
	read("storage", "directory", &settings.StorageDirectory)
	read("storage", "max_snapshot_bytes", &settings.MaxSnapshotBytes)
	read("catalog", "refresh_interval", &settings.RefreshInterval)
	read("catalog", "stale_after", &settings.StaleAfter)
	read("upstream_defaults", "connect_timeout", &settings.ConnectTimeout)
	read("upstream_defaults", "call_timeout", &settings.CallTimeout)
	read("upstream_defaults", "refresh_timeout", &settings.RefreshTimeout)
	read("upstream_defaults", "max_concurrent_calls", &settings.MaxConcurrentCalls)
	read("upstream_defaults", "breaker.consecutive_failures", &settings.BreakerThreshold)
	read("upstream_defaults", "breaker.open_duration", &settings.BreakerOpenDuration)
	read("upstream_defaults", "max_event_bytes", &settings.MaxEventBytes)
	read("upstream_defaults", "max_response_bytes", &settings.MaxResponseBytes)
	read("search", "default_top_k", &settings.Search.DefaultTopK)
	read("search", "max_top_k", &settings.Search.MaxTopK)
	read("search", "timeout", &settings.Search.Timeout)
	read("search", "query_cache_entries", &settings.Search.QueryCacheEntries)
	read("search", "query_cache_ttl", &settings.Search.QueryCacheTTL)
	read("search", "keyword_weight", &settings.Search.KeywordWeight)
	read("search", "embedding_weight", &settings.Search.EmbeddingWeight)
	read("search", "rrf_constant", &settings.Search.RRFConstant)
	read("embedding", "provider", &settings.Embedding.Provider)
	read("embedding", "model", &settings.Embedding.Model)
	read("embedding", "model_revision", &settings.Embedding.ModelRevision)
	read("embedding", "base_url", &settings.Embedding.BaseURL)
	read("embedding", "dimensions", &settings.Embedding.Dimensions)
	read("embedding", "timeout", &settings.Embedding.Timeout)
	read("embedding", "max_concurrency", &settings.Embedding.MaxConcurrency)
	read("embedding", "batch_size", &settings.Embedding.BatchSize)
	read("embedding", "max_response_bytes", &settings.Embedding.MaxResponseBytes)
	// search.indexed_text_max_chars is OPTIONAL: absent leaves the raw zero
	// (the search layer applies its default); present must be correctly typed.
	if err == nil {
		err = readOptionalSetting(c, "search", "indexed_text_max_chars", &settings.Search.IndexedTextMaxChars)
	}
	// Resource discovery caps are OPTIONAL (plan §4.6/R5): absent leaves the
	// raw zero, which discovery maps onto the upstream defaults; present
	// values must be integers within the documented bounds.
	if err == nil {
		err = readOptionalSetting(c, "catalog", "max_pages_per_server", &settings.MaxResourcePages)
	}
	if err == nil {
		err = readOptionalSetting(c, "catalog", "max_resources_per_server", &settings.MaxResourcesPerServer)
	}
	// The host/origin lists are OPTIONAL: an absent key leaves the slice nil
	// and disables the check (plan §4.5/§4.6), unlike every other value above.
	if err == nil {
		err = readOptionalSequence(c, "http", "allowed_hosts", &settings.AllowedHosts)
	}
	if err == nil {
		err = readOptionalSequence(c, "http", "allowed_origins", &settings.AllowedOrigins)
	}
	if err != nil {
		return Command{}, err
	}
	return settings, nil
}

// readSetting copies one scalar setting into its typed destination. It reports
// the section and key through metadata, never the value, so a rejected document
// cannot leak a secret through the error (spec §5.2 C-1 direct setting guards).
//
// For embedding.model/embedding.base_url on a parsed Config, the effective
// per-load snapshot supplies the resolved bytes (spec §4.1); a directly
// constructed Config (no snapshot) keeps reading the raw map, so an unresolved
// mapping value fails as a type error and never triggers a lazy environment
// lookup.
func readSetting(c Config, section, key string, target any) error {
	name := section + "." + key
	if section == "embedding" && embeddingEnvFields[key] && c.embeddingSnapshot != nil {
		if effective, ok := c.embeddingSnapshot.values[key]; ok {
			if destination, isString := target.(*string); isString {
				*destination = effective
				return nil
			}
		}
	}
	fail := func(code, property, shape, reason string) error {
		return direct(Diagnostic{
			Path: c.Origin(), Key: name,
			Code: code, Property: property, Shape: shape, Reason: reason,
		})
	}
	leaf := c.section(section)
	walk := splitDots(key)
	for _, part := range walk[:len(walk)-1] {
		child, ok := leaf[part].(map[string]any)
		if !ok {
			return fail("setting_missing", "value", "missing", "configuration is missing")
		}
		leaf = child
	}
	value, ok := leaf[walk[len(walk)-1]]
	if !ok {
		return fail("setting_missing", "value", "missing", "configuration is missing")
	}
	switch destination := target.(type) {
	case *string:
		text, ok := value.(string)
		if !ok {
			return fail("setting_type", "type", actualKind(value), "must be a string")
		}
		*destination = text
	case *int:
		number, ok := integerValue(value)
		if !ok {
			return fail("setting_type", "type", actualKind(value), "must be an integer")
		}
		*destination = int(number)
	case *int64:
		number, ok := integerValue(value)
		if !ok {
			return fail("setting_type", "type", actualKind(value), "must be an integer")
		}
		*destination = number
	case *float64:
		number, ok := numberValue(value)
		if !ok {
			return fail("setting_type", "type", actualKind(value), "must be a number")
		}
		*destination = number
	case *time.Duration:
		text, ok := value.(string)
		if !ok {
			return fail("setting_duration", "type", "wrong_type", "must be a duration string")
		}
		duration, err := time.ParseDuration(text)
		if err != nil {
			return fail("setting_duration", "type", "invalid_duration", "must be a duration string")
		}
		*destination = duration
	default:
		return fail("setting_internal", "destination", "unsupported_destination", "configuration reader has no destination")
	}
	return nil
}

// readOptionalSetting copies one optional scalar setting into its typed
// destination. An absent section or key returns nil leaving the destination
// zero; a present value delegates to readSetting typing, so a wrong type
// fails closed with setting_type.
func readOptionalSetting(c Config, section, key string, target any) error {
	leaf := c.section(section)
	if leaf == nil {
		return nil
	}
	walk := splitDots(key)
	for _, part := range walk[:len(walk)-1] {
		child, ok := leaf[part].(map[string]any)
		if !ok {
			return nil
		}
		leaf = child
	}
	if _, ok := leaf[walk[len(walk)-1]]; !ok {
		return nil
	}
	return readSetting(c, section, key, target)
}

// readOptionalSequence copies an optional sequence of strings into its typed
// destination. Unlike readSetting, an absent key is legal: it leaves the
// destination nil, so the run loop treats the check as disabled (plan
// §4.5/§4.6). A present value must be a sequence of strings and is copied, so
// the returned slice never aliases caller-visible memory. Element and sequence
// validation belong to admission (Parse); these checks only keep the storage
// conversion total.
func readOptionalSequence(c Config, section, key string, destination *[]string) error {
	name := section + "." + key
	value, ok := c.section(section)[key]
	if !ok {
		return nil
	}
	sequence, ok := value.([]any)
	if !ok {
		return direct(Diagnostic{
			Path: c.Origin(), Key: name,
			Code: "setting_type", Property: "type", Shape: actualKind(value),
			Reason: "must be a sequence of strings",
		})
	}
	if len(sequence) == 0 {
		*destination = []string{}
		return nil
	}
	entries := make([]string, len(sequence))
	for index, entry := range sequence {
		text, ok := entry.(string)
		if !ok {
			return direct(Diagnostic{
				Path: c.Origin(), Key: fmt.Sprintf("%s[%d]", name, index),
				Code: "setting_type", Property: "type", Shape: actualKind(entry),
				Reason: "must be a sequence of strings",
			})
		}
		entries[index] = text
	}
	*destination = entries
	return nil
}

func (c Config) section(name string) map[string]any {
	switch name {
	case "http":
		return c.HTTP
	case "operations":
		return c.Operations
	case "storage":
		return c.Storage
	case "catalog":
		return c.Catalog
	case "search":
		return c.Search
	case "embedding":
		return c.Embedding
	case "upstream_defaults":
		return c.UpstreamDefaults
	default:
		return nil
	}
}

func integerValue(value any) (int64, bool) {
	switch number := value.(type) {
	case int:
		return int64(number), true
	case int64:
		return number, true
	case uint64:
		return int64(number), true
	case float64:
		if number != float64(int64(number)) {
			return 0, false
		}
		return int64(number), true
	default:
		return 0, false
	}
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case float64:
		return number, true
	default:
		return 0, false
	}
}

func splitDots(key string) []string {
	parts := make([]string, 0, 2)
	start := 0
	for index := 0; index <= len(key); index++ {
		if index == len(key) || key[index] == '.' {
			parts = append(parts, key[start:index])
			start = index + 1
		}
	}
	return parts
}
