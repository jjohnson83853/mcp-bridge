package core

import (
	"encoding/base64"
	"regexp"
	"strings"
	"unicode/utf8"
)

// BridgeResourceURIPrefix is the scheme/host of every bridge-published
// resource URI. The base64url alphabet never contains '/', and the validated
// server-id grammar never contains '/', so the two-segment split is
// unambiguous and the mapping (serverID, rawURI) -> URI is injective.
const BridgeResourceURIPrefix = "mcp-bridge://resource/"

// bridgeResourceServerIDPattern mirrors catalog.ServerIDPattern (the
// server-id grammar is a spec-level constant shared across the bridge; it is
// restated here because core cannot import catalog without breaking the
// catalog package's own tests).
var bridgeResourceServerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// BridgeResourceURI is a pure function of (serverID, rawURI): the stable,
// lossless bridge resource URI
// mcp-bridge://resource/<serverID>/<base64.RawURLEncoding(UTF-8 rawURI)>.
// It round-trips percent-encoded, Unicode, multi-segment, and
// query/fragment-bearing raw URIs unchanged.
func BridgeResourceURI(serverID, rawURI string) string {
	return BridgeResourceURIPrefix + serverID + "/" + base64.RawURLEncoding.EncodeToString([]byte(rawURI))
}

// ParseBridgeResourceURI decodes one bridge resource URI into its owning
// server id and the exact raw upstream URI it was built from. It validates
// the exact prefix, the server id against the catalog grammar, a strict
// unpadded base64url payload, and a non-empty valid-UTF-8 raw URI. Anything
// else decodes as not ok.
func ParseBridgeResourceURI(uri string) (serverID, rawURI string, ok bool) {
	rest, found := strings.CutPrefix(uri, BridgeResourceURIPrefix)
	if !found {
		return "", "", false
	}
	id, encoded, found := strings.Cut(rest, "/")
	if !found || id == "" || encoded == "" {
		return "", "", false
	}
	if !bridgeResourceServerIDPattern.MatchString(id) {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", false
	}
	rawURI = string(raw)
	if rawURI == "" || !utf8.ValidString(rawURI) {
		return "", "", false
	}
	return id, rawURI, true
}
