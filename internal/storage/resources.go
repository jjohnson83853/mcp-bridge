package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
)

// ResourceSchemaVersion is the only resources.json schema version. The
// snapshot is additive to snapshot.json: old binaries ignore the file
// entirely, so no snapshot.json migration is needed (spec §8).
const ResourceSchemaVersion = 1

// Resource is one durable row of a discovered upstream static resource. The
// raw URI is stored verbatim; its bridge URI is derived at validation time,
// so the row round-trips percent-encoded, Unicode, and multi-segment URIs
// without provenance text appended to any metadata field (spec R3).
type Resource struct {
	ServerID            string          `json:"server_id"`
	EndpointFingerprint string          `json:"endpoint_fingerprint"`
	RawURI              string          `json:"raw_uri"`
	Name                string          `json:"name"`
	Title               string          `json:"title,omitempty"`
	Description         string          `json:"description,omitempty"`
	MIMEType            string          `json:"mime_type,omitempty"`
	Size                int64           `json:"size,omitempty"`
	Icons               json.RawMessage `json:"icons,omitempty"`
	Annotations         json.RawMessage `json:"annotations,omitempty"`
}

// BridgeURI derives the resource's bridge URI (pure function of the row).
func (r Resource) BridgeURI() string {
	return core.BridgeResourceURI(r.ServerID, r.RawURI)
}

// ResourceSnapshot is the durable resources.json document.
type ResourceSnapshot struct {
	SchemaVersion int        `json:"schema_version"`
	Resources     []Resource `json:"resources"`
	Checksum      string     `json:"checksum"`
}

// ChecksumValue computes the canonical checksum: SHA-256 over the JSON
// encoding of the snapshot with its checksum cleared (mirrors PromptSnapshot).
func (r *ResourceSnapshot) ChecksumValue() (string, error) {
	canonical := *r
	canonical.Checksum = ""
	encoded, err := json.Marshal(&canonical)
	if err != nil {
		return "", fmt.Errorf("storage: resource canonical encoding failed: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// Validate enforces schema version 1, row identity rules, duplicate-free
// (server, raw URI) pairs and bridge URIs, valid optional JSON payloads, and
// the canonical sort by server id then bridge URI.
func (r *ResourceSnapshot) Validate() error {
	if r == nil || r.SchemaVersion != ResourceSchemaVersion {
		return fmt.Errorf("storage: unsupported resource schema version")
	}
	seenPairs := make(map[string]bool, len(r.Resources))
	seenURIs := make(map[string]bool, len(r.Resources))
	previous := ""
	for _, row := range r.Resources {
		if !serverIDPattern.MatchString(row.ServerID) || strings.TrimSpace(row.EndpointFingerprint) == "" {
			return fmt.Errorf("storage: invalid resource server identity")
		}
		if row.RawURI == "" || !utf8.ValidString(row.RawURI) || row.Name == "" {
			return fmt.Errorf("storage: invalid resource identity")
		}
		pair := row.ServerID + "\x00" + row.RawURI
		if seenPairs[pair] {
			return fmt.Errorf("storage: duplicate resource identity")
		}
		seenPairs[pair] = true
		uri := row.BridgeURI()
		if seenURIs[uri] {
			return fmt.Errorf("storage: duplicate resource bridge URI")
		}
		seenURIs[uri] = true
		if len(row.Icons) > 0 && !json.Valid(row.Icons) {
			return fmt.Errorf("storage: invalid resource icons")
		}
		if len(row.Annotations) > 0 && !json.Valid(row.Annotations) {
			return fmt.Errorf("storage: invalid resource annotations")
		}
		if previous != "" && uri < previous {
			return fmt.Errorf("storage: resource rows are not canonically ordered")
		}
		previous = uri
	}
	return nil
}

// SortResourceRows orders rows canonically by server id then bridge URI. It
// copies the slice; the input is never mutated.
func SortResourceRows(rows []Resource) []Resource {
	out := append([]Resource(nil), rows...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].ServerID != out[j].ServerID {
			return out[i].ServerID < out[j].ServerID
		}
		return out[i].BridgeURI() < out[j].BridgeURI()
	})
	return out
}
