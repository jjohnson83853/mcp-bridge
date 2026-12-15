package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Durable co-occurrence transition bounds (spec-DC-3): every cap is enforced
// in prune/load, never by caller discipline.
const (
	TransitionsFile         = "transitions.json"
	TransitionSchemaVersion = 1
	MaxTransitionCount      = 100
	MaxTransitionsPerPrev   = 32
	MaxTransitionPrevs      = 1024
	MaxTransitionsBytes     = 8 << 20 // 8388608
)

// ErrTransitionsUnusable marks a transitions file that exists but fails
// validation (corrupt, bad checksum, over caps, or over the byte cap). The
// bridge degrades to a cold store with failure=unusable_file; a plain read
// error is reported without this sentinel (failure=read), and an absent file
// is ErrNoSnapshot (silent cold).
var ErrTransitionsUnusable = errors.New("storage: transitions file is unusable")

// errUncertainPublish wraps a directory-sync failure that happens AFTER the
// atomic rename: the new file may already be visible, so the outcome is an
// uncertain commit, never a rollback (DC-40).
var errUncertainPublish = errors.New("storage: publish outcome uncertain after rename")

// TransitionEntry is one bounded prev -> next co-occurrence count, keyed by
// canonical public tool names.
type TransitionEntry struct {
	Prev  string `json:"prev"`
	Next  string `json:"next"`
	Count int    `json:"count"`
}

// Transitions is the on-disk schema-1 document. It lives in its own file,
// independent of the session-free catalog snapshot.
type Transitions struct {
	SchemaVersion int               `json:"schema_version"`
	Entries       []TransitionEntry `json:"entries"`
	Checksum      string            `json:"checksum"`
}

func (t *Transitions) checksumValue() (string, error) {
	canonical := *t
	canonical.Entries = sortedTransitionEntries(t.Entries)
	canonical.Checksum = ""
	encoded, err := json.Marshal(&canonical)
	if err != nil {
		return "", fmt.Errorf("storage: transitions canonical encoding failed: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func sortedTransitionEntries(entries []TransitionEntry) []TransitionEntry {
	sorted := append([]TransitionEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Prev != sorted[j].Prev {
			return sorted[i].Prev < sorted[j].Prev
		}
		return sorted[i].Next < sorted[j].Next
	})
	return sorted
}

// validate checks the loaded bounds: schema, identity, caps, saturation.
func (t *Transitions) validate() error {
	if t == nil || t.SchemaVersion != TransitionSchemaVersion {
		return errors.New("unsupported transitions schema version")
	}
	prevs := make(map[string]int, len(t.Entries))
	for _, entry := range t.Entries {
		if entry.Prev == "" || entry.Next == "" || entry.Prev == entry.Next {
			return errors.New("invalid transition identity")
		}
		if entry.Count < 1 || entry.Count > MaxTransitionCount {
			return errors.New("transition count out of bounds")
		}
		if prevs[entry.Prev] >= MaxTransitionsPerPrev {
			return errors.New("too many nexts for one prev")
		}
		prevs[entry.Prev]++
	}
	if len(prevs) > MaxTransitionPrevs {
		return errors.New("too many prev keys")
	}
	seen := make(map[TransitionEntry]struct{}, len(t.Entries))
	for _, entry := range t.Entries {
		key := TransitionEntry{Prev: entry.Prev, Next: entry.Next}
		if _, dup := seen[key]; dup {
			return errors.New("duplicate transition entry")
		}
		seen[key] = struct{}{}
	}
	return nil
}

func decodeTransitions(raw []byte) (*Transitions, error) {
	if len(raw) > MaxTransitionsBytes {
		return nil, fmt.Errorf("%w: file exceeds byte cap", ErrTransitionsUnusable)
	}
	transitions := &Transitions{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(transitions); err != nil {
		return nil, fmt.Errorf("%w: decode: %v", ErrTransitionsUnusable, err)
	}
	if err := decoder.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data", ErrTransitionsUnusable)
	}
	if err := transitions.validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTransitionsUnusable, err)
	}
	checksum, err := transitions.checksumValue()
	if err != nil || transitions.Checksum != checksum {
		return nil, fmt.Errorf("%w: checksum mismatch", ErrTransitionsUnusable)
	}
	return transitions, nil
}

func transitionsToMap(entries []TransitionEntry) map[string]map[string]int {
	counts := make(map[string]map[string]int)
	for _, entry := range entries {
		if counts[entry.Prev] == nil {
			counts[entry.Prev] = make(map[string]int)
		}
		counts[entry.Prev][entry.Next] = entry.Count
	}
	return counts
}

func mapToTransitions(counts map[string]map[string]int) []TransitionEntry {
	entries := make([]TransitionEntry, 0)
	for prev, nexts := range counts {
		for next, count := range nexts {
			entries = append(entries, TransitionEntry{Prev: prev, Next: next, Count: count})
		}
	}
	return sortedTransitionEntries(entries)
}

func cloneTransitionCounts(counts map[string]map[string]int) map[string]map[string]int {
	clone := make(map[string]map[string]int, len(counts))
	for prev, nexts := range counts {
		copied := make(map[string]int, len(nexts))
		for next, count := range nexts {
			copied[next] = count
		}
		clone[prev] = copied
	}
	return clone
}

func encodeTransitions(counts map[string]map[string]int) ([]byte, error) {
	doc := Transitions{SchemaVersion: TransitionSchemaVersion, Entries: mapToTransitions(counts)}
	if doc.Entries == nil {
		doc.Entries = []TransitionEntry{}
	}
	checksum, err := doc.checksumValue()
	if err != nil {
		return nil, err
	}
	doc.Checksum = checksum
	encoded, err := json.Marshal(&doc)
	if err != nil {
		return nil, fmt.Errorf("storage: encode transitions: %w", err)
	}
	return encoded, nil
}

// evictionLess orders eviction candidates: lowest count first, ties by
// (prev, next) ascending byte order (DC-3).
func transitionEvictionLess(a, b TransitionEntry) bool {
	if a.Count != b.Count {
		return a.Count < b.Count
	}
	if a.Prev != b.Prev {
		return a.Prev < b.Prev
	}
	return a.Next < b.Next
}

func lowestTransitionEntry(counts map[string]map[string]int, onlyPrev string) (TransitionEntry, bool) {
	var lowest TransitionEntry
	found := false
	for prev, nexts := range counts {
		if onlyPrev != "" && prev != onlyPrev {
			continue
		}
		for next, count := range nexts {
			candidate := TransitionEntry{Prev: prev, Next: next, Count: count}
			if !found || transitionEvictionLess(candidate, lowest) {
				lowest = candidate
				found = true
			}
		}
	}
	return lowest, found
}

func evictTransitionEntry(counts map[string]map[string]int, entry TransitionEntry) {
	delete(counts[entry.Prev], entry.Next)
	if len(counts[entry.Prev]) == 0 {
		delete(counts, entry.Prev)
	}
}

// pruneTransitions sanitizes counts in place and evicts deterministically
// until the per-prev cap, the prev cap, and the serialized byte cap all hold.
// The just-inserted entry is evictable by the same rule.
func pruneTransitions(counts map[string]map[string]int) {
	for prev, nexts := range counts {
		for next, count := range nexts {
			switch {
			case prev == next || count <= 0:
				delete(nexts, next)
			case count > MaxTransitionCount:
				nexts[next] = MaxTransitionCount
			}
		}
		if len(nexts) == 0 {
			delete(counts, prev)
		}
	}
	for {
		overPrev := ""
		for prev, nexts := range counts {
			if len(nexts) > MaxTransitionsPerPrev && (overPrev == "" || prev < overPrev) {
				overPrev = prev
			}
		}
		if overPrev == "" {
			break
		}
		entry, _ := lowestTransitionEntry(counts, overPrev)
		evictTransitionEntry(counts, entry)
	}
	for len(counts) > MaxTransitionPrevs {
		entry, _ := lowestTransitionEntry(counts, "")
		evictTransitionEntry(counts, entry)
	}
	// Byte cap: evict in batches sized from the measured overflow so the
	// re-marshal loop stays proportional to the number of rounds, while the
	// final authority is always an exact encoded-length check.
	for {
		encoded, err := encodeTransitions(counts)
		if err != nil || len(encoded) <= MaxTransitionsBytes {
			return
		}
		entries := mapToTransitions(counts)
		if len(entries) == 0 {
			return
		}
		batch := (len(encoded)-MaxTransitionsBytes)*len(entries)/len(encoded) + 1
		if batch < 1 {
			batch = 1
		}
		if batch > len(entries) {
			batch = len(entries)
		}
		for i := 0; i < batch; i++ {
			entry, ok := lowestTransitionEntry(counts, "")
			if !ok {
				return
			}
			evictTransitionEntry(counts, entry)
		}
	}
}

// TransitionOutcome reports how a recorded increment settled. Only
// TransitionAcked increments are visible to search (DC-54).
type TransitionOutcome int

const (
	// TransitionAcked: durable acknowledgement completed; the increment is
	// part of the search-visible acked snapshot.
	TransitionAcked TransitionOutcome = iota
	// TransitionRolledBack: the write failed before the atomic rename; the
	// increment was discarded and retained nowhere.
	TransitionRolledBack
	// TransitionUncertain: the rename happened but the directory sync failed.
	// The candidate increment is held uncertain (never rolled back, never
	// search-visible) until a reload/reconcile proves the disk state.
	TransitionUncertain
)

func (o TransitionOutcome) String() string {
	switch o {
	case TransitionAcked:
		return "acked"
	case TransitionRolledBack:
		return "rolled_back"
	case TransitionUncertain:
		return "uncertain"
	default:
		return "unknown"
	}
}

// TransitionsPath is the published transitions file path.
func (s *Store) TransitionsPath() string { return filepath.Join(s.directory, TransitionsFile) }

// loadTransitionsLocked reloads the on-disk file as the acked snapshot and
// clears the uncertain set. Absent and unusable files both settle as a cold
// (empty) acked snapshot; a read error leaves prior state untouched so an
// uncertain candidate is retained for a later reconciliation.
func (s *Store) loadTransitionsLocked() error {
	info, statErr := os.Stat(s.TransitionsPath())
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("storage: read transitions: %w", statErr)
	}
	if statErr == nil && info.Size() > MaxTransitionsBytes {
		s.ackedTransitions = map[string]map[string]int{}
		s.uncertainTransitions = map[string]map[string]int{}
		s.transitionsLoaded = true
		return fmt.Errorf("%w: file exceeds byte cap", ErrTransitionsUnusable)
	}
	raw, err := os.ReadFile(s.TransitionsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.ackedTransitions = map[string]map[string]int{}
			s.uncertainTransitions = map[string]map[string]int{}
			s.transitionsLoaded = true
			return ErrNoSnapshot
		}
		return fmt.Errorf("storage: read transitions: %w", err)
	}
	transitions, err := decodeTransitions(raw)
	if err != nil {
		s.ackedTransitions = map[string]map[string]int{}
		s.uncertainTransitions = map[string]map[string]int{}
		s.transitionsLoaded = true
		return err
	}
	s.ackedTransitions = transitionsToMap(transitions.Entries)
	s.uncertainTransitions = map[string]map[string]int{}
	s.transitionsLoaded = true
	return nil
}

// LoadTransitions loads transitions.json through this store as the acked
// snapshot. An absent file is ErrNoSnapshot (silent cold); a corrupt or
// oversized file is ErrTransitionsUnusable; any other failure is a read
// error. Loading never fails the caller fatally: every error settles cold.
func (s *Store) LoadTransitions() error {
	if s == nil {
		return ErrNoSnapshot
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	if s.ackedTransitions == nil {
		s.ackedTransitions = map[string]map[string]int{}
	}
	if s.uncertainTransitions == nil {
		s.uncertainTransitions = map[string]map[string]int{}
	}
	return s.loadTransitionsLocked()
}

// ReconcileTransitions reloads the on-disk state as the acked snapshot,
// clearing the uncertain set: an uncertain increment the disk proves
// persisted becomes eligible, one the disk proves absent is discarded. An
// absent file reconciles to a cold snapshot without error.
func (s *Store) ReconcileTransitions() error {
	err := s.LoadTransitions()
	if errors.Is(err, ErrNoSnapshot) {
		return nil
	}
	return err
}

func incrementTransition(counts map[string]map[string]int, prev, next string) {
	if counts[prev] == nil {
		counts[prev] = make(map[string]int)
	}
	if counts[prev][next] < MaxTransitionCount {
		counts[prev][next]++
	}
}

// RecordTransition synchronously persists one prev -> next increment through
// this store and only then publishes it to the acked (search-visible)
// snapshot. A pre-rename write failure rolls the increment back; a
// post-rename directory-sync failure holds it uncertain, suppressed from
// ranking until a reload/reconcile proves the disk state (DC-21/DC-40/DC-54).
// When uncertain candidates are pending, the first step reloads the disk
// state (reconciliation) and the new increment applies on top of it.
func (s *Store) RecordTransition(prev, next string) TransitionOutcome {
	if s == nil || s.closed || prev == "" || next == "" || prev == next {
		return TransitionRolledBack
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	if s.ackedTransitions == nil {
		s.ackedTransitions = map[string]map[string]int{}
	}
	if s.uncertainTransitions == nil {
		s.uncertainTransitions = map[string]map[string]int{}
	}
	if len(s.uncertainTransitions) > 0 {
		if err := s.loadTransitionsLocked(); err != nil && !errors.Is(err, ErrNoSnapshot) {
			return TransitionRolledBack
		}
	} else if !s.transitionsLoaded {
		if err := s.loadTransitionsLocked(); err != nil && !errors.Is(err, ErrNoSnapshot) {
			// Cold base: an unusable/read-failed file still records from an
			// empty acked snapshot rather than bricking the call path.
			s.transitionsLoaded = true
		}
	}
	candidate := cloneTransitionCounts(s.ackedTransitions)
	incrementTransition(candidate, prev, next)
	pruneTransitions(candidate)
	encoded, err := encodeTransitions(candidate)
	if err != nil {
		return TransitionRolledBack
	}
	if err := s.publishFile(TransitionsFile, encoded); err != nil {
		if errors.Is(err, errUncertainPublish) {
			incrementTransition(s.uncertainTransitions, prev, next)
			return TransitionUncertain
		}
		return TransitionRolledBack
	}
	s.ackedTransitions = candidate
	s.transitionsLoaded = true
	return TransitionAcked
}

// AckedTransitionsFor returns a copy of the acked (search-visible) counts for
// one prev key: next public name -> count. Uncertain candidates are never
// included.
func (s *Store) AckedTransitionsFor(prev string) map[string]int {
	if s == nil {
		return nil
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	nexts := s.ackedTransitions[prev]
	if len(nexts) == 0 {
		return nil
	}
	copied := make(map[string]int, len(nexts))
	for next, count := range nexts {
		copied[next] = count
	}
	return copied
}

// AckedTransitions returns a deep copy of the whole acked snapshot.
func (s *Store) AckedTransitions() map[string]map[string]int {
	if s == nil {
		return nil
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	return cloneTransitionCounts(s.ackedTransitions)
}

// TransitionEntryCount is the number of acked stored entries.
func (s *Store) TransitionEntryCount() int {
	if s == nil {
		return 0
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	total := 0
	for _, nexts := range s.ackedTransitions {
		total += len(nexts)
	}
	return total
}

// UncertainTransitionCount is the number of retained uncertain candidates.
func (s *Store) UncertainTransitionCount() int {
	if s == nil {
		return 0
	}
	s.transitionsMu.Lock()
	defer s.transitionsMu.Unlock()
	total := 0
	for _, nexts := range s.uncertainTransitions {
		total += len(nexts)
	}
	return total
}

// SetDirectorySyncHookForTest replaces the post-rename directory sync. It is
// a test seam for the uncertain-commit oracle (DC-54); production wiring
// never sets it. Passing nil restores real directory sync.
func (s *Store) SetDirectorySyncHookForTest(hook func(directory string) error) {
	if s == nil {
		return
	}
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	s.dirSyncHook = hook
}
