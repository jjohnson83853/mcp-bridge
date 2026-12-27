package config

import (
	"strings"
	"testing"
)

// R7/AC6: resources_disabled parses as a boolean with the same grammar and
// validation as prompts_disabled, and it changes the public fingerprint.
func TestResourcesDisabledParses(t *testing.T) {
	cfg, err := Parse([]byte(`schema_version: 1
http: {listen: ":8080", max_request_bytes: 1000, requests_per_second: 1, burst: 1, max_sessions: 1, session_idle_timeout: "5s", allowed_hosts: [], allowed_origins: []}
operations: {listen: ":8081", requests_per_second: 1, burst: 1}
storage: {directory: "/tmp/mcp-state", max_snapshot_bytes: 1000}
catalog: {refresh_interval: "1m", stale_after: "2m"}
upstream_defaults: {connect_timeout: "1s", call_timeout: "1s", refresh_timeout: "1s", max_concurrent_calls: 2, max_event_bytes: 1000, max_response_bytes: 1000, breaker: {consecutive_failures: 3, open_duration: "5s"}}
search: {default_top_k: 1, max_top_k: 2, timeout: "1s", query_cache_entries: 1, query_cache_ttl: "1s", keyword_weight: 0.5, embedding_weight: 0.5, rrf_constant: 1}
embedding: {provider: "p", model: "m", model_revision: "r", base_url: "http://x", dimensions: 2, timeout: "1s", max_concurrency: 1, batch_size: 1, max_response_bytes: 10}
servers:
  - id: alpha
    endpoint: "http://a"
    resources_disabled: true
`), "config.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cfg.Servers) != 1 || !cfg.Servers[0].ResourcesDisabled {
		t.Fatalf("resources_disabled not parsed: %+v", cfg.Servers)
	}
}

func TestResourcesDisabledRejectsNonBoolean(t *testing.T) {
	doc := `schema_version: 1
http: {listen: ":8080", max_request_bytes: 1000, requests_per_second: 1, burst: 1, max_sessions: 1, session_idle_timeout: "5s", allowed_hosts: [], allowed_origins: []}
operations: {listen: ":8081", requests_per_second: 1, burst: 1}
storage: {directory: "/tmp/mcp-state", max_snapshot_bytes: 1000}
catalog: {refresh_interval: "1m", stale_after: "2m"}
upstream_defaults: {connect_timeout: "1s", call_timeout: "1s", refresh_timeout: "1s", max_concurrent_calls: 2, max_event_bytes: 1000, max_response_bytes: 1000, breaker: {consecutive_failures: 3, open_duration: "5s"}}
search: {default_top_k: 1, max_top_k: 2, timeout: "1s", query_cache_entries: 1, query_cache_ttl: "1s", keyword_weight: 0.5, embedding_weight: 0.5, rrf_constant: 1}
embedding: {provider: "p", model: "m", model_revision: "r", base_url: "http://x", dimensions: 2, timeout: "1s", max_concurrency: 1, batch_size: 1, max_response_bytes: 10}
servers:
  - id: alpha
    endpoint: "http://a"
    resources_disabled: "yes"
`
	if _, err := Parse([]byte(doc), "config.yaml"); err == nil {
		t.Fatal("non-boolean resources_disabled must be rejected")
	}
}

func TestResourcesDisabledAffectsFingerprint(t *testing.T) {
	base := `schema_version: 1
http: {listen: ":8080", max_request_bytes: 1000, requests_per_second: 1, burst: 1, max_sessions: 1, session_idle_timeout: "5s", allowed_hosts: [], allowed_origins: []}
operations: {listen: ":8081", requests_per_second: 1, burst: 1}
storage: {directory: "/tmp/mcp-state", max_snapshot_bytes: 1000}
catalog: {refresh_interval: "1m", stale_after: "2m"}
upstream_defaults: {connect_timeout: "1s", call_timeout: "1s", refresh_timeout: "1s", max_concurrent_calls: 2, max_event_bytes: 1000, max_response_bytes: 1000, breaker: {consecutive_failures: 3, open_duration: "5s"}}
search: {default_top_k: 1, max_top_k: 2, timeout: "1s", query_cache_entries: 1, query_cache_ttl: "1s", keyword_weight: 0.5, embedding_weight: 0.5, rrf_constant: 1}
embedding: {provider: "p", model: "m", model_revision: "r", base_url: "http://x", dimensions: 2, timeout: "1s", max_concurrency: 1, batch_size: 1, max_response_bytes: 10}
servers:
  - id: alpha
    endpoint: "http://a"
%s`
	without, err := Parse([]byte(strings.Replace(base, "%s", "", 1)), "config.yaml")
	if err != nil {
		t.Fatalf("parse without: %v", err)
	}
	with, err := Parse([]byte(strings.Replace(base, "%s", "    resources_disabled: true", 1)), "config.yaml")
	if err != nil {
		t.Fatalf("parse with: %v", err)
	}
	if without.Fingerprint() == with.Fingerprint() {
		t.Fatal("resources_disabled must change the config fingerprint")
	}
}

// R5: the optional catalog resource cap reads into Command and is bounded.
func TestMaxResourcesPerServerCommand(t *testing.T) {
	base := `schema_version: 1
http: {listen: ":8080", max_request_bytes: 1000, requests_per_second: 1, burst: 1, max_sessions: 1, session_idle_timeout: "5s", allowed_hosts: [], allowed_origins: []}
operations: {listen: ":8081", requests_per_second: 1, burst: 1}
storage: {directory: "/tmp/mcp-state", max_snapshot_bytes: 1000}
catalog: {refresh_interval: "1m", stale_after: "2m", max_pages_per_server: 12, max_resources_per_server: 50}
upstream_defaults: {connect_timeout: "1s", call_timeout: "1s", refresh_timeout: "1s", max_concurrent_calls: 2, max_event_bytes: 1000, max_response_bytes: 1000, breaker: {consecutive_failures: 3, open_duration: "5s"}}
search: {default_top_k: 1, max_top_k: 2, timeout: "1s", query_cache_entries: 1, query_cache_ttl: "1s", keyword_weight: 0.5, embedding_weight: 0.5, rrf_constant: 1}
embedding: {provider: "p", model: "m", model_revision: "r", base_url: "http://x", dimensions: 2, timeout: "1s", max_concurrency: 1, batch_size: 1, max_response_bytes: 10}
servers:
  - id: alpha
    endpoint: "http://a"
`
	cfg, err := Parse([]byte(base), "config.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	command, err := cfg.Command()
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if command.MaxResourcePages != 12 || command.MaxResourcesPerServer != 50 {
		t.Fatalf("caps not read: %+v", command)
	}

	// Out-of-bounds values are rejected with one typed record.
	bad := strings.Replace(base, "max_resources_per_server: 50", "max_resources_per_server: 0", 1)
	if _, err := Parse([]byte(bad), "config.yaml"); err == nil {
		t.Fatal("max_resources_per_server 0 must be rejected")
	}

	// Absent caps leave the zero that maps onto the upstream defaults.
	absent := strings.Replace(base, ", max_pages_per_server: 12, max_resources_per_server: 50", "", 1)
	cfgAbsent, err := Parse([]byte(absent), "config.yaml")
	if err != nil {
		t.Fatalf("parse absent: %v", err)
	}
	commandAbsent, err := cfgAbsent.Command()
	if err != nil {
		t.Fatalf("command absent: %v", err)
	}
	if commandAbsent.MaxResourcePages != 0 || commandAbsent.MaxResourcesPerServer != 0 {
		t.Fatalf("absent caps must stay zero: %+v", commandAbsent)
	}
}
