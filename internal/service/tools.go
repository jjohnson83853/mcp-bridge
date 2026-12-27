package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// ToolSurfaceConfig carries the non-secret search settings of the tool
// surface. A nil Provider is a supported configuration: search degrades to
// keyword mode with a finite reason (plan §4.4/§4.8).
type ToolSurfaceConfig struct {
	Search   search.Config
	Provider search.Provider
	Model    search.ModelIdentity
	PageSize int

	// Logger receives the tool surface's own terminal observability records.
	// A nil Logger is a supported configuration: the surface serves with
	// request observability disabled rather than failing validation.
	Logger          *observe.Logger
	RetainedResults func() config.RetainedResultBounds
	Metrics         *observe.Metrics

	// Policy is the immutable startup authorization snapshot. The zero
	// value (!Enabled) preserves legacy behavior.
	Policy auth.Policy
	// Resolver resolves the per-request principal at every seam. Nil is
	// supported: no principal resolves (denied when Policy is Enabled).
	Resolver auth.PrincipalResolver
	// DenialRecorder emits the single authorization record+metric per
	// target-policy refusal. Nil derives one from Logger/Metrics.
	DenialRecorder *observe.AuthorizationDenialRecorder
	// PromptSource supplies prompt name -> server definitions for the
	// prompts/list server filter. Nil fails closed when Enabled.
	PromptSource PromptDefinitionSource
	// ResourceSource supplies bridge resource URI -> server definitions for
	// the resources/list server filter. Nil fails closed when Enabled.
	ResourceSource ResourceDefinitionSource

	// TransitionStore is the injected durable store carrying co-occurrence
	// transitions (DC-19: the already-open production store, never a
	// directory and never a second Open). Nil disables transitions (cold,
	// today behavior for zero-value test constructions).
	TransitionStore *storage.Store
}

// PromptDefinitions maps a prompt name to its owning server id.
type PromptDefinitions map[string]string

// PromptDefinitionSource supplies a snapshot of prompt definitions. T5's
// PromptSurface satisfies it; T4 tests stub it.
type PromptDefinitionSource interface {
	Definitions() PromptDefinitions
}

const codeInsufficientScope = "insufficient_scope"

// ToolSurface registers and serves the bridge's five built-in tools. Every handler
// reads the published generation at call time, so a reload is observed without
// re-registering the tool list.
type ToolSurface struct {
	runtime       *Runtime
	cfg           ToolSurfaceConfig
	logger        *observe.Logger
	processSecret [32]byte
	pageSize      int

	searchTopKDefault int
	searchTopKMax     int

	cached   *search.Searcher
	cacheKey string
	results  *resultStore

	mu                            sync.Mutex
	resultMu                      sync.Mutex
	server                        *mcp.Server
	builtinTools                  []*mcp.Tool
	receivingMiddlewareRegistered bool
	testBeforeExposureAdmission   func()
	testExposureAdmissionSink     func(exposureAdmissionRejection)
	testAfterExposureAdmission    func(projectionOwner)
	testAfterDiscoveryAdmission   func()
	projectionOnce                sync.Once
	coordinator                   *projectionCoordinator
	publisherOwner                projectionOwner
	denyRecorder                  *observe.AuthorizationDenialRecorder

	// transitionMu serializes session last-tool state and the synchronous
	// persist-then-apply recording path. lastByOwner is bounded at
	// maxTransitionOwners with oldest-owner eviction.
	transitionMu   sync.Mutex
	lastByOwner    map[projectionOwner]string
	lastOwnerOrder []projectionOwner
}

// maxTransitionOwners bounds session last-tool state (DC-6).
const maxTransitionOwners = 1024

// sessionIDOf is the ONE guarded SDK-session-id extractor for every seam:
// a nil request, nil session interface, or typed-nil *mcp.ServerSession
// yields "" (branch 0); otherwise sess.ID(). Raw GetSession().ID() calls
// are prohibited at seams (typed-nil unsafe).
func sessionIDOf(req mcp.Request) string {
	if req == nil {
		return ""
	}
	switch r := req.(type) {
	case *mcp.CallToolRequest:
		if r == nil {
			return ""
		}
	case *mcp.ListToolsRequest:
		if r == nil {
			return ""
		}
	case *mcp.ListPromptsRequest:
		if r == nil {
			return ""
		}
	case *mcp.GetPromptRequest:
		if r == nil {
			return ""
		}
	}
	session := req.GetSession()
	if session == nil {
		return ""
	}
	if serverSession, ok := session.(*mcp.ServerSession); ok {
		if serverSession == nil {
			return ""
		}
	}
	return session.ID()
}

// resolvePrincipal resolves the caller principal via Resolve(ctx,
// sessionIDOf(req)) before any barrier section. A nil resolver resolves
// no principal.
func (t *ToolSurface) resolvePrincipal(ctx context.Context, req mcp.Request) (*auth.Principal, bool) {
	if t == nil || t.cfg.Resolver == nil {
		return nil, false
	}
	return t.cfg.Resolver.Resolve(ctx, sessionIDOf(req))
}

func (t *ToolSurface) allowsTool(p *auth.Principal, serverID, rawTool string) bool {
	return t.cfg.Policy.Allows(p, serverID, rawTool)
}

func (t *ToolSurface) allowsServer(p *auth.Principal, serverID string) bool {
	return t.cfg.Policy.AllowsServer(p, serverID)
}

// searchEligible builds the always-installed search eligibility predicate
// over one captured generation. A prompt is returned only when it is
// get-able: (1) present in the assembly prompt set, (2) its server is
// present and available this generation, (3) the server client implements
// the prompt fetcher prompts/get asserts, (4) its stored Arguments are
// publishable, and (5) when policy is enabled, the principal is allowed
// that server (the prompts/get server-level rule, never the per-tool
// rule). Disabled and unready servers therefore exclude prompts even
// when policy is disabled. For tools the predicate is exactly HEAD: the
// per-tool rule when policy is enabled, unrestricted when it is not.
func (t *ToolSurface) searchEligible(p *auth.Principal, assembly *Assembly) func(serverID, rawName, kind string) bool {
	type promptKey struct{ serverID, rawName string }
	prompts := make(map[promptKey]storage.Prompt, len(assembly.Prompts()))
	for _, prompt := range assembly.Prompts() {
		prompts[promptKey{prompt.ServerID, prompt.RawName}] = prompt
	}
	return func(serverID, rawName, kind string) bool {
		if kind == search.KindPrompt {
			prompt, ok := prompts[promptKey{serverID, rawName}]
			if !ok {
				return false
			}
			server, ok := assembly.Server(serverID)
			if !ok {
				return false
			}
			health, ok := assembly.Health(serverID)
			if !ok || health.Availability != AvailabilityAvailable {
				return false
			}
			if _, ok := server.Client.(promptFetcher); !ok {
				return false
			}
			if !promptArgumentsPublishable(prompt.Arguments) {
				return false
			}
			if t.cfg.Policy.Enabled && !t.allowsServer(p, serverID) {
				return false
			}
			return true
		}
		if !t.cfg.Policy.Enabled {
			return true
		}
		return t.allowsTool(p, serverID, rawName)
	}
}

func denialKind(p *auth.Principal) string {
	if p == nil {
		return ""
	}
	switch p.Kind {
	case auth.PrincipalOAuth:
		return "oauth"
	case auth.PrincipalStatic:
		return "static"
	default:
		return ""
	}
}

func denialSubject(p *auth.Principal) string {
	if p == nil {
		return ""
	}
	if p.Subject != "" {
		return p.Subject
	}
	return p.CredentialID
}

// emitAuthorizationDenial records exactly one authorization denial for a
// target-policy refusal (recorder carries server/tool fields; the wire
// refusal itself stays payload-free). Silent discovery filtering never
// calls this.
func (t *ToolSurface) emitAuthorizationDenial(p *auth.Principal, operation, serverID, rawTool, requestID, operationID, corrState string, start time.Time) {
	t.contributeOperation(requestID, operationID, "not_attempted")
	recorder := t.denyRecorder
	if recorder == nil {
		recorder = t.cfg.DenialRecorder
	}
	if recorder == nil && (t.logger != nil || t.cfg.Metrics != nil) {
		recorder = observe.NewAuthorizationDenialRecorder(t.logger, t.cfg.Metrics)
	}
	if recorder == nil {
		return
	}
	recorder.RecordAuthorizationDenial(observe.AuthorizationDenial{
		Operation:        operation,
		AuthKind:         denialKind(p),
		Subject:          denialSubject(p),
		Server:           serverID,
		Tool:             rawTool,
		RequestID:        requestID,
		OperationID:      operationID,
		CorrelationState: corrState,
		Duration:         time.Since(start),
	})
}

func insufficientScopeResult() *mcp.CallToolResult {
	return errorResult(codeInsufficientScope, "insufficient scope", core.ExecutionNotStarted)
}

// filterPromptList silently drops prompts whose owning server the
// principal may not use. When Enabled, a nil source or unknown prompt
// name fails closed (hidden).
func (t *ToolSurface) filterPromptList(p *auth.Principal, prompts []*mcp.Prompt) []*mcp.Prompt {
	if !t.cfg.Policy.Enabled {
		return prompts
	}
	if t.cfg.PromptSource == nil {
		return nil
	}
	defs := t.cfg.PromptSource.Definitions()
	filtered := make([]*mcp.Prompt, 0, len(prompts))
	for _, prompt := range prompts {
		if prompt == nil {
			continue
		}
		serverID, ok := defs[prompt.Name]
		if !ok || !t.allowsServer(p, serverID) {
			continue
		}
		filtered = append(filtered, prompt)
	}
	return filtered
}

// filterResourceList drops resources whose owning server the principal may
// not use and sorts the remainder deterministically by bridge URI. When
// Enabled, a nil source or unknown URI fails closed (hidden).
func (t *ToolSurface) filterResourceList(p *auth.Principal, resources []*mcp.Resource) []*mcp.Resource {
	defs := ResourceDefinitions(nil)
	if t.cfg.Policy.Enabled {
		if t.cfg.ResourceSource == nil {
			return nil
		}
		defs = t.cfg.ResourceSource.Definitions()
	}
	filtered := make([]*mcp.Resource, 0, len(resources))
	for _, resource := range resources {
		if resource == nil {
			continue
		}
		if t.cfg.Policy.Enabled {
			serverID, ok := defs[resource.URI]
			if !ok || !t.allowsServer(p, serverID) {
				continue
			}
		}
		filtered = append(filtered, resource)
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].URI < filtered[j].URI })
	return filtered
}

// NewToolSurface validates the tool surface's own configuration.
func NewToolSurface(runtime *Runtime, cfg ToolSurfaceConfig) (*ToolSurface, error) {
	if runtime == nil {
		return nil, errors.New("service: tool surface needs a runtime")
	}
	if cfg.Model.Dimensions <= 0 {
		return nil, errors.New("service: tool surface needs the embedding model dimensions")
	}

	topKDefault, topKMax := cfg.Search.EffectiveBounds()

	surface := &ToolSurface{
		runtime:           runtime,
		cfg:               cfg,
		logger:            cfg.Logger,
		searchTopKDefault: topKDefault,
		searchTopKMax:     topKMax,
		denyRecorder:      cfg.DenialRecorder,
	}
	if surface.denyRecorder == nil && (cfg.Logger != nil || cfg.Metrics != nil) {
		surface.denyRecorder = observe.NewAuthorizationDenialRecorder(cfg.Logger, cfg.Metrics)
	}
	if _, err := rand.Read(surface.processSecret[:]); err != nil {
		return nil, fmt.Errorf("service: process secret initialization: %w", err)
	}
	if cfg.PageSize > 0 {
		surface.pageSize = cfg.PageSize
	} else {
		surface.pageSize = mcp.DefaultPageSize
	}
	surface.lastByOwner = make(map[projectionOwner]string)
	if cfg.TransitionStore != nil {
		surface.loadStartupTransitions()
	}
	return surface, nil
}

// loadStartupTransitions loads transitions.json through the injected store:
// an absent file is silent cold (no warn, no counter, DC-37); a corrupt or
// oversized file warns with failure=unusable_file and a read error with
// failure=read, both at operation=startup (DC-43). Never fatal.
func (t *ToolSurface) loadStartupTransitions() {
	store := t.cfg.TransitionStore
	switch err := store.LoadTransitions(); {
	case err == nil:
		if t.cfg.Metrics != nil {
			t.cfg.Metrics.SetTransitionsEntries(store.TransitionEntryCount())
		}
	case errors.Is(err, storage.ErrNoSnapshot):
		// Silent cold.
	default:
		failure := "read"
		if errors.Is(err, storage.ErrTransitionsUnusable) {
			failure = "unusable_file"
		}
		t.recordTransitionDegraded("startup", failure)
	}
}

// recordTransitionDegraded emits the single warn record + failure counter
// for one degraded transition-store episode. The record never claims a disk
// outcome (no rolled-back language for uncertain commits, DC-40/DC-54).
func (t *ToolSurface) recordTransitionDegraded(operation, failure string) {
	if t.cfg.Metrics != nil {
		t.cfg.Metrics.RecordTransitionStoreFailure()
	}
	if t.logger != nil {
		t.logger.Log(observe.Entry{
			Level:     "warn",
			Event:     "transition_store_degraded",
			Operation: operation,
			Outcome:   "degraded",
			Fields:    map[string]any{"failure": failure},
		})
	}
}

// recordTransition is the shared synchronous persist-then-apply hook for the
// two success boundaries (call_tool and the pinned direct path). Only after
// durable acknowledgement does the increment enter the acked snapshot that
// search reads; a pre-rename failure rolls it back and a post-rename sync
// failure holds it uncertain, suppressed from ranking in every session
// until reconciliation (DC-21/DC-40/DC-54). The session last tool advances
// on every successful call, including self-repeats and degraded persists.
func (t *ToolSurface) recordTransition(owner projectionOwner, canonicalName string) {
	store := t.cfg.TransitionStore
	if store == nil || canonicalName == "" {
		return
	}
	t.transitionMu.Lock()
	defer t.transitionMu.Unlock()
	prev, hasPrev := t.lastByOwner[owner]
	outcome := storage.TransitionAcked
	if hasPrev && prev != canonicalName {
		outcome = store.RecordTransition(prev, canonicalName)
	}
	t.setLastLocked(owner, canonicalName)
	if outcome != storage.TransitionAcked {
		t.recordTransitionDegraded("call_tool", "write")
		return
	}
	if hasPrev && prev != canonicalName && t.cfg.Metrics != nil {
		t.cfg.Metrics.SetTransitionsEntries(store.TransitionEntryCount())
	}
}

func (t *ToolSurface) setLastLocked(owner projectionOwner, canonicalName string) {
	if t.lastByOwner == nil {
		t.lastByOwner = make(map[projectionOwner]string)
	}
	if _, exists := t.lastByOwner[owner]; !exists {
		t.lastOwnerOrder = append(t.lastOwnerOrder, owner)
		for len(t.lastOwnerOrder) > maxTransitionOwners {
			oldest := t.lastOwnerOrder[0]
			t.lastOwnerOrder = t.lastOwnerOrder[1:]
			delete(t.lastByOwner, oldest)
		}
	}
	t.lastByOwner[owner] = canonicalName
}

// sessionAdjustmentsFor builds the search session inputs for one owner: the
// session last tool, the acked transition counts out of it (uncertain
// candidates are never handed to search, DC-54), and the kind-gated
// exposure predicate over the owner's current projection targets.
func (t *ToolSurface) sessionAdjustmentsFor(owner projectionOwner) (string, map[string]int, func(kind, serverID, rawName string) bool) {
	t.transitionMu.Lock()
	prev := t.lastByOwner[owner]
	t.transitionMu.Unlock()
	var transitions map[string]int
	if store := t.cfg.TransitionStore; store != nil && prev != "" {
		transitions = store.AckedTransitionsFor(prev)
	}
	targets := t.exposedTargets(owner)
	exposed := func(kind, serverID, rawName string) bool {
		if kind != search.KindTool {
			return false
		}
		_, ok := targets[logicalToolTarget{serverID: serverID, rawName: rawName}]
		return ok
	}
	return prev, transitions, exposed
}

func (t *ToolSurface) searchBounds() (topKDefault, topKMax int) {
	if t.searchTopKDefault != 0 && t.searchTopKMax != 0 {
		return t.searchTopKDefault, t.searchTopKMax
	}
	return t.cfg.Search.EffectiveBounds()
}

// boolPtr returns a fresh pointer for an advisory hint literal, so callers
// never share a mutable hint value.
func boolPtr(value bool) *bool { return &value }

var publicToolNamePattern = regexp.MustCompile(catalog.PublicToolNamePattern)

func renderBuiltinDescriptors(resolvedPins []core.ResolvedPin, topKDefault, topKMax int, omitPinnedEnumeration ...bool) []*mcp.Tool {
	omitPinned := len(omitPinnedEnumeration) > 0 && omitPinnedEnumeration[0]
	pinnedNames := make([]string, 0, len(resolvedPins))
	for _, pin := range resolvedPins {
		if pin.Binding == nil {
			continue
		}
		pinnedNames = append(pinnedNames, publishedToolName(pin.PinnedTool.ServerID, pin.PinnedTool.RawName))
	}
	sort.Strings(pinnedNames)

	searchDescription := "Search the bridge's indexed tools. Search results contain tool_name, a one-line bounded description, and score; full schemas are available only via describe_tool. Every search result carries read_only (true, false, or null when unknown); pass read_only to filter by it. Tools declared in your tools list MUST be invoked directly instead of searching. Unpinned tools remain discoverable through this tool."
	if len(pinnedNames) > 0 && !omitPinned {
		searchDescription = "Search the bridge's indexed tools. Search results contain tool_name, a one-line bounded description, and score; full schemas are available only via describe_tool. Every search result carries read_only (true, false, or null when unknown); pass read_only to filter by it. The following tools are already directly declared in your tools list and MUST be invoked directly instead of searching: " +
			strings.Join(pinnedNames, ", ") +
			". Unpinned tools remain discoverable through this tool."
	}

	return []*mcp.Tool{
		{
			Name:        catalog.ToolSearchTools,
			Description: searchDescription,
			InputSchema: catalog.SearchToolsInputSchema(topKDefault, topKMax),
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    true,
				DestructiveHint: boolPtr(false),
				IdempotentHint:  true,
				OpenWorldHint:   boolPtr(false),
			},
		},
		{
			Name:        catalog.ToolDescribeTool,
			Description: "Describe one indexed tool with its exact stored schema. DO NOT use this tool to discover input schemas for tools that are already declared in your tools list; invoke those tools directly. Use this tool only to inspect tool metadata, provenance, or unpinned tools.",
			InputSchema: catalog.DescribeToolInputSchema(),
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    true,
				DestructiveHint: boolPtr(false),
				IdempotentHint:  true,
				OpenWorldHint:   boolPtr(false),
			},
		},
		{
			Name:        catalog.ToolCallTool,
			Description: "Call one indexed upstream tool through the bridge. Directly declared tools in your active tools list MUST be invoked directly instead of calling this multiplexer. Use this tool only to invoke unpinned upstream tools discovered via search_tools.",
			InputSchema: catalog.CallToolInputSchema(),
			Annotations: &mcp.ToolAnnotations{
				DestructiveHint: boolPtr(true),
				IdempotentHint:  false,
				OpenWorldHint:   boolPtr(true),
			},
		},
		{
			Name:        catalog.ToolRetrieveResult,
			Description: "Retrieve a retained result page by handle and page number (default 1). The response identifies total_pages; over-ceiling results arrive as a bounded preview plus a handle whose pages reconstruct the retained bytes byte-for-byte when concatenated.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"handle": map[string]any{
						"type":    "string",
						"pattern": "^[A-Za-z0-9_-]{43}$",
					},
					"page": map[string]any{
						"type":    "integer",
						"minimum": 1,
						"default": 1,
					},
				},
				"required":             []string{"handle"},
				"additionalProperties": false,
			},
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    true,
				DestructiveHint: boolPtr(false),
				IdempotentHint:  true,
				OpenWorldHint:   boolPtr(false),
			},
		},
		{
			Name:        catalog.ToolExposeTools,
			Description: "Search results are not exposed automatically. Use expose_tools to declare up to 8 discovered tools into this session's tools list; configured pinned tools are already declared.",
			InputSchema: catalog.ExposeToolsInputSchema(),
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    false,
				DestructiveHint: boolPtr(false),
				IdempotentHint:  true,
				OpenWorldHint:   boolPtr(false),
			},
		},
		{
			Name:        catalog.ToolListCatalog,
			Description: "List the visible catalog as paged tool_name and read_only entries in stable order, so a client can rebuild a read-only allowlist from one catalog_revision without per-tool describe_tool calls.",
			InputSchema: catalog.ListCatalogInputSchema(),
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    true,
				DestructiveHint: boolPtr(false),
				IdempotentHint:  true,
				OpenWorldHint:   boolPtr(false),
			},
		},
	}
}

func (t *ToolSurface) registerBuiltinTools(server *mcp.Server, descriptors []*mcp.Tool) {
	for _, descriptor := range descriptors {
		switch descriptor.Name {
		case catalog.ToolSearchTools:
			server.AddTool(descriptor, t.searchTools)
		case catalog.ToolDescribeTool:
			server.AddTool(descriptor, t.describeTool)
		case catalog.ToolCallTool:
			server.AddTool(descriptor, t.callTool)
		case catalog.ToolRetrieveResult:
			server.AddTool(descriptor, t.retrieveResult)
		case catalog.ToolExposeTools:
			server.AddTool(descriptor, t.exposeTools)
		case catalog.ToolListCatalog:
			server.AddTool(descriptor, t.listCatalog)
		}
	}
}

func (t *ToolSurface) publishBuiltinTools(descriptors []*mcp.Tool) {
	t.mu.Lock()
	server := t.server
	previous := t.builtinTools
	t.mu.Unlock()
	if server == nil || sameBuiltinTools(previous, descriptors) {
		return
	}
	t.registerBuiltinTools(server, descriptors)
	t.mu.Lock()
	t.builtinTools = descriptors
	t.mu.Unlock()
}

// Register installs the bridge's built-in tools on server with their exact
// input schemas. It is not safe for concurrent use with tool calls.
func (t *ToolSurface) Register(server *mcp.Server) error {
	if server == nil {
		return errors.New("service: tool surface needs a server")
	}
	c := t.projectionCoordinator()
	c.publicationMu.Lock()
	defer c.publicationMu.Unlock()
	if err := c.attachServer(server); err != nil {
		return err
	}
	topKDefault, topKMax := t.searchBounds()
	descriptors := renderBuiltinDescriptors(nil, topKDefault, topKMax, t.cfg.Policy.Enabled)
	t.mu.Lock()
	t.server = server
	t.builtinTools = descriptors
	t.mu.Unlock()
	t.registerBuiltinTools(server, descriptors)
	return nil
}

// Published rebases pinned projections for every live owner after the runtime
// accepts an assembly. Reconciliation failures do not roll back accepted
// runtime state; delayed callbacks cannot regress the complete projection.
func (t *ToolSurface) Published(assembly *Assembly) error {
	if assembly == nil {
		return nil
	}
	t.projectionCoordinator()
	t.mu.Lock()
	server := t.server
	t.mu.Unlock()
	if server == nil {
		return nil
	}
	if err := t.publishProjection(t.publisherOwner, assembly); err != nil {
		return err
	}
	return nil
}

// callPinnedTool admits one direct invocation against the authenticated
// session's current projection and transfers its immutable execution tuple.
func (t *ToolSurface) callPinnedTool(ctx context.Context, req *mcp.CallToolRequest, registeredName string, registeredDescriptorKey []byte) (*mcp.CallToolResult, error) {
	var requestID string
	corrState := "unavailable"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		carrier := req.Extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
		if len(carrier) == 32 && validHex(carrier) {
			requestID = carrier
			corrState = "valid"
		}
	}
	operationID := observe.CorrelationID("")
	start := time.Now()
	owner, ownerOK := t.directRequestOwner(req)
	toolName := ""
	if req != nil && req.Params != nil {
		toolName = req.Params.Name
	}
	args := rawArguments(req)
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage(`{}`)
	}
	attribution := errorAttribution{toolName: boundedAttributionValue(toolName, maxAttributedToolNameBytes)}
	if !ownerOK {
		return t.rejectPinnedCall(ctx, requestID, operationID, corrState, start, codeUnknownTool, "unknown preloaded tool", "unknown_tool", attribution)
	}
	principal, _ := t.resolvePrincipal(ctx, req)

	coordinator := t.projectionCoordinator()
	coordinator.barrier.Lock()
	assembly := t.runtime.current.Load()
	var projection *toolProjection
	var projected projectedTool
	var lease *Lease
	failureCode, failureMessage, failureReason := "", "", ""
	switch {
	case assembly == nil:
		failureCode, failureMessage, failureReason = codeBackendUnavailable, "no catalog generation is published", "backend_unavailable"
	case toolName != registeredName:
		failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
	case !coordinator.acceptedKnown || coordinator.acceptedGeneration != assembly.Generation():
		failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
	default:
		_, live := coordinator.liveOwners[owner]
		projection = coordinator.projections[owner]
		registration := coordinator.union[toolName]
		if projection != nil {
			projected, _ = projectedToolAt(projection, toolName)
		}
		switch {
		case !live || projection == nil || projection.owner != owner || projection.runtimeGeneration != assembly.Generation():
			failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
		case registration == nil || projected.binding == nil || !hasProjectionReference(registration, owner):
			failureCode, failureMessage, failureReason = codeUnknownTool, "unknown preloaded tool", "unknown_tool"
		case registration.target != projected.target || projected.target.serverID != projected.binding.ServerID || projected.target.rawName != projected.binding.RawName:
			failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
		case !sameToolDescriptorKey(registration.descriptorKey, registeredDescriptorKey) || !sameToolDescriptorKey(projected.descriptorKey, registeredDescriptorKey):
			failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
		case !bytes.Equal(projected.inputSchema, projected.binding.Def.InputSchema):
			failureCode, failureMessage, failureReason = codeCatalogChanged, "the catalog revision changed", "catalog_changed"
		default:
			// Capture only under the barrier; the lease is acquired
			// after the policy check below (no Acquire inside the barrier).
		}
	}
	coordinator.barrier.Unlock()

	if failureCode != "" {
		if projected.binding != nil {
			attribution.server = projected.binding.ServerID
		}
		return t.rejectPinnedCall(ctx, requestID, operationID, corrState, start, failureCode, failureMessage, failureReason, attribution)
	}
	if !t.allowsTool(principal, projected.binding.ServerID, projected.binding.RawName) {
		// Policy-only leg: exactly one authorization record via the
		// recorder, superseding the rejectPinnedCall warn for this leg.
		t.emitAuthorizationDenial(principal, "call_tool", projected.binding.ServerID, projected.binding.RawName, requestID, operationID, corrState, start)
		return insufficientScopeResult(), nil
	}
	lease, acquired := assembly.Acquire(projected.binding.ServerID)
	if !acquired {
		attribution.server = projected.binding.ServerID
		return t.rejectPinnedCall(ctx, requestID, operationID, corrState, start, codeBackendUnavailable, "the server of this tool is draining", "backend_busy", attribution)
	}
	// Re-validate the captured generation/binding after Acquire.
	coordinator.barrier.Lock()
	current := coordinator.projections[owner]
	registration := coordinator.union[toolName]
	revalidated := coordinator.acceptedKnown && coordinator.acceptedGeneration == assembly.Generation() &&
		t.runtime.current.Load() == assembly &&
		current != nil && current.owner == owner && current.runtimeGeneration == assembly.Generation() &&
		registration != nil && registration.target == projected.target &&
		sameToolDescriptorKey(registration.descriptorKey, registeredDescriptorKey)
	if revalidated {
		fresh, found := projectedToolAt(current, toolName)
		revalidated = found && fresh.target == projected.target &&
			fresh.binding != nil && fresh.binding.ServerID == projected.binding.ServerID &&
			fresh.binding.RawName == projected.binding.RawName &&
			sameToolDescriptorKey(fresh.descriptorKey, registeredDescriptorKey)
	}
	coordinator.barrier.Unlock()
	if !revalidated {
		lease.Release()
		attribution.server = projected.binding.ServerID
		return t.rejectPinnedCall(ctx, requestID, operationID, corrState, start, codeCatalogChanged, "the catalog revision changed", "catalog_changed", attribution)
	}
	contract := outputSchemaContract(projected.binding.ServerID, projected.binding.RawName, projected.binding.Def.OutputSchema)
	contract.schema = projected.binding.Def.OutputSchema
	contract.maxObject = projected.maxObject
	contract.wrapResult = projected.wrapResult
	contract.repairable = projected.repairable
	contract.servedName = projected.descriptor.Name
	contract.executionState = "executed"
	execution := boundDirectExecution{
		surface:      t,
		assembly:     assembly,
		target:       projected.target,
		binding:      projected.binding,
		inputSchema:  projected.inputSchema,
		lease:        lease,
		requestID:    requestID,
		operationID:  operationID,
		correlation:  corrState,
		requestStart: start,
		request:      req,
		contract:     contract,
	}
	result, err := t.callDirectExecution(ctx, execution, args)
	if err == nil && result != nil && !result.IsError {
		t.recordTransition(owner, core.PublicName(projected.binding.ServerID, projected.binding.RawName))
	}
	return result, err
}
func (t *ToolSurface) callDirectExecution(ctx context.Context, execution boundDirectExecution, args json.RawMessage) (*mcp.CallToolResult, error) {
	transferred := false
	defer func() {
		if !transferred {
			execution.lease.Release()
		}
	}()
	if coordinator := t.projectionCoordinator(); coordinator.testAfterDirectCapture != nil {
		coordinator.testAfterDirectCapture()
	}
	transferred = true
	return execution.call(ctx, args)
}

func (t *ToolSurface) directRequestOwner(req *mcp.CallToolRequest) (projectionOwner, bool) {
	if req == nil {
		return projectionOwner{}, false
	}
	sessionID := sessionIDOf(req)
	if sessionID == "" {
		t.projectionCoordinator()
		return t.publisherOwner, true
	}
	epoch, valid := requestExposureEpoch(req)
	if !valid {
		return projectionOwner{}, false
	}
	return projectionOwner{kind: projectionSession, sessionID: sessionID, epoch: epoch}, true
}

func hasProjectionReference(registration *unionTool, owner projectionOwner) bool {
	_, ok := registration.references[owner]
	return ok
}

func (t *ToolSurface) rejectPinnedCall(ctx context.Context, requestID, operationID, corrState string, start time.Time, code, message, reason string, attribution errorAttribution) (*mcp.CallToolResult, error) {
	t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", reason, attribution)
	return errorResultWithAttribution(code, message, core.ExecutionNotStarted, attribution), nil
}
func (t *ToolSurface) pinnedToolHandler(name string, registeredDescriptor *mcp.Tool) func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	registeredDescriptorKey := marshalToolDescriptor(registeredDescriptor)
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return t.callPinnedTool(ctx, req, name, registeredDescriptorKey)
	}
}

// searcher returns the searcher of the published generation, rebuilding it
// only when the generation's catalog, model identity or pin set changed so the
// search layer's own caches keep their value.
func (t *ToolSurface) searcher(assembly *Assembly) (*search.Searcher, error) {
	key := fmt.Sprintf("%d\x00%s\x00%s\x00%d", assembly.Generation(), assembly.CatalogRevision(), t.cfg.Model.Digest(), len(assembly.Pins()))
	t.mu.Lock()
	if t.cached != nil && t.cacheKey == key {
		cached := t.cached
		t.mu.Unlock()
		return cached, nil
	}
	t.mu.Unlock()
	cfg := t.cfg.Search
	cfg.Metrics = t.cfg.Metrics
	searcher, err := search.NewSearcher(t.snapshot(assembly), t.cfg.Provider, cfg)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.cached = searcher
	t.cacheKey = key
	t.mu.Unlock()
	return searcher, nil
}

// snapshot is the immutable search aggregate of one generation: the indexed
// tools are exactly the generation's published catalog bindings, and the
// vectors are the durable embeddings whose content and model identity still
// match them (plan §4.8/§4.9).
func (t *ToolSurface) snapshot(assembly *Assembly) search.Snapshot {
	result := search.Snapshot{
		Revision: assembly.CatalogRevision(),
		Model:    t.cfg.Model,
	}
	embeddings := map[string]storageEmbedding{}
	if durable := assembly.Snapshot(); durable != nil {
		for _, row := range durable.Embeddings {
			if row.ModelIdentityDigest != t.cfg.Model.Digest() {
				continue
			}
			embeddings[row.ToolIdentity] = storageEmbedding{contentHash: row.ContentHash, vector: row.Vector}
		}
	}
	pinned := assembly.PinnedNames()
	for _, binding := range assembly.catalog.Bindings() {
		vocabulary := assembly.vocabularyFor(binding.ServerID, binding.RawName)
		contentHash := search.ContentHashWithVocabulary(binding.RawName, binding.Def.Description, binding.Def.InputSchema, vocabulary, t.cfg.Search.EffectiveIndexedTextBudget())
		document := search.Document{
			ServerID:    binding.ServerID,
			RawName:     binding.RawName,
			PublicName:  core.PublicName(binding.ServerID, binding.RawName),
			Description: binding.Def.Description,
			InputSchema: binding.Def.InputSchema,
			Vocabulary:  vocabulary,
			Pinned:      pinned[core.PublicName(binding.ServerID, binding.RawName)],
			ReadOnly:    effectiveReadOnlyHint(assembly, &binding),
			Kind:        search.KindTool,
		}
		identity := storage.ToolIdentity(binding.ServerID, binding.RawName)
		if embedding, ok := embeddings[identity]; ok &&
			embedding.contentHash == contentHash &&
			len(embedding.vector) == t.cfg.Model.Dimensions {
			document.Vector = embedding.vector
		}
		result.Documents = append(result.Documents, document)
	}
	// Prompt documents join the same snapshot beside the tools: one per
	// publishable assembly prompt (unpublishable Arguments are skipped, so
	// they neither match nor count), carrying the stored public name and
	// the upstream description verbatim with the synthesized argument
	// schema. The retained vector attaches only when its digest-filtered
	// record still matches the recomputed formatter hash and the model
	// dimensions (defence in depth; the build filter already dropped
	// stale-digest rows).
	promptEmbeddings := map[string]storageEmbedding{}
	for _, row := range assembly.PromptEmbeddings() {
		if row.ModelIdentityDigest != t.cfg.Model.Digest() {
			continue
		}
		promptEmbeddings[row.ToolIdentity] = storageEmbedding{contentHash: row.ContentHash, vector: row.Vector}
	}
	for _, prompt := range assembly.Prompts() {
		if !promptArgumentsPublishable(prompt.Arguments) {
			continue
		}
		schema := promptIndexedSchema(prompt.Arguments)
		contentHash := search.ContentHash(prompt.RawName, prompt.Description, schema, t.cfg.Search.EffectiveIndexedTextBudget())
		document := search.Document{
			ServerID:    prompt.ServerID,
			RawName:     prompt.RawName,
			PublicName:  prompt.PublicName,
			Description: prompt.Description,
			InputSchema: schema,
			Pinned:      false,
			ReadOnly:    nil,
			Kind:        search.KindPrompt,
		}
		identity := storage.PromptIdentity(prompt.ServerID, prompt.RawName)
		if embedding, ok := promptEmbeddings[identity]; ok &&
			embedding.contentHash == contentHash &&
			len(embedding.vector) == t.cfg.Model.Dimensions {
			document.Vector = embedding.vector
		}
		result.Documents = append(result.Documents, document)
	}
	for _, serverID := range assembly.ServerIDs() {
		health, ok := assembly.Health(serverID)
		if !ok {
			continue
		}
		result.Backends = append(result.Backends, search.Backend{
			Server:        serverID,
			Status:        health.Status,
			Availability:  health.Availability,
			Reason:        health.Reason,
			Revision:      assembly.CatalogRevision(),
			LastSuccessAt: health.LastSuccessAt,
		})
	}
	return result
}

// storageEmbedding is one indexed embedding of the published snapshot.
type storageEmbedding struct {
	contentHash string
	vector      []float64
}

// searchTools answers one global search (plan §4.4).
func (t *ToolSurface) searchTools(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	request, err := search.DecodeRequest(rawArguments(req), t.cfg.Search)
	if err != nil {
		return failureResult(err), nil
	}
	assembly := t.runtime.Current()
	if assembly == nil {
		return errorResult(codeBackendUnavailable, "no catalog generation is published", core.ExecutionNotStarted), nil
	}
	principal, _ := t.resolvePrincipal(ctx, req)
	owner, ownerOK := t.directRequestOwner(req)
	if !ownerOK {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	searcher, err := t.searcher(assembly)
	if err != nil {
		return failureResult(err), nil
	}
	// The kind-aware predicate is installed on every call, policy enabled
	// or not: tools keep the HEAD rule (unrestricted unless enabled),
	// while prompts get-ability (availability, prompt-capable client,
	// publishability) applies even with policy disabled.
	eligible := t.searchEligible(principal, assembly)
	searchOpts := []search.SearchOption{search.WithEligibleFilter(eligible)}
	prevTool, transitions, exposed := t.sessionAdjustmentsFor(owner)
	searchOpts = append(searchOpts, search.WithSessionAdjustments(prevTool, transitions, exposed))
	response, err := searcher.Search(ctx, request, searchOpts...)
	if err != nil {
		return failureResult(err), nil
	}
	if t.cfg.Metrics != nil {
		if response.SessionBoosted {
			t.cfg.Metrics.RecordSessionAdjustment("boost")
		}
		if response.SessionDemoted {
			t.cfg.Metrics.RecordSessionAdjustment("demote")
		}
	}
	if response.CatalogRevision != assembly.CatalogRevision() {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	// Authorization already applied silently in eligibility before
	// ranking/truncation, so the authorized page backfills; the guard
	// loop below is defense-in-depth only (kind-aware, re-checking prompts
	// with the same predicate including publishability), and no denial
	// record/metric is emitted for hidden entries.
	filtered := response
	filtered.Results = make([]search.Result, 0, len(response.Results))
	for _, result := range response.Results {
		if eligible(result.Server, result.UpstreamName, result.Kind) {
			filtered.Results = append(filtered.Results, result)
		}
	}
	if !request.IncludeServers {
		filtered.Backends = nil
	}
	if t.cfg.Policy.Enabled {
		// Intersect the servers block and upstream degraded entries with
		// the principal-visible set: a server grant, or an allowed
		// published binding or get-able prompt (absent servers have none,
		// so they are visible only via a server grant). Global reasons
		// are unchanged. Backends are copied only for the opt-in branch;
		// the default path allocates no server rows.
		allowedBinding := map[string]bool{}
		if catalogBridge := assembly.Catalog(); catalogBridge != nil {
			for _, binding := range catalogBridge.Bindings() {
				if t.allowsTool(principal, binding.ServerID, binding.RawName) {
					allowedBinding[binding.ServerID] = true
				}
			}
		}
		for _, prompt := range assembly.Prompts() {
			if eligible(prompt.ServerID, prompt.RawName, search.KindPrompt) {
				allowedBinding[prompt.ServerID] = true
			}
		}
		visible := func(serverID string) bool {
			return t.allowsServer(principal, serverID) || allowedBinding[serverID]
		}
		if request.IncludeServers {
			filtered.Backends = make([]search.Backend, 0, len(response.Backends))
			for _, backend := range response.Backends {
				if visible(backend.Server) {
					filtered.Backends = append(filtered.Backends, backend)
				}
			}
		}
		filtered.DegradedReasons = make([]string, 0, len(response.DegradedReasons))
		for _, reason := range response.DegradedReasons {
			if serverID, ok := strings.CutPrefix(reason, "upstream_unavailable:"); ok {
				if visible(serverID) {
					filtered.DegradedReasons = append(filtered.DegradedReasons, reason)
				}
				continue
			}
			filtered.DegradedReasons = append(filtered.DegradedReasons, reason)
		}
	}
	payload := searchPayloadForCaller(filtered, response, t.cfg.Policy.Enabled, request.IncludeServers)
	raw, err := json.Marshal(payload)
	if err != nil {
		return errorResult(codeInternalError, "failed to marshal search response", core.ExecutionNotStarted), nil
	}
	if t.testAfterDiscoveryAdmission != nil {
		t.testAfterDiscoveryAdmission()
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: payload,
	}
	return t.boundedCallToolResult(req, result, "", errorAttribution{}, emptyContract()), nil
}

// resolveBinding locates a published binding by either the wire tool name or
// its derived public name (server/hash), so hybrid wire-name callers resolve
// to the same binding as public-hash callers. The second return value is the
// public tool name the binding was found under.
func resolveBinding(catalog *core.Bridge, toolName string) (*core.Binding, string, bool) {
	if catalog == nil {
		return nil, "", false
	}
	if binding, ok := catalog.Binding(toolName); ok {
		return &binding, toolName, true
	}
	if server, tool, ok := config.ParseWireToolName(toolName); ok {
		pub := core.PublicName(server, tool)
		if binding, ok := catalog.Binding(pub); ok {
			return &binding, pub, true
		}
	}
	return nil, "", false
}

// classifyLookupMiss derives the miss class from the published catalog.
func classifyLookupMiss(assembly *Assembly, toolName string) (kind, segment string) {
	serverID, _, ok := config.ParseWireToolName(toolName)
	if !ok {
		return "unparseable_name", ""
	}
	var catalog *core.Bridge
	if assembly != nil {
		catalog = assembly.catalog
	}
	if catalog != nil {
		for _, binding := range catalog.Bindings() {
			if binding.ServerID == serverID {
				return "unknown_tool", ""
			}
		}
	}
	// Absent-configured (D-B/D-A): no binding above means zero published
	// tools; a configured server whose status is not none was contacted
	// but published nothing.
	if assembly != nil {
		if health, ok := assembly.Health(serverID); ok && health.Status != storage.StatusNone {
			return "upstream_unavailable", serverID
		}
	}
	return "unknown_server", serverID
}

func (t *ToolSurface) describeOutputSchema(binding *core.Binding, requestedName string) json.RawMessage {
	target := logicalToolTarget{serverID: binding.ServerID, rawName: binding.RawName}
	coordinator := t.projectionCoordinator()
	coordinator.barrier.Lock()
	defer coordinator.barrier.Unlock()
	for _, entry := range coordinator.union {
		if entry.target != target {
			continue
		}
		schema, _ := entry.descriptor.OutputSchema.(json.RawMessage)
		return append(json.RawMessage(nil), schema...)
	}
	for _, projection := range coordinator.projections {
		for _, projected := range projection.byName {
			if projected.target == target {
				if !projected.repairable {
					return nil
				}
				return append(json.RawMessage(nil), binding.Def.OutputSchema...)
			}
		}
	}
	_, _, repairable := computePublicationVerdict(binding.Def.OutputSchema, requestedName, binding.ServerID)
	if !repairable {
		return nil
	}
	return append(json.RawMessage(nil), binding.Def.OutputSchema...)
}

// describeTool answers one exact stored definition (plan §4.4).
func (t *ToolSurface) describeTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var requestID string
	corrState := "unavailable"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		carrier := req.Extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
		if len(carrier) == 32 && validHex(carrier) {
			requestID = carrier
			corrState = "valid"
		}
	}
	operationID := observe.CorrelationID("")
	start := time.Now()
	principal, _ := t.resolvePrincipal(ctx, req)
	var wire struct {
		ToolName        string `json:"tool_name"`
		CatalogRevision string `json:"catalog_revision"`
	}
	if err := decodeStrict(rawArguments(req), &wire); err != nil {
		return errorResultWithAttribution(search.CodeInvalidArguments, "describe arguments are not a valid describe request", core.ExecutionNotStarted, errorAttribution{toolName: requestedToolName(rawArguments(req))}), nil
	}
	attribution := errorAttribution{toolName: boundedAttributionValue(wire.ToolName, maxAttributedToolNameBytes)}
	assembly := t.runtime.Current()
	if assembly == nil {
		return errorResultWithAttribution(codeBackendUnavailable, "no catalog generation is published", core.ExecutionNotStarted, attribution), nil
	}
	if wire.CatalogRevision == "" {
		wire.CatalogRevision = assembly.CatalogRevision()
	} else {
		if !isValidCatalogRevision(wire.CatalogRevision) {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "describe_tool", "invalid_arguments", attribution)
			return errorResultWithAttribution(search.CodeInvalidArguments, "catalog_revision is not a valid 64-character hexadecimal digest", core.ExecutionNotStarted, attribution), nil
		}
		if wire.CatalogRevision != assembly.CatalogRevision() {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "describe_tool", "catalog_changed", attribution)
			return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, attribution), nil
		}
	}
	owner, ownerOK := t.directRequestOwner(req)
	if !ownerOK {
		return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, attribution), nil
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, attribution), nil
	}
	binding, pub, ok := resolveBinding(assembly.catalog, wire.ToolName)
	if !ok {
		attribution.lookupMiss, attribution.missSegment = classifyLookupMiss(assembly, wire.ToolName)
		return errorResultWithAttribution(codeUnknownTool, "no such tool in the published catalog", core.ExecutionNotStarted, attribution), nil
	}
	attribution.server = binding.ServerID
	if !t.allowsTool(principal, binding.ServerID, binding.RawName) {
		t.emitAuthorizationDenial(principal, "describe_tool", binding.ServerID, binding.RawName, requestID, operationID, corrState, start)
		return insufficientScopeResult(), nil
	}
	health, _ := assembly.Health(binding.ServerID)
	pinnedNames := assembly.PinnedNames()
	payload := map[string]any{
		"server":            binding.ServerID,
		"catalog_revision":  assembly.CatalogRevision(),
		"availability":      health.Availability,
		"tool_name":         wire.ToolName,
		"upstream_name":     binding.RawName,
		"description":       binding.Def.Description,
		"pinned":            pinnedNames[pub],
		"validation_status": "supported",
	}
	if metadata := upstreamMetadataValue(binding.Def.Metadata); metadata != nil {
		payload["upstream_metadata"] = metadata
	}
	if pinnedNames[pub] {
		// Pinned tools answer with the generation's effective view: the
		// effective description and metadata (source → server defaults →
		// exact-tool exception) plus the provenance of every winning field
		// path. A pinned tool without a view has no applicable metadata
		// layer for its server, so it falls back to the source-effective
		// values with an explicit empty provenance list. An empty list
		// means no correction.
		effective, description, overrides, ok := assembly.PinMetadataView(binding.ServerID, binding.RawName)
		if ok {
			payload["description"] = description
			if overrides == nil {
				overrides = []MetadataOverrideField{}
			}
			payload["metadata_override_fields"] = overrides
			if effectiveView := upstreamMetadataValue(effective); effectiveView != nil {
				payload["metadata"] = effectiveView
			}
		} else {
			payload["metadata_override_fields"] = []MetadataOverrideField{}
			if sourceView := upstreamMetadataValue(binding.Def.Metadata); sourceView != nil {
				payload["metadata"] = sourceView
			}
		}
	} else if assembly.toolMetadata != nil {
		if metadata, hasMetadata := assembly.toolMetadata[binding.ServerID]; hasMetadata {
			toolPatch := metadata.tools[binding.RawName]
			if len(metadata.defaults) > 0 || len(toolPatch) > 0 {
				view, err := deriveToolMetadata(binding.Def, metadata.defaults, toolPatch)
				if err == nil {
					payload["description"] = view.Definition.Description
					payload["metadata_override_fields"] = view.OverrideFields
					if effectiveView := upstreamMetadataValue(view.Definition.Metadata); effectiveView != nil {
						payload["metadata"] = effectiveView
					}
				}
			}
		}
	}
	if schema := binding.Def.InputSchema; len(schema) > 0 {
		if err := catalog.ValidateSchemaDocument(string(schema)); err != nil {
			payload["validation_status"] = "unsupported"
			payload["validation_reason"] = "the stored input schema is not resolvable"
		}
		payload["input_schema"] = rawValue(t.presentSchema("describe_tool", schema))
	}
	if schema := t.describeOutputSchema(binding, wire.ToolName); len(schema) > 0 {
		payload["output_schema"] = rawValue(t.presentSchema("describe_tool", schema))
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return errorResultWithAttribution(codeInternalError, "failed to marshal describe response", core.ExecutionNotStarted, attribution), nil
	}
	if t.testAfterDiscoveryAdmission != nil {
		t.testAfterDiscoveryAdmission()
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, attribution), nil
	}
	t.contributeOperation(requestID, operationID, "not_attempted")
	if t.logger != nil {
		duration := time.Since(start)
		t.logger.Log(observe.Entry{
			Level:     "info",
			Event:     "mcp_complete",
			RequestID: requestID,
			Operation: "describe_tool",
			Duration:  duration,
			Outcome:   "success",
			Fields: map[string]any{
				"operation_id":      operationID,
				"mcp_method":        "tools_call",
				"correlation_state": corrState,
			},
		})
	}
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: payload,
	}
	return t.boundedCallToolResult(req, result, "", errorAttribution{toolName: boundedAttributionValue(wire.ToolName, maxAttributedToolNameBytes), server: binding.ServerID}, emptyContract()), nil
}

// listCatalogWire is the strict list_catalog argument shape. Limit and
// offset are pointers so an explicit zero limit rejects instead of falling
// back to the default.
type listCatalogWire struct {
	CatalogRevision string    `json:"catalog_revision"`
	Servers         *[]string `json:"servers"`
	Limit           *int      `json:"limit"`
	Offset          *int      `json:"offset"`
}

// listCatalog lists the principal-visible catalog as paged
// {tool_name, read_only} entries in stable public-name order.
func (t *ToolSurface) listCatalog(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var requestID string
	corrState := "unavailable"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		carrier := req.Extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
		if len(carrier) == 32 && validHex(carrier) {
			requestID = carrier
			corrState = "valid"
		}
	}
	operationID := observe.CorrelationID("")
	start := time.Now()
	principal, _ := t.resolvePrincipal(ctx, req)
	var wire listCatalogWire
	if err := decodeStrict(rawArguments(req), &wire); err != nil {
		t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_arguments")
		return errorResult(search.CodeInvalidArguments, "list_catalog arguments are not a valid list request", core.ExecutionNotStarted), nil
	}
	assembly := t.runtime.Current()
	if assembly == nil {
		return errorResult(codeBackendUnavailable, "no catalog generation is published", core.ExecutionNotStarted), nil
	}
	if wire.CatalogRevision == "" {
		wire.CatalogRevision = assembly.CatalogRevision()
	} else {
		if !isValidCatalogRevision(wire.CatalogRevision) {
			t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_arguments")
			return errorResult(search.CodeInvalidArguments, "catalog_revision is not a valid 64-character hexadecimal digest", core.ExecutionNotStarted), nil
		}
		if wire.CatalogRevision != assembly.CatalogRevision() {
			t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "catalog_changed")
			return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
		}
	}
	limit := 50
	if wire.Limit != nil {
		if *wire.Limit < 1 || *wire.Limit > 100 {
			t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_arguments")
			return errorResult(search.CodeInvalidArguments, "limit must be between 1 and 100", core.ExecutionNotStarted), nil
		}
		limit = *wire.Limit
	}
	offset := 0
	if wire.Offset != nil {
		if *wire.Offset < 0 {
			t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_arguments")
			return errorResult(search.CodeInvalidArguments, "offset must not be negative", core.ExecutionNotStarted), nil
		}
		offset = *wire.Offset
	}
	var servers map[string]bool
	if wire.Servers != nil && len(*wire.Servers) > 0 {
		if len(*wire.Servers) > 32 {
			t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_arguments")
			return errorResult(search.CodeInvalidArguments, "servers exceeds maximum of 32 entries", core.ExecutionNotStarted), nil
		}
		configured := make(map[string]bool, len(assembly.ServerIDs()))
		for _, serverID := range assembly.ServerIDs() {
			configured[serverID] = true
		}
		servers = make(map[string]bool, len(*wire.Servers))
		for _, serverID := range *wire.Servers {
			if !configured[serverID] {
				t.logAdmissionFailure(ctx, requestID, operationID, corrState, start, "list_catalog", "invalid_filter")
				return failureResult(&search.Failure{Code: search.CodeInvalidFilter, Message: "servers must name configured servers"}), nil
			}
			servers[serverID] = true
		}
	}
	owner, ownerOK := t.directRequestOwner(req)
	if !ownerOK {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	visible := make([]map[string]any, 0)
	if assembly.catalog != nil {
		for _, binding := range assembly.catalog.Bindings() {
			if servers != nil && !servers[binding.ServerID] {
				continue
			}
			if t.cfg.Policy.Enabled && !t.allowsTool(principal, binding.ServerID, binding.RawName) {
				continue
			}
			visible = append(visible, map[string]any{
				"tool_name": effectiveWireName(binding.ServerID, binding.RawName),
				"read_only": effectiveReadOnlyHint(assembly, &binding),
			})
		}
	}
	total := len(visible)
	page := make([]map[string]any, 0)
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		page = append(page, visible[offset:end]...)
	}
	payload := map[string]any{
		"catalog_revision": assembly.CatalogRevision(),
		"total_count":      total,
		"limit":            limit,
		"offset":           offset,
		"has_more":         offset+len(page) < total,
		"tools":            page,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return errorResult(codeInternalError, "failed to marshal list response", core.ExecutionNotStarted), nil
	}
	if t.testAfterDiscoveryAdmission != nil {
		t.testAfterDiscoveryAdmission()
	}
	if !t.discoveryOwnerValid(owner, assembly) {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	t.contributeOperation(requestID, operationID, "not_attempted")
	if t.logger != nil {
		t.logger.Log(observe.Entry{
			Level:     "info",
			Event:     "mcp_complete",
			RequestID: requestID,
			Operation: "list_catalog",
			Duration:  time.Since(start),
			Outcome:   "success",
			Fields: map[string]any{
				"operation_id":      operationID,
				"mcp_method":        "tools_call",
				"correlation_state": corrState,
			},
		})
	}
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: payload,
	}
	return t.boundedCallToolResult(req, result, "", errorAttribution{}, emptyContract()), nil
}

type exposeToolsWire struct {
	ToolNames       []string `json:"tool_names"`
	CatalogRevision string   `json:"catalog_revision"`
}

func (t *ToolSurface) exposeTools(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var requestID string
	corrState := "unavailable"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		carrier := req.Extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
		if len(carrier) == 32 && validHex(carrier) {
			requestID = carrier
			corrState = "valid"
		}
	}
	operationID := observe.CorrelationID("")
	start := time.Now()
	principal, _ := t.resolvePrincipal(ctx, req)

	var wire exposeToolsWire
	if err := decodeStrict(rawArguments(req), &wire); err != nil {
		return errorResult(search.CodeInvalidArguments, "expose_tools arguments are not a valid expose request", core.ExecutionNotStarted), nil
	}
	assembly := t.runtime.Current()
	if assembly == nil {
		return errorResult(codeBackendUnavailable, "no catalog generation is published", core.ExecutionNotStarted), nil
	}
	if wire.CatalogRevision == "" {
		wire.CatalogRevision = assembly.CatalogRevision()
	} else {
		if !isValidCatalogRevision(wire.CatalogRevision) {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, catalog.ToolExposeTools, "invalid_arguments", errorAttribution{})
			return errorResultWithAttribution(search.CodeInvalidArguments, "catalog_revision is not a valid 64-character hexadecimal digest", core.ExecutionNotStarted, errorAttribution{}), nil
		}
		if wire.CatalogRevision != assembly.CatalogRevision() {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, catalog.ToolExposeTools, "catalog_changed", errorAttribution{})
			return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, errorAttribution{}), nil
		}
	}
	owner, ownerOK := t.directRequestOwner(req)
	if !ownerOK || !t.discoveryOwnerValid(owner, assembly) {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	if owner.kind != projectionSession {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	if len(wire.ToolNames) == 0 || len(wire.ToolNames) > catalog.MaxExposeToolsPerRequest {
		return errorResult(search.CodeInvalidArguments, "tool_names must contain between 1 and 8 unique public tool names", core.ExecutionNotStarted), nil
	}
	seenNames := make(map[string]struct{}, len(wire.ToolNames))
	for _, name := range wire.ToolNames {
		if _, duplicate := seenNames[name]; duplicate || !publicToolNamePattern.MatchString(name) {
			return errorResultWithAttribution(search.CodeInvalidArguments, "tool_names must contain between 1 and 8 unique public tool names", core.ExecutionNotStarted, errorAttribution{toolName: name}), nil
		}
		seenNames[name] = struct{}{}
	}

	type resolvedTarget struct {
		binding    *core.Binding
		publicName string
	}
	targets := make(map[logicalToolTarget]resolvedTarget, len(wire.ToolNames))
	for _, name := range wire.ToolNames {
		binding, publicName, found := resolveBinding(assembly.catalog, name)
		if !found {
			lookupMiss, missSegment := classifyLookupMiss(assembly, name)
			attribution := errorAttribution{toolName: name, lookupMiss: lookupMiss, missSegment: missSegment}
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, catalog.ToolExposeTools, "unknown_tool", attribution)
			return errorResultWithAttribution(codeUnknownTool, "no such tool in the published catalog", core.ExecutionNotStarted, attribution), nil
		}
		target := logicalToolTarget{serverID: binding.ServerID, rawName: binding.RawName}
		if _, duplicate := targets[target]; !duplicate {
			targets[target] = resolvedTarget{binding: binding, publicName: publicName}
		}
	}

	// Atomic policy refusal: first by sorted input order, no commit.
	sortedNames := append([]string(nil), wire.ToolNames...)
	sort.Strings(sortedNames)
	for _, name := range sortedNames {
		binding, _, found := resolveBinding(assembly.catalog, name)
		if !found {
			continue
		}
		if !t.allowsTool(principal, binding.ServerID, binding.RawName) {
			t.emitAuthorizationDenial(principal, catalog.ToolExposeTools, binding.ServerID, binding.RawName, requestID, operationID, corrState, start)
			return insufficientScopeResult(), nil
		}
	}

	coordinator := t.projectionCoordinator()
	coordinator.barrier.Lock()
	previous := coordinator.projections[owner]
	coordinator.barrier.Unlock()
	if previous == nil {
		return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
	}
	pinnedNames := assembly.PinnedNames()
	pending := make(map[logicalToolTarget]struct{}, len(targets))
	declared := make([]string, 0, len(targets))
	exposed := make([]string, 0, len(targets))
	for target, resolved := range targets {
		if pinnedNames[resolved.publicName] {
			declared = append(declared, publishedToolName(resolved.binding.ServerID, resolved.binding.RawName))
			continue
		}
		name := effectiveWireName(resolved.binding.ServerID, resolved.binding.RawName)
		declared = append(declared, name)
		pending[target] = struct{}{}
		if _, alreadyDeclared := previous.interests[target]; !alreadyDeclared {
			exposed = append(exposed, name)
		}
	}
	sort.Strings(declared)
	sort.Strings(exposed)
	if len(pending) > 0 {
		if err := t.commitDiscovery(owner, assembly, pending); err != nil {
			if errors.Is(err, errAcceptedGenerationMismatch) {
				return errorResult(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted), nil
			}
			return failureResult(err), nil
		}
	}
	payload := map[string]any{
		"exposed":          exposed,
		"declared":         declared,
		"catalog_revision": assembly.CatalogRevision(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return errorResult(codeInternalError, "failed to marshal expose response", core.ExecutionNotStarted), nil
	}
	t.contributeOperation(requestID, operationID, "not_attempted")
	if t.logger != nil {
		t.logger.Log(observe.Entry{
			Level:     "info",
			Event:     "mcp_complete",
			RequestID: requestID,
			Operation: catalog.ToolExposeTools,
			Duration:  time.Since(start),
			Outcome:   "success",
			Fields: map[string]any{
				"operation_id":      operationID,
				"mcp_method":        "tools_call",
				"correlation_state": corrState,
			},
		})
	}
	result := &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: payload,
	}
	return t.boundedCallToolResult(req, result, "", errorAttribution{}, emptyContract()), nil
}

// logAdmissionFailure records a terminal rejection before any upstream dispatch.
func (t *ToolSurface) logAdmissionFailure(ctx context.Context, requestID, operationID, corrState string, start time.Time, operation string, reason string) {
	t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, operation, reason, errorAttribution{})
}

func (t *ToolSurface) logAdmissionFailureWithAttribution(ctx context.Context, requestID, operationID, corrState string, start time.Time, operation, reason string, attribution errorAttribution) {
	t.contributeOperation(requestID, operationID, "not_attempted")
	if t.logger == nil {
		return
	}
	fields := map[string]any{
		"operation_id":      operationID,
		"mcp_method":        "tools_call",
		"stage":             "tool_admission",
		"correlation_state": corrState,
	}
	if tool := boundedAttributionValue(attribution.toolName, maxAttributedToolNameBytes); tool != "" {
		fields["tool"] = tool
	}
	t.logger.Log(observe.Entry{
		Level:     "warn",
		Event:     "mcp_complete",
		RequestID: requestID,
		Server:    boundedAttributionValue(attribution.server, maxAttributedServerBytes),
		Operation: operation,
		Duration:  time.Since(start),
		Outcome:   "error",
		Error:     observe.RuntimeErrorInfo(reason),
		Fields:    fields,
	})
}

// validHex reports whether the provided string is a valid lowercase hexadecimal identifier.
func validHex(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
func isValidCatalogRevision(rev string) bool {
	return len(rev) == 64 && validHex(rev)
}

// callTool admits and forwards exactly one execution (plan §4.4/§4.5).
func (t *ToolSurface) callTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// Observability scope: the internal request identity rides the private
	// carrier the inbound edge attached to this POST and is never caller
	// controlled; the operation identity scopes this decoded tools/call
	// execution independently. A missing or invalid carrier leaves the
	// request identity empty and reports correlation as unavailable.
	var requestID string
	corrState := "unavailable"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		carrier := req.Extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
		if len(carrier) == 32 && validHex(carrier) {
			requestID = carrier
			corrState = "valid"
		}
	}
	operationID := observe.CorrelationID("")
	start := time.Now()
	principal, _ := t.resolvePrincipal(ctx, req)
	var wire struct {
		ToolName        string          `json:"tool_name"`
		CatalogRevision string          `json:"catalog_revision"`
		Arguments       json.RawMessage `json:"arguments"`
		Projection      json.RawMessage `json:"projection"`
	}
	if err := decodeStrict(rawArguments(req), &wire); err != nil {
		attribution := errorAttribution{toolName: requestedToolName(rawArguments(req))}
		t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "invalid_arguments", attribution)
		return errorResultWithAttribution(search.CodeInvalidArguments, "call arguments are not a valid call request", core.ExecutionNotStarted, attribution), nil
	}
	attribution := errorAttribution{toolName: boundedAttributionValue(wire.ToolName, maxAttributedToolNameBytes)}
	assembly := t.runtime.Current()
	if assembly == nil {
		t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "backend_unavailable", attribution)
		return errorResultWithAttribution(codeBackendUnavailable, "no catalog generation is published", core.ExecutionNotStarted, attribution), nil
	}
	// Revision admission precedes every other check, so a stale expected
	// revision is never answered with a schema verdict about the new catalog.
	if wire.CatalogRevision == "" {
		wire.CatalogRevision = assembly.CatalogRevision()
	} else {
		if !isValidCatalogRevision(wire.CatalogRevision) {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "invalid_arguments", attribution)
			return errorResultWithAttribution(search.CodeInvalidArguments, "catalog_revision is not a valid 64-character hexadecimal digest", core.ExecutionNotStarted, attribution), nil
		}
		if wire.CatalogRevision != assembly.CatalogRevision() {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "catalog_changed", attribution)
			return errorResultWithAttribution(codeCatalogChanged, "the catalog revision changed", core.ExecutionNotStarted, attribution), nil
		}
	}
	binding, pub, ok := resolveBinding(assembly.catalog, wire.ToolName)
	if !ok {
		attribution.lookupMiss, attribution.missSegment = classifyLookupMiss(assembly, wire.ToolName)
		t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "unknown_tool", attribution)
		return errorResultWithAttribution(codeUnknownTool, "no such tool in the published catalog", core.ExecutionNotStarted, attribution), nil
	}
	attribution.server = binding.ServerID
	if !t.allowsTool(principal, binding.ServerID, binding.RawName) {
		t.emitAuthorizationDenial(principal, "call_tool", binding.ServerID, binding.RawName, requestID, operationID, corrState, start)
		return insufficientScopeResult(), nil
	}
	health, _ := assembly.Health(binding.ServerID)
	if health.Availability != AvailabilityAvailable {
		t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "backend_unavailable", attribution)
		return errorResultWithAttribution(codeBackendUnavailable, "the server of this tool is not available", core.ExecutionNotStarted, attribution), nil
	}
	args := wire.Arguments
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage(`{}`)
	}
	_, projectionArgs := projectionRequestArgs(wire.Projection, args)
	fieldsBudget := maxProjectionFieldsBudget(16*67 + 1)
	if t.cfg.RetainedResults != nil {
		fieldsBudget = projectionFieldsBudget(t.cfg.RetainedResults())
	}
	preDecision, projectionErr := decideProjection(binding.ServerID, binding.RawName, projectionPath(projectionArgs), projectionArgs, 0, fieldsBudget)
	if projectionErr != nil {
		t.recordProjectionDecision(binding.ServerID, preDecision, "rejected", true)
		return errorResultWithAttribution(search.CodeInvalidArguments, projectionErr.Error(), core.ExecutionNotStarted, attribution), nil
	}

	if len(binding.Def.InputSchema) > 0 {
		if err := catalog.ValidateSchemaDocument(string(binding.Def.InputSchema)); err != nil {
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "unsupported_schema", attribution)
			return errorResultWithAttribution(codeUnsupportedSchema, "the stored input schema cannot be applied", core.ExecutionNotStarted, attribution), nil
		}
		if err := catalog.ValidateSchema(string(binding.Def.InputSchema), string(args)); err != nil {
			// The validator's own text may quote submitted values, so the
			// rejection is answered with a fixed, payload-free message.
			if path, ok := catalog.FirstInvalidPropertyPath(string(binding.Def.InputSchema), string(args)); ok {
				attribution.propertyPath = path
			}
			t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "invalid_arguments", attribution)
			return errorResultWithAttribution(search.CodeInvalidArguments, "arguments do not satisfy the tool's stored input schema", core.ExecutionNotStarted, attribution), nil
		}
	}

	lease, ok := assembly.Acquire(binding.ServerID)
	if !ok {
		t.logAdmissionFailureWithAttribution(ctx, requestID, operationID, corrState, start, "call_tool", "backend_busy", attribution)
		return errorResultWithAttribution(codeBackendUnavailable, "the server of this tool is draining", core.ExecutionNotStarted, attribution), nil
	}
	defer lease.Release()
	backendCallID := observe.CorrelationID("")
	backendStart := time.Now()
	envelope, dispatchErr := assembly.catalog.Dispatch(ctx, pub, wire.CatalogRevision, args, lease.Server().Client)
	if dispatchErr != nil {
		if t.logger != nil {
			outcome := "error"
			if dispatchErr.Code == "deadline_exceeded" {
				outcome = "timeout"
			}
			t.logger.Log(observe.Entry{
				Level:     "warn",
				Event:     "backend_complete",
				RequestID: requestID,
				Server:    binding.ServerID,
				Operation: "call_tool",
				Duration:  time.Since(backendStart),
				Outcome:   outcome,
				Error:     observe.RuntimeErrorInfo(dispatchErr.Code),
				Fields: map[string]any{
					"operation_id":    operationID,
					"backend_call_id": backendCallID,
					"tool":            core.PublicName(binding.ServerID, binding.RawName),
				},
			})
			t.logger.Log(observe.Entry{
				Level:     "warn",
				Event:     "mcp_complete",
				RequestID: requestID,
				Operation: "call_tool",
				Duration:  time.Since(start),
				Outcome:   "error",
				Error:     observe.RuntimeErrorInfo(dispatchErr.Code),
				Fields: map[string]any{
					"operation_id":     operationID,
					"mcp_method":       "tools_call",
					"mcp_message_kind": "request",
					"stage":            "backend_dispatch",
				},
			})
		}
		t.contributeOperation(requestID, operationID, upstreamStateFromDispatchCode(dispatchErr.Code))
		recordDispatchError(t.cfg.Metrics, binding.ServerID, dispatchErr)
		return errorResultWithAttribution(dispatchErr.Code, dispatchMessage(dispatchErr.Code), dispatchErr.ExecutionState, attribution), nil
	}
	upstream := decodeUpstreamResult(envelope.UpstreamResult)
	projectionResultDecision, projectionErr := transformProjectionResult(&upstream, preDecision, binding.ServerID, binding.RawName, projectionPath(projectionArgs), projectionArgs, fieldsBudget)
	if projectionErr != nil {
		t.recordProjectionDecision(binding.ServerID, projectionResultDecision, "rejected", true)
		return errorResultWithAttribution(search.CodeInvalidArguments, projectionErr.Error(), "executed", attribution), nil
	}
	if projectionDecisionDisclosed(projectionResultDecision) {
		outcome := "skipped"
		logEvent := projectionResultDecision.Reason != projectionReasonFullRequested && projectionResultDecision.Reason != projectionReasonUpstreamError
		if projectionResultDecision.Applied {
			outcome, logEvent = "applied", false
		}
		t.recordProjectionDecision(binding.ServerID, projectionResultDecision, outcome, logEvent)
	}

	// A healthy transport delivering a tool-reported failure keeps the
	// classes distinct: upstream succeeded transporting, the tool errored.
	if upstream.IsError {
		t.contributeOperation(requestID, operationID, "tool_error")
	} else {
		t.contributeOperation(requestID, operationID, "succeeded")
	}
	uCount, uText, uStructured := summarizeShape(upstream.Content, upstream.StructuredContent)
	if t.logger != nil {
		// The admitted dispatch is terminal evidence of its own boundary:
		// one record per actual upstream call, joined to the operation and
		// request scope by the fresh identities minted above. A healthy
		// transport delivering a tool-reported failure terminates as error.
		level, outcome := "info", "success"
		if upstream.IsError {
			level, outcome = "warn", "error"
		}
		fields := map[string]any{
			"operation_id":                 operationID,
			"correlation_state":            corrState,
			"backend_call_id":              backendCallID,
			"tool":                         core.PublicName(binding.ServerID, binding.RawName),
			"upstream_content_count":       uCount,
			"upstream_text_presence":       uText,
			"upstream_structured_presence": uStructured,
		}
		reason := "none"
		if upstream.IsError {
			reason = "tool_reported_error"
		}
		t.logger.Log(observe.Entry{
			Level:     level,
			Event:     "backend_complete",
			RequestID: requestID,
			Server:    binding.ServerID,
			Operation: "call_tool",
			Duration:  time.Since(backendStart),
			Outcome:   outcome,
			Error:     observe.RuntimeErrorInfo(reason),
			Fields:    fields,
		})
	}

	upstreamResultValue, err := multiplexerUpstreamResult(envelope.UpstreamResult, upstream, projectionResultDecision)
	if err != nil {
		return errorResultWithAttribution(codeInternalError, "the bridge could not encode the projected result", core.ExecutionUnknown, attribution), nil
	}
	payload := map[string]any{
		"server":          envelope.Server,
		"tool_name":       wire.ToolName,
		"request_id":      newRequestID(),
		"upstream_result": upstreamResultValue,
	}
	if projectionDecisionDisclosed(projectionResultDecision) {
		payload["projection"] = projectionDisclosure(projectionResultDecision)
	}
	if upstream.IsError && len(binding.Def.OutputSchema) > 0 {
		for key, value := range multiplexerFailureFields(upstream.Content, upstream.StructuredContent, binding.Def.OutputSchema, wire.ToolName, binding.ServerID) {
			if _, present := payload[key]; !present {
				payload[key] = value
			}
		}
	}
	fCount, fText, fStructured := summarizeShape(upstream.Content, payload)
	if t.logger != nil {
		// The decoded MCP operation is terminal evidence of its own boundary:
		// one record per tools/call the surface actually executed. A
		// tool-reported failure terminates at the backend_response stage.
		level, outcome := "info", "success"
		if upstream.IsError {
			level, outcome = "warn", "error"
		}
		fields := map[string]any{
			"operation_id":              operationID,
			"correlation_state":         corrState,
			"mcp_method":                "tools_call",
			"mcp_message_kind":          "request",
			"final_content_count":       fCount,
			"final_text_presence":       fText,
			"final_structured_presence": fStructured,
		}
		reason := "none"
		if upstream.IsError {
			reason = "tool_reported_error"
			fields["stage"] = "backend_response"
		}
		t.logger.Log(observe.Entry{
			Level:     level,
			Event:     "mcp_complete",
			RequestID: requestID,
			Operation: "call_tool",
			Duration:  time.Since(start),
			Outcome:   outcome,
			Error:     observe.RuntimeErrorInfo(reason),
			Fields:    fields,
		})
	}
	var upstreamCode string
	if upstreamResult, ok := payload["upstream_result"].(map[string]any); ok {
		if structuredContent, ok := upstreamResult["structuredContent"].(map[string]any); ok {
			upstreamCode, _ = structuredContent["code"].(string)
		}
	}
	result := &mcp.CallToolResult{
		Content:           upstream.Content,
		StructuredContent: payload,
		IsError:           upstream.IsError,
	}
	if !result.IsError {
		if transitionOwner, ownerOK := t.directRequestOwner(req); ownerOK {
			t.recordTransition(transitionOwner, core.PublicName(binding.ServerID, binding.RawName))
		}
	}
	identity := t.invocationIdentityForResult(
		req, binding.ServerID, binding.RawName, assembly.CatalogRevision(), args, upstream, projectionResultDecision,
	)
	if identity != nil {
		return t.boundedCallToolResultWithIdentity(req, result, upstreamCode, identity, attribution, emptyContract()), nil
	}
	if projectionDecisionDisclosed(projectionResultDecision) {
		return t.boundedCallToolResult(req, result, upstreamCode, attribution, emptyContract(), projectionResultDecision), nil
	}
	return t.boundedCallToolResult(req, result, upstreamCode, attribution, emptyContract()), nil
}

// summarizeShape inspects a tool result's content blocks and structured
// payload, reporting the block count and whether text or structured data
// is present. It feeds terminal logging without leaking payload contents.
func summarizeShape(content []mcp.Content, structured any) (int, string, string) {
	contentCount := len(content)
	textPresence := "absent"
	for _, c := range content {
		if _, ok := c.(*mcp.TextContent); ok {
			textPresence = "present"
			break
		}
	}
	structuredPresence := "absent"
	if structured != nil {
		structuredPresence = "present"
	}
	return contentCount, textPresence, structuredPresence
}

// decodeUpstreamResult reads the upstream's complete CallToolResult so the
// outer result preserves its content blocks and error flag unchanged.
func decodeUpstreamResult(raw json.RawMessage) mcp.CallToolResult {
	if len(raw) == 0 {
		return mcp.CallToolResult{}
	}
	var result mcp.CallToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return mcp.CallToolResult{}
	}
	return result
}

// effectiveWireName returns the semantic wire name when it fits the identifier
// contract, and the deterministic public hash otherwise.
func effectiveWireName(serverID, rawName string) string {
	wire := config.WireToolName(serverID, rawName)
	valid := len(wire) <= 64 && len(serverID) > 0 && len(serverID) <= 32 && len(rawName) > 0
	if valid {
		valid = serverID[0] >= 'a' && serverID[0] <= 'z'
	}
	for i := 1; valid && i < len(serverID); i++ {
		char := serverID[i]
		valid = char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-'
	}
	for i := 0; valid && i < len(rawName); i++ {
		char := rawName[i]
		valid = char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' || char == '_' || char == '-'
	}
	if !valid {
		return core.PublicName(serverID, rawName)
	}
	return wire
}

// publishedToolName returns the semantic wire name when the published grammar
// admits it, and the deterministic public hash otherwise.
func publishedToolName(serverID, rawName string) string {
	wire := config.WireToolName(serverID, rawName)
	if publicToolNamePattern.MatchString(wire) {
		return wire
	}
	return core.PublicName(serverID, rawName)
}

const (
	searchDescriptionMaxBytes              = 36
	searchDescriptionTruncationMarker      = "…"
	searchDescriptionTruncationPrefixBytes = searchDescriptionMaxBytes - len(searchDescriptionTruncationMarker)
)

func normalizeSearchDescription(description string) string {
	var normalized strings.Builder
	normalizedStarted := false
	pendingSpace := false
	for offset, r := range description {
		if r == ' ' || unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			if !normalizedStarted {
				normalized.Grow(len(description))
				normalized.WriteString(description[:offset])
				normalizedStarted = true
			}
			pendingSpace = normalized.Len() > 0
			continue
		}
		if !normalizedStarted {
			continue
		}
		if pendingSpace {
			normalized.WriteByte(' ')
			pendingSpace = false
		}
		normalized.WriteRune(r)
	}
	if !normalizedStarted {
		return description
	}
	return normalized.String()
}

func boundSearchDescription(description string) string {
	encodedBytes := 0
	prefixBytes := 0
	for offset := 0; offset < len(description); {
		r, size := utf8.DecodeRuneInString(description[offset:])
		encodedBytes += searchDescriptionJSONRuneBytes(r)
		if encodedBytes <= searchDescriptionTruncationPrefixBytes {
			prefixBytes = offset + size
		}
		offset += size
	}
	if encodedBytes <= searchDescriptionMaxBytes {
		return description
	}
	return description[:prefixBytes] + searchDescriptionTruncationMarker
}

func searchDescriptionJSONRuneBytes(r rune) int {
	switch r {
	case '"', '\\', '\b', '\f', '\n', '\r', '\t':
		return 2
	case '<', '>', '&', '\u2028', '\u2029':
		return 6
	}
	if r < 0x20 {
		return 6
	}
	return utf8.RuneLen(r)
}

// searchPayloadForCaller renders the (possibly filtered) results; when
// Enabled, match_count is omitted and truncated reflects the PRE-filter
// page (pre.MatchCount > len(pre.Results)). Root servers rows are rendered
// only when includeServers is true, and the shared backend slice is never
// sorted in place.
func searchPayloadForCaller(response, preFilter search.Response, enabled bool, includeServers bool) map[string]any {
	results := make([]map[string]any, 0, len(response.Results))
	for _, result := range response.Results {
		description := boundSearchDescription(normalizeSearchDescription(result.Description))
		if result.Kind == search.KindPrompt {
			// Prompt entries carry exactly seven fields: the prompt public
			// name (the raw upstream name is never exposed), the owning
			// server, the normalized/bounded upstream description, the
			// score, read_only null, kind prompt, and already_exposed
			// (always false: exposure is kind-gated to tools, DC-18).
			results = append(results, map[string]any{
				"tool_name":       result.ToolName,
				"server":          result.Server,
				"description":     description,
				"score":           result.Score,
				"read_only":       nil,
				"kind":            search.KindPrompt,
				"already_exposed": result.AlreadyExposed,
			})
			continue
		}
		toolName := effectiveWireName(result.Server, result.UpstreamName)
		results = append(results, map[string]any{
			"tool_name":       toolName,
			"description":     description,
			"score":           result.Score,
			"read_only":       result.ReadOnly,
			"kind":            result.Kind,
			"already_exposed": result.AlreadyExposed,
		})
	}
	reasons := make([]string, 0, len(response.DegradedReasons))
	reasons = append(reasons, response.DegradedReasons...)
	payload := map[string]any{
		"catalog_revision": response.CatalogRevision,
		"mode":             response.Mode,
		"degraded_reasons": reasons,
		"results":          results,
	}
	if includeServers {
		backends := make([]search.Backend, len(response.Backends))
		copy(backends, response.Backends)
		sort.Slice(backends, func(i, j int) bool { return backends[i].Server < backends[j].Server })
		servers := make([]map[string]any, 0, len(backends))
		for _, backend := range backends {
			servers = append(servers, map[string]any{
				"server":       backend.Server,
				"status":       backend.Status,
				"availability": backend.Availability,
				"reason":       backend.Reason,
				"tools":        backend.Tools,
			})
		}
		payload["servers"] = servers
	}
	if enabled {
		if preFilter.MatchCount > len(preFilter.Results) {
			payload["truncated"] = true
		}
	} else if response.MatchCount > len(response.Results) {
		payload["match_count"] = response.MatchCount
		payload["truncated"] = true
	}
	return payload
}

// Bridge tool-layer error codes beyond the core dispatch set.
const (
	codeCatalogChanged     = "catalog_changed"
	codeUnknownTool        = "unknown_tool"
	codeBackendUnavailable = "backend_unavailable"
	codeUnsupportedSchema  = "unsupported_schema"
	codeInternalError      = "internal_error"
)

// contributeOperation links the terminal HTTP completion record to this
// decoded operation through the existing server-owned operation identity and
// the actual upstream outcome class. The contribution is a no-op without an
// in-flight owner and never trusts caller-supplied identities.
func (t *ToolSurface) contributeOperation(requestID, operationID, upstream string) {
	observe.ContributeOperationEvidenceByID(requestID, observe.HTTPOperationEvidence{
		Relation: "single", IDState: "available", ID: operationID, Upstream: upstream,
	})
}

// upstreamStateFromDispatchCode maps an actual existing typed dispatch
// failure code onto the finite upstream evidence classes. Unmapped codes stay
// explicitly unavailable rather than being rewritten into a supported
// certainty.
func upstreamStateFromDispatchCode(code string) string {
	switch code {
	case "backend_auth_failed":
		return "auth_failed"
	case "backend_unavailable", "backend_busy", "deadline_exceeded",
		"upstream_protocol_error":
		return "transport_failed"
	default:
		return "unavailable"
	}
}

// failureResult maps a search-layer failure onto the tool-layer error shape.
func failureResult(err error) *mcp.CallToolResult {
	var failure *search.Failure
	if errors.As(err, &failure) {
		return errorResult(failure.Code, failure.Message, core.ExecutionNotStarted)
	}
	return errorResult(codeInternalError, "the bridge could not answer the request", core.ExecutionNotStarted)
}

// dispatchMessage is the fixed, payload-free text for one dispatch code.
func dispatchMessage(code string) string {
	switch code {
	case codeCatalogChanged:
		return "the catalog revision changed"
	case codeUnknownTool:
		return "no such tool in the published catalog"
	case "unsupported_capability":
		return "the upstream requested an unsupported interaction"
	case "parameter_header_unsupported":
		return "parameter headers are not supported by the upstream protocol"
	default:
		return "the upstream call did not complete"
	}
}

// rawArguments is the client's exact argument bytes, never re-encoded.
func rawArguments(req *mcp.CallToolRequest) json.RawMessage {
	if req == nil || req.Params == nil {
		return nil
	}
	return req.Params.Arguments
}

// decodeStrict rejects unknown fields and non-object arguments.
func decodeStrict(raw json.RawMessage, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("service: empty arguments")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// rawValue decodes stored JSON for embedding in a structured result. Invalid
// input decodes to nil rather than being rewritten.
func rawValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	return value
}

// timestamp renders one success time; a never-succeeded server reports null.
func timestamp(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC().Format(time.RFC3339Nano)
}

// newRequestID is the opaque per-execution correlation id of the envelope.
func newRequestID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(id[:])
}

// Projection is the optional call_tool field-selection request. SelectPresent
// is derived from upstream arguments before admission and is never a wire
// property.
type Projection struct {
	Full          *bool    `json:"full"`
	Fields        []string `json:"fields"`
	SelectPresent bool     `json:"-"`
}

func projectionRequestArgs(rawProjection, rawArguments json.RawMessage) (Projection, map[string]any) {
	var projection Projection
	if len(rawProjection) > 0 {
		_ = json.Unmarshal(rawProjection, &projection)
	}
	arguments, _ := rawValue(rawArguments).(map[string]any)
	decisionArgs := make(map[string]any, 3)
	if len(rawProjection) > 0 {
		decisionArgs["projection"] = rawValue(rawProjection)
	}
	for _, name := range []string{"path", "select"} {
		value, ok := arguments[name]
		if !ok {
			continue
		}
		if name == "select" {
			projection.SelectPresent = projectionSelectPresent(value)
			if !projection.SelectPresent {
				continue
			}
		}
		decisionArgs[name] = value
	}
	return projection, decisionArgs
}

func projectionPath(args map[string]any) string {
	path, _ := args["path"].(string)
	return path
}

func (t *ToolSurface) recordProjectionDecision(server string, decision projectionDecision, outcome string, logEvent bool) {
	tool := decision.Entry
	if tool == "" {
		tool = "not_allowlisted"
	}
	if t.cfg.Metrics != nil {
		t.cfg.Metrics.RecordProjection(server, tool, outcome)
	}
	if !logEvent || t.logger == nil || decision.Reason == "" {
		return
	}
	event, eventOutcome := "projection_skipped", "degraded"
	if outcome == "rejected" {
		event, eventOutcome = "projection_rejected", "denied"
	}
	t.logger.Log(observe.Entry{
		Level:     "warn",
		Event:     event,
		Server:    server,
		Operation: "call_tool",
		Outcome:   eventOutcome,
		Error:     observe.RuntimeErrorInfo(decision.Reason),
		Fields:    map[string]any{"projection_reason": decision.Reason, "tool": tool},
	})
}

// contentCarrier is one {"content":[{"type":"text","text":...}]} wrapping
// layer (live #185 TC-1/TC-2 docker_proxy carrier) around a projection
// payload: the owning decoded object and the text block index to rewrite.
type contentCarrier struct {
	wrapper map[string]any
	index   int
}

type projectionPayload struct {
	items         []any
	wrapper       map[string]any
	wrapperKey    string
	wrapperString bool
	rootString    bool
	carriers      []contentCarrier
}

func decodeProjectionJSON(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if offset := int(decoder.InputOffset()); len(bytes.TrimSpace(raw[offset:])) != 0 {
		return nil, errors.New("service: trailing projection payload data")
	}
	return value, nil
}

func projectionPayloadFromValue(value any) (projectionPayload, bool) {
	switch value := value.(type) {
	case []any:
		return projectionPayload{items: value}, true
	case string:
		inner, err := decodeProjectionJSON([]byte(value))
		if err != nil {
			return projectionPayload{}, false
		}
		payload, ok := projectionPayloadFromValue(inner)
		if !ok {
			return projectionPayload{}, false
		}
		payload.rootString = true
		return payload, true
	case map[string]any:
		if result, ok := value["result"]; ok {
			payload, ok := projectionPayloadFromValue(result)
			if !ok || payload.wrapper != nil {
				return projectionPayload{}, false
			}
			payload.rootString = false
			payload.wrapper = value
			payload.wrapperKey = "result"
			_, payload.wrapperString = result.(string)
			return payload, true
		}
		rawContent, ok := value["content"]
		if !ok {
			return projectionPayload{}, false
		}
		blocks, ok := rawContent.([]any)
		if !ok {
			return projectionPayload{}, false
		}
		for index, rawBlock := range blocks {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				continue
			}
			if blockType, present := block["type"]; present && blockType != "text" {
				continue
			}
			text, ok := block["text"].(string)
			if !ok {
				continue
			}
			decoded, err := decodeProjectionJSON([]byte(text))
			if err != nil {
				continue
			}
			payload, ok := projectionPayloadFromValue(decoded)
			if !ok {
				continue
			}
			payload.carriers = append([]contentCarrier{{wrapper: value, index: index}}, payload.carriers...)
			return payload, true
		}
		return projectionPayload{}, false
	default:
		return projectionPayload{}, false
	}
}

func projectionPayloadFromText(content []mcp.Content) (projectionPayload, int, string) {
	for index, block := range content {
		text, ok := block.(*mcp.TextContent)
		if !ok || text == nil {
			continue
		}
		value, err := decodeProjectionJSON([]byte(text.Text))
		if err != nil {
			return projectionPayload{}, index, projectionReasonPayloadUnparseable
		}
		if wrapper, ok := value.(map[string]any); ok {
			if wrapped, ok := wrapper["result"].(string); ok {
				if _, err := decodeProjectionJSON([]byte(wrapped)); err != nil {
					return projectionPayload{}, index, projectionReasonPayloadUnparseable
				}
			}
		}
		payload, ok := projectionPayloadFromValue(value)
		if !ok {
			return projectionPayload{}, index, projectionReasonPayloadShapeUnexpected
		}
		return payload, index, ""
	}
	return projectionPayload{}, -1, projectionReasonPayloadUnparseable
}

func projectionStructuredContentItems(structured any) ([]any, bool, bool) {
	if structured == nil {
		return nil, true, false
	}
	object, ok := structured.(map[string]any)
	if !ok || object == nil {
		return nil, false, false
	}
	value, present := object["result"]
	if !present {
		return nil, true, false
	}
	payload, ok := projectionPayloadFromValue(value)
	if !ok || payload.wrapper != nil {
		return nil, false, true
	}
	return payload.items, true, true
}

func sameProjectionItems(left, right []any) bool {
	normalize := func(items []any) ([]byte, bool) {
		encoded, err := json.Marshal(items)
		if err != nil {
			return nil, false
		}
		decoded, err := decodeProjectionJSON(encoded)
		if err != nil {
			return nil, false
		}
		encoded, err = json.Marshal(decoded)
		return encoded, err == nil
	}
	leftJSON, leftOK := normalize(left)
	rightJSON, rightOK := normalize(right)
	return leftOK && rightOK && bytes.Equal(leftJSON, rightJSON)
}

func projectedPayloadJSON(payload projectionPayload, items []any, itemJSON []byte) ([]byte, error) {
	encoded := itemJSON
	for i := len(payload.carriers) - 1; i >= 0; i-- {
		carrier := payload.carriers[i]
		wrapper := make(map[string]any, len(carrier.wrapper))
		for key, value := range carrier.wrapper {
			wrapper[key] = value
		}
		rawContent, ok := wrapper["content"].([]any)
		if !ok || carrier.index < 0 || carrier.index >= len(rawContent) {
			return nil, errors.New("service: malformed content carrier")
		}
		content := append([]any(nil), rawContent...)
		blockSource, ok := content[carrier.index].(map[string]any)
		if !ok {
			return nil, errors.New("service: malformed content carrier block")
		}
		block := make(map[string]any, len(blockSource))
		for key, value := range blockSource {
			block[key] = value
		}
		block["text"] = string(encoded)
		content[carrier.index] = block
		wrapper["content"] = content
		var err error
		encoded, err = json.Marshal(wrapper)
		if err != nil {
			return nil, err
		}
	}
	if payload.wrapper != nil {
		wrapper := make(map[string]any, len(payload.wrapper))
		for key, value := range payload.wrapper {
			wrapper[key] = value
		}
		switch {
		case payload.wrapperString:
			wrapper[payload.wrapperKey] = string(encoded)
		case len(payload.carriers) > 0:
			decoded, err := decodeProjectionJSON(encoded)
			if err != nil {
				return nil, err
			}
			wrapper[payload.wrapperKey] = decoded
		default:
			wrapper[payload.wrapperKey] = items
		}
		var err error
		encoded, err = json.Marshal(wrapper)
		if err != nil {
			return nil, err
		}
	}
	if payload.rootString {
		return json.Marshal(string(encoded))
	}
	return encoded, nil
}

func projectionFailure(decision projectionDecision, reason string) projectionDecision {
	decision.Applied = false
	decision.Reason = reason
	return decision
}

// invocationIdentityForResult builds a reuse key only for retained, session-scoped
// deliveries with a resolved exposure epoch and no projection decision.
func (t *ToolSurface) invocationIdentityForResult(
	request mcp.Request,
	serverID, toolName, catalogRevision string,
	arguments json.RawMessage,
	result any,
	decision projectionDecision,
) *resultInvocationIdentity {
	if t.cfg.RetainedResults == nil || !projectionDecisionIsZero(decision) {
		return nil
	}
	owner, _ := t.resultOwner(request, false)
	if owner.publisher || owner.sessionID == "" || owner.epoch == "" {
		return nil
	}
	epoch, ok := requestExposureEpoch(request)
	if !ok || epoch == 0 {
		return nil
	}
	resultBytes, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	return &resultInvocationIdentity{
		serverID:        serverID,
		toolName:        toolName,
		catalogRevision: catalogRevision,
		arguments:       canonicalArgumentBytes(arguments),
		result:          resultBytes,
	}
}

func transformProjectionResult(result *mcp.CallToolResult, decision projectionDecision, server, tool, path string, args map[string]any, fieldsBudget int) (projectionDecision, error) {
	if result.IsError {
		if decision.Mode == projectionModeFull || decision.Mode == projectionModeFields {
			return projectionFailure(decision, projectionReasonUpstreamError), nil
		}
		return projectionDecision{}, nil
	}
	if decision.Reason == projectionReasonFullRequested || decision.Reason == projectionReasonUpstreamSelectPresent || decision.Entry == "" {
		return decision, nil
	}
	structuredItems, mirrorable, hasStructuredPayload := projectionStructuredContentItems(result.StructuredContent)
	if !mirrorable {
		return projectionFailure(decision, projectionReasonStructuredContentNotMirrorable), nil
	}
	payload, textIndex, reason := projectionPayloadFromText(result.Content)
	if reason != "" {
		return projectionFailure(decision, reason), nil
	}
	if hasStructuredPayload && !sameProjectionItems(payload.items, structuredItems) {
		return projectionFailure(decision, projectionReasonStructuredContentNotMirrorable), nil
	}
	projected, transformedDecision, err := transformProjection(server, tool, path, args, payload.items, fieldsBudget)
	if err != nil {
		return transformedDecision, err
	}
	if !transformedDecision.Applied {
		return transformedDecision, nil
	}
	itemsJSON, err := json.Marshal(projected)
	if err != nil {
		return projectionFailure(transformedDecision, projectionReasonPayloadUnparseable), nil
	}
	textJSON, err := projectedPayloadJSON(payload, projected, itemsJSON)
	if err != nil {
		return projectionFailure(transformedDecision, projectionReasonPayloadUnparseable), nil
	}
	content := append([]mcp.Content(nil), result.Content...)
	text, ok := content[textIndex].(*mcp.TextContent)
	if !ok || text == nil {
		return projectionFailure(transformedDecision, projectionReasonPayloadShapeUnexpected), nil
	}
	updatedText := *text
	updatedText.Text = string(textJSON)
	content[textIndex] = &updatedText
	result.Content = content
	if structured, ok := result.StructuredContent.(map[string]any); ok {
		if value, present := structured["result"]; present {
			updated := make(map[string]any, len(structured))
			for key, value := range structured {
				updated[key] = value
			}
			if _, isString := value.(string); isString {
				updated["result"] = string(itemsJSON)
			} else if structuredPayload, ok := projectionPayloadFromValue(value); ok && (len(structuredPayload.carriers) > 0 || structuredPayload.wrapper != nil || structuredPayload.rootString) {
				encoded, err := projectedPayloadJSON(structuredPayload, projected, itemsJSON)
				if err != nil {
					return projectionFailure(transformedDecision, projectionReasonPayloadUnparseable), nil
				}
				decoded, err := decodeProjectionJSON(encoded)
				if err != nil {
					return projectionFailure(transformedDecision, projectionReasonPayloadUnparseable), nil
				}
				updated["result"] = decoded
			} else {
				updated["result"] = projected
			}
			result.StructuredContent = updated
		}
	}
	return transformedDecision, nil
}

func projectionDecisionDisclosed(decision projectionDecision) bool {
	return decision.Entry != "" || decision.Reason != ""
}

func projectionDisclosure(decision projectionDecision) map[string]any {
	fields := decision.Fields
	if fields == nil {
		fields = []string{}
	}
	disclosure := map[string]any{
		"v":       1,
		"applied": decision.Applied,
		"entry":   decision.Entry,
		"mode":    decision.Mode,
	}
	// Live #185 TC-3: when an upstream select supersedes bridge defaults,
	// the bridge did not choose the advertised fields, so none are listed.
	if decision.Reason != projectionReasonUpstreamSelectPresent {
		disclosure["fields"] = fields
	}
	if !decision.Applied {
		disclosure["reason"] = decision.Reason
	}
	return disclosure
}

func multiplexerUpstreamResult(raw json.RawMessage, transformed mcp.CallToolResult, decision projectionDecision) (any, error) {
	if !decision.Applied {
		return rawValue(raw), nil
	}
	encoded, err := projectedResultEncoder(transformed)
	if err != nil {
		return nil, err
	}
	return rawValue(encoded), nil
}

// classifyFailureStage maps one classified dispatch failure to its closed
// bridge_errors_total stage/reason tuple (R4/AD4), keyed PRIMARILY by the
// explicit bounded failure-origin metadata set at the producing boundary;
// the code only refines producer-established subclasses within an origin and
// ExecutionState determines no stage. ok=false means no series: the
// (origin, code-class) pair is outside the closed table (inventoried BLOCKED
// sub-case — e.g. admission_refusal+unknown_tool/catalog_changed, the U1
// residual) or the origin is empty/unknown. Nothing is guessed from
// (code, ExecutionState) alone.
func classifyFailureStage(origin core.FailureOrigin, detail, code string) (stage, reason string, ok bool) {
	switch origin {
	case core.OriginAdmissionRefusal:
		switch code {
		case "backend_busy", "backend_unavailable":
			// Local admission refusal (slot saturation, breaker-open/half-open,
			// nil session, closed dedicated runtime): no CallTool attempt, no
			// upstream communication — never transport.
			return observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true
		}
		return "", "", false
	case core.OriginPreAdmissionCancellation:
		// Context already done at AdmitCall entry: no CallTool attempt. The
		// converted public code/state (incl. internal_error+unknown) never
		// reclassifies this as transport.
		return observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true
	case core.OriginConnectionHandshake:
		// SDK Connect failure before preparation: an upstream endpoint attempt
		// initiated and failed — the same public backend_unavailable+not_started
		// pair as breaker refusal, opposite stage proven by origin alone.
		return observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true
	case core.OriginPreparation:
		switch detail {
		case core.OriginDetailBeforeWork, core.OriginDetailCancelled:
			// The internal before-work subclass (carrier/classifier-only
			// oracle, never production-reachable without an unauthorized
			// pre-prepare ctx short-circuit) and production-reachable
			// warm-prepare cancellation: cancelled before CallTool.
			return observe.ErrorStageAdmission, observe.ErrorReasonAdmissionFailed, true
		}
		switch code {
		case "invalid_arguments":
			return observe.ErrorStageSchemaValidation, observe.ErrorReasonInvalidConfiguration, true
		case "parameter_header_unsupported":
			return observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true
		}
		// Deadline during the invoked upstream ListTools and every other
		// non-cancel warm-prepare failure: upstream communication occurred.
		return observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true
	case core.OriginCallToolExecution:
		switch code {
		case "upstream_protocol_error", "unsupported_capability":
			return observe.ErrorStageUpstreamProtocol, observe.ErrorReasonNone, true
		}
		return observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true
	case core.OriginDuringCallToolCancellation:
		// Context canceled inside session.CallTool: execution uncertainty, so
		// transport — origin, not the shared public pair, distinguishes this
		// from pre-admission cancellation.
		return observe.ErrorStageUpstreamTransport, observe.ErrorReasonNone, true
	}
	return "", "", false
}

// recordDispatchError records exactly one bridge_errors_total series for one
// classified dispatch failure, attributed to the upstream server when known
// and the aggregate otherwise (AD1). Nil metrics and refused classifications
// record nothing; the catalog and direct paths are mutually exclusive per
// call, so recording cannot double-count.
func recordDispatchError(metrics *observe.Metrics, server string, dispatchErr *core.DispatchError) {
	if metrics == nil || dispatchErr == nil {
		return
	}
	stage, reason, ok := classifyFailureStage(dispatchErr.Origin, dispatchErr.OriginDetail, dispatchErr.Code)
	if !ok {
		return
	}
	if server == "" {
		server = observe.BridgeServerID
	}
	metrics.RecordError(server, stage, reason)
}
