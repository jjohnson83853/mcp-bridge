package core

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestBridgeResourceURIInjectiveAndRoundTrip(t *testing.T) {
	// AC1/R1: two servers exposing the same raw URI stay distinct.
	first := BridgeResourceURI("alpha", "file:///README.md")
	second := BridgeResourceURI("beta", "file:///README.md")
	if first == second {
		t.Fatalf("distinct servers must not collide: %q", first)
	}
	for _, tc := range []struct {
		serverID, rawURI string
	}{
		{"alpha", "file:///README.md"},
		{"alpha", "file:///a%20space.txt"},
		{"alpha", "file:///ünïcode/名前.md"},
		{"alpha", "db://host/db/schema/table/row"},
		{"alpha", "https://example.test/path?query=1&x=2#frag"},
		{"a1", "x"},
	} {
		uri := BridgeResourceURI(tc.serverID, tc.rawURI)
		want := fmt.Sprintf("mcp-bridge://resource/%s/%s", tc.serverID, base64.RawURLEncoding.EncodeToString([]byte(tc.rawURI)))
		if uri != want {
			t.Fatalf("unexpected URI shape %q, want %q", uri, want)
		}
		serverID, rawURI, ok := ParseBridgeResourceURI(uri)
		if !ok {
			t.Fatalf("ParseBridgeResourceURI(%q) not ok", uri)
		}
		if serverID != tc.serverID || rawURI != tc.rawURI {
			t.Fatalf("round trip mismatch: got (%q,%q) want (%q,%q)", serverID, rawURI, tc.serverID, tc.rawURI)
		}
	}
}

func TestParseBridgeResourceURIMalformed(t *testing.T) {
	valid := BridgeResourceURI("alpha", "file:///x")
	// Repeated generation/restart stability: identical inputs give identical URIs.
	if again := BridgeResourceURI("alpha", "file:///x"); again != valid {
		t.Fatalf("bridge URI is not a pure function: %q vs %q", again, valid)
	}
	for _, uri := range []string{
		"",
		"file:///README.md",
		"mcp-bridge://resource/",
		"mcp-bridge://resource/alpha",
		"mcp-bridge://resource/alpha/",
		"mcp-bridge://resource//aGVsbG8",
		"mcp-bridge://resource/Alpha/aGVsbG8",
		"mcp-bridge://resource/al_pha/aGVsbG8",
		"mcp-bridge://resource/alpha/aGVsbG8=", // padded payload is not RawURLEncoding
		"mcp-bridge://resource/alpha/!!!!",
		"mcp-bridge://resource/alpha/aGVsb", // invalid base64 length
		"mcp-bridge://resource/alpha/" + base64.RawURLEncoding.EncodeToString([]byte("\xff\xfe")),
	} {
		if _, _, ok := ParseBridgeResourceURI(uri); ok {
			t.Fatalf("malformed URI %q decoded ok", uri)
		}
	}
}

func TestBridgeResourceURISegmentSplitUnambiguous(t *testing.T) {
	// A raw URI containing slashes and a server id containing dashes still
	// decode via the first-slash split because neither grammar permits '/'.
	raw := "db://host/db/schema/table/row"
	uri := BridgeResourceURI("srv-a", raw)
	if got := strings.Split(strings.TrimPrefix(uri, BridgeResourceURIPrefix), "/"); len(got) != 2 {
		t.Fatalf("expected two segments, got %d in %q", len(got), uri)
	}
}
