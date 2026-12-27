package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/search"
)

func payloadTestResponse() search.Response {
	readOnly := true
	return search.Response{
		CatalogRevision: strings.Repeat("a", 64),
		Mode:            search.ModeKeyword,
		DegradedReasons: []string{"embed_provider_unavailable", "upstream_unavailable:beta"},
		MatchCount:      3,
		Results: []search.Result{
			{
				ToolName:     "alpha__read",
				Server:       "alpha",
				UpstreamName: "read",
				Description:  "read one row",
				Score:        1.5,
				Kind:         search.KindTool,
				ReadOnly:     &readOnly,
			},
			{
				ToolName: "alpha__prompt",
				Server:   "alpha",
				Kind:     search.KindPrompt,
				Score:    1.0,
			},
		},
		Backends: []search.Backend{
			{Server: "zeta", Status: "stale", Availability: "unavailable", Reason: "connect_failed", Tools: 0},
			{Server: "alpha", Status: "fresh", Availability: "available", Tools: 2},
		},
	}
}

func TestSearchPayloadForCallerIncludeServersContract(t *testing.T) {
	response := payloadTestResponse()
	base := searchPayloadForCaller(response, response, false, false)
	if _, present := base["servers"]; present {
		t.Fatalf("default payload contains servers key: %v", base)
	}
	encodedBase, err := json.Marshal(base)
	if err != nil {
		t.Fatalf("marshal default payload: %v", err)
	}
	if strings.Contains(string(encodedBase), `"servers"`) {
		t.Fatalf("default payload wire contains servers field: %s", encodedBase)
	}

	optIn := searchPayloadForCaller(response, response, false, true)
	rows, ok := optIn["servers"].([]map[string]any)
	if !ok || len(rows) != 2 {
		t.Fatalf("opt-in servers = %#v; want two rows", optIn["servers"])
	}
	if rows[0]["server"] != "alpha" || rows[1]["server"] != "zeta" {
		t.Fatalf("opt-in servers order = %v/%v; want sorted [alpha zeta]", rows[0]["server"], rows[1]["server"])
	}
	if len(rows[0]) != 5 {
		t.Fatalf("opt-in server row fields = %v; want exactly the five diagnostic fields", rows[0])
	}
	for _, key := range []string{"server", "status", "availability", "reason", "tools"} {
		if _, present := rows[0][key]; !present {
			t.Fatalf("opt-in server row missing %q: %v", key, rows[0])
		}
	}
	if rows[0]["server"] != "alpha" || rows[0]["status"] != "fresh" || rows[0]["availability"] != "available" ||
		rows[0]["reason"] != "" || rows[0]["tools"] != 2 {
		t.Fatalf("opt-in alpha row = %v; want exact backend values", rows[0])
	}
	if response.Backends[0].Server != "zeta" || response.Backends[1].Server != "alpha" {
		t.Fatalf("Backends mutated in place: %v", response.Backends)
	}

	delete(optIn, "servers")
	if !reflect.DeepEqual(base, optIn) {
		t.Fatalf("default and opt-in payloads differ beyond servers:\ndefault = %#v\nopt-in  = %#v", base, optIn)
	}

	emptyHits := search.Response{
		CatalogRevision: strings.Repeat("b", 64),
		Mode:            search.ModeKeyword,
		Backends: []search.Backend{
			{Server: "only", Status: "fresh", Availability: "available", Tools: 0},
		},
	}
	emptyOptIn := searchPayloadForCaller(emptyHits, emptyHits, false, true)
	emptyRows, ok := emptyOptIn["servers"].([]map[string]any)
	if !ok || len(emptyRows) != 1 || emptyRows[0]["server"] != "only" {
		t.Fatalf("empty-hit opt-in servers = %#v; want the server row", emptyOptIn["servers"])
	}
	emptyDefault := searchPayloadForCaller(emptyHits, emptyHits, false, false)
	if _, present := emptyDefault["servers"]; present {
		t.Fatalf("empty-hit default payload contains servers key: %v", emptyDefault)
	}

	noBackends := searchPayloadForCaller(search.Response{CatalogRevision: strings.Repeat("c", 64), Mode: search.ModeKeyword}, search.Response{}, false, true)
	if rows, ok := noBackends["servers"].([]map[string]any); !ok || len(rows) != 0 {
		t.Fatalf("opt-in servers with no backends = %#v; want empty array", noBackends["servers"])
	}
}

func TestSearchPayloadForCallerDefaultSizeInvariantAcrossBackends(t *testing.T) {
	base := payloadTestResponse()
	var want []byte
	for _, count := range []int{0, 1, 128} {
		response := base
		response.Backends = make([]search.Backend, count)
		for index := range response.Backends {
			response.Backends[index] = search.Backend{
				Server: "s" + strings.Repeat("x", 8), Status: "fresh", Availability: "available", Tools: index,
			}
		}
		payload := searchPayloadForCaller(response, response, false, false)
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload with %d backends: %v", count, err)
		}
		if strings.Contains(string(encoded), `"servers"`) {
			t.Fatalf("default payload with %d backends contains servers key: %s", count, encoded)
		}
		if count == 0 {
			want = encoded
			continue
		}
		if string(encoded) != string(want) {
			t.Fatalf("default payload bytes changed with %d backends:\n got %s\nwant %s", count, encoded, want)
		}
	}
}

func TestSearchPayloadForCallerEnabledConditionalsUnchangedByOptIn(t *testing.T) {
	response := payloadTestResponse()
	preFilter := response
	preFilter.MatchCount = 5
	preFilter.Results = response.Results[:1]
	response.Results = response.Results[:1]
	response.MatchCount = 5

	disabled := searchPayloadForCaller(response, preFilter, false, false)
	optInDisabled := searchPayloadForCaller(response, preFilter, false, true)
	if disabled["match_count"] != 5 || disabled["truncated"] != true {
		t.Fatalf("disabled clip metadata = match_count:%v truncated:%v; want 5/true", disabled["match_count"], disabled["truncated"])
	}
	delete(optInDisabled, "servers")
	if !reflect.DeepEqual(disabled, optInDisabled) {
		t.Fatalf("opt-in changed disabled metadata: %#v vs %#v", disabled, optInDisabled)
	}

	enabled := searchPayloadForCaller(response, preFilter, true, false)
	if _, present := enabled["match_count"]; present {
		t.Fatalf("enabled payload contains match_count: %v", enabled)
	}
	if enabled["truncated"] != true {
		t.Fatalf("enabled truncated = %v; want true from the pre-filter page", enabled["truncated"])
	}
	optInEnabled := searchPayloadForCaller(response, preFilter, true, true)
	delete(optInEnabled, "servers")
	if !reflect.DeepEqual(enabled, optInEnabled) {
		t.Fatalf("opt-in changed enabled payload: %#v vs %#v", enabled, optInEnabled)
	}
}
