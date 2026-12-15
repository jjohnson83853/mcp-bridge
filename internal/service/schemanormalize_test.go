package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

func decodeNorm(t *testing.T, raw []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return v
}

func normCase(t *testing.T, raw string) ([]byte, string) {
	t.Helper()
	return normalizeSchemaForPresentation([]byte(raw))
}

func expectPresented(t *testing.T, raw, want string) {
	t.Helper()
	got, reason := normCase(t, raw)
	if reason != "" {
		t.Fatalf("reason = %q; want normalized presentation of %s", reason, raw)
	}
	if !jsonEqual(t, got, []byte(want)) {
		t.Fatalf("presented = %s; want structural %s", got, want)
	}
}

func expectFallback(t *testing.T, raw, wantReason string) []byte {
	t.Helper()
	got, reason := normCase(t, raw)
	if reason != wantReason {
		t.Fatalf("reason = %q; want %q (presented prefix %.80s)", reason, wantReason, got)
	}
	if string(got) != raw {
		t.Fatalf("fallback is not byte-identical original")
	}
	return got
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	return fmt.Sprint(decodeNorm(t, a)) == fmt.Sprint(decodeNorm(t, b))
}

func TestNormalizeInlinesSoleKeyLocalRefAndPrunesDefs(t *testing.T) {
	expectPresented(t,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"},"unused":{"type":"boolean"}}}`,
		`{"type":"object","properties":{"x":{"type":"integer"}}}`)
}

func TestNormalizeInlinesChainedLocalRefs(t *testing.T) {
	expectPresented(t,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"type":"string"}}}`,
		`{"type":"object","properties":{"x":{"type":"string"}}}`)
}

func TestNormalizeRefWithSiblingsPassesThroughAndRetains(t *testing.T) {
	expectPresented(t,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/n","title":"t"}},"$defs":{"n":{"type":"integer"},"unused":{"type":"boolean"}}}`,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/n","title":"t"}},"$defs":{"n":{"type":"integer"}}}`)
}

func TestNormalizeCollapsesNullableAnyOfAndOneOf(t *testing.T) {
	expectPresented(t, `{"anyOf":[{"type":"string"},{"type":"null"}]}`,
		`{"type":["string","null"],"nullable":true}`)
	expectPresented(t, `{"oneOf":[{"type":"null"},{"type":"integer"}]}`,
		`{"type":["integer","null"],"nullable":true}`)
}

func TestNormalizeNullableSiblingPrecedence(t *testing.T) {
	// Outer siblings win over derived nullable.
	expectPresented(t, `{"title":"outer","nullable":false,"anyOf":[{"type":"string"},{"type":"null"}]}`,
		`{"title":"outer","nullable":false,"type":["string","null"]}`)
	// Derived nullable wins over non-null branch keys.
	expectPresented(t, `{"anyOf":[{"type":"string","nullable":false},{"type":"null"}]}`,
		`{"type":["string","null"],"nullable":true}`)
}

func TestNormalizeUnwrapsSingleBranchAndDropsEmptyCompositions(t *testing.T) {
	expectPresented(t, `{"title":"outer","anyOf":[{"title":"inner","type":"integer"}]}`,
		`{"title":"outer","type":"integer"}`)
	expectPresented(t, `{"oneOf":[{"type":"integer"}]}`, `{"type":"integer"}`)
	expectPresented(t, `{"allOf":[{"type":"integer","minimum":2}]}`,
		`{"type":"integer","minimum":2}`)
	expectPresented(t, `{"type":"object","anyOf":[]}`, `{"type":"object"}`)
	expectPresented(t, `{"type":"object","oneOf":[]}`, `{"type":"object"}`)
}

func TestNormalizeUnknownConstructsPassThroughAndNumbersPreserved(t *testing.T) {
	got, reason := normCase(t, `{"type":"object","x-vendor":{"foo":[1,2.50]},"maximum":1.50e3}`)
	if reason != "" {
		t.Fatalf("reason = %q; want passthrough", reason)
	}
	if !jsonEqual(t, got, []byte(`{"type":"object","x-vendor":{"foo":[1,2.50]},"maximum":1.50e3}`)) {
		t.Fatalf("presented = %s; want structural passthrough", got)
	}
	if !bytes.Contains(got, []byte("1.50e3")) {
		t.Fatalf("number literal token not preserved: %s", got)
	}
}

func TestNormalizeUnknownKeywordRefRetained(t *testing.T) {
	// $ref with siblings under an unknown keyword: passthrough, def retained,
	// unrelated def pruned.
	expectPresented(t,
		`{"type":"object","x-custom":{"$ref":"#/$defs/n","note":"keep"},"$defs":{"n":{"type":"integer"},"unused":{"type":"boolean"}}}`,
		`{"type":"object","x-custom":{"$ref":"#/$defs/n","note":"keep"},"$defs":{"n":{"type":"integer"}}}`)
}

func TestNormalizeDoesNotRewriteInstanceData(t *testing.T) {
	expectPresented(t,
		`{"type":"object","properties":{"x":{"type":"object","default":{"$ref":"#/$defs/n"}}},"$defs":{"n":{"type":"integer"}}}`,
		`{"type":"object","properties":{"x":{"type":"object","default":{"$ref":"#/$defs/n"}}}}`)
}

func TestNormalizeCyclicRefFallsBackByteIdentical(t *testing.T) {
	expectFallback(t,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`,
		"cycle")
	// schema_validation_test.go inactive-conditional cycle shape.
	expectFallback(t,
		`{"type":"object","properties":{"x":{"if":{"type":"integer"},"then":{"$ref":"#/$defs/a"}},"z":{"type":"integer"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`,
		"cycle")
}

func refChain(n int) string {
	var b strings.Builder
	b.WriteString(`{"type":"object","properties":{"x":{"$ref":"#/$defs/d1"}},"$defs":{`)
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"d%d":`, i)
		if i == n {
			b.WriteString(`{"type":"string"}`)
		} else {
			fmt.Fprintf(&b, `{"$ref":"#/$defs/d%d"}`, i+1)
		}
	}
	b.WriteString("}}")
	return b.String()
}

func TestNormalizeDepthBoundary16And17(t *testing.T) {
	expectPresented(t, refChain(16),
		`{"type":"object","properties":{"x":{"type":"string"}}}`)
	expectFallback(t, refChain(17), "budget")
}

func TestNormalizeOversizeInputAndDefs(t *testing.T) {
	big := `{"type":"object","title":"` + strings.Repeat("a", 1<<20) + `"}`
	expectFallback(t, big, "oversize")

	var b strings.Builder
	b.WriteString(`{"type":"object","$defs":{`)
	for i := range 65 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"d%d":{"type":"integer"}`, i)
	}
	b.WriteString("}}")
	expectFallback(t, b.String(), "oversize")
}

func TestNormalizeOversizeOutput(t *testing.T) {
	// Input below 1MiB, no refs (no expansion charge), re-encoded output
	// above 512KiB: deterministic oversize (not budget).
	raw := `{"type":"object","title":"` + strings.Repeat("a", 600<<10) + `"}`
	expectFallback(t, raw, "oversize")
}

func TestNormalizeFanOutExpansionBudget(t *testing.T) {
	// One ~100-node def inlined 100 times charges ~10000 nodes > 8192:
	// deterministic budget abort (DC-45), original bytes.
	var defProps strings.Builder
	for i := range 50 {
		if i > 0 {
			defProps.WriteString(",")
		}
		fmt.Fprintf(&defProps, `"p%d":{"type":"integer"}`, i)
	}
	var props strings.Builder
	for i := range 100 {
		if i > 0 {
			props.WriteString(",")
		}
		fmt.Fprintf(&props, `"x%d":{"$ref":"#/$defs/n"}`, i)
	}
	raw := fmt.Sprintf(`{"type":"object","properties":{%s},"$defs":{"n":{"type":"object","properties":{%s}}}}`,
		props.String(), defProps.String())
	expectFallback(t, raw, "budget")
}

func TestNormalizeSameResourceAbsoluteURIRef(t *testing.T) {
	// schema_validation_test.go:172 shape.
	expectPresented(t,
		`{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"}},"type":"object","properties":{"x":{"$ref":"https://example.test/root#/$defs/n"}}}`,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"type":"integer"}}}`)
}

func TestNormalizeLegacyDefinitionsRef(t *testing.T) {
	// schema_validation_test.go:173 shape.
	expectPresented(t,
		`{"type":"object","definitions":{"n":{"type":"integer"}},"properties":{"x":{"$ref":"#/definitions/n"}}}`,
		`{"type":"object","definitions":{"n":{"type":"integer"}},"properties":{"x":{"type":"integer"}}}`)
}

func TestNormalizeRelativeNestedResourceRefRetained(t *testing.T) {
	// schema_validation_test.go:174 shape: nested $id "sub" resource; its
	// sibling $ref resolves in its own resource, def retained per-resource.
	expectPresented(t,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"$id":"sub","$defs":{"n":{"type":"integer"},"junk":{"type":"boolean"}},"$ref":"#/$defs/n"}},"$defs":{"rootjunk":{"type":"boolean"}}}`,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"$id":"sub","$defs":{"n":{"type":"integer"}},"$ref":"#/$defs/n"}}}`)
}

func TestNormalizeSameResourceAnchorRef(t *testing.T) {
	// schema_validation_test.go:175 shape.
	expectPresented(t,
		`{"$id":"https://example.test/root","type":"object","$defs":{"n":{"$anchor":"integerValue","type":"integer"}},"properties":{"x":{"$ref":"#integerValue"}}}`,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"$anchor":"integerValue","type":"integer"}}}`)
}

func TestNormalizeCrossResourceRetentionOrFallbackShape(t *testing.T) {
	// schema_validation_test.go:176 shape (DC-52): nested-$id property
	// references root $defs/n via absolute URI with siblings ($id) ->
	// passthrough; root n retained (resource-qualified), root junk pruned,
	// sub's unrelated same-named n prunable.
	expectPresented(t,
		`{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"},"junk":{"type":"boolean"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$defs":{"n":{"type":"string"},"subjunk":{"type":"boolean"}},"$ref":"https://example.test/root#/$defs/n"}}}`,
		`{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$ref":"https://example.test/root#/$defs/n"}}}`)
}

func TestNormalizeChainedCrossResourceRetention(t *testing.T) {
	// DC-52 chained: x (sub) -> root a (retained via absolute URI, sibling
	// $id passthrough); a -> root b (sibling passthrough inside a) retained
	// transitively; junk pruned.
	expectPresented(t,
		`{"$id":"https://example.test/root","$defs":{"a":{"type":"object","properties":{"y":{"$ref":"https://example.test/root#/$defs/b","title":"t"}}},"b":{"type":"integer"},"junk":{"type":"boolean"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$ref":"https://example.test/root#/$defs/a"}}}`,
		`{"$id":"https://example.test/root","$defs":{"a":{"type":"object","properties":{"y":{"$ref":"https://example.test/root#/$defs/b","title":"t"}}},"b":{"type":"integer"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$ref":"https://example.test/root#/$defs/a"}}}`)
}

func TestNormalizeRootRefIntoNestedResourceBothDirections(t *testing.T) {
	// Root sole-key ref into embedded sub resource def: inlined.
	expectPresented(t,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"$id":"https://example.test/sub","$defs":{"n":{"type":"integer"}}},"y":{"$ref":"https://example.test/sub#/$defs/n"}}}`,
		`{"$id":"https://example.test/root","type":"object","properties":{"x":{"$id":"https://example.test/sub"},"y":{"type":"integer"}}}`)
}

func TestNormalizeDynamicRefRetention(t *testing.T) {
	// schema_validation_test.go dynamic shape: $dynamicRef "#node" present
	// in two resources; both anchor defs retained conservatively, junk pruned.
	expectPresented(t,
		`{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"urn:root","$defs":{"outer":{"$dynamicAnchor":"node","type":"integer"},"junk":{"type":"boolean"}},"properties":{"x":{"$id":"urn:sub","$defs":{"inner":{"$dynamicAnchor":"node","type":"string"}},"$dynamicRef":"#node"},"z":{}},"type":"object"}`,
		`{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"urn:root","$defs":{"outer":{"$dynamicAnchor":"node","type":"integer"}},"properties":{"x":{"$id":"urn:sub","$defs":{"inner":{"$dynamicAnchor":"node","type":"string"}},"$dynamicRef":"#node"},"z":{}},"type":"object"}`)
}

func TestNormalizeExternalRefPassthroughNoRetention(t *testing.T) {
	expectPresented(t,
		`{"type":"object","properties":{"x":{"$ref":"https://other.test/ext.json#/$defs/n"}},"$defs":{"unused":{"type":"boolean"}}}`,
		`{"type":"object","properties":{"x":{"$ref":"https://other.test/ext.json#/$defs/n"}}}`)
}

func TestNormalizeUnresolvableInternalRefFallsBackError(t *testing.T) {
	expectFallback(t,
		`{"type":"object","properties":{"x":{"$ref":"#/$defs/missing"}}}`,
		"error")
}

func TestNormalizeMalformedJSONFallsBackError(t *testing.T) {
	got, reason := normCase(t, `{`)
	if reason != "error" || string(got) != `{` {
		t.Fatalf("got (%s,%q); want original with error", got, reason)
	}
}

func TestPresentSchemaEmitsFallbackDebugAndCounterHook(t *testing.T) {
	var stdout, stderr bytes.Buffer
	surface := &ToolSurface{logger: observe.NewLogger(&stdout, &stderr)}
	var hooked []string
	BindSchemaNormalizationFallbackCounter(func(operation, reason string) {
		hooked = append(hooked, operation+"/"+reason)
	})
	defer BindSchemaNormalizationFallbackCounter(nil)

	raw := []byte(`{"type":"object","properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`)
	got := surface.presentSchema("describe_tool", raw)
	if string(got) != string(raw) {
		t.Fatalf("presented = %s; want byte-identical fallback", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("debug fallback went to stderr: %s", stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &record); err != nil {
		t.Fatalf("decode fallback record %q: %v", stdout.String(), err)
	}
	if record["event"] != "schema_normalization_fallback" || record["level"] != "debug" ||
		record["operation"] != "describe_tool" || record["failure"] != "cycle" {
		t.Fatalf("record = %#v; want debug schema_normalization_fallback/describe_tool/cycle", record)
	}
	if len(hooked) != 1 || hooked[0] != "describe_tool/cycle" {
		t.Fatalf("counter hook calls = %v; want [describe_tool/cycle]", hooked)
	}
}

// DC-58: a cyclic schema presented through the production tools/list
// descriptor producer (prepareProjectionWithBuiltinTools threaded with the
// ToolSurface logger) must fall back to the original bytes, increment the
// tools_list counter, and emit the debug schema_normalization_fallback
// record on stdout (stderr empty) — not merely report the counter.
func TestDescriptorPathCyclicSchemaEmitsFallbackDebugAndCounter(t *testing.T) {
	var stdout, stderr bytes.Buffer
	logger := observe.NewLogger(&stdout, &stderr)
	var hooked []string
	BindSchemaNormalizationFallbackCounter(func(operation, reason string) {
		hooked = append(hooked, operation+"/"+reason)
	})
	defer BindSchemaNormalizationFallbackCounter(nil)

	raw := `{"type":"object","properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`
	binding := &core.Binding{
		ServerID: "alpha",
		RawName:  "read",
		Def: core.ToolDefinition{
			RawName:     "read",
			Description: "read",
			InputSchema: json.RawMessage(raw),
		},
	}
	name := publishedToolName("alpha", "read")
	projection, err := prepareProjectionWithBuiltinTools(
		projectionOwner{kind: projectionSession, sessionID: "dc58-descriptor-test", epoch: 1}, nil, 1,
		[]projectionToolSpec{{name: name, binding: binding}}, nil, nil, logger,
	)
	if err != nil {
		t.Fatalf("prepare projection: %v", err)
	}
	descriptor := projection.byName[name].descriptor
	if descriptor == nil {
		t.Fatalf("projection has no descriptor for %q", name)
	}
	descriptorRaw, err := json.Marshal(descriptor.InputSchema)
	if err != nil {
		t.Fatalf("marshal descriptor input: %v", err)
	}
	if string(descriptorRaw) != raw {
		t.Fatalf("descriptor input = %s; want original bytes unchanged %s", descriptorRaw, raw)
	}
	if string(binding.Def.InputSchema) != raw {
		t.Fatalf("stored definition mutated: %s", binding.Def.InputSchema)
	}
	if stderr.Len() != 0 {
		t.Fatalf("debug fallback went to stderr: %s", stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &record); err != nil {
		t.Fatalf("decode fallback record %q: %v", stdout.String(), err)
	}
	if record["event"] != "schema_normalization_fallback" || record["level"] != "debug" ||
		record["operation"] != "tools_list" || record["outcome"] != "degraded" || record["failure"] != "cycle" {
		t.Fatalf("record = %#v; want debug schema_normalization_fallback/tools_list/degraded/cycle", record)
	}
	if len(hooked) != 1 || hooked[0] != "tools_list/cycle" {
		t.Fatalf("counter hook calls = %v; want [tools_list/cycle]", hooked)
	}
}

func TestSDKToolDescriptorPresentsNormalizedSchemaAndKeepsOriginal(t *testing.T) {
	def := core.ToolDefinition{
		RawName:     "read",
		Description: "read",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"}}}`),
	}
	descriptor, err := sdkToolDescriptor("alpha__read", def)
	if err != nil {
		t.Fatalf("sdkToolDescriptor: %v", err)
	}
	descriptorRaw, err := json.Marshal(descriptor.InputSchema)
	if err != nil {
		t.Fatalf("marshal descriptor input: %v", err)
	}
	if !jsonEqual(t, descriptorRaw, []byte(`{"type":"object","properties":{"x":{"type":"integer"}}}`)) {
		t.Fatalf("descriptor input = %s; want inlined presentation", descriptorRaw)
	}
	if string(def.InputSchema) != `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"}}}` {
		t.Fatalf("stored definition mutated: %s", def.InputSchema)
	}
}
