package catalog_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
)

func TestJSONSchemaValidationMatrix(t *testing.T) {
	tests := []struct {
		name      string
		schema    string
		instance  string
		wantError bool
	}{
		{"large integer exact", `{"type":"integer","maximum":9007199254740992}`, `9007199254740993`, true},
		{"large decimal exact", `{"maximum":9007199254740992}`, `9007199254740992.5`, true},
		{"required", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`, `{}`, true},
		{"additional property", `{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":false}`, `{"a":"ok","b":1}`, true},
		{"enum", `{"enum":["yes","no"]}`, `"maybe"`, true},
		{"valid", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"],"additionalProperties":false}`, `{"a":"ok"}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := catalog.ValidateSchema(tc.schema, tc.instance)
			if (err != nil) != tc.wantError {
				t.Fatalf("ValidateSchema error=%v, wantError=%t", err, tc.wantError)
			}
		})
	}
}

func TestJSONSchemaRejectsUnresolvableExternalRef(t *testing.T) {
	err := catalog.ValidateSchema(`{"$ref":"https://schema.invalid/external.json"}`, `1`)
	if err == nil {
		t.Fatal("external reference was not rejected")
	}
}

func TestSchemaAdmissionDistinguishesStructureFromResolvability(t *testing.T) {
	unresolvable := `{"type":"object","properties":{"x":{"$ref":"#/$defs/missing"}}}`
	tests := []struct {
		name      string
		schema    string
		wantError bool
	}{
		{"unresolvable internal reference", unresolvable, false},
		{"resolvable internal reference", `{"$defs":{"x":{"type":"string"}},"type":"object","properties":{"x":{"$ref":"#/$defs/x"}}}`, false},
		{"type outside the dialect", `{"type":5}`, true},
		{"truncated document", `{"type":"object"`, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := catalog.ValidateSchemaStructure(tc.schema); (err != nil) != tc.wantError {
				t.Fatalf("ValidateSchemaStructure error=%v, wantError=%t", err, tc.wantError)
			}
		})
	}

	// The durable catalog retains a well-formed schema it cannot resolve,
	// because such a tool stays searchable and describable; only applying a
	// schema to arguments demands resolvability.
	if err := catalog.ValidateSchemaStructure(unresolvable); err != nil {
		t.Fatalf("retainable schema rejected: %v", err)
	}
	if err := catalog.ValidateSchemaDocument(unresolvable); err == nil {
		t.Fatal("unresolvable schema accepted as applicable")
	}
}
func TestInertAnnotationsKeepPropertyPath(t *testing.T) {
	const githubSchema = `{"type":"object","properties":{"method":{"enum":["get","patch"],"x-mcp-header":"method"},"owner":{"type":"string","x-mcp-header":"owner"},"repo":{"type":"string","x-mcp-header":"repo"},"issue_number":{"type":"integer","x-mcp-header":"issue_number"}},"required":["method","owner","repo","issue_number"]}`
	tests := []struct {
		name        string
		schema      string
		instance    string
		wantPointer string
	}{
		{"inert-annotated single type offender", githubSchema, `{"method":"get","owner":"octocat","repo":"hello-world","issue_number":"abc"}`, "/issue_number"},
		{"inert-annotated single enum offender", githubSchema, `{"method":"del","owner":"o","repo":"r","issue_number":1}`, "/method"},
		{"inert-annotated single missing required", githubSchema, `{"owner":"octocat","repo":"hello-world","issue_number":1}`, "/method"},
		{"inert-annotated multi-offender omission", githubSchema, `{"method":"del","owner":"o","repo":"r","issue_number":"abc"}`, ""},
		{"Portainer control", `{"type":"object","additionalProperties":false}`, `{"environment_id":"x"}`, "/environment_id"},
		{"inert-only node", `{"type":"object","properties":{"a":{"type":"integer","x-mcp-header":"h"}}}`, `{"a":"bad"}`, "/a"},
		{"non-inert Extra still omitted", `{"type":"object","properties":{"a":{"type":"integer","x-custom-assert":1}}}`, `{"a":"bad"}`, ""},
		{"existing unrepresentable row", `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"urn:root","$defs":{"outer":{"$dynamicAnchor":"node","type":"integer"}},"properties":{"x":{"$id":"urn:sub","$defs":{"inner":{"$dynamicAnchor":"node","type":"string"}},"$dynamicRef":"#node"},"z":{}}}`, `{"x":"ok","z":1}`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := catalog.ValidateSchema(tc.schema, tc.instance); err == nil {
				t.Fatal("ValidateSchema unexpectedly succeeded")
			}
			pointer, ok := catalog.FirstInvalidPropertyPath(tc.schema, tc.instance)
			if ok != (tc.wantPointer != "") || pointer != tc.wantPointer {
				t.Fatalf("FirstInvalidPropertyPath() = (%q, %t), want (%q, %t)", pointer, ok, tc.wantPointer, tc.wantPointer != "")
			}
		})
	}
}

func TestFirstInvalidPropertyPath(t *testing.T) {
	const draft7 = `"$schema":"http://json-schema.org/draft-07/schema#",`
	const draft7HTTPS = `"$schema":"https://json-schema.org/draft-07/schema#",`
	tests := []struct {
		name        string
		schema      string
		instance    string
		wantPointer string
		wantInvalid bool
	}{
		{"type and minimum", `{"type":"object","properties":{"limit":{"type":"integer","minimum":1}},"required":["limit"],"additionalProperties":false}`, `{"limit":0}`, "/limit", true},
		{"missing required", `{"type":"object","properties":{"limit":{"type":"integer"}},"required":["limit"]}`, `{}`, "/limit", true},
		{"one additional property", `{"type":"object","properties":{"limit":{"type":"integer"}},"additionalProperties":false}`, `{"limit":1,"extra":2}`, "/extra", true},
		{"nested enum", `{"type":"object","properties":{"config":{"type":"object","properties":{"mode":{"enum":["read","write"]}}}}}`, `{"config":{"mode":"x"}}`, "/config/mode", true},
		{"valid instance", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`, `{"a":"ok"}`, "", false},
		{"root mismatch", `{"type":"object"}`, `[]`, "", true},
		{"anyOf pattern projection", `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","pattern":"^Q$"}]}},"required":["x"]}`, `{"x":0}`, "/x", true},
		{"anyOf alternatives projection", `{"type":"object","properties":{"x":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}},"required":["x"]}`, `{"x":"bad"}`, "/x", true},
		{"properties and patternProperties are conjunctive", `{"type":"object","properties":{"x":{}},"patternProperties":{"^x$":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}}}`, `{"x":"bad"}`, "/x", true},
		{"all matching patterns are conjunctive", `{"type":"object","patternProperties":{"^x":{"type":"integer"},"x$":{"type":"boolean"}}}`, `{"x":"bad"}`, "/x", true},
		{"shared reference target deduplicated after expansion", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"},"z":{}},"patternProperties":{"^x$":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"}}}`, `{"x":"bad","z":1}`, "/x", true},
		{"shared reference valid control", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"},"z":{}},"patternProperties":{"^x$":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"integer"}}}`, `{"x":1,"z":1}`, "", false},
		{"two bad properties omit", `{"properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}`, `{"a":"bad","b":"bad"}`, "", true},
		{"first property uniquely owns failure", `{"properties":{"a":{"type":"integer"},"b":{}}}`, `{"a":"bad","b":1}`, "/a", true},
		{"second property uniquely owns failure", `{"properties":{"a":{},"b":{"type":"integer"}}}`, `{"a":1,"b":"bad"}`, "/b", true},
		{"2020 reference sibling fixture S", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{}}}`, `{"x":0}`, "/x", true},
		{"draft-07 reference sibling fixture S is ignored", `{` + draft7 + `"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{}}}`, `{"x":0}`, "", false},
		{"2020 reference sibling fixture S2", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{"type":"integer"}}}`, `{"x":1}`, "/x", true},
		{"draft-07 reference sibling fixture S2 is ignored", `{` + draft7 + `"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}]}},"$defs":{"n":{"type":"integer"}}}`, `{"x":1}`, "", false},
		{"draft-07 sibling matrix localizes the remaining property", `{` + draft7 + `"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"ok","z":"bad"}`, "/z", true},
		{"draft-07 sibling alternate URI declaration", `{` + draft7HTTPS + `"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"ok","z":"bad"}`, "/z", true},
		{"2020 sibling matrix multiple offenders omit", `{"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"bad","z":"bad"}`, "", true},
		{"2020 sibling matrix singleton", `{"type":"object","properties":{"a":{"$ref":"#/$defs/str","type":"integer"},"z":{"type":"integer"}},"$defs":{"str":{"type":"string"}}}`, `{"a":"bad","z":1}`, "/a", true},
		{"draft-07 prefixItems ignored", `{` + draft7 + `"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a",5]}`, "/x/1", true},
		{"2020 array matrix multiple indices omit", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a",5]}`, "", true},
		{"2020 array matrix singleton index", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a","ok"]}`, "/x/0", true},
		{"draft-07 tuple array items", `{` + draft7 + `"type":"object","properties":{"x":{"items":[{"type":"integer"},{"type":"string"}],"additionalItems":{"type":"boolean"}}}}`, `{"x":[1,5]}`, "/x/1", true},
		{"2020 prefixItems and items index zero", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":["a"]}`, "/x/0", true},
		{"2020 prefixItems and items later index", `{"type":"object","properties":{"x":{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}}}`, `{"x":[1,5]}`, "/x/1", true},
		{"single missing required member", `{"type":"object","required":["limit"]}`, `{}`, "/limit", true},
		{"multiple missing required members omit", `{"type":"object","required":["b","a"]}`, `{}`, "", true},
		{"single additional key", `{"type":"object","properties":{"x":{}},"additionalProperties":false}`, `{"x":1,"z":2}`, "/z", true},
		{"multiple additional keys omit", `{"type":"object","properties":{"x":{}},"additionalProperties":false}`, `{"x":1,"z":2,"a":3}`, "", true},
		{"complete probe attributes last key", `{"type":"object","properties":{"a":{},"b":{},"z":{"type":"integer"}}}`, `{"a":1,"b":2,"z":"bad"}`, "/z", true},
		{"pointer escaping tilde", `{"type":"object","properties":{"a~b":{"type":"integer"}}}`, `{"a~b":"bad"}`, "/a~0b", true},
		{"literal percent property names", `{"type":"object","properties":{"%":{"type":"integer"},"a%2Fb":{"type":"integer"}}}`, `{"%":"bad","a%2Fb":1}`, "/%", true},
		{"literal percent-encoded-looking property names", `{"type":"object","properties":{"%":{"type":"integer"},"a%2Fb":{"type":"integer"}}}`, `{"%":1,"a%2Fb":"bad"}`, "/a%2Fb", true},
		{"root self-reference localizes nested missing member", `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`, `{"x":{},"z":1}`, "/x/z", true},
		{"root self-reference valid control", `{"type":"object","required":["z"],"properties":{"x":{"$ref":"#"},"z":{}}}`, `{"x":{"z":1},"z":1}`, "", false},
		{"satisfiable shared root projection", `{"type":"object","required":["x","z"],"minProperties":2,"properties":{"x":{"type":"integer"},"z":{}}}`, `{"x":"bad","z":1}`, "/x", true},
		{"reference expansion accumulates allOf levels", `{"type":"object","allOf":[{"properties":{"x":{"$ref":"#/$defs/n"}}},{"patternProperties":{"^x$":{"$ref":"#/$defs/n"}}}],"$defs":{"n":{"type":"integer"}}}`, `{"x":"bad"}`, "/x", true},
		{"conjoining resolve failure is omitted", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","anyOf":[{"type":"boolean"}],"$defs":{"n":{}}}},"$defs":{"unused":{}}}`, `{"x":"bad"}`, "", true},
		{"nested required ownership remains omitted", `{"type":"object","properties":{"x":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}},"required":["a","b"]}}}`, `{"x":{"a":"bad","b":"bad"}}`, "", true},
		{"inline missing required members omitted", `{"type":"object","properties":{"x":{"type":"object","required":["a","b"]}}}`, `{"x":{}}`, "", true},
		{"reference missing required members omitted", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"object","required":["a","b"]}}}`, `{"x":{}}`, "", true},
		{"inline singleton required member", `{"type":"object","properties":{"x":{"type":"object","required":["a"]}}}`, `{"x":{}}`, "/x/a", true},
		{"reference singleton required member", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"object","required":["a"]}}}`, `{"x":{}}`, "/x/a", true},
		{"inline two present failures omitted", `{"type":"object","properties":{"x":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}}}`, `{"x":{"a":"bad","b":"bad"}}`, "", true},
		{"reference two present failures omitted", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}}}`, `{"x":{"a":"bad","b":"bad"}}`, "", true},
		{"inline singleton present failure", `{"type":"object","properties":{"x":{"type":"object","properties":{"a":{"type":"integer"},"b":{}}}}}`, `{"x":{"a":"bad","b":1}}`, "/x/a", true},
		{"reference singleton present failure", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n"}},"$defs":{"n":{"type":"object","properties":{"a":{"type":"integer"},"b":{}}}}}`, `{"x":{"a":"bad","b":1}}`, "/x/a", true},
		{"reference and sibling required claim deduplicated", `{"type":"object","properties":{"x":{"$ref":"#/$defs/n","required":["a"]}},"$defs":{"n":{"type":"object","required":["a"]}}}`, `{"x":{}}`, "/x/a", true},
		{"root propertyNames rejection omitted", `{"type":"object","propertyNames":{"pattern":"^a$"},"properties":{"a":{"type":"integer"}}}`, `{"a":"bad","b":1}`, "", true},
		{"child propertyNames rejection owns its container", `{"type":"object","properties":{"x":{"type":"object","propertyNames":{"pattern":"^a$"}}}}`, `{"x":{"b":0}}`, "/x", true},
		{"dependentRequired cross-property rejection omitted", `{"type":"object","dependentRequired":{"a":["b"]},"properties":{"a":{"type":"integer"}}}`, `{"a":"bad"}`, "", true},
		{"dependentSchemas cross-property rejection omitted", `{"type":"object","dependentSchemas":{"a":{"required":["b"]}},"properties":{"a":{"type":"integer"}}}`, `{"a":"bad"}`, "", true},
		{"unsatisfied root oneOf has no candidate", `{"type":"object","oneOf":[{"properties":{"a":{"type":"integer"}}},{"properties":{"b":{"type":"integer"}}}]}`, `{"a":"bad","b":"bad"}`, "", true},
		{"dynamic reference is outside the closed class", `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"urn:root","$defs":{"outer":{"$dynamicAnchor":"node","type":"integer"}},"properties":{"x":{"$id":"urn:sub","$defs":{"inner":{"$dynamicAnchor":"node","type":"string"}},"$dynamicRef":"#node"},"z":{}}}`, `{"x":"ok","z":1}`, "", true},
		{"recursive reference cycle in an inactive conditional is omitted", `{"type":"object","properties":{"x":{"if":{"type":"integer"},"then":{"$ref":"#/$defs/a"}},"z":{"type":"integer"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`, `{"x":"ok","z":"bad"}`, "", true},
		{"same-resource absolute URI reference", `{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"}},"type":"object","properties":{"x":{"$ref":"https://example.test/root#/$defs/n"}}}`, `{"x":"bad"}`, "/x", true},
		{"same-resource legacy definitions reference", `{"type":"object","definitions":{"n":{"type":"integer"}},"properties":{"x":{"$ref":"#/definitions/n"}}}`, `{"x":"bad"}`, "/x", true},
		{"relative nested resource ID reference", `{"$id":"https://example.test/root","type":"object","properties":{"x":{"$id":"sub","$defs":{"n":{"type":"integer"}},"$ref":"#/$defs/n"}}}`, `{"x":"bad"}`, "/x", true},
		{"same-resource anchor reference", `{"$id":"https://example.test/root","type":"object","$defs":{"n":{"$anchor":"integerValue","type":"integer"}},"properties":{"x":{"$ref":"#integerValue"}}}`, `{"x":"bad"}`, "/x", true},
		{"cross-resource reference is outside the closed class", `{"$id":"https://example.test/root","$defs":{"n":{"type":"integer"}},"type":"object","properties":{"x":{"$id":"https://example.test/sub","$ref":"https://example.test/root#/$defs/n"}}}`, `{"x":"bad"}`, "", true},
		{"unevaluatedProperties is outside the closed class", `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"x":{}},"unevaluatedProperties":false}`, `{"x":1,"extra":2}`, "", true},
		{"unevaluatedItems is outside the closed class", `{"$schema":"https://json-schema.org/draft/2020-12/schema","prefixItems":[],"unevaluatedItems":false}`, `[1]`, "", true},
		{"malformed schema cannot be localized", `{`, `{"x":1}`, "", true},
		{"malformed instance cannot be localized", `{"type":"object","properties":{"x":{"type":"integer"}}}`, `{"x":`, "", true},
		{"trailing instance value cannot be localized", `{"type":"object"}`, `{} {}`, "", true},
		{"unresolvable external reference cannot be localized", `{"type":"object","properties":{"x":{"$ref":"https://schema.invalid/external.json"}}}`, `{"x":1}`, "", true},
		{"number type accepts an integer value", `{"type":"object","properties":{"x":{"type":"number"}}}`, `{"x":3}`, "", false},
		{"number type rejects a string value", `{"type":"object","properties":{"x":{"type":"number"}}}`, `{"x":"three"}`, "/x", true},
		{"const compares nested object and array values", `{"type":"object","properties":{"x":{"const":{"a":[1,2]}}}}`, `{"x":{"a":[1,3]}}`, "/x", true},
		{"dependentRequired passes when every dependent is present", `{"type":"object","dependentRequired":{"a":["b"]},"properties":{"a":{"type":"integer"},"b":{}}}`, `{"a":1,"b":2}`, "", false},
		{"additionalProperties ignores declared and pattern-matched keys", `{"type":"object","properties":{"known":{}},"patternProperties":{"^extension-":{}},"additionalProperties":false}`, `{"known":1,"extension-ok":2,"extra":3}`, "/extra", true},
		{"missing required and extra property are distinct owners", `{"type":"object","required":["needed"],"additionalProperties":false}`, `{"extra":1}`, "", true},
		{"reference pointer descends through properties", `{"type":"object","properties":{"x":{"$ref":"#/$defs/object/properties/value"}},"$defs":{"object":{"properties":{"value":{"type":"integer"}}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer selects an anyOf branch", `{"type":"object","properties":{"x":{"$ref":"#/$defs/choice/anyOf/0"}},"$defs":{"choice":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer unescapes tilde and slash", `{"type":"object","properties":{"x":{"$ref":"#/$defs/a~0~1b"}},"$defs":{"a~/b":{"type":"integer"}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer selects a oneOf branch", `{"type":"object","properties":{"x":{"$ref":"#/$defs/choice/oneOf/0"}},"$defs":{"choice":{"oneOf":[{"type":"integer"},{"type":"boolean"}]}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer selects a 2020 prefix item", `{"type":"object","properties":{"x":{"$ref":"#/$defs/list/prefixItems/0"}},"$defs":{"list":{"prefixItems":[{"type":"integer"}]}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through a single items schema", `{"type":"object","properties":{"x":{"$ref":"#/$defs/list/items"}},"$defs":{"list":{"items":{"type":"integer"}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer selects a draft-07 tuple item", `{` + draft7 + `"type":"object","definitions":{"tuple":{"items":[{"type":"integer"}]}},"properties":{"x":{"$ref":"#/definitions/tuple/items/0"}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through additionalProperties", `{"type":"object","properties":{"x":{"$ref":"#/$defs/object/additionalProperties"}},"$defs":{"object":{"additionalProperties":{"type":"integer"}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through propertyNames", `{"type":"object","properties":{"x":{"$ref":"#/$defs/object/propertyNames"}},"$defs":{"object":{"propertyNames":{"pattern":"^a$"}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through not", `{"type":"object","properties":{"x":{"$ref":"#/$defs/negative/not"}},"$defs":{"negative":{"not":{"type":"integer"}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through then", `{"type":"object","properties":{"x":{"$ref":"#/$defs/conditional/then"}},"$defs":{"conditional":{"if":{"const":true},"then":{"type":"integer"}}}}`, `{"x":"bad"}`, "/x", true},
		{"contains failure is outside the closed class", `{"type":"object","properties":{"x":{"contains":{"type":"integer"}}}}`, `{"x":["bad"]}`, "", true},
		{"large exact integer satisfies numeric constraints", `{"type":"object","properties":{"x":{"type":"integer","minimum":1}}}`, `{"x":9223372036854775808}`, "", false},
		{"out-of-range exponent remains unlocalizable", `{"type":"object","properties":{"x":{"type":"number","minimum":1}}}`, `{"x":1e1000}`, "/x", true},
		{"reference pointer selects an allOf branch", `{"type":"object","properties":{"x":{"$ref":"#/$defs/choice/allOf/0"}},"$defs":{"choice":{"allOf":[{"type":"integer"}]}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through patternProperties", `{"type":"object","properties":{"x":{"$ref":"#/$defs/object/patternProperties/foo"}},"$defs":{"object":{"patternProperties":{"foo":{"type":"integer"}}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through dependentSchemas", `{"type":"object","properties":{"x":{"$ref":"#/$defs/object/dependentSchemas/trigger"}},"$defs":{"object":{"dependentSchemas":{"trigger":{"type":"object","required":["missing"]}}}}}`, `{"x":{}}`, "/x/missing", true},
		{"reference pointer descends through draft-07 additionalItems", `{` + draft7 + `"type":"object","definitions":{"tuple":{"items":[{"type":"string"}],"additionalItems":{"type":"boolean"}}},"properties":{"x":{"$ref":"#/definitions/tuple/additionalItems"}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through if", `{"type":"object","properties":{"x":{"$ref":"#/$defs/conditional/if"}},"$defs":{"conditional":{"if":{"type":"integer"},"then":{}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer descends through else", `{"type":"object","properties":{"x":{"$ref":"#/$defs/conditional/else"}},"$defs":{"conditional":{"if":{"type":"integer"},"else":{"type":"boolean"}}}}`, `{"x":"bad"}`, "/x", true},
		{"reference pointer rejects a leading-zero array index", `{"type":"object","properties":{"x":{"$ref":"#/$defs/choice/anyOf/01"}},"$defs":{"choice":{"anyOf":[{"type":"integer"},{"type":"boolean"}]}}}`, `{"x":"bad"}`, "", true},
		{"false property schema owns the complete value", `{"type":"object","properties":{"x":false}}`, `{"x":{"secret":1}}`, "/x", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			validationErr := catalog.ValidateSchema(tc.schema, tc.instance)
			if (validationErr != nil) != tc.wantInvalid {
				t.Fatalf("ValidateSchema error=%v, wantInvalid=%t", validationErr, tc.wantInvalid)
			}
			pointer, ok := catalog.FirstInvalidPropertyPath(tc.schema, tc.instance)
			if ok != (tc.wantPointer != "") || pointer != tc.wantPointer {
				t.Fatalf("FirstInvalidPropertyPath() = (%q, %t), want (%q, %t)", pointer, ok, tc.wantPointer, tc.wantPointer != "")
			}
			if ok && pointer == "" {
				t.Fatal("successful property path must be non-empty")
			}
		})
	}

	t.Run("reference expansion cycle is omitted", func(t *testing.T) {
		schema := `{"type":"object","properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"$ref":"#/$defs/b"},"b":{"$ref":"#/$defs/a"}}}`
		if pointer, ok := catalog.FirstInvalidPropertyPath(schema, `{"x":"bad"}`); ok || pointer != "" {
			t.Fatalf("cyclic reference returned (%q, %t), want omission", pointer, ok)
		}
	})
	var deepSchema strings.Builder
	deepSchema.WriteString(`{"type":"object","properties":{"x":{"$ref":"#/$defs/n0"}},"$defs":{`)
	for i := range 17 {
		fmt.Fprintf(&deepSchema, `"n%d":{"$ref":"#/$defs/n%d"},`, i, i+1)
	}
	deepSchema.WriteString(`"n17":{"type":"integer"}}}`)
	t.Run("reference expansion depth is bounded", func(t *testing.T) {
		instance := `{"x":"bad"}`
		if err := catalog.ValidateSchema(deepSchema.String(), instance); err == nil {
			t.Fatal("deep reference instance unexpectedly validated")
		}
		if pointer, ok := catalog.FirstInvalidPropertyPath(deepSchema.String(), instance); ok || pointer != "" {
			t.Fatalf("deep reference returned (%q, %t), want omission", pointer, ok)
		}
	})

	const hugeBoundSchema = `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","minLength":1.000000e9}]}},"required":["x"]}`
	const smallBoundSchema = `{"type":"object","properties":{"x":{"anyOf":[{"type":"string","minLength":1.000000e0}]}},"required":["x"]}`
	const instance = `{"x":0}`
	measure := func(schema string) testing.BenchmarkResult {
		return testing.Benchmark(func(b *testing.B) {
			for range b.N {
				if pointer, ok := catalog.FirstInvalidPropertyPath(schema, instance); !ok || pointer != "/x" {
					b.Fatalf("FirstInvalidPropertyPath() = (%q, %t), want (/x, true)", pointer, ok)
				}
			}
		})
	}
	t.Run("resource-safety bound ratio and deterministic result", func(t *testing.T) {
		for name, schema := range map[string]string{"huge": hugeBoundSchema, "small": smallBoundSchema} {
			if pointer, ok := catalog.FirstInvalidPropertyPath(schema, instance); !ok || pointer != "/x" {
				t.Fatalf("%s bound returned (%q, %t), want (/x, true)", name, pointer, ok)
			}
		}
		first, firstOK := catalog.FirstInvalidPropertyPath(hugeBoundSchema, instance)
		second, secondOK := catalog.FirstInvalidPropertyPath(hugeBoundSchema, instance)
		if first != second || firstOK != secondOK || first != "/x" || !firstOK {
			t.Fatalf("repeated calls differ: (%q, %t), (%q, %t)", first, firstOK, second, secondOK)
		}
		huge := measure(hugeBoundSchema).AllocedBytesPerOp()
		small := measure(smallBoundSchema).AllocedBytesPerOp()
		if small == 0 || huge > 4*small {
			t.Fatalf("allocated bytes per op huge=%d small=%d; huge-bound ratio exceeds the 4x ceiling", huge, small)
		}
		hugeAllocs := testing.AllocsPerRun(100, func() { catalog.FirstInvalidPropertyPath(hugeBoundSchema, instance) })
		smallAllocs := testing.AllocsPerRun(100, func() { catalog.FirstInvalidPropertyPath(smallBoundSchema, instance) })
		if hugeAllocs != smallAllocs {
			t.Fatalf("allocation-count smoke guard huge=%g small=%g", hugeAllocs, smallAllocs)
		}
	})

	t.Run("schema and instance inputs remain unchanged and values are not reported", func(t *testing.T) {
		schema := `{"type":"object","properties":{"secret":{"type":"integer"}}}`
		instanceJSON := `{"secret":"secret-value"}`
		schemaBefore, instanceBefore := []byte(schema), []byte(instanceJSON)
		pointer, ok := catalog.FirstInvalidPropertyPath(schema, instanceJSON)
		if !ok || pointer != "/secret" {
			t.Fatalf("FirstInvalidPropertyPath() = (%q, %t), want (/secret, true)", pointer, ok)
		}
		if !bytes.Equal(schemaBefore, []byte(schema)) || !bytes.Equal(instanceBefore, []byte(instanceJSON)) {
			t.Fatal("property-path derivation mutated its input bytes")
		}
		if strings.Contains(pointer, "secret-value") {
			t.Fatalf("property path echoed an instance value: %q", pointer)
		}
	})
}
