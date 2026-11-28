package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

type sequenceResultEntropy struct{ draw uint64 }

func (r *sequenceResultEntropy) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(r.draw>>uint((i%8)*8)) ^ byte(i*31)
	}
	r.draw++
	return len(p), nil
}

type failedResultEntropy struct{}

func (failedResultEntropy) Read([]byte) (int, error) { return 0, errors.New("entropy unavailable") }

func resultStoreBounds() config.RetainedResultBounds {
	return config.RetainedResultBounds{
		DeliveryCeilingBytes:   512,
		PreviewCeilingBytes:    324,
		MaxRetainedResultBytes: 256,
		MaxBytesPerNamespace:   4096,
		MaxEntriesPerNamespace: 4,
		MaxBytesAggregate:      8192,
		HandleTTL:              time.Hour,
		TombstoneTTL:           15 * time.Minute,
		MaxUpstreamCodeBytes:   32,
		MaxMarkersPerNamespace: 4,
	}
}

func newTestResultStore(bounds config.RetainedResultBounds, clock *time.Time, entropy io.Reader) *resultStore {
	return newResultStore(bounds, observe.NewLogger(io.Discard, io.Discard), observe.NewMetrics(nil), func() time.Time { return *clock }, entropy)
}

func sessionResultNamespace(session, epoch string) resultNamespace {
	return resultNamespace{sessionID: session, epoch: epoch}
}

func publisherResultNamespace() resultNamespace { return resultNamespace{publisher: true} }

func ownerIs(owner resultNamespace) resultOwnerResolver {
	return func(resultNamespace) (resultNamespace, bool) { return owner, true }
}

func commitResult(t *testing.T, store *resultStore, owner resultNamespace, resolver resultOwnerResolver, payload string) resultCommit {
	t.Helper()
	result := store.commit(owner, resolver, []byte(payload), "", false, nil, emptyContract())
	if result.retention != "" {
		t.Fatalf("commit failed with %q", result.retention)
	}
	if result.handle == "" {
		t.Fatal("admitted result has no handle")
	}
	return result
}

func invalidHandleBytes(t *testing.T, result resultLookup) []byte {
	t.Helper()
	if result.code != "invalid_handle" || result.rejection == nil {
		t.Fatalf("lookup = %#v; want shared invalid_handle rejection", result)
	}
	encoded, err := json.Marshal(result.rejection)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestHandleOwnerEpochBinding(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.MaxEntriesPerNamespace = 1001
	bounds.MaxBytesPerNamespace = 1 << 20
	bounds.MaxBytesAggregate = 2 << 20
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	seen := make(map[string]struct{}, 1000)
	for i := range 1000 {
		committed := commitResult(t, store, owner, ownerIs(owner), `{"same":true}`)
		if len(committed.handle) != 43 {
			t.Fatalf("handle length = %d; want 43", len(committed.handle))
		}
		for _, char := range committed.handle {
			if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", char) {
				t.Fatalf("handle contains non-base64url character %q", char)
			}
		}
		if _, duplicate := seen[committed.handle]; duplicate {
			t.Fatalf("duplicate handle %q", committed.handle)
		}
		seen[committed.handle] = struct{}{}
		if i == 0 {
			if got := store.lookup(committed.handle, owner, ownerIs(owner), 1); got.code != "" {
				t.Fatalf("owner lookup code = %q", got.code)
			}
			foreign := sessionResultNamespace("session-b", "epoch-1")
			if got := store.lookup(committed.handle, foreign, ownerIs(foreign), 1); got.code != "invalid_handle" {
				t.Fatalf("cross-namespace lookup = %q; want invalid_handle", got.code)
			}
			bumped := sessionResultNamespace("session-a", "epoch-2")
			if got := store.lookup(committed.handle, owner, func(resultNamespace) (resultNamespace, bool) { return bumped, true }, 1); got.code != "invalid_handle" {
				t.Fatalf("post-epoch-bump lookup = %q; want invalid_handle", got.code)
			}
		}
	}
	failed := newTestResultStore(bounds, &now, failedResultEntropy{})
	if got := failed.commit(owner, ownerIs(owner), []byte(`{"same":true}`), "", false, nil, emptyContract()); got.retention != "result_entropy_unavailable" || got.handle != "" {
		t.Fatalf("entropy failure = %#v; want result_entropy_unavailable without a handle", got)
	}
}

func TestHandleExpiry(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	committed := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("x", 80))
	now = now.Add(time.Hour)
	if got := store.lookup(committed.handle, owner, ownerIs(owner), 1); got.code != "result_expired" {
		t.Fatalf("at handle TTL lookup = %q; want result_expired", got.code)
	}
	now = now.Add(14 * time.Minute)
	if got := store.lookup(committed.handle, owner, ownerIs(owner), 1); got.code != "result_expired" {
		t.Fatalf("before marker deadline lookup = %q; want result_expired", got.code)
	}
	now = now.Add(time.Minute)
	if got := store.lookup(committed.handle, owner, ownerIs(owner), 1); got.code != "invalid_handle" {
		t.Fatalf("at marker deadline lookup = %q; want invalid_handle", got.code)
	}
}

func TestRetentionBounded(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.MaxEntriesPerNamespace = 2
	bounds.MaxBytesPerNamespace = 200
	bounds.MaxRetainedResultBytes = 100
	bounds.MaxBytesAggregate = 2048
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	owner := publisherResultNamespace()
	first := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("a", 60))
	second := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("b", 60))
	third := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("c", 60))
	if got := store.lookup(first.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("FIFO-oldest lookup = %q; want result_evicted", got.code)
	}
	if got := store.lookup(second.handle, owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("second entry lookup = %q; want retained", got.code)
	}
	if got := store.lookup(third.handle, owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("third entry lookup = %q; want retained", got.code)
	}
	tooLarge := store.commit(owner, ownerIs(owner), []byte(strings.Repeat("z", 101)), "", false, nil, emptyContract())
	if tooLarge.retention != "result_capacity_exceeded" || tooLarge.handle != "" {
		t.Fatalf("over-cap commit = %#v; want result_capacity_exceeded", tooLarge)
	}
	stats := store.stats()
	if stats.entries != 2 || stats.namespacePayloadBytes > bounds.MaxBytesPerNamespace || stats.aggregateBytes > bounds.MaxBytesAggregate {
		t.Fatalf("retained stats exceed configured bounds: %#v", stats)
	}
	byteBounds := resultStoreBounds()
	byteBounds.MaxEntriesPerNamespace = 4
	byteBounds.MaxBytesPerNamespace = 100
	byteBounds.MaxRetainedResultBytes = 100
	byteStore := newTestResultStore(byteBounds, &now, &sequenceResultEntropy{})
	byteFirst := commitResult(t, byteStore, owner, ownerIs(owner), strings.Repeat("d", 40))
	byteSecond := commitResult(t, byteStore, owner, ownerIs(owner), strings.Repeat("e", 40))
	byteThird := commitResult(t, byteStore, owner, ownerIs(owner), strings.Repeat("f", 40))
	if got := byteStore.lookup(byteFirst.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("byte-bound FIFO-oldest lookup = %q; want result_evicted", got.code)
	}
	if got := byteStore.lookup(byteSecond.handle, owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("byte-bound second lookup = %q; want retained", got.code)
	}
	if got := byteStore.lookup(byteThird.handle, owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("byte-bound third lookup = %q; want retained", got.code)
	}
	if got := byteStore.stats(); got.entries != 2 || got.namespacePayloadBytes > byteBounds.MaxBytesPerNamespace {
		t.Fatalf("byte-bound stats = %#v", got)
	}
}

func TestRetiredNamespaceTombstone(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	committed := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("x", 64))
	before := store.stats().aggregateBytes
	store.retire(owner)
	retired := store.stats()
	if retired.entries != 0 || retired.tombstones != 1 || retired.aggregateBytes != before-64-256+256 {
		t.Fatalf("retirement state = %#v; want one funded tombstone", retired)
	}
	absentOwner := func(resultNamespace) (resultNamespace, bool) { return resultNamespace{}, false }
	if got := store.lookup(committed.handle, owner, absentOwner, 1); got.code != "invalid_handle" {
		t.Fatalf("retired handle lookup = %q; want invalid_handle", got.code)
	}
	late := store.commit(owner, absentOwner, []byte(strings.Repeat("n", 64)), "", false, nil, emptyContract())
	if late.retention != "result_namespace_retired" || late.handle != "" || store.stats().aggregateBytes != retired.aggregateBytes {
		t.Fatalf("post-retirement commit = %#v, stats=%#v", late, store.stats())
	}
	now = now.Add(15 * time.Minute)
	if got := store.stats().aggregateBytes; got != retired.aggregateBytes-256 {
		t.Fatalf("tombstone charge at half-open deadline = %d; want %d", got, retired.aggregateBytes-256)
	}
}

func TestHandleRejectionUniformStore(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	committed := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("x", 64))
	foreign := sessionResultNamespace("session-b", "epoch-1")
	retired := sessionResultNamespace("session-c", "epoch-1")
	retiredHandle := commitResult(t, store, retired, ownerIs(retired), strings.Repeat("y", 64))
	store.retire(retired)
	bumped := sessionResultNamespace("session-a", "epoch-2")
	absent := func(resultNamespace) (resultNamespace, bool) { return resultNamespace{}, false }
	cases := []resultLookup{
		store.lookup(strings.Repeat("A", 43), owner, ownerIs(owner), 1),
		store.lookup(strings.Repeat("B", 43), owner, ownerIs(owner), 1),
		store.lookup(committed.handle, foreign, ownerIs(foreign), 1),
		store.lookup(committed.handle, owner, func(resultNamespace) (resultNamespace, bool) { return bumped, true }, 1),
		store.lookup(retiredHandle.handle, retired, absent, 1),
		store.lookup(committed.handle, resultNamespace{}, absent, 1),
	}
	want := invalidHandleBytes(t, cases[0])
	for i, result := range cases[1:] {
		if got := invalidHandleBytes(t, result); !bytes.Equal(got, want) {
			t.Errorf("rejection %d differs: %s != %s", i+1, got, want)
		}
	}
}

func TestEvictedHandleRetrieval(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.MaxEntriesPerNamespace = 1
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	owner := publisherResultNamespace()
	first := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("a", 64))
	_ = commitResult(t, store, owner, ownerIs(owner), strings.Repeat("b", 64))
	if got := store.lookup(first.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("live eviction marker lookup = %q; want result_evicted", got.code)
	}
	now = now.Add(15 * time.Minute)
	if got := store.lookup(first.handle, owner, ownerIs(owner), 1); got.code != "invalid_handle" {
		t.Fatalf("cleared eviction marker lookup = %q; want invalid_handle", got.code)
	}
}

func TestEvictionNamespaceIsolation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.MaxEntriesPerNamespace = 1
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	namespaceA := sessionResultNamespace("session-a", "epoch-1")
	namespaceB := sessionResultNamespace("session-b", "epoch-1")
	a := commitResult(t, store, namespaceA, ownerIs(namespaceA), strings.Repeat("a", 64))
	b := commitResult(t, store, namespaceB, ownerIs(namespaceB), strings.Repeat("b", 64))
	_ = commitResult(t, store, namespaceA, ownerIs(namespaceA), strings.Repeat("c", 64))
	if got := store.lookup(a.handle, namespaceA, ownerIs(namespaceA), 1); got.code != "result_evicted" {
		t.Fatalf("namespace A oldest handle = %q; want result_evicted", got.code)
	}
	if got := store.lookup(b.handle, namespaceB, ownerIs(namespaceB), 1); got.code != "" {
		t.Fatalf("namespace B handle = %q; want retained", got.code)
	}
}

func TestRetirementAdmissionUnconditional(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.MaxRetainedResultBytes = 256
	bounds.MaxBytesPerNamespace = 256
	bounds.MaxBytesAggregate = 600
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	retiring := sessionResultNamespace("session-a", "epoch-1")
	other := sessionResultNamespace("session-b", "epoch-1")
	_ = commitResult(t, store, retiring, ownerIs(retiring), strings.Repeat("a", 64))
	_ = commitResult(t, store, other, ownerIs(other), strings.Repeat("b", 24))
	before := store.stats().aggregateBytes
	if before != bounds.MaxBytesAggregate {
		t.Fatalf("aggregate before retirement = %d; want saturated %d", before, bounds.MaxBytesAggregate)
	}
	store.retire(retiring)
	after := store.stats()
	if after.aggregateBytes > before || after.tombstones != 1 || after.entries != 1 {
		t.Fatalf("retirement was not funded by own releases: before=%d after=%#v", before, after)
	}
	absentOwner := func(resultNamespace) (resultNamespace, bool) { return resultNamespace{}, false }
	late := store.commit(retiring, absentOwner, []byte(strings.Repeat("c", 64)), "", false, nil, emptyContract())
	if late.retention != "result_namespace_retired" || late.handle != "" || store.stats().aggregateBytes != after.aggregateBytes {
		t.Fatalf("late commit after retirement = %#v; stats=%#v", late, store.stats())
	}
	zeroEffect := sessionResultNamespace("session-empty", "epoch-1")
	beforeEmpty := store.stats()
	store.retire(zeroEffect)
	if got := store.stats(); got != beforeEmpty {
		t.Fatalf("retiring a namespace with no records changed store: before=%#v after=%#v", beforeEmpty, got)
	}
}

func TestMarkerAdmissionBound(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	transition := now
	bounds := resultStoreBounds()
	bounds.MaxEntriesPerNamespace = 1
	bounds.MaxMarkersPerNamespace = 1
	store := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	owner := publisherResultNamespace()

	first := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("a", 64))
	now = now.Add(time.Minute)
	second := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("b", 64))
	before := store.stats()
	third := commitResult(t, store, owner, ownerIs(owner), strings.Repeat("c", 64))
	after := store.stats()

	if got, want := after.aggregateBytes, before.aggregateBytes; got != want {
		t.Fatalf("marker-cap swap aggregate delta = %d; want 0 (reservation converts, evicted marker released, new entry reserves)", got-before.aggregateBytes)
	}
	if after.entries != 1 || after.tombstones != 0 || after.markers != 1 {
		t.Fatalf("marker commit moved an entry/tombstone charge: before=%#v after=%#v", before, after)
	}
	if got := store.lookup(first.handle, owner, ownerIs(owner), 1); got.code != "invalid_handle" {
		t.Fatalf("cap-evicted oldest marker lookup = %q; want invalid_handle", got.code)
	}
	if got := store.lookup(second.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("newest marker lookup = %q; want result_evicted", got.code)
	}

	entry := store.entries[third.handle]
	now = transition.Add(bounds.TombstoneTTL)
	beforeBornDead := store.stats()
	store.installMarker(entry, "result_evicted", transition)
	if got := store.stats(); got != beforeBornDead {
		t.Fatalf("born-dead marker changed retained state: before=%#v after=%#v", beforeBornDead, got)
	}
	if got := store.lookup(second.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("born-dead marker changed live marker result = %q; want result_evicted", got.code)
	}
	if got := store.lookup(third.handle, owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("born-dead marker changed live entry result = %q; want retained", got.code)
	}
	store.sweep()
	if got := store.stats(); got != beforeBornDead {
		t.Fatalf("sweep changed retained state: before=%#v after=%#v", beforeBornDead, got)
	}
	if got := store.lookup(second.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("sweep changed logical result = %q; want result_evicted", got.code)
	}
}
func TestDuplicateIdentityMatchAndMiss(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	identity := &resultInvocationIdentity{
		serverID:        "server-a",
		toolName:        "read_file",
		catalogRevision: "revision-1",
		arguments:       []byte(`{"path":"/tmp/data"}`),
		result:          []byte(`{"text":"first"}`),
	}
	committed := store.commitWithIdentity(owner, ownerIs(owner), []byte("retained payload"), "", false, identity, nil, emptyContract())
	if committed.retention != "" || committed.handle == "" {
		t.Fatalf("identity commit = %#v; want a retained handle", committed)
	}
	entry := store.entries[committed.handle]
	if got := store.lookupIdentity(owner, ownerIs(owner), identity); got != entry {
		t.Fatalf("identity lookup = %p; want committed entry %p", got, entry)
	}
	unknown := &resultInvocationIdentity{
		serverID:        identity.serverID,
		toolName:        identity.toolName,
		catalogRevision: identity.catalogRevision,
		arguments:       identity.arguments,
		result:          []byte(`{"text":"unknown"}`),
	}
	if got := store.lookupIdentity(owner, ownerIs(owner), unknown); got != nil {
		t.Fatalf("unknown identity lookup = %p; want nil", got)
	}
	if got := store.lookupIdentity(owner, func(resultNamespace) (resultNamespace, bool) {
		return sessionResultNamespace("session-b", "epoch-1"), true
	}, identity); got != nil {
		t.Fatalf("mismatched owner lookup = %p; want nil", got)
	}

	publisher := publisherResultNamespace()
	publisherIdentity := &resultInvocationIdentity{
		serverID: "server-a",
		toolName: "publisher",
		result:   []byte("publisher result"),
	}
	if result := store.commitWithIdentity(publisher, ownerIs(publisher), []byte("publisher"), "", false, publisherIdentity, nil, emptyContract()); result.retention != "" {
		t.Fatalf("publisher commit = %#v; want success", result)
	}
	if got := store.lookupIdentity(publisher, ownerIs(publisher), publisherIdentity); got != nil {
		t.Fatalf("publisher identity lookup = %p; want nil", got)
	}
	sessionless := resultNamespace{}
	if got := store.lookupIdentity(sessionless, ownerIs(sessionless), identity); got != nil {
		t.Fatalf("session-less identity lookup = %p; want nil", got)
	}

	expiresAt := entry.expiresAt
	now = now.Add(30 * time.Minute)
	if got := store.lookupIdentity(owner, ownerIs(owner), identity); got != entry {
		t.Fatalf("live identity lookup = %p; want entry %p", got, entry)
	}
	if entry.expiresAt != expiresAt {
		t.Fatalf("identity match refreshed expiry to %v; want unchanged %v", entry.expiresAt, expiresAt)
	}
	now = expiresAt
	if got := store.lookupIdentity(owner, ownerIs(owner), identity); got != nil {
		t.Fatalf("expired identity lookup = %p; want nil", got)
	}
	if !entry.live || len(store.namespaces[owner].markers) != 0 {
		t.Fatalf("expired identity lookup mutated store: live=%t markers=%d", entry.live, len(store.namespaces[owner].markers))
	}

	replacement := store.commitWithIdentity(owner, ownerIs(owner), []byte("fresh payload"), "", false, identity, nil, emptyContract())
	if replacement.retention != "" || replacement.handle == "" || replacement.handle == committed.handle {
		t.Fatalf("post-expiry commit = %#v; want a fresh handle", replacement)
	}
	if got := store.lookupIdentity(owner, ownerIs(owner), identity); got != store.entries[replacement.handle] {
		t.Fatalf("post-expiry identity lookup = %p; want replacement %p", got, store.entries[replacement.handle])
	}
	if got := store.lookup(committed.handle, owner, ownerIs(owner), 1); got.code != "result_expired" {
		t.Fatalf("expired original handle lookup = %q; want result_expired", got.code)
	}
	store.retire(owner)
	if got := store.lookupIdentity(owner, ownerIs(owner), identity); got != nil {
		t.Fatalf("retired identity lookup = %p; want nil", got)
	}
}

func TestDuplicateChangedResultDeliversFreshStore(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := sessionResultNamespace("session-a", "epoch-1")
	identityA := &resultInvocationIdentity{
		serverID:        "server-a",
		toolName:        "read_file",
		catalogRevision: "revision-1",
		arguments:       []byte(`{"path":"/tmp/data"}`),
		result:          []byte(`{"text":"result one"}`),
	}
	identityB := &resultInvocationIdentity{
		serverID:        identityA.serverID,
		toolName:        identityA.toolName,
		catalogRevision: identityA.catalogRevision,
		arguments:       identityA.arguments,
		result:          []byte(`{"text":"result two"}`),
	}
	if got := store.lookupIdentity(owner, ownerIs(owner), identityB); got != nil {
		t.Fatalf("changed-result pre-commit lookup = %p; want nil", got)
	}
	first := store.commitWithIdentity(owner, ownerIs(owner), []byte("result one"), "", false, identityA, nil, emptyContract())
	if first.retention != "" {
		t.Fatalf("first commit = %#v; want success", first)
	}
	entryA := store.entries[first.handle]
	if got := store.lookupIdentity(owner, ownerIs(owner), identityB); got != nil {
		t.Fatalf("changed-result lookup before its commit = %p; want nil", got)
	}
	second := store.commitWithIdentity(owner, ownerIs(owner), []byte("result two"), "", false, identityB, nil, emptyContract())
	if second.retention != "" {
		t.Fatalf("second commit = %#v; want success", second)
	}
	entryB := store.entries[second.handle]
	if entryA == entryB {
		t.Fatal("different result bytes unexpectedly share a retained entry")
	}
	if got := store.lookupIdentity(owner, ownerIs(owner), identityA); got != entryA {
		t.Fatalf("first identity lookup = %p; want entry A %p", got, entryA)
	}
	if got := store.lookupIdentity(owner, ownerIs(owner), identityB); got != entryB {
		t.Fatalf("changed-result identity lookup = %p; want entry B %p", got, entryB)
	}
}

func TestDuplicateEpochBumpIsolationStore(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	oldOwner := sessionResultNamespace("session-a", "epoch-1")
	newOwner := sessionResultNamespace("session-a", "epoch-2")
	identity := &resultInvocationIdentity{
		serverID:        "server-a",
		toolName:        "read_file",
		catalogRevision: "revision-1",
		arguments:       []byte(`{"path":"/tmp/data"}`),
		result:          []byte(`{"text":"same result"}`),
	}
	oldCommit := store.commitWithIdentity(oldOwner, ownerIs(oldOwner), []byte("old epoch"), "", false, identity, nil, emptyContract())
	if oldCommit.retention != "" {
		t.Fatalf("old epoch commit = %#v; want success", oldCommit)
	}
	if got := store.lookupIdentity(newOwner, ownerIs(newOwner), identity); got != nil {
		t.Fatalf("new epoch lookup before commit = %p; want nil", got)
	}
	newCommit := store.commitWithIdentity(newOwner, ownerIs(newOwner), []byte("new epoch"), "", false, identity, nil, emptyContract())
	if newCommit.retention != "" {
		t.Fatalf("new epoch commit = %#v; want success", newCommit)
	}
	oldEntry := store.entries[oldCommit.handle]
	newEntry := store.entries[newCommit.handle]
	if oldEntry == newEntry {
		t.Fatal("different epochs unexpectedly share a retained entry")
	}
	if got := store.lookupIdentity(oldOwner, ownerIs(oldOwner), identity); got != oldEntry {
		t.Fatalf("old epoch lookup = %p; want entry %p", got, oldEntry)
	}
	if got := store.lookupIdentity(newOwner, ownerIs(newOwner), identity); got != newEntry {
		t.Fatalf("new epoch lookup = %p; want entry %p", got, newEntry)
	}
}

func TestSmallResultRetainedForReuse(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	bounds := resultStoreBounds()
	bounds.DeliveryCeilingBytes = 100
	bounds.MaxRetainedResultBytes = 256
	bounds.MaxEntriesPerNamespace = 16
	bounds.MaxBytesPerNamespace = 16 * 1024
	bounds.MaxBytesAggregate = 64 * 1024
	bounds.MaxMarkersPerNamespace = 32
	owner := sessionResultNamespace("session-a", "epoch-1")
	newIdentity := func(result byte) *resultInvocationIdentity {
		return &resultInvocationIdentity{
			serverID:        "server-a",
			toolName:        "read_file",
			catalogRevision: "revision-1",
			arguments:       []byte(`{"path":"/tmp/data"}`),
			result:          []byte{result},
		}
	}

	accountingStore := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	beforeAccounting := accountingStore.stats()
	accountingCommit := accountingStore.commitWithIdentity(owner, ownerIs(owner), []byte("small"), "", false, newIdentity(1), nil, emptyContract())
	if accountingCommit.retention != "" {
		t.Fatalf("small accounting commit = %#v; want success", accountingCommit)
	}
	afterAccounting := accountingStore.stats()
	if got, want := afterAccounting.namespacePayloadBytes-beforeAccounting.namespacePayloadBytes, uint64(len("small")); got != want {
		t.Fatalf("small namespace payload delta = %d; want %d", got, want)
	}
	if got, want := afterAccounting.aggregateBytes-beforeAccounting.aggregateBytes, uint64(len("small"))+resultRecordCharge; got != want {
		t.Fatalf("small aggregate delta = %d; want %d", got, want)
	}

	entryStore := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	type retainedFixture struct {
		handle   string
		identity *resultInvocationIdentity
	}
	var largeEntries []retainedFixture
	var smallEntries []retainedFixture
	for i := range 16 {
		if i == 1 || i == 3 {
			identity := newIdentity(byte(i + 2))
			committed := entryStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("s", 100)), "", false, identity, nil, emptyContract())
			if committed.retention != "" {
				t.Fatalf("small fixture %d commit = %#v; want success", i, committed)
			}
			smallEntries = append(smallEntries, retainedFixture{handle: committed.handle, identity: identity})
			continue
		}
		committed := entryStore.commit(owner, ownerIs(owner), []byte(strings.Repeat("l", 101)), "", false, nil, emptyContract())
		if committed.retention != "" {
			t.Fatalf("large fixture %d commit = %#v; want success", i, committed)
		}
		largeEntries = append(largeEntries, retainedFixture{handle: committed.handle})
	}
	otherOwner := sessionResultNamespace("session-b", "epoch-1")
	otherCommit := entryStore.commit(otherOwner, ownerIs(otherOwner), []byte(strings.Repeat("o", 101)), "", false, nil, emptyContract())
	if otherCommit.retention != "" {
		t.Fatalf("other namespace commit = %#v; want success", otherCommit)
	}
	newSmallIdentity := newIdentity(4)
	newSmall := entryStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("n", 100)), "", false, newSmallIdentity, nil, emptyContract())
	if newSmall.retention != "" {
		t.Fatalf("small cap commit = %#v; want success", newSmall)
	}
	if got := entryStore.lookup(smallEntries[0].handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("oldest small handle lookup = %q; want result_evicted", got.code)
	}
	if got := entryStore.lookupIdentity(owner, ownerIs(owner), smallEntries[0].identity); got != nil {
		t.Fatalf("evicted small identity lookup = %p; want nil", got)
	}
	for i, fixture := range largeEntries {
		if got := entryStore.lookup(fixture.handle, owner, ownerIs(owner), 1); got.code != "" || got.entry == nil {
			t.Fatalf("large entry %d lookup = %#v; want live entry", i, got)
		}
	}
	if got := entryStore.lookupIdentity(owner, ownerIs(owner), smallEntries[1].identity); got == nil || got.handle != smallEntries[1].handle {
		t.Fatalf("next-oldest small lookup = %#v; want retained handle %q", got, smallEntries[1].handle)
	}
	if got := entryStore.lookup(otherCommit.handle, otherOwner, ownerIs(otherOwner), 1); got.code != "" {
		t.Fatalf("other namespace handle lookup = %q; want retained", got.code)
	}

	fallbackStore := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	var fallbackEntries []string
	for i := range 16 {
		committed := fallbackStore.commit(owner, ownerIs(owner), []byte(strings.Repeat("f", 101)), "", false, nil, emptyContract())
		if committed.retention != "" {
			t.Fatalf("fallback fixture %d commit = %#v; want success", i, committed)
		}
		fallbackEntries = append(fallbackEntries, committed.handle)
	}
	fallbackCommit := fallbackStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("x", 100)), "", false, newIdentity(5), nil, emptyContract())
	if fallbackCommit.retention != "" {
		t.Fatalf("no-small-victim commit = %#v; want success", fallbackCommit)
	}
	if got := fallbackStore.lookup(fallbackEntries[0], owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("no-small-victim FIFO handle = %q; want result_evicted", got.code)
	}
	if got := fallbackStore.lookup(fallbackEntries[1], owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("no-small-victim second handle = %q; want retained", got.code)
	}

	largeCommitStore := newTestResultStore(bounds, &now, &sequenceResultEntropy{})
	firstSmallIdentity := newIdentity(6)
	firstSmall := largeCommitStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("s", 100)), "", false, firstSmallIdentity, nil, emptyContract())
	if firstSmall.retention != "" {
		t.Fatalf("large-commit first small = %#v; want success", firstSmall)
	}
	var largeCommitFixtures []string
	for i := 1; i < 16; i++ {
		committed := largeCommitStore.commit(owner, ownerIs(owner), []byte(strings.Repeat("l", 101)), "", false, nil, emptyContract())
		if committed.retention != "" {
			t.Fatalf("large-commit fixture %d = %#v; want success", i, committed)
		}
		largeCommitFixtures = append(largeCommitFixtures, committed.handle)
	}
	largeCommit := largeCommitStore.commit(owner, ownerIs(owner), []byte(strings.Repeat("z", 101)), "", false, nil, emptyContract())
	if largeCommit.retention != "" {
		t.Fatalf("large commit = %#v; want success", largeCommit)
	}
	if got := largeCommitStore.lookup(firstSmall.handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("large-commit FIFO oldest handle = %q; want result_evicted", got.code)
	}
	if got := largeCommitStore.lookupIdentity(owner, ownerIs(owner), firstSmallIdentity); got != nil {
		t.Fatalf("large-commit evicted identity lookup = %p; want nil", got)
	}
	if got := largeCommitStore.lookup(largeCommitFixtures[0], owner, ownerIs(owner), 1); got.code != "" {
		t.Fatalf("large-commit second handle = %q; want retained", got.code)
	}

	aggregateBounds := bounds
	aggregateBounds.MaxEntriesPerNamespace = 32
	aggregateBounds.MaxBytesPerNamespace = 20 * 1024
	aggregateBounds.MaxBytesAggregate = 6000
	aggregateStore := newTestResultStore(aggregateBounds, &now, &sequenceResultEntropy{})
	var aggregateSmall []retainedFixture
	var aggregateLarge []string
	for i := range 16 {
		if i == 1 || i == 3 {
			identity := newIdentity(byte(i + 10))
			committed := aggregateStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("s", 100)), "", false, identity, nil, emptyContract())
			if committed.retention != "" {
				t.Fatalf("aggregate small fixture %d = %#v; want success", i, committed)
			}
			aggregateSmall = append(aggregateSmall, retainedFixture{handle: committed.handle, identity: identity})
			continue
		}
		committed := aggregateStore.commit(owner, ownerIs(owner), []byte(strings.Repeat("l", 101)), "", false, nil, emptyContract())
		if committed.retention != "" {
			t.Fatalf("aggregate large fixture %d = %#v; want success", i, committed)
		}
		aggregateLarge = append(aggregateLarge, committed.handle)
	}
	aggregateCommit := aggregateStore.commitWithIdentity(owner, ownerIs(owner), []byte(strings.Repeat("n", 100)), "", false, newIdentity(20), nil, emptyContract())
	if aggregateCommit.retention != "" {
		t.Fatalf("aggregate small commit = %#v; want success", aggregateCommit)
	}
	if got := aggregateStore.lookup(aggregateSmall[0].handle, owner, ownerIs(owner), 1); got.code != "result_evicted" {
		t.Fatalf("aggregate oldest small handle = %q; want result_evicted", got.code)
	}
	if got := aggregateStore.lookupIdentity(owner, ownerIs(owner), aggregateSmall[0].identity); got != nil {
		t.Fatalf("aggregate evicted small identity lookup = %p; want nil", got)
	}
	for i, handle := range aggregateLarge {
		if got := aggregateStore.lookup(handle, owner, ownerIs(owner), 1); got.code != "" {
			t.Fatalf("aggregate large entry %d lookup = %q; want retained", i, got.code)
		}
	}
	if got := aggregateStore.stats().aggregateBytes; got > aggregateBounds.MaxBytesAggregate {
		t.Fatalf("aggregate after protected eviction = %d; limit %d", got, aggregateBounds.MaxBytesAggregate)
	}
}

func TestCommitPersistsReferenceAndSkipsMutatedCapture(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	store := newTestResultStore(resultStoreBounds(), &now, &sequenceResultEntropy{})
	owner := publisherResultNamespace()
	reference := map[string]any{"relative_path": "./fixture", "content": "contents"}
	contract := outputSchemaContract("fixture-server", "fixture-tool", json.RawMessage(`{"required":["relative_path","content"]}`))

	committed := store.commit(owner, ownerIs(owner), []byte("verbatim payload"), "", false, reference, contract)
	if committed.handle == "" || committed.retention != "" {
		t.Fatalf("reference commit = %#v", committed)
	}
	entry := store.entries[committed.handle]
	stored, ok := entry.reference.(map[string]any)
	if !ok || stored["relative_path"] != reference["relative_path"] || stored["content"] != reference["content"] {
		t.Fatalf("stored reference = %#v", entry.reference)
	}
	if entry.contract.server != "fixture-server" || entry.contract.tool != "fixture-tool" || len(entry.contract.requiredProperties) != 2 || entry.contract.requiredProperties[0] != "relative_path" || entry.contract.requiredProperties[1] != "content" {
		t.Fatalf("stored schema contract = %#v", entry.contract)
	}

	mutated := projectionDecision{Mutated: true}
	mutatedCommit := store.commit(owner, ownerIs(owner), []byte("mutated payload"), "", false, reference, contract, mutated)
	if mutatedCommit.handle == "" || mutatedCommit.retention != "" {
		t.Fatalf("mutated reference commit = %#v", mutatedCommit)
	}
	mutatedEntry := store.entries[mutatedCommit.handle]
	if mutatedEntry.reference != nil || mutatedEntry.projection == nil || !mutatedEntry.projection.Mutated {
		t.Fatalf("mutated reference capture was retained: %#v", mutatedEntry)
	}
}
