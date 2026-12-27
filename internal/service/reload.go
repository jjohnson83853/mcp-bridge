package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// ReloadDeps are the injected collaborators of one membership reload. The
// command layer supplies the real discovery, client, and persistence
// implementations; tests supply fakes.
type ReloadDeps struct {
	// Discover reports the exact tool definitions an upstream currently
	// exposes. A failure rejects the whole candidate reload.
	Discover        func(server config.Server) ([]core.ToolDefinition, error)
	DiscoverPrompts func(server config.Server) ([]storage.Prompt, error)
	// DiscoverResources discovers one server's static resources for this
	// generation (R1). Nil keeps resource handling dormant.
	DiscoverResources func(server config.Server) ([]storage.Resource, error)
	LoadPrompts       func() (*storage.PromptSnapshot, error)
	PersistPrompts    func(snapshot *storage.PromptSnapshot) error
	// LoadResources restores the previous run's durable resource rows at
	// startup; PersistResources persists this generation's rows.
	LoadResources    func() (*storage.ResourceSnapshot, error)
	PersistResources func(snapshot *storage.ResourceSnapshot) error
	// Logger receives structured warnings for prompt persistence fallbacks.
	Logger *observe.Logger
	// NewClient builds one dedicated upstream client for a server whose
	// identity or credentials are new in this candidate.
	NewClient func(server config.Server) (core.Upstream, error)
	// Persist stores the reconciled candidate snapshot. It runs before the
	// candidate is published, so a failure publishes nothing.
	Persist func(snapshot *storage.Snapshot) error
	// Embed computes the vectors of the tools that have no current one. It is
	// the only dependency that contacts the embedding provider; a nil Embed
	// keeps the reused vectors and leaves the rest absent (plan §4.8/§4.9).
	Embed func(documents []search.Document) ([]storage.Embedding, error)
	// Close releases one dedicated client after its generation and leases
	// have drained.
	Close func(client core.Upstream) error
	// Now stamps the reconciled snapshot.
	Now func() time.Time
	// ModelIdentityDigest is the canonical 64-hex embedding model identity of
	// this run; a change invalidates stored vectors without touching exact
	// definitions.
	ModelIdentityDigest string
	// IndexedTextMaxChars is the raw indexed-text budget (0 = default) the
	// durable rows are rendered and hashed at, converged with the embedder
	// and the serving snapshot budget.
	IndexedTextMaxChars int
	// SystemScope is the single startup source for the authorization
	// system scope (serve.go env read). It seeds the frozen startup
	// Policy and digest; later builds ignore candidate scope changes.
	SystemScope string
	// Metrics is the optional observability surface receiving the embedding
	// request counters and the per-server coverage gauge (R8/AD7). Nil-safe:
	// a nil Metrics records nothing.
	Metrics *observe.Metrics
}

// ServerRuntime is one server of a published generation: its identity and the
// exact dedicated client every call on that generation must use.
type ServerRuntime struct {
	ID          string
	Endpoint    string
	Credentials string
	Client      core.Upstream

	// available reports whether this generation's own probe of the server
	// succeeded. It is never derived from holding a client, so a cold
	// admission stays unavailable until a complete accepted discovery
	// advances that server (plan §4.5).
	available bool

	tracker *leaseTracker
}

// Assembly is one immutable published generation of the bridge runtime: the
// effective flat membership, the aggregate catalog, the inbound token
// fingerprints, and the reconciled snapshot. It is never mutated after
// publication; a reload builds a successor and swaps one pointer.
type Assembly struct {
	generation  uint64
	fingerprint string
	revision    string
	auth        [][32]byte
	catalog     *core.Bridge
	servers     map[string]ServerRuntime
	pins        []core.ResolvedPin
	snapshot    *storage.Snapshot
	prompts     []storage.Prompt
	// resources are this generation's published static resource rows. They
	// are immutable after publication like prompts; Resources returns a copy.
	resources []storage.Resource
	// promptEmbeddings are this generation's digest-filtered prompt vectors,
	// keyed by storage.PromptIdentity. Immutable after publication, like
	// prompts; PromptEmbeddings returns a deep copy.
	promptEmbeddings []storage.Embedding
	// pinMetadata is the per-pin effective metadata view this generation
	// derived from the server defaults, keyed by serverID + "\x00" + rawName.
	// It is immutable after publication and nil when no defaults are configured.
	pinMetadata map[string]pinMetadataEntry
	// toolMetadata is the immutable accepted defaults/exact overlay per server.
	// Dynamic projections apply these patches only after a target is interested.
	toolMetadata map[string]serverToolMetadata
	// vocabulary is the immutable effective search vocabulary per tool,
	// keyed by serverID + "\x00" + rawName. It feeds indexed text only.
	vocabulary map[string][]string
	// Authorization generation pair (CR-19): the serving hash->credential-id
	// map swapped atomically with auth, the retained lifetime value bindings,
	// the frozen startup policy and its digest, and the dormant-grant set
	// noticed at this publication.
	authCredentialIDs map[[32]byte]string
	boundValues       map[[32]byte]string
	authPolicy        auth.Policy
	authDigest        [32]byte
	dormantGrants     map[string]bool
}

// pinMetadataEntry is one pinned tool's effective metadata view, its
// effective description, and the provenance of every winning override field.
type pinMetadataEntry struct {
	Effective      core.ToolMetadata
	Description    string
	OverrideFields []MetadataOverrideField
}

// PinMetadataView returns one pinned tool's effective metadata, effective
// description, and the sorted winning override paths, or false when the
// generation derived no effective view for that pin. In a live generation
// absence means no metadata layer applies to that pin's server; startup
// generations have no resolved pins, so they never present a pinned tool
// here. The boolean is the authority: a present entry with an empty
// description means the effective description is empty. The returned
// metadata is the generation's own immutable view and must never be mutated
// by callers.
func (a *Assembly) PinMetadataView(serverID, rawName string) (core.ToolMetadata, string, []MetadataOverrideField, bool) {
	if a == nil || len(a.pinMetadata) == 0 {
		return core.ToolMetadata{}, "", nil, false
	}
	entry, ok := a.pinMetadata[serverID+"\x00"+rawName]
	if !ok {
		return core.ToolMetadata{}, "", nil, false
	}
	return entry.Effective, entry.Description, entry.OverrideFields, true
}

// Generation is the monotonic publication counter of this assembly.
func (a *Assembly) Generation() uint64 { return a.generation }

// ConfigFingerprint is the public configuration identity this generation runs
// (config §4.2).
func (a *Assembly) ConfigFingerprint() string { return a.fingerprint }

// CatalogRevision is the global catalog revision of this generation.
func (a *Assembly) CatalogRevision() string { return a.revision }

// Catalog is the immutable aggregate catalog of this generation.
func (a *Assembly) Catalog() *core.Bridge { return a.catalog }

// ClientTokenHashes are the inbound token fingerprints accepted by this
// generation. A reload never mutates them in place.
func (a *Assembly) ClientTokenHashes() [][32]byte {
	return append([][32]byte(nil), a.auth...)
}

// CredentialPair returns this generation's accepted (hashes, idMap) pair
// from the one immutable generation, so a caller can never straddle a
// publication boundary between the two halves.
func (a *Assembly) CredentialPair() CredentialPair {
	ids := make(map[[32]byte]string, len(a.authCredentialIDs))
	for hash, id := range a.authCredentialIDs {
		ids[hash] = id
	}
	return CredentialPair{Hashes: a.ClientTokenHashes(), CredentialIDs: ids}
}

// AuthorizationPolicy returns the frozen startup authorization snapshot of
// this generation. Reloads never republish it (restart-only).
func (a *Assembly) AuthorizationPolicy() auth.Policy {
	return clonePolicy(a.authPolicy)
}

func clonePolicy(p auth.Policy) auth.Policy {
	out := auth.Policy{Enabled: p.Enabled, SystemScope: p.SystemScope}
	if p.Scopes != nil {
		out.Scopes = make(map[string]auth.Grant, len(p.Scopes))
		for name, grant := range p.Scopes {
			out.Scopes[name] = cloneGrant(grant)
		}
	}
	if p.Credentials != nil {
		out.Credentials = make(map[string]auth.Grant, len(p.Credentials))
		for id, grant := range p.Credentials {
			out.Credentials[id] = cloneGrant(grant)
		}
	}
	return out
}

func cloneGrant(g auth.Grant) auth.Grant {
	return auth.Grant{Servers: append([]string(nil), g.Servers...), Tools: append([]auth.ToolGrant(nil), g.Tools...)}
}

// DormantGrant is one exact-tool grant whose (server, tool) is absent from
// the published catalog: it grants nothing until that exact function exists.
type DormantGrant struct {
	Subject string // "scope:<name>" or "credential:<id>"
	Server  string
	Tool    string
}

func (d DormantGrant) Key() string { return d.Subject + "\x00" + d.Server + "\x00" + d.Tool }

// DormantGrants lists, in stable order, every exact-tool grant of policy
// whose function is absent from bindings. Server grants never dorm over
// individual tools, so only exact tool grants are listed.
func DormantGrants(policy auth.Policy, bindings []core.Binding) []DormantGrant {
	present := make(map[string]bool, len(bindings))
	for _, binding := range bindings {
		present[binding.ServerID+"\x00"+binding.RawName] = true
	}
	var out []DormantGrant
	collect := func(subject string, grant auth.Grant) {
		for _, tool := range grant.Tools {
			if !present[tool.Server+"\x00"+tool.Tool] {
				out = append(out, DormantGrant{Subject: subject, Server: tool.Server, Tool: tool.Tool})
			}
		}
	}
	for name, grant := range policy.Scopes {
		collect("scope:"+name, grant)
	}
	for id, grant := range policy.Credentials {
		collect("credential:"+id, grant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}

// Snapshot is the reconciled durable snapshot this generation published.
func (a *Assembly) Snapshot() *storage.Snapshot { return a.snapshot }
func (a *Assembly) Prompts() []storage.Prompt   { return append([]storage.Prompt(nil), a.prompts...) }

// Resources returns a deep copy of this generation's published resource rows.
func (a *Assembly) Resources() []storage.Resource {
	return append([]storage.Resource(nil), a.resources...)
}

// ResourceCounts reports this generation's per-server static/template counts
// for the publication lifecycle gauge (R9/T14). Servers without rows count
// zero, which publication writes explicitly.
func (a *Assembly) ResourceCounts() map[string]ResourceCounts {
	counts := make(map[string]ResourceCounts, len(a.servers))
	for serverID := range a.servers {
		counts[serverID] = ResourceCounts{}
	}
	for _, row := range a.resources {
		count, ok := counts[row.ServerID]
		if !ok {
			count = ResourceCounts{}
		}
		count.Static++
		counts[row.ServerID] = count
	}
	return counts
}

// PromptEmbeddings returns a deep copy of this generation's prompt vectors,
// beside Prompts. Callers may mutate the result freely; the generation's own
// rows are never aliased.
func (a *Assembly) PromptEmbeddings() []storage.Embedding {
	return clonePromptEmbeddings(a.promptEmbeddings)
}

func clonePromptEmbeddings(embeddings []storage.Embedding) []storage.Embedding {
	if len(embeddings) == 0 {
		return nil
	}
	cloned := make([]storage.Embedding, len(embeddings))
	for i, row := range embeddings {
		cloned[i] = row
		cloned[i].Vector = append([]float64(nil), row.Vector...)
	}
	return cloned
}

// promptEmbeddingsForPrompts keeps only the vectors whose prompt identity is
// present in prompts, so filtering prompt rows out (a server leaving the
// membership, prompts disabled) drops their vectors with them.
func promptEmbeddingsForPrompts(embeddings []storage.Embedding, prompts []storage.Prompt) []storage.Embedding {
	if len(embeddings) == 0 {
		return nil
	}
	present := make(map[string]bool, len(prompts))
	for _, prompt := range prompts {
		present[storage.PromptIdentity(prompt.ServerID, prompt.RawName)] = true
	}
	kept := make([]storage.Embedding, 0, len(embeddings))
	for _, row := range embeddings {
		if present[row.ToolIdentity] {
			kept = append(kept, row)
		}
	}
	return kept
}

// ServerIDs lists the configured servers of this generation in stable order.
func (a *Assembly) ServerIDs() []string {
	ids := make([]string, 0, len(a.servers))
	for id := range a.servers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Server resolves one configured server of this generation.
func (a *Assembly) Server(serverID string) (ServerRuntime, bool) {
	server, ok := a.servers[serverID]
	return server, ok
}

// ServerHealth is one published server's catalog status and runtime
// availability (plan §4.5): the status comes from the durable snapshot, the
// availability from whether this generation holds a live client.
type ServerHealth struct {
	Status        string
	Availability  string
	Reason        string
	LastSuccessAt time.Time
}

// Availability values of one published server (plan §4.5). "probing" is never
// published by a generation: a generation either holds a client or it does not.
const (
	AvailabilityAvailable   = "available"
	AvailabilityUnavailable = "unavailable"
)

// Health reports one configured server's status and availability. An unknown
// server reports false.
func (a *Assembly) Health(serverID string) (ServerHealth, bool) {
	server, ok := a.servers[serverID]
	if !ok {
		return ServerHealth{}, false
	}
	health := ServerHealth{Availability: AvailabilityUnavailable}
	if server.available {
		health.Availability = AvailabilityAvailable
	}
	if a.snapshot != nil {
		for _, row := range a.snapshot.Servers {
			if row.ServerID == serverID {
				health.Status = row.CatalogStatus
				health.Reason = row.Reason
				health.LastSuccessAt = row.LastSuccessAt
				break
			}
		}
	}
	return health, true
}

// Pins are the resolved pinned prerequisite tools of this generation, in
// configured order.
func (a *Assembly) Pins() []core.ResolvedPin {
	return append([]core.ResolvedPin(nil), a.pins...)
}

// PinnedNames reports the public names of this generation's resolved pins.
func (a *Assembly) PinnedNames() map[string]bool {
	names := make(map[string]bool, len(a.pins))
	for _, pin := range a.pins {
		if pin.Binding == nil {
			continue
		}
		names[core.PublicName(pin.PinnedTool.ServerID, pin.PinnedTool.RawName)] = true
	}
	return names
}

// Acquire pins this generation for one call to serverID. It fails once the
// generation has been retired, so a caller that raced a reload re-reads the
// pointer instead of reaching a closed client. It also fails while this
// generation's own probe of the server has not succeeded, so an outage can
// never hand out a lease for dispatch (fail-closed, plan §4.5).
func (a *Assembly) Acquire(serverID string) (*Lease, bool) {
	server, ok := a.servers[serverID]
	if !ok {
		return nil, false
	}
	if !server.available {
		return nil, false
	}
	if !server.tracker.acquire() {
		return nil, false
	}
	return &Lease{server: server, tracker: server.tracker}, true
}

// Runtime is the single publication point of the bridge runtime. Every request
// reads one Assembly through it; a reload replaces that pointer once.
type Runtime struct {
	// commitMu serializes durable candidate writes with runtime acceptance.
	// Serving and projection admission use the separate coordinator barrier.
	commitMu        sync.Mutex
	current         atomic.Pointer[Assembly]
	coordinatorOnce sync.Once
	coordinator     *projectionCoordinator
	// startupPair is the initial candidate's (hashes, idMap) pair, seeded
	// by the first build and served until the first accepted publication
	// (F7 startup-window fallback).
	startupPair atomic.Pointer[CredentialPair]
}

// NewRuntime returns an empty runtime with no published generation.
func NewRuntime() *Runtime { return &Runtime{} }

// Current returns the published generation, or nil before the first reload.
func (r *Runtime) Current() *Assembly { return r.current.Load() }

// CredentialPair returns the serving (hashes, idMap) generation pair from
// ONE runtime.Current() load, so hashes and ids can never straddle a
// publication boundary. Before the first accepted publication it returns
// the startup pair seeded by the first build.
func (r *Runtime) CredentialPair() CredentialPair {
	if assembly := r.current.Load(); assembly != nil {
		return assembly.CredentialPair()
	}
	if pair := r.startupPair.Load(); pair != nil {
		ids := make(map[[32]byte]string, len(pair.CredentialIDs))
		for hash, id := range pair.CredentialIDs {
			ids[hash] = id
		}
		return CredentialPair{Hashes: append([][32]byte(nil), pair.Hashes...), CredentialIDs: ids}
	}
	return CredentialPair{}
}

// Acquire pins the published generation for one call to serverID.
func (r *Runtime) Acquire(serverID string) (*Lease, bool) {
	c := r.progressiveCoordinator()
	c.barrier.Lock()
	defer c.barrier.Unlock()
	assembly := r.current.Load()
	if assembly == nil || (c.acceptedKnown && c.acceptedGeneration != assembly.Generation()) {
		return nil, false
	}
	return assembly.Acquire(serverID)
}

// Lease is one in-flight call pinned to the exact server, endpoint, and
// dedicated client of the generation it was admitted on.
type Lease struct {
	server  ServerRuntime
	tracker *leaseTracker
	once    sync.Once
}

// Server returns the pinned server runtime the call must use.
func (l *Lease) Server() ServerRuntime { return l.server }

// Release ends the lease. It is idempotent; the last release of a retired
// generation triggers that generation's client close.
func (l *Lease) Release() { l.once.Do(func() { l.tracker.release() }) }

// leaseTracker drains one server's generation: new leases are refused once it
// is retired, and the client closes exactly once, after every lease admitted
// before retirement has been released.
type leaseTracker struct {
	mu      sync.Mutex
	leases  int
	retired bool
	closed  bool
	onDrain func()
}

func (t *leaseTracker) acquire() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.retired {
		return false
	}
	t.leases++
	return true
}

func (t *leaseTracker) release() {
	t.mu.Lock()
	t.leases--
	drain := t.retired && t.leases == 0 && !t.closed
	var onDrain func()
	if drain {
		t.closed = true
		onDrain = t.onDrain
		t.onDrain = nil
	}
	t.mu.Unlock()
	if onDrain != nil {
		go onDrain()
	}
}

// retire drains the generation: it refuses new leases and closes the client
// once the leases admitted before retirement have been released. A generation
// with no outstanding lease closes immediately.
func (t *leaseTracker) retire(onDrain func()) {
	t.mu.Lock()
	t.retired = true
	immediate := t.leases == 0 && !t.closed
	if immediate {
		t.closed = true
		t.onDrain = nil
	} else {
		t.onDrain = onDrain
	}
	t.mu.Unlock()
	if immediate {
		go onDrain()
	}
}

// buildMode distinguishes the two candidate admissions: a reload validates the
// whole membership and rejects the candidate on any failure, a refresh keeps
// every server's last known good catalog when its own discovery fails.
type buildMode int

const (
	buildReload buildMode = iota
	buildRefresh
	buildStartup
)

// String names the mode for operator-facing error text (plan §4.7/§4.10).
func (m buildMode) String() string {
	switch m {
	case buildRefresh:
		return "refresh"
	case buildStartup:
		return "startup"
	default:
		return "reload"
	}
}

// buildInput is one candidate build of a published generation.
type buildInput struct {
	mode      buildMode
	previous  *Assembly
	candidate *config.Config
	deps      ReloadDeps
	// reason classifies one server's discovery failure into the finite status
	// vocabulary. Refresh only; a reload rejects the candidate instead.
	reason func(server config.Server, err error) string
	// durable is the validated snapshot of the previous run. Startup admits
	// each server from it without contacting any upstream (plan §4.5).
	durable *storage.Snapshot
}

// serverOutcome records how one configured server resolved in a build.
type serverOutcome struct {
	id string
	// failed marks a server whose own discovery failed.
	failed bool
	reason string
	// notProbed marks a cold-admission server this process has not contacted
	// yet; restored says whether a complete catalog came back from disk.
	notProbed bool
	restored  bool
}

type pinBlocker struct {
	server        string
	tool          string
	propertyPath  string
	blockerClass  string
	failureReason string
}

type pinResolutionError struct {
	blockers        []pinBlocker
	discoveredTools map[string][]string
}

func (e *pinResolutionError) Error() string { return "unresolved mandatory pins" }

func resolveCandidatePins(candidate *config.Config, catalog *core.Bridge, definitions map[string][]core.ToolDefinition, outcomes []serverOutcome) ([]core.ResolvedPin, *pinResolutionError) {
	discoveryFailures := make(map[string]string, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.failed {
			discoveryFailures[outcome.id] = safePinDiscoveryCause(outcome.reason)
		}
	}

	resolved := make([]core.ResolvedPin, 0, len(candidate.Pins))
	blockers := make([]pinBlocker, 0)
	serversWithMissingPins := make(map[string]struct{})
	for index, configured := range candidate.Pins {
		serverID, toolName := configured["server"], configured["tool"]
		binding, ok := catalog.Binding(core.PublicName(serverID, toolName))
		if !ok {
			blocker := pinBlocker{
				server:       serverID,
				tool:         toolName,
				propertyPath: fmt.Sprintf("pins[%d]", index),
				blockerClass: "tool_absent",
			}
			if reason, failed := discoveryFailures[serverID]; failed {
				blocker.blockerClass = "server_unverified"
				blocker.failureReason = reason
			} else {
				serversWithMissingPins[serverID] = struct{}{}
			}
			blockers = append(blockers, blocker)
			continue
		}
		bindingCopy := binding
		resolved = append(resolved, core.ResolvedPin{
			PinnedTool: core.PinnedTool{ServerID: serverID, RawName: toolName},
			Binding:    &bindingCopy,
		})
	}
	if len(blockers) == 0 {
		return resolved, nil
	}

	discoveredTools := make(map[string][]string, len(serversWithMissingPins))
	for serverID := range serversWithMissingPins {
		names := make([]string, 0, len(definitions[serverID]))
		for _, definition := range definitions[serverID] {
			if validPinToolName(definition.RawName) {
				names = append(names, definition.RawName)
			}
		}
		sort.Strings(names)
		discoveredTools[serverID] = names
	}
	return nil, &pinResolutionError{blockers: blockers, discoveredTools: discoveredTools}
}

func safePinDiscoveryCause(reason string) string {
	switch reason {
	case RefreshReasonUnavailable, RefreshReasonDiscoveryFailed, RefreshReasonClientMissing:
		return reason
	default:
		return RefreshReasonDiscoveryFailed
	}
}

func validPinToolName(name string) bool {
	if name == "" {
		return false
	}
	for index := range len(name) {
		char := name[index]
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}

// Reload validates one candidate membership and, on success, publishes exactly
// one new generation (plan §4.10 steps 1-6). On any failure it returns an error
// and leaves the published generation, its catalog, its inbound token
// fingerprints, and its working clients exactly as they were; clients it
// created for the rejected candidate are closed.
func (r *Runtime) Reload(candidate *config.Config, deps ReloadDeps) (*Assembly, error) {
	if candidate == nil {
		return nil, errors.New("service: reload needs a candidate configuration")
	}
	if deps.Discover == nil || deps.NewClient == nil || deps.Now == nil {
		return nil, errors.New("service: reload needs discovery, client, and clock dependencies")
	}
	return r.build(buildInput{
		mode:      buildReload,
		previous:  r.current.Load(),
		candidate: candidate,
		deps:      deps,
	})
}

// AdmitStartup publishes the local generation this process starts from (plan
// §4.5/§4.7): every configured server gets its own dedicated client built from
// the CURRENT credentials and effective limits, its catalog is reconstructed
// from the durable snapshot, and no upstream is contacted. Availability is
// unavailable and a restored catalog is stale until an independent, bounded
// discovery probe advances that server, so no all-server startup barrier
// exists. A nil or unreadable durable snapshot simply admits every server with
// no catalog.
func (r *Runtime) AdmitStartup(candidate *config.Config, deps ReloadDeps, durable *storage.Snapshot) (*Assembly, error) {
	if candidate == nil {
		return nil, errors.New("service: startup needs a candidate configuration")
	}
	if deps.NewClient == nil || deps.Now == nil {
		return nil, errors.New("service: startup needs client and clock dependencies")
	}
	return r.build(buildInput{
		mode:      buildStartup,
		previous:  r.current.Load(),
		candidate: candidate,
		deps:      deps,
		durable:   durable,
	})
}

// build assembles and, unless any step fails, publishes the successor of the
// current generation. Nothing is published on failure (plan §4.10 step 4).
func (r *Runtime) build(in buildInput) (*Assembly, error) {
	previous := in.previous
	base := in.reconcileBase(previous)
	pending := pendingReinstatement(base, in.candidate.Servers)
	reinstated := reinstatedServers(base, in.candidate.Servers)
	if in.mode == buildRefresh && len(reinstated) != 0 {
		return nil, fmt.Errorf("service: refresh reinstatement invariant violated for server %q", reinstated[0])
	}
	if pending {
		if in.deps.Persist == nil {
			return nil, fmt.Errorf("service: %s reinstatement requires snapshot persistence", in.mode)
		}
		if in.deps.PersistPrompts == nil {
			return nil, fmt.Errorf("service: %s reinstatement requires prompt persistence", in.mode)
		}
		if in.mode == buildStartup && in.deps.LoadPrompts == nil {
			return nil, errors.New("service: startup reinstatement requires prompt loading")
		}
	}
	at := in.deps.Now().UTC()
	// Authorization generation pair (CR-19): the frozen policy comes from
	// the previous generation when one exists, else from this first
	// candidate with the startup SystemScope. Staged lifetime bindings are
	// a copy of the retained map; they reach the serving pair only if this
	// build is accepted and published, and are discarded otherwise.
	frozenPolicy := in.candidate.AuthorizationPolicy(in.deps.SystemScope)
	if previous != nil {
		frozenPolicy = clonePolicy(previous.authPolicy)
	}
	stagedBound := make(map[[32]byte]string)
	if previous != nil {
		for hash, id := range previous.boundValues {
			stagedBound[hash] = id
		}
	}
	servingIDs := make(map[[32]byte]string)
	for hash, id := range in.candidate.ClientTokenCredentialIDs() {
		if _, ok := frozenPolicy.Credentials[id]; !ok {
			continue
		}
		if bound, exists := stagedBound[hash]; exists {
			if bound == id {
				servingIDs[hash] = id
			}
			continue
		}
		stagedBound[hash] = id
		servingIDs[hash] = id
	}
	candidateDigest := in.candidate.AuthorizationDigest(frozenPolicy.SystemScope)
	if previous == nil && r.startupPair.Load() == nil {
		r.startupPair.Store(&CredentialPair{
			Hashes:        in.candidate.ClientTokenHashes(),
			CredentialIDs: servingIDs,
		})
	}
	next := &Assembly{
		generation:   1,
		fingerprint:  in.candidate.Fingerprint(),
		auth:         in.candidate.ClientTokenHashes(),
		catalog:      core.NewBridge(),
		servers:      make(map[string]ServerRuntime, len(in.candidate.Servers)),
		toolMetadata: cloneServerToolMetadata(in.candidate),

		authCredentialIDs: servingIDs,
		boundValues:       stagedBound,
		authPolicy:        frozenPolicy,
		authDigest:        candidateDigest,
	}
	if previous != nil {
		next.generation = previous.generation + 1
	}
	if previous != nil {
		next.prompts = previous.Prompts()
		next.promptEmbeddings = previous.PromptEmbeddings()
	}
	if in.mode == buildStartup && in.deps.LoadPrompts != nil {
		loaded, err := in.deps.LoadPrompts()
		if err != nil {
			if pending {
				if !errors.Is(err, storage.ErrNoSnapshot) {
					if in.deps.Logger != nil {
						in.deps.Logger.Log(observe.Entry{
							Level:     "warn",
							Event:     "internal_warning",
							Operation: "prompt_load",
							Outcome:   "degraded",
							Error:     observe.RuntimeErrorInfo("internal_error"),
						})
					}
					return nil, fmt.Errorf("service: startup load prompts: %w", err)
				}
			} else if in.deps.Logger != nil {
				in.deps.Logger.Log(observe.Entry{
					Level:     "warn",
					Event:     "internal_warning",
					Operation: "prompt_load",
					Outcome:   "degraded",
					Error:     observe.RuntimeErrorInfo("internal_error"),
				})
			}
		} else if loaded != nil {
			next.prompts = append([]storage.Prompt(nil), loaded.Prompts...)
			next.promptEmbeddings = clonePromptEmbeddings(loaded.Embeddings)
		}
	}
	// Candidate prompt seeding order (pinned): seed from the previous
	// generation or the loaded snapshot, then the explicit model-digest
	// filter on every build mode (startup included, so a model change can
	// never serve or persist a stale prompt vector), then the membership
	// filter carrying the embeddings with their rows. Per-server
	// IndexPrompts retention happens at the indexing phase below.
	next.promptEmbeddings = currentPromptEmbeddings(next.promptEmbeddings, in.deps.ModelIdentityDigest)
	next.prompts = promptsForServers(next.prompts, in.candidate.Servers)
	next.promptEmbeddings = promptEmbeddingsForPrompts(next.promptEmbeddings, next.prompts)

	// Resource seeding (pinned, R4/R6): a non-startup build seeds from the
	// previous generation; startup restores the durable rows before the
	// first refresh. Both then filter membership/disabled, and startup
	// additionally drops rows whose endpoint fingerprint no longer matches.
	if previous != nil {
		next.resources = previous.Resources()
	}
	if in.mode == buildStartup && in.deps.LoadResources != nil {
		loaded, err := in.deps.LoadResources()
		switch {
		case err == nil && loaded != nil:
			next.resources = append([]storage.Resource(nil), loaded.Resources...)
		case err != nil && !errors.Is(err, storage.ErrNoSnapshot):
			// Corrupt or untrusted rows degrade to empty, never fatal
			// (spec §8 mirrors the prompt load path).
			if in.deps.Logger != nil {
				in.deps.Logger.Log(observe.Entry{
					Level:     "warn",
					Event:     "internal_warning",
					Operation: "resource_load",
					Outcome:   "degraded",
					Error:     observe.RuntimeErrorInfo("internal_error"),
				})
			}
		}
	}
	next.resources = resourcesForServers(next.resources, in.candidate.Servers)
	if in.mode == buildStartup {
		for _, server := range in.candidate.Servers {
			fingerprint := endpointFingerprint(server.Endpoint)
			kept := make([]storage.Resource, 0, len(next.resources))
			for _, row := range next.resources {
				if row.ServerID != server.ID || row.EndpointFingerprint == fingerprint {
					kept = append(kept, row)
				}
			}
			next.resources = kept
		}
	}

	var created []core.Upstream
	published := false
	defer func() {
		if published || in.deps.Close == nil {
			return
		}
		for _, client := range created {
			_ = in.deps.Close(client)
		}
	}()

	configured := make([]storage.ConfiguredServer, 0, len(in.candidate.Servers))
	outcomes := make([]serverOutcome, 0, len(in.candidate.Servers))
	definitions := make(map[string][]core.ToolDefinition, len(in.candidate.Servers))
	for _, server := range in.candidate.Servers {
		credentials, ok := in.candidate.ServerCredentialFingerprint(server.ID)
		if !ok {
			return nil, fmt.Errorf("service: %s cannot identify credentials of server %q", in.mode, server.ID)
		}
		runtime := ServerRuntime{
			ID:          server.ID,
			Endpoint:    server.Endpoint,
			Credentials: credentials,
			tracker:     &leaseTracker{},
		}
		if held, ok := previousServer(previous, server.ID); ok && in.mode != buildStartup &&
			held.Endpoint == server.Endpoint && held.Credentials == credentials {
			runtime.Client = held.Client
		} else {
			if in.mode == buildRefresh {
				// A refresh never creates or rotates a client: membership and
				// credential changes belong to an atomic reload.
				return nil, fmt.Errorf("service: refresh cannot adopt a new client for server %q", server.ID)
			}
			// A reload and a cold startup both build a dedicated client from
			// the CURRENT credentials and effective limits; startup never
			// adopts a live client from a previous process generation.
			client, err := in.deps.NewClient(server)
			if err != nil {
				return nil, fmt.Errorf("service: %s client for server %q: %w", in.mode, server.ID, err)
			}
			runtime.Client = client
			created = append(created, client)
		}
		if server.PromptsDisabled {
			next.prompts = replaceServerPrompts(next.prompts, server.ID, nil)
		} else if in.mode != buildStartup && in.deps.DiscoverPrompts != nil {
			if discovered, err := in.deps.DiscoverPrompts(server); err == nil {
				next.prompts = replaceServerPrompts(next.prompts, server.ID, discovered)
			}
		}
		if server.ResourcesDisabled {
			// R7: an opted-out server contributes no rows in any generation,
			// so stale rows are purged across list, persistence, and lookup.
			next.resources = replaceServerResources(next.resources, server.ID, nil)
		}
		var defs []core.ToolDefinition
		if in.mode == buildStartup {
			// No upstream is contacted: the local generation serves whatever
			// complete catalog the previous run stored, and a server without
			// one stays empty until a probe succeeds (plan §4.5).
			defs = definitionsFromSnapshot(in.durable, server.ID, server.Endpoint)
			outcomes = append(outcomes, serverOutcome{
				id:        server.ID,
				notProbed: true,
				restored:  len(defs) > 0,
			})
		} else {
			discovered, err := in.deps.Discover(server)
			switch {
			case err == nil:
				defs = discovered
				runtime.available = true
				outcomes = append(outcomes, serverOutcome{id: server.ID})
			case in.mode == buildReload:
				return nil, fmt.Errorf("service: reload discovery for server %q: %w", server.ID, err)
			default:
				// A refresh isolates the outage: the server keeps its complete
				// last known good catalog, or stays empty when this generation
				// never had one, and the pass still advances the others.
				defs = serverDefinitions(previous, server.ID)
				reason := RefreshReasonDiscoveryFailed
				if in.reason != nil {
					reason = in.reason(server, err)
				}
				outcomes = append(outcomes, serverOutcome{id: server.ID, failed: true, reason: reason})
			}
			// R4/R5 (spec auto-decision): a server whose tool discovery
			// failed contributes no resource rows this generation, so peers
			// keep serving while the failed server clears.
			if !server.ResourcesDisabled && in.deps.DiscoverResources != nil {
				next.resources = replaceServerResources(next.resources, server.ID, nil)
				in.warnResourceDegraded()
			}
		}
		if err := next.catalog.Register(server.ID, server.Endpoint, defs); err != nil {
			return nil, fmt.Errorf("service: %s catalog for server %q: %w", in.mode, server.ID, err)
		}
		if in.mode != buildStartup && !server.ResourcesDisabled && in.deps.DiscoverResources != nil && runtime.available {
			rows, err := in.deps.DiscoverResources(server)
			if err != nil {
				// R5: a bound exceedance or malformed listing affects only
				// this server; the refresh still publishes its peers.
				next.resources = replaceServerResources(next.resources, server.ID, nil)
				in.warnResourceDegraded()
			} else {
				for i := range rows {
					rows[i].ServerID = server.ID
					rows[i].EndpointFingerprint = endpointFingerprint(server.Endpoint)
				}
				rows = storage.SortResourceRows(rows)
				next.resources = replaceServerResources(next.resources, server.ID, rows)
			}
		}
		definitions[server.ID] = defs
		next.servers[server.ID] = runtime
		configured = append(configured, storage.ConfiguredServer{
			ServerID:            server.ID,
			EndpointFingerprint: endpointFingerprint(server.Endpoint),
		})
	}
	sort.Slice(next.prompts, func(i, j int) bool {
		if next.prompts[i].ServerID != next.prompts[j].ServerID {
			return next.prompts[i].ServerID < next.prompts[j].ServerID
		}
		return next.prompts[i].RawName < next.prompts[j].RawName
	})
	next.resources = storage.SortResourceRows(next.resources)
	next.revision = next.catalog.Revision()
	dormantNow := DormantGrants(frozenPolicy, next.catalog.Bindings())
	next.dormantGrants = make(map[string]bool, len(dormantNow))
	for _, grant := range dormantNow {
		next.dormantGrants[grant.Key()] = true
	}

	if in.mode == buildStartup {
		// Startup contacts no upstream, so its catalog is only the durable
		// snapshot; a fresh generation defers pin resolution until its first
		// live refresh.
		next.pins = nil
	} else {
		resolvedPins, pinErr := resolveCandidatePins(in.candidate, next.catalog, definitions, outcomes)
		if pinErr != nil {
			return nil, fmt.Errorf("service: %s pins: %w", in.mode, pinErr)
		}
		resolvedPins, pinMetadata, err := applyServerMetadataDefaults(in.candidate, resolvedPins, definitions, in.mode)
		if err != nil {
			return nil, err
		}
		next.pins = resolvedPins
		next.pinMetadata = pinMetadata
	}

	snapshot, err := storage.Reconcile(base, storage.ReconcileInput{
		CreatedAt:               at,
		ConfigPublicFingerprint: next.fingerprint,
		CatalogRevision:         next.revision,
		ModelIdentityDigest:     in.deps.ModelIdentityDigest,
		Servers:                 configured,
	})
	if err != nil {
		return nil, fmt.Errorf("service: %s reconcile: %w", in.mode, err)
	}
	for _, serverID := range reinstated {
		next.prompts = replaceServerPrompts(next.prompts, serverID, nil)
		next.resources = replaceServerResources(next.resources, serverID, nil)
	}
	for _, outcome := range outcomes {
		switch {
		case outcome.failed:
			snapshot, err = storage.StampServerFailure(snapshot, outcome.id, outcome.reason, at)
		case outcome.notProbed && outcome.restored:
			snapshot, err = storage.StampServerFailure(snapshot, outcome.id, RefreshReasonNotProbed, at)
		case outcome.notProbed:
			snapshot, err = storage.StampServerEmpty(snapshot, outcome.id, at)
		default:
			snapshot, err = storage.StampServerSuccess(snapshot, outcome.id, at)
		}
		if err != nil {
			return nil, fmt.Errorf("service: %s stamp server %q: %w", in.mode, outcome.id, err)
		}
	}
	// Index this cycle's exact catalog into the durable rows and complete the
	// vectors it can reuse or recompute (plan §4.8/§4.9, AC-13): the snapshot
	// is where the published catalog and its vectors survive a restart, so a
	// candidate whose rows cannot be admitted is rejected instead of being
	// persisted partially.
	for _, server := range in.candidate.Servers {
		serverVocabulary := func(serverID, rawName string) []string {
			return effectiveVocabulary(server, rawName)
		}
		if len(definitions[server.ID]) > 0 {
			if next.vocabulary == nil {
				next.vocabulary = make(map[string][]string)
			}
			for _, def := range definitions[server.ID] {
				next.vocabulary[server.ID+"\x00"+def.RawName] = effectiveVocabulary(server, def.RawName)
			}
		}
		snapshot, err = storage.IndexTools(snapshot, server.ID, indexedToolRowsWithVocabulary(server.ID, definitions[server.ID], in.deps.IndexedTextMaxChars, serverVocabulary))
		if err != nil {
			return nil, fmt.Errorf("service: %s index server %q: %w", in.mode, server.ID, err)
		}
	}
	// Index prompts at the same phase as tools: each configured server's
	// final rows (after discovery, disabled clears, and the reinstatement
	// purge above) are re-rendered with their content hashes and passed
	// through IndexPrompts, which retains only vectors whose identity
	// survives with an equal hash. This drops vectors for changed and
	// removed prompts - and for purged servers - before completion.
	// Vectors for prompts the final row set no longer carries (removed,
	// disabled, or reinstated-purged above) drop with their rows before
	// retention, and every server's rows are pre-indexed so validating the
	// first server's replacement never sees a peer's raw discovered rows.
	next.promptEmbeddings = promptEmbeddingsForPrompts(next.promptEmbeddings, next.prompts)
	indexedPrompts := make([]storage.Prompt, 0, len(next.prompts))
	for _, server := range in.candidate.Servers {
		serverPrompts := make([]storage.Prompt, 0, len(next.prompts))
		for _, prompt := range next.prompts {
			if prompt.ServerID == server.ID {
				serverPrompts = append(serverPrompts, prompt)
			}
		}
		indexedPrompts = append(indexedPrompts, indexedPromptRows(server.ID, serverPrompts, in.deps.IndexedTextMaxChars)...)
	}
	promptSnapshot := &storage.PromptSnapshot{
		SchemaVersion: storage.PromptSchemaVersion,
		Prompts:       indexedPrompts,
		Embeddings:    next.promptEmbeddings,
	}
	for _, server := range in.candidate.Servers {
		serverPrompts := make([]storage.Prompt, 0, len(next.prompts))
		for _, prompt := range next.prompts {
			if prompt.ServerID == server.ID {
				serverPrompts = append(serverPrompts, prompt)
			}
		}
		promptSnapshot, err = storage.IndexPrompts(promptSnapshot, server.ID, indexedPromptRows(server.ID, serverPrompts, in.deps.IndexedTextMaxChars))
		if err != nil {
			return nil, fmt.Errorf("service: %s index prompts server %q: %w", in.mode, server.ID, err)
		}
	}
	next.prompts = promptSnapshot.Prompts
	next.promptEmbeddings = promptSnapshot.Embeddings
	if in.mode != buildStartup {
		// A cold local admission contacts no upstream, so it never asks the
		// embedding provider either; the first refresh completes the vectors.
		// Startup likewise embeds no prompts: it carries only the
		// digest-filtered loaded vectors indexed above.
		snapshot = in.fillVectors(snapshot)
		next.promptEmbeddings = in.fillPromptVectors(next.prompts, next.promptEmbeddings)
	}
	// Recompute the per-server tool-row coverage gauge at the build's
	// index-change/catalog-refresh/model-identity-change hook (R8/AC38): the
	// ratio covers exactly the rows valid for the live digest, so a model
	// change drops stale coverage and a failed pass never raises it. A cache
	// hit never reaches this path (CR7-5).
	if in.deps.Metrics != nil {
		for server, ratio := range embeddingCoverage(snapshot, in.deps.ModelIdentityDigest) {
			in.deps.Metrics.SetEmbeddingCoverage(server, ratio)
		}
	}
	// Keep slow persistence outside the serving barrier, but serialize it with
	// admission so a candidate that lost the expected-generation race is never
	// persisted.
	r.commitMu.Lock()
	defer r.commitMu.Unlock()
	if err := r.validateAcceptance(previous); err != nil {
		return nil, fmt.Errorf("service: %s accept runtime: %w", in.mode, err)
	}
	if pending {
		if in.deps.PersistResources != nil {
			if err := in.deps.PersistResources(&storage.ResourceSnapshot{
				SchemaVersion: storage.ResourceSchemaVersion,
				Resources:     storage.SortResourceRows(next.resources),
			}); err != nil {
				if in.deps.Logger != nil {
					in.deps.Logger.Log(observe.Entry{
						Level:     "warn",
						Event:     "internal_warning",
						Operation: "resource_persist",
						Outcome:   "degraded",
						Error:     observe.RuntimeErrorInfo("internal_error"),
					})
				}
				return nil, fmt.Errorf("service: %s persist resources: %w", in.mode, err)
			}
		}
		candidatePrompts := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: append([]storage.Prompt(nil), next.prompts...), Embeddings: next.PromptEmbeddings()}
		if err := in.deps.PersistPrompts(candidatePrompts); err != nil {
			if in.deps.Logger != nil {
				in.deps.Logger.Log(observe.Entry{
					Level:     "warn",
					Event:     "internal_warning",
					Operation: "prompt_persist",
					Outcome:   "degraded",
					Error:     observe.RuntimeErrorInfo("internal_error"),
				})
			}
			return nil, fmt.Errorf("service: %s persist prompts: %w", in.mode, err)
		}
		if err := in.deps.Persist(snapshot); err != nil {
			return nil, fmt.Errorf("service: %s persist: %w", in.mode, err)
		}
	} else {
		if in.deps.Persist != nil {
			if err := in.deps.Persist(snapshot); err != nil {
				return nil, fmt.Errorf("service: %s persist: %w", in.mode, err)
			}
		}
		if in.mode != buildStartup && in.deps.PersistPrompts != nil {
			candidatePrompts := &storage.PromptSnapshot{SchemaVersion: storage.PromptSchemaVersion, Prompts: append([]storage.Prompt(nil), next.prompts...), Embeddings: next.PromptEmbeddings()}
			if err := in.deps.PersistPrompts(candidatePrompts); err != nil {
				if in.deps.Logger != nil {
					in.deps.Logger.Log(observe.Entry{
						Level:     "warn",
						Event:     "internal_warning",
						Operation: "prompt_persist",
						Outcome:   "degraded",
						Error:     observe.RuntimeErrorInfo("internal_error"),
					})
				}
				if previous != nil {
					next.prompts = previous.Prompts()
					next.promptEmbeddings = previous.PromptEmbeddings()
				}
			}
		}
		if in.mode != buildStartup && in.deps.PersistResources != nil {
			if err := in.deps.PersistResources(&storage.ResourceSnapshot{
				SchemaVersion: storage.ResourceSchemaVersion,
				Resources:     storage.SortResourceRows(next.resources),
			}); err != nil {
				if in.deps.Logger != nil {
					in.deps.Logger.Log(observe.Entry{
						Level:     "warn",
						Event:     "internal_warning",
						Operation: "resource_persist",
						Outcome:   "degraded",
						Error:     observe.RuntimeErrorInfo("internal_error"),
					})
				}
				if previous != nil {
					// A persistence fallback restores the previous
					// generation's rows, so serving stays consistent with
					// what resources.json last durably held.
					next.resources = previous.Resources()
				}
			}
		}
	}
	next.snapshot = snapshot

	if err := r.accept(next, previous); err != nil {
		return nil, fmt.Errorf("service: %s accept runtime: %w", in.mode, err)
	}
	published = true
	retirePrevious(previous, next, in.deps)
	if previous != nil && in.deps.Logger != nil {
		before := make(map[string]int)
		for _, binding := range previous.catalog.Bindings() {
			before[binding.ServerID]++
		}
		after := make(map[string]int)
		for _, binding := range next.catalog.Bindings() {
			after[binding.ServerID]++
		}
		serverIDs := make([]string, 0, len(before)+len(after))
		for serverID := range before {
			serverIDs = append(serverIDs, serverID)
		}
		for serverID := range after {
			if _, ok := before[serverID]; !ok {
				serverIDs = append(serverIDs, serverID)
			}
		}
		sort.Strings(serverIDs)
		for _, serverID := range serverIDs {
			toolsBefore, toolsAfter := before[serverID], after[serverID]
			var level, event, outcome string
			switch {
			case toolsBefore > 0 && toolsAfter == 0:
				level, event, outcome = "warn", "catalog_server_removed", "degraded"
			case toolsBefore == 0 && toolsAfter > 0:
				level, event, outcome = "info", "catalog_server_admitted", "success"
			default:
				continue
			}
			in.deps.Logger.Log(observe.Entry{
				Level:      level,
				Event:      event,
				Server:     serverID,
				Generation: next.generation,
				Operation:  "publish",
				Outcome:    outcome,
				Fields: map[string]any{
					"previous_generation": previous.generation,
					"catalog_revision":    next.revision,
					"tools_before":        toolsBefore,
					"tools_after":         toolsAfter,
				},
			})
		}
	}
	// Restart-only authorization (R9): a digest-changing reload publishes
	// its catalog/token rotation but keeps the frozen snapshot, and warns
	// once; a token-value-only (digest-equal) reload never warns. Dormant
	// grants warn only when newly noticed at this publication.
	if in.deps.Logger != nil {
		if previous != nil && candidateDigest != previous.authDigest {
			in.deps.Logger.Log(observe.Entry{
				Level:     "warn",
				Event:     "authorization_reload_ignored",
				Operation: "reload",
				Outcome:   "degraded",
			})
		}
		for _, grant := range dormantNow {
			if previous != nil && previous.dormantGrants[grant.Key()] {
				continue
			}
			in.deps.Logger.Log(observe.Entry{
				Level:     "warn",
				Event:     "authorization_grant_dormant",
				Server:    grant.Server,
				Operation: "reload",
				Outcome:   "degraded",
			})
		}
	}
	if in.deps.Logger != nil {
		for _, serverID := range reinstated {
			in.deps.Logger.Log(observe.Entry{
				Level:     "warn",
				Event:     "binding_reinstated",
				Server:    serverID,
				Operation: in.mode.String(),
				Outcome:   "degraded",
			})
		}
	}
	return next, nil
}

// fillPromptVectors completes the indexed prompt rows with the vectors of
// the prompts that have no current one, mirroring fillVectors for tools: a
// nil embedder, an empty missing set, or a failed/unusable pass keeps the
// retained (already digest-filtered) set, so a stale-digest record can
// never survive a bad pass.
func (in buildInput) fillPromptVectors(prompts []storage.Prompt, embeddings []storage.Embedding) []storage.Embedding {
	documents := missingPromptVectors(prompts, embeddings, in.deps.ModelIdentityDigest, in.deps.IndexedTextMaxChars)
	if in.deps.Embed == nil || len(documents) == 0 {
		return embeddings
	}
	embedded, err := in.deps.Embed(documents)
	in.recordDocumentEmbedding(documents, err, embedded)
	if err != nil || len(embedded) == 0 {
		return embeddings
	}
	return mergePromptVectors(prompts, embeddings, in.deps.ModelIdentityDigest, embedded)
}

func promptsForServers(prompts []storage.Prompt, servers []config.Server) []storage.Prompt {
	allowed := make(map[string]bool, len(servers))
	for _, server := range servers {
		if !server.PromptsDisabled {
			allowed[server.ID] = true
		}
	}
	filtered := make([]storage.Prompt, 0, len(prompts))
	for _, prompt := range prompts {
		if allowed[prompt.ServerID] {
			filtered = append(filtered, prompt)
		}
	}
	return filtered
}

func replaceServerPrompts(current []storage.Prompt, serverID string, replacement []storage.Prompt) []storage.Prompt {
	updated := make([]storage.Prompt, 0, len(current)+len(replacement))
	for _, prompt := range current {
		if prompt.ServerID != serverID {
			updated = append(updated, prompt)
		}
	}
	for _, prompt := range replacement {
		if prompt.ServerID == serverID {
			updated = append(updated, prompt)
		}
	}
	return updated
}

// resourcesForServers filters resource rows to the configured, non-opted-out
// membership of this build (R1/R7).
func resourcesForServers(resources []storage.Resource, servers []config.Server) []storage.Resource {
	allowed := make(map[string]bool, len(servers))
	for _, server := range servers {
		if !server.ResourcesDisabled {
			allowed[server.ID] = true
		}
	}
	filtered := make([]storage.Resource, 0, len(resources))
	for _, row := range resources {
		if allowed[row.ServerID] {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// replaceServerResources swaps one server's rows for the replacement,
// returning a new slice; the input is never mutated.
func replaceServerResources(current []storage.Resource, serverID string, replacement []storage.Resource) []storage.Resource {
	updated := make([]storage.Resource, 0, len(current)+len(replacement))
	for _, row := range current {
		if row.ServerID != serverID {
			updated = append(updated, row)
		}
	}
	for _, row := range replacement {
		if row.ServerID == serverID {
			updated = append(updated, row)
		}
	}
	return updated
}

// warnResourceDegraded emits the bounded per-server resource-discovery
// degradation record: operation refresh, outcome degraded, no URI, name,
// or title (spec §7).
func (in buildInput) warnResourceDegraded() {
	if in.deps.Logger != nil {
		in.deps.Logger.Log(observe.Entry{
			Level:     "warn",
			Event:     "internal_warning",
			Operation: "refresh",
			Outcome:   "degraded",
			Error:     observe.RuntimeErrorInfo("internal_error"),
		})
	}
}

// reconcileBase is the durable snapshot a build reconciles its membership
// against: the in-memory snapshot of the generation it supersedes, or - for a
// startup admission, which supersedes no live generation - the validated
// snapshot of the previous run, so that run's exact catalog, vectors, and
// tombstones survive the restart instead of being dropped (plan §4.5/§4.9,
// AC-13/AC-15/AC-16).
func (in buildInput) reconcileBase(previous *Assembly) *storage.Snapshot {
	if in.mode == buildStartup && in.durable != nil {
		return in.durable
	}
	return previousSnapshot(previous)
}
func pendingReinstatement(base *storage.Snapshot, servers []config.Server) bool {
	if base == nil {
		return false
	}
	for _, binding := range base.Bindings {
		if !binding.Retired {
			continue
		}
		for _, server := range servers {
			if server.ID == binding.ServerID {
				return true
			}
		}
	}
	return false
}

func reinstatedServers(base *storage.Snapshot, servers []config.Server) []string {
	if base == nil {
		return nil
	}
	var reinstated []string
	for _, binding := range base.Bindings {
		if !binding.Retired {
			continue
		}
		for _, server := range servers {
			if server.ID == binding.ServerID {
				reinstated = append(reinstated, binding.ServerID)
				break
			}
		}
	}
	sort.Strings(reinstated)
	return reinstated
}

// definitionsFromSnapshot reconstructs one server's exact tool definitions from
// the durable snapshot of the previous run, and only while the server's
// endpoint still matches the durable binding: a changed endpoint must not
// serve the cache of the endpoint it left behind, so it admits empty until a
// probe rebuilds its catalog. The four fields a definition is hashed from
// survive the round trip byte-exactly in canonical form, so a restored catalog
// keeps its public names and revision (plan §4.9, AC-13).
func definitionsFromSnapshot(snapshot *storage.Snapshot, serverID string, endpoint string) []core.ToolDefinition {
	if snapshot == nil {
		return nil
	}
	expected := endpointFingerprint(endpoint)
	var binding *storage.Binding
	for index := range snapshot.Bindings {
		if snapshot.Bindings[index].ServerID == serverID {
			binding = &snapshot.Bindings[index]
			break
		}
	}
	if binding == nil || binding.Retired || binding.EndpointFingerprint != expected {
		return nil
	}
	var defs []core.ToolDefinition
	for _, row := range snapshot.Tools {
		if row.ServerID != serverID {
			continue
		}
		def := core.ToolDefinition{
			RawName:      row.RawName,
			Description:  row.Description,
			InputSchema:  row.InputSchema,
			OutputSchema: row.OutputSchema,
		}
		if row.Metadata != nil {
			def.Metadata = row.Metadata.Clone()
		}
		defs = append(defs, def)
	}
	return defs
}

// serverDefinitions returns one server's exact tool definitions from a
// published generation, or nothing when that generation never held the server.
func serverDefinitions(previous *Assembly, serverID string) []core.ToolDefinition {
	if previous == nil || previous.catalog == nil {
		return nil
	}
	var defs []core.ToolDefinition
	for _, binding := range previous.catalog.Bindings() {
		if binding.ServerID == serverID {
			defs = append(defs, binding.Def)
		}
	}
	return defs
}

// Drain retires the published generation, so every dedicated client closes once
// its in-flight leases release. It is the process shutdown path: the runtime
// publishes nothing afterwards.
func (r *Runtime) Drain(deps ReloadDeps) {
	assembly := r.current.Load()
	if assembly == nil {
		return
	}
	retirePrevious(assembly, &Assembly{servers: map[string]ServerRuntime{}}, deps)
}

// retirePrevious drains the generations a publication superseded: every server
// the new generation does not carry forward is retired, and its client closes
// after the last lease admitted before the swap is released.
func retirePrevious(previous, next *Assembly, deps ReloadDeps) {
	if previous == nil {
		return
	}
	for serverID, server := range previous.servers {
		if carried, ok := next.servers[serverID]; ok && carried.Client == server.Client {
			// The client lives on in the new generation: the retired
			// generation still refuses new leases, but drains without
			// closing a client the successor still owns.
			server.tracker.retire(func() {})
			continue
		}
		server.tracker.retire(clientCloser(deps, server.Client))
	}
}

// clientCloser returns the drain callback of one retired client.
func clientCloser(deps ReloadDeps, client core.Upstream) func() {
	return func() {
		if deps.Close != nil {
			_ = deps.Close(client)
		}
	}
}

func previousServer(assembly *Assembly, serverID string) (ServerRuntime, bool) {
	if assembly == nil {
		return ServerRuntime{}, false
	}
	return assembly.Server(serverID)
}

func previousSnapshot(assembly *Assembly) *storage.Snapshot {
	if assembly == nil {
		return nil
	}
	return assembly.snapshot
}

func endpointFingerprint(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}
