package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resourceRow(serverID, rawURI string) Resource {
	return Resource{
		ServerID:            serverID,
		EndpointFingerprint: "aa",
		RawURI:              rawURI,
		Name:                "row-" + serverID,
	}
}

func validResourceSnapshot(rows ...Resource) *ResourceSnapshot {
	return &ResourceSnapshot{SchemaVersion: ResourceSchemaVersion, Resources: SortResourceRows(rows)}
}

// AC3: metadata incl. icons and annotations survives a save/load round trip
// unchanged; the bridge URI stays a pure function of (serverID, rawURI).
func TestResourceSnapshotRoundTrip(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	icons, _ := json.Marshal([]map[string]any{{"src": "https://x/icon.png", "sizes": []string{"48x48"}}})
	annotations, _ := json.Marshal(map[string]any{"audience": []string{"user"}, "priority": 0.5})
	row := Resource{
		ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "file:///ünïcode/a%20b.md",
		Name: "readme", Title: "Read me", Description: "d", MIMEType: "text/markdown",
		Size: 42, Icons: icons, Annotations: annotations,
	}
	snapshot := validResourceSnapshot(row, resourceRow("beta", "db://host/db/t"))
	bridge := row.BridgeURI()
	if bridge == resourceRow("beta", "db://host/db/t").BridgeURI() {
		t.Fatal("bridge URIs must differ across servers")
	}
	if err := store.SaveResources(snapshot); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := store.LoadResources()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Resources) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(loaded.Resources))
	}
	got := loaded.Resources[0]
	if got.ServerID != "alpha" || got.RawURI != row.RawURI || got.Name != row.Name ||
		got.Title != row.Title || got.Description != row.Description || got.MIMEType != row.MIMEType ||
		got.Size != row.Size || got.EndpointFingerprint != row.EndpointFingerprint {
		t.Fatalf("metadata round trip mismatch: %+v", got)
	}
	if string(got.Icons) != string(icons) || string(got.Annotations) != string(annotations) {
		t.Fatalf("icons/annotations round trip mismatch: %s %s", got.Icons, got.Annotations)
	}
	if got.BridgeURI() != bridge {
		t.Fatalf("bridge URI changed across persistence: %q vs %q", got.BridgeURI(), bridge)
	}
}

func TestResourceSnapshotValidation(t *testing.T) {
	t.Run("rejects malformed rows", func(t *testing.T) {
		for _, rows := range [][]Resource{
			{Resource{ServerID: "Alpha", EndpointFingerprint: "aa", RawURI: "u", Name: "n"}},
			{Resource{ServerID: "alpha", EndpointFingerprint: "", RawURI: "u", Name: "n"}},
			{Resource{ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "", Name: "n"}},
			{Resource{ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "\xff", Name: "n"}},
			{Resource{ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "u", Name: ""}},
			{resourceRow("alpha", "u"), resourceRow("alpha", "u")},
			{Resource{ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "u", Name: "n", Icons: json.RawMessage("{")}},
			{Resource{ServerID: "alpha", EndpointFingerprint: "aa", RawURI: "u", Name: "n", Annotations: json.RawMessage("[")}},
		} {
			if err := validResourceSnapshot(rows...).Validate(); err == nil {
				t.Fatalf("expected rejection for %+v", rows)
			}
		}
	})
	t.Run("rejects non-v1", func(t *testing.T) {
		if err := (&ResourceSnapshot{SchemaVersion: 2}).Validate(); err == nil {
			t.Fatal("expected schema version rejection")
		}
	})
	t.Run("rejects non-canonical order", func(t *testing.T) {
		rows := []Resource{resourceRow("beta", "u"), resourceRow("alpha", "u")}
		if err := (&ResourceSnapshot{SchemaVersion: 1, Resources: rows}).Validate(); err == nil {
			t.Fatal("expected canonical order rejection")
		}
	})
}

// R6/spec §8: an untrusted (corrupt) resources.json is never overwritten and
// a missing file is a cold start.
func TestResourceSnapshotLoadTrust(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := store.LoadResources(); err != ErrNoSnapshot {
		t.Fatalf("missing file must be ErrNoSnapshot, got %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ResourceSnapshotFile), []byte("{"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	store2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer store2.Close()
	if _, err := store2.LoadResources(); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("corrupt snapshot must fail, got %v", err)
	}
	if err := store2.SaveResources(validResourceSnapshot(resourceRow("alpha", "u"))); err == nil {
		t.Fatal("must refuse to overwrite an untrusted resource snapshot")
	}
}
