package service

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestInvocationIdentityKeyDomains(t *testing.T) {
	t.Run("canonical arguments", func(t *testing.T) {
		tests := []struct {
			name     string
			inputs   []json.RawMessage
			wantJSON string
		}{
			{
				name:     "empty object whitespace",
					inputs:   []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{ }`)},
				wantJSON: `{}`,
			},
			{
				name: "object key order and whitespace",
				inputs: []json.RawMessage{
					json.RawMessage(`{"a":1,"b":2}`),
					json.RawMessage(` { "b" : 2 , "a" : 1 } `),
				},
				wantJSON: `{"a":1,"b":2}`,
			},
			{
				name:     "large integer fidelity",
				inputs:   []json.RawMessage{json.RawMessage(`9007199254740993`)},
				wantJSON: `9007199254740993`,
			},
			{
				name:     "invalid input falls back exactly",
				inputs:   []json.RawMessage{json.RawMessage(` {not-json} `)},
				wantJSON: ` {not-json} `,
			},
			{
				name:     "empty input defaults to object",
				inputs:   []json.RawMessage{nil, {}},
				wantJSON: `{}`,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var firstKey string
				for index, raw := range tt.inputs {
					got := canonicalArgumentBytes(raw)
					if !bytes.Equal(got, []byte(tt.wantJSON)) {
						t.Fatalf("canonicalArgumentBytes(%q) = %q, want %q", raw, got, tt.wantJSON)
					}

					identity := newTestInvocationIdentity(raw)
					key := identity.key()
					if index == 0 {
						firstKey = key
					} else if key != firstKey {
						t.Fatalf("equivalent arguments produced different keys: %q != %q", key, firstKey)
					}
				}
			})
		}
	})

	t.Run("identity domains", func(t *testing.T) {
		base := newTestInvocationIdentity(json.RawMessage(`{"a":1}`))
		baseKey := base.key()

		if got := newTestInvocationIdentity(json.RawMessage(`{"a":1}`)).key(); got != baseKey {
			t.Fatalf("identical components produced different keys: %q != %q", got, baseKey)
		}

		tests := []struct {
			name   string
			change func(*resultInvocationIdentity)
		}{
			{name: "serverID", change: func(i *resultInvocationIdentity) { i.serverID = "other-server" }},
			{name: "toolName", change: func(i *resultInvocationIdentity) { i.toolName = "other-tool" }},
			{name: "catalogRevision", change: func(i *resultInvocationIdentity) { i.catalogRevision = "other-revision" }},
			{name: "arguments", change: func(i *resultInvocationIdentity) { i.arguments = []byte(`{"a":2}`) }},
			{name: "result", change: func(i *resultInvocationIdentity) { i.result = []byte("different-result") }},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				identity := newTestInvocationIdentity(json.RawMessage(`{"a":1}`))
				tt.change(identity)
				if got := identity.key(); got == baseKey {
					t.Fatalf("changing %s did not change the key %q", tt.name, got)
				}
			})
		}
	})

	t.Run("AD1 revision precedes arguments", func(t *testing.T) {
		identity := &resultInvocationIdentity{
			serverID:        "srv",
			toolName:        "tool",
			catalogRevision: "r1",
			arguments:       []byte(`{}`),
			result:          []byte("ok"),
		}
		const wantKey = "a78a92a60897758028ed59a90acd3c41a49a564870ce021f4c09e4e280dad632"
		if got := identity.key(); got != wantKey {
			t.Fatalf("key() = %q, want AD1 digest %q", got, wantKey)
		}

		swapped := &resultInvocationIdentity{
			serverID:        identity.serverID,
			toolName:        identity.toolName,
			catalogRevision: `{}`,
			arguments:       []byte(`"r1"`),
			result:          []byte("ok"),
		}
		if got := swapped.key(); got == wantKey {
			t.Fatalf("swapping catalog revision and arguments preserved key %q", got)
		}
	})
}

func TestInvocationIdentityKeyMemoized(t *testing.T) {
	identity := &resultInvocationIdentity{
		serverID:        "server",
		toolName:        "tool",
		catalogRevision: "revision",
		arguments:       []byte(`{}`),
		result:          []byte("before"),
	}

	firstKey := identity.key()
	if got := identity.key(); got != firstKey {
		t.Fatalf("repeated key() changed digest: got %q, want %q", got, firstKey)
	}

	identity.result[0] = 'a'
	if got := identity.key(); got != firstKey {
		t.Fatalf("key() after in-place mutation = %q, want memoized %q", got, firstKey)
	}

	fresh := &resultInvocationIdentity{
		serverID:        identity.serverID,
		toolName:        identity.toolName,
		catalogRevision: identity.catalogRevision,
		arguments:       append([]byte(nil), identity.arguments...),
		result:          append([]byte(nil), identity.result...),
	}
	if freshKey := fresh.key(); freshKey == firstKey {
		t.Fatalf("fresh identity over mutated bytes retained old digest %q", freshKey)
	}
}

func newTestInvocationIdentity(arguments json.RawMessage) *resultInvocationIdentity {
	return &resultInvocationIdentity{
		serverID:        "server",
		toolName:        "tool",
		catalogRevision: "revision",
		arguments:       canonicalArgumentBytes(arguments),
		result:          []byte("result"),
	}
}
