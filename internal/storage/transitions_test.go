package storage_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// transitionsChecksum mirrors the store canonical checksum discipline.
func transitionsChecksum(entries []storage.TransitionEntry) string {
	sorted := append([]storage.TransitionEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Prev != sorted[j].Prev {
			return sorted[i].Prev < sorted[j].Prev
		}
		return sorted[i].Next < sorted[j].Next
	})
	canonical := storage.Transitions{SchemaVersion: 1, Entries: sorted}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func craftTransitionsFile(t *testing.T, directory string, entries []storage.TransitionEntry) []byte {
	t.Helper()
	doc := storage.Transitions{SchemaVersion: 1, Entries: entries, Checksum: transitionsChecksum(entries)}
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal transitions: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, storage.TransitionsFile), encoded, 0o600); err != nil {
		t.Fatalf("write transitions: %v", err)
	}
	return encoded
}

func openTransitionsStore(t *testing.T, directory string) *storage.Store {
	t.Helper()
	store, err := storage.Open(directory)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestTransitionsRecordAckedPersistsAcrossReopen(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	if err := store.LoadTransitions(); !errors.Is(err, storage.ErrNoSnapshot) {
		t.Fatalf("absent load err = %v; want ErrNoSnapshot (silent cold)", err)
	}
	if got := store.RecordTransition("alpha__a", "alpha__b"); got != storage.TransitionAcked {
		t.Fatalf("record A->B outcome = %v; want acked", got)
	}
	if got := store.RecordTransition("alpha__a", "alpha__b"); got != storage.TransitionAcked {
		t.Fatalf("record A->B#2 outcome = %v; want acked", got)
	}
	if got := store.RecordTransition("alpha__a", "alpha__c"); got != storage.TransitionAcked {
		t.Fatalf("record A->C outcome = %v; want acked", got)
	}
	if got := store.AckedTransitionsFor("alpha__a"); len(got) != 2 || got["alpha__b"] != 2 || got["alpha__c"] != 1 {
		t.Fatalf("acked A = %v; want {b:2 c:1}", got)
	}
	if _, err := os.Stat(filepath.Join(directory, "snapshot.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("transitions must not touch snapshot.json, stat err = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened := openTransitionsStore(t, directory)
	if err := reopened.LoadTransitions(); err != nil {
		t.Fatalf("reopen load: %v", err)
	}
	if got := reopened.AckedTransitionsFor("alpha__a"); len(got) != 2 || got["alpha__b"] != 2 {
		t.Fatalf("reopened acked A = %v; want persisted counts", got)
	}
}

func TestTransitionsSaturationAndPerPrevPrune(t *testing.T) {
	directory := t.TempDir()
	entries := []storage.TransitionEntry{{Prev: "p__saturated", Next: "n__x", Count: 100}}
	for i := 0; i < 32; i++ {
		entries = append(entries, storage.TransitionEntry{
			Prev: "p__a", Next: fmt.Sprintf("n__%02d", i), Count: 100 - i,
		})
	}
	craftTransitionsFile(t, directory, entries)
	store := openTransitionsStore(t, directory)
	if err := store.LoadTransitions(); err != nil {
		t.Fatalf("load seeded: %v", err)
	}
	// Saturation: a saturated pair never exceeds 100.
	if got := store.RecordTransition("p__saturated", "n__x"); got != storage.TransitionAcked {
		t.Fatalf("saturated record outcome = %v; want acked", got)
	}
	if got := store.AckedTransitionsFor("p__saturated")["n__x"]; got != 100 {
		t.Fatalf("saturated count = %d; want 100", got)
	}
	// Per-prev cap: a 33rd next evicts the lowest-count entry (the new one here).
	if got := store.RecordTransition("p__a", "n__new"); got != storage.TransitionAcked {
		t.Fatalf("33rd-next record outcome = %v; want acked", got)
	}
	acked := store.AckedTransitionsFor("p__a")
	if len(acked) != 32 {
		t.Fatalf("acked per-prev entries = %d; want 32", len(acked))
	}
	if _, present := acked["n__new"]; present {
		t.Fatalf("just-inserted lowest entry must be evictable; acked = %v", acked)
	}
	if acked["n__31"] != 69 {
		t.Fatalf("lowest seeded entry count = %d; want 69 retained", acked["n__31"])
	}
}

func TestTransitionsPrevCapPrune(t *testing.T) {
	directory := t.TempDir()
	entries := make([]storage.TransitionEntry, 0, 1024)
	for i := 0; i < 1024; i++ {
		entries = append(entries, storage.TransitionEntry{
			Prev: fmt.Sprintf("p__%04d", i), Next: "n__x", Count: 1,
		})
	}
	craftTransitionsFile(t, directory, entries)
	store := openTransitionsStore(t, directory)
	if err := store.LoadTransitions(); err != nil {
		t.Fatalf("load seeded: %v", err)
	}
	if got := store.RecordTransition("p__zzzz", "n__x"); got != storage.TransitionAcked {
		t.Fatalf("record outcome = %v; want acked", got)
	}
	if got := store.TransitionEntryCount(); got != 1024 {
		t.Fatalf("entry count after prune = %d; want 1024", got)
	}
	// Equal counts evict by (prev,next) ascending: p__0000 goes, p__zzzz stays.
	if got := store.AckedTransitionsFor("p__0000"); len(got) != 0 {
		t.Fatalf("p__0000 must be evicted first; got %v", got)
	}
	if got := store.AckedTransitionsFor("p__zzzz")["n__x"]; got != 1 {
		t.Fatalf("just-inserted prev count = %d; want 1", got)
	}
}

func TestTransitionsByteCapEnforcedOnRecord(t *testing.T) {
	directory := t.TempDir()
	entries := make([]storage.TransitionEntry, 0, 3201)
	// 100 prevs x 32 nexts, all count 1, plus one giant next on the last prev
	// (sorted last so deterministic tie eviction removes small keys first).
	for p := 0; p < 100; p++ {
		for n := 0; n < 32; n++ {
			entries = append(entries, storage.TransitionEntry{
				Prev: fmt.Sprintf("p%03d", p), Next: fmt.Sprintf("n%02d", n), Count: 1,
			})
		}
	}
	base := craftTransitionsFile(t, directory, entries)
	padName := "z" + strings.Repeat("q", 8388608-len(base)-4096)
	entries = append(entries, storage.TransitionEntry{Prev: "pzzz", Next: padName, Count: 1})
	encoded := craftTransitionsFile(t, directory, entries)
	if len(encoded) > 8388608 {
		t.Fatalf("seeded file = %d bytes; want <= 8388608 for a valid load", len(encoded))
	}
	store := openTransitionsStore(t, directory)
	if err := store.LoadTransitions(); err != nil {
		t.Fatalf("load seeded: %v", err)
	}
	if got := store.RecordTransition("p000", "nnew"); got != storage.TransitionAcked {
		t.Fatalf("record outcome = %v; want acked", got)
	}
	info, err := os.Stat(filepath.Join(directory, storage.TransitionsFile))
	if err != nil {
		t.Fatalf("stat transitions: %v", err)
	}
	if info.Size() > 8388608 {
		t.Fatalf("serialized file = %d bytes; want <= 8388608", info.Size())
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened := openTransitionsStore(t, directory)
	if err := reopened.LoadTransitions(); err != nil {
		t.Fatalf("pruned set must reopen: %v", err)
	}
	if got := reopened.AckedTransitionsFor("pzzz")[padName]; got != 1 {
		t.Fatalf("giant entry must survive deterministic prune; count = %d", got)
	}
}

func TestTransitionsLoadDistinctions(t *testing.T) {
	t.Run("corrupt is unusable", func(t *testing.T) {
		directory := t.TempDir()
		if err := os.WriteFile(filepath.Join(directory, storage.TransitionsFile), []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		store := openTransitionsStore(t, directory)
		if err := store.LoadTransitions(); !errors.Is(err, storage.ErrTransitionsUnusable) {
			t.Fatalf("corrupt load err = %v; want ErrTransitionsUnusable", err)
		}
	})
	t.Run("bad checksum is unusable", func(t *testing.T) {
		directory := t.TempDir()
		craftTransitionsFile(t, directory, []storage.TransitionEntry{{Prev: "a", Next: "b", Count: 1}})
		path := filepath.Join(directory, storage.TransitionsFile)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc storage.Transitions
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		doc.Checksum = strings.Repeat("0", 64)
		encoded, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		store := openTransitionsStore(t, directory)
		if err := store.LoadTransitions(); !errors.Is(err, storage.ErrTransitionsUnusable) {
			t.Fatalf("bad-checksum load err = %v; want ErrTransitionsUnusable", err)
		}
	})
	t.Run("oversized is unusable", func(t *testing.T) {
		directory := t.TempDir()
		junk := append([]byte(`{"schema_version":1,"entries":[],"checksum":"`), bytes_()...)
		if err := os.WriteFile(filepath.Join(directory, storage.TransitionsFile), junk, 0o600); err != nil {
			t.Fatal(err)
		}
		store := openTransitionsStore(t, directory)
		if err := store.LoadTransitions(); !errors.Is(err, storage.ErrTransitionsUnusable) {
			t.Fatalf("oversized load err = %v; want ErrTransitionsUnusable", err)
		}
	})
	t.Run("directory in place of file is a read failure", func(t *testing.T) {
		directory := t.TempDir()
		if err := os.Mkdir(filepath.Join(directory, storage.TransitionsFile), 0o700); err != nil {
			t.Fatal(err)
		}
		store := openTransitionsStore(t, directory)
		err := store.LoadTransitions()
		if err == nil || errors.Is(err, storage.ErrNoSnapshot) || errors.Is(err, storage.ErrTransitionsUnusable) {
			t.Fatalf("read-failure load err = %v; want a plain read error", err)
		}
	})
	t.Run("self entry in file is unusable", func(t *testing.T) {
		directory := t.TempDir()
		craftTransitionsFile(t, directory, []storage.TransitionEntry{{Prev: "a", Next: "a", Count: 1}})
		store := openTransitionsStore(t, directory)
		if err := store.LoadTransitions(); !errors.Is(err, storage.ErrTransitionsUnusable) {
			t.Fatalf("self-entry load err = %v; want ErrTransitionsUnusable", err)
		}
	})
}

func bytes_() []byte {
	return []byte(strings.Repeat("x", 8388608) + `"}`)
}

func TestTransitionsPreRenameFailureRollsBack(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	if got := store.RecordTransition("a", "b"); got != storage.TransitionAcked {
		t.Fatalf("setup record outcome = %v; want acked", got)
	}
	// Removing the state directory makes the temp write fail before rename.
	if err := os.RemoveAll(directory); err != nil {
		t.Fatal(err)
	}
	if got := store.RecordTransition("b", "c"); got != storage.TransitionRolledBack {
		t.Fatalf("pre-rename failure outcome = %v; want rolled back", got)
	}
	if got := store.AckedTransitionsFor("b"); len(got) != 0 {
		t.Fatalf("rolled-back increment must not be acked; got %v", got)
	}
	if got := store.AckedTransitionsFor("a")["b"]; got != 1 {
		t.Fatalf("prior acked count = %d; want 1", got)
	}
	if got := store.UncertainTransitionCount(); got != 0 {
		t.Fatalf("pre-rename failure must retain nothing uncertain; got %d", got)
	}
}

func failingDirSync(string) error { return errors.New("injected directory sync failure") }

func TestTransitionsPostRenameUncertainSuppressedThenReconciles(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	store.SetDirectorySyncHookForTest(failingDirSync)
	if got := store.RecordTransition("a", "b"); got != storage.TransitionUncertain {
		t.Fatalf("post-rename sync failure outcome = %v; want uncertain", got)
	}
	// DC-54: acked snapshot unchanged, so no search can see a boost from it.
	if got := store.AckedTransitionsFor("a"); len(got) != 0 {
		t.Fatalf("uncertain increment leaked into acked snapshot: %v", got)
	}
	if got := store.UncertainTransitionCount(); got != 1 {
		t.Fatalf("uncertain count = %d; want 1 retained candidate", got)
	}
	// The rename already happened: the file on disk proves persisted.
	store.SetDirectorySyncHookForTest(nil)
	if err := store.ReconcileTransitions(); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := store.AckedTransitionsFor("a")["b"]; got != 1 {
		t.Fatalf("reconciled acked count = %d; want 1 (disk proved persisted)", got)
	}
	if got := store.UncertainTransitionCount(); got != 0 {
		t.Fatalf("uncertain count after reconcile = %d; want 0", got)
	}
}

func TestTransitionsUncertainAbsentOnReconcileIsDiscarded(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	store.SetDirectorySyncHookForTest(failingDirSync)
	if got := store.RecordTransition("a", "b"); got != storage.TransitionUncertain {
		t.Fatalf("outcome = %v; want uncertain", got)
	}
	if err := os.Remove(filepath.Join(directory, storage.TransitionsFile)); err != nil {
		t.Fatal(err)
	}
	store.SetDirectorySyncHookForTest(nil)
	if err := store.ReconcileTransitions(); err != nil {
		t.Fatalf("reconcile absent: %v", err)
	}
	if got := store.AckedTransitionsFor("a"); len(got) != 0 {
		t.Fatalf("absent-on-disk uncertain increment must be discarded; got %v", got)
	}
}

func TestTransitionsNextFullAckReconcilesUncertainFirst(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	store.SetDirectorySyncHookForTest(failingDirSync)
	if got := store.RecordTransition("a", "b"); got != storage.TransitionUncertain {
		t.Fatalf("outcome = %v; want uncertain", got)
	}
	store.SetDirectorySyncHookForTest(nil)
	if got := store.RecordTransition("b", "c"); got != storage.TransitionAcked {
		t.Fatalf("next record outcome = %v; want acked", got)
	}
	if got := store.AckedTransitionsFor("a")["b"]; got != 1 {
		t.Fatalf("reconciled base A->B = %d; want 1", got)
	}
	if got := store.AckedTransitionsFor("b")["c"]; got != 1 {
		t.Fatalf("new increment B->C = %d; want 1", got)
	}
}

func TestTransitionsSelfRecordStoresNothing(t *testing.T) {
	directory := t.TempDir()
	store := openTransitionsStore(t, directory)
	_ = store.RecordTransition("a", "a")
	if got := store.AckedTransitionsFor("a"); len(got) != 0 {
		t.Fatalf("self transition stored: %v", got)
	}
	if got := store.UncertainTransitionCount(); got != 0 {
		t.Fatalf("self transition uncertain: %d", got)
	}
}
