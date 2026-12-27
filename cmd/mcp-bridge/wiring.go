package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
	"github.com/jjohnson83853/mcp-bridge/internal/upstream"
)

// configHolder keeps the configuration the loader staged and the one the
// published generation was admitted from. The two differ only while a reload
// is being admitted, so a candidate the runtime rejects can never change how
// the process behaves (plan §4.10, §4.12).
type configHolder struct {
	mu          sync.Mutex
	staged      *config.Config
	stagedAt    config.Command
	published   *config.Config
	publishedAt config.Command
}

func newConfigHolder() *configHolder { return &configHolder{} }

// stage records the candidate a load just resolved. It does not publish it: the
// loop commits the candidate only when the runtime admits it.
func (h *configHolder) stage(candidate *config.Config, settings config.Command) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.staged, h.stagedAt = candidate, settings
}

// commit publishes the staged candidate. The loop calls it once the runtime has
// admitted the candidate, so the edge keeps serving the previous generation
// until then.
func (h *configHolder) commit() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.staged != nil {
		h.published, h.publishedAt = h.staged, h.stagedAt
	}
}

// settings reports the effective settings of the current generation: the
// published one once a generation exists, and the staged candidate before the
// first admission publishes it.
func (h *configHolder) settings() config.Command {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.published != nil {
		return h.publishedAt
	}
	return h.stagedAt
}

// stagedSettings reports the settings of the candidate being admitted.
func (h *configHolder) stagedSettings() config.Command {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stagedAt
}

// publishedSettings reports the settings of the published generation, or nil
// when no generation has been admitted yet.
func (h *configHolder) publishedSettings() *config.Command {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.published == nil {
		return nil
	}
	settings := h.publishedAt
	return &settings
}

// bounds reports the admission bounds of the current generation, so a reload
// that changes them takes effect without restarting the process (plan §4.5).
func (h *configHolder) bounds() service.InboundBounds {
	settings := h.settings()
	return service.InboundBounds{
		MaxRequestBytes: settings.MaxRequestBytes,
		MaxSessions:     settings.MaxSessions,
		SessionIdle:     settings.SessionIdle,
		AllowedHosts:    settings.AllowedHosts,
		AllowedOrigins:  settings.AllowedOrigins,
	}
}

// restartOnlyField reports the first setting this process binds once and that a
// reload therefore cannot change (plan §4.10: an immutable edit is rejected
// rather than silently half-applied). The listeners, the state directory, the
// refresh interval, the operations limiter, and the embedding and search
// identities are all fixed for the lifetime of the process.
func restartOnlyField(published, candidate config.Command) string {
	switch {
	case candidate.HTTPListen != published.HTTPListen:
		return "http.listen"
	case candidate.OperationsListen != published.OperationsListen:
		return "operations.listen"
	case candidate.StorageDirectory != published.StorageDirectory:
		return "storage.directory"
	case candidate.MaxSnapshotBytes != published.MaxSnapshotBytes:
		return "storage.max_snapshot_bytes"
	case candidate.RefreshInterval != published.RefreshInterval:
		return "catalog.refresh_interval"
	case candidate.OpsRequestsPerSecond != published.OpsRequestsPerSecond:
		return "operations.requests_per_second"
	case candidate.OpsBurst != published.OpsBurst:
		return "operations.burst"
	case candidate.Search != published.Search:
		return "search"
	case candidate.Embedding != published.Embedding:
		return "embedding"
	}
	return ""
}

// startupAuthorization builds the restart-only authorization snapshot once
// from the initial candidate. systemScope comes from the single startup
// source (auth.NewConfigFromEnv at serve.go) and is injected into both the
// Policy and its digest; config Parse never re-reads the env. An invalid
// scope (whitespace/control/>128 chars, or empty) is a startup failure
// naming only the setting, never a value-bearing diagnostic beyond it.
func startupAuthorization(candidate *config.Config, systemScope string) (auth.Policy, error) {
	if !validSystemScope(systemScope) {
		return auth.Policy{}, errors.New("configuration: MCP_SYSTEM_SCOPE is invalid")
	}
	return candidate.AuthorizationPolicy(systemScope), nil
}

func validSystemScope(scope string) bool {
	if scope == "" || len(scope) > 128 {
		return false
	}
	for _, r := range scope {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// principalResolverCell breaks the construction cycle between the tool
// surface (which needs the resolver in its config literal) and the inbound
// handler (which is that resolver but is constructed after the surface).
// The cell forwards to the handler once serve wiring assigns it, before
// any listener serves; an unset cell resolves no principal.
type principalResolverCell struct {
	handler *service.InboundHandler
}

func (c *principalResolverCell) Resolve(ctx context.Context, sdkSessionID string) (*auth.Principal, bool) {
	if c == nil || c.handler == nil {
		return nil, false
	}
	return c.handler.Resolve(ctx, sdkSessionID)
}

// upstreamRegistry owns the dedicated upstream clients of the published
// generation, keyed by configured server identity (plan §4.3, §4.10).
type upstreamRegistry struct {
	holder *configHolder
	logger *observe.Logger

	mu      sync.Mutex
	clients map[string]*upstream.Dedicated
}

func newUpstreamRegistry(holder *configHolder, logger *observe.Logger) *upstreamRegistry {
	return &upstreamRegistry{holder: holder, logger: logger, clients: make(map[string]*upstream.Dedicated)}
}

// newClient builds one dedicated runtime from the candidate's credentials and
// effective limits. A replaced runtime is closed by the loop through close.
func (r *upstreamRegistry) newClient(server config.Server) (core.Upstream, error) {
	candidate := r.holder.staged
	if candidate == nil {
		return nil, errors.New("bridge: no configuration is staged")
	}
	settings := r.holder.stagedSettings()
	credentials, err := candidate.ServerCredentials(server.ID)
	if err != nil {
		return nil, err
	}
	limits, err := candidate.ServerLimits(server.ID)
	if err != nil {
		return nil, err
	}
	options := upstream.ServerOptions{
		ID:                  server.ID,
		Endpoint:            server.Endpoint,
		BearerToken:         credentials.Bearer,
		Headers:             credentials.Headers,
		ConnectTimeout:      settings.ConnectTimeout,
		CallTimeout:         settings.CallTimeout,
		MaxConcurrentCalls:  settings.MaxConcurrentCalls,
		BreakerThreshold:    settings.BreakerThreshold,
		BreakerOpenDuration: settings.BreakerOpenDuration,
		Now:                 time.Now,
	}
	if limits.MaxConcurrentCalls != nil {
		options.MaxConcurrentCalls = *limits.MaxConcurrentCalls
	}
	if limits.CallTimeout != nil {
		options.CallTimeout = *limits.CallTimeout
	}
	client, err := upstream.NewDedicated(upstream.DedicatedOptions{
		Server: options, Stateless: server.ServerStateless(), Logger: r.logger,
		RetryInterval: settings.RefreshInterval,
	})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.clients[server.ID] = client
	r.mu.Unlock()
	return client, nil
}

// discover probes one server through its dedicated runtime under the
// configured refresh timeout.
func (r *upstreamRegistry) discover(server config.Server) ([]core.ToolDefinition, error) {
	r.mu.Lock()
	client, ok := r.clients[server.ID]
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("bridge: no dedicated client for server %q", server.ID)
	}
	timeout := r.holder.stagedSettings().RefreshTimeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return client.Discover(ctx)
}

// discoverPrompts publishes only opaque names while retaining the upstream
// prompt name as private provenance for get routing.
func (r *upstreamRegistry) discoverPrompts(server config.Server) ([]storage.Prompt, error) {
	r.mu.Lock()
	client, ok := r.clients[server.ID]
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("bridge: no dedicated client for server %q", server.ID)
	}

	timeout := r.holder.stagedSettings().RefreshTimeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	definitions, err := client.DiscoverPrompts(ctx)
	if err != nil {
		return nil, err
	}
	prompts := make([]storage.Prompt, 0, len(definitions))
	publicNames := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		if definition == nil {
			return nil, errors.New("bridge: upstream returned an invalid prompt definition")
		}
		publicName := core.PromptPublicName(server.ID, definition.Name)
		if _, exists := publicNames[publicName]; exists {
			return nil, fmt.Errorf("bridge: ambiguous prompt publication for server %q", server.ID)
		}
		publicNames[publicName] = struct{}{}
		arguments, err := json.Marshal(definition.Arguments)
		if err != nil {
			return nil, fmt.Errorf("bridge: encode prompt definition for server %q: %w", server.ID, err)
		}
		prompts = append(prompts, storage.Prompt{
			ServerID: server.ID, RawName: definition.Name, PublicName: publicName,
			Title: definition.Title, Description: definition.Description, Arguments: arguments,
		})
	}
	return prompts, nil

}

// discoverResources converts one server's discovered static resources into
// durable rows, preserving every metadata field byte-semantically (icons and
// annotations marshal to JSON) and validating the derived bridge URI
// round-trips through core.
func (r *upstreamRegistry) discoverResources(server config.Server) ([]storage.Resource, error) {
	r.mu.Lock()
	client, ok := r.clients[server.ID]
	r.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("bridge: no dedicated client for server %q", server.ID)
	}

	timeout := r.holder.stagedSettings().RefreshTimeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	settings := r.holder.stagedSettings()
	limits := upstream.ResolveResourceLimits(upstream.ResourceLimits{
		MaxPages:     settings.MaxResourcePages,
		MaxResources: settings.MaxResourcesPerServer,
	})
	definitions, err := client.DiscoverResources(ctx, limits)
	if err != nil {
		return nil, err
	}
	rows := make([]storage.Resource, 0, len(definitions))
	for _, definition := range definitions {
		if definition == nil {
			return nil, errors.New("bridge: upstream returned an invalid resource definition")
		}
		bridgeURI := core.BridgeResourceURI(server.ID, definition.URI)
		if decodedServer, decodedRaw, ok := core.ParseBridgeResourceURI(bridgeURI); !ok || decodedServer != server.ID || decodedRaw != definition.URI {
			return nil, fmt.Errorf("bridge: bridge resource URI does not round-trip for server %q", server.ID)
		}
		row := storage.Resource{
			ServerID:    server.ID,
			RawURI:      definition.URI,
			Name:        definition.Name,
			Title:       definition.Title,
			Description: definition.Description,
			MIMEType:    definition.MIMEType,
			Size:        definition.Size,
		}
		if len(definition.Icons) > 0 {
			icons, err := json.Marshal(definition.Icons)
			if err != nil {
				return nil, fmt.Errorf("bridge: encode resource icons for server %q: %w", server.ID, err)
			}
			row.Icons = icons
		}
		if definition.Annotations != nil {
			annotations, err := json.Marshal(definition.Annotations)
			if err != nil {
				return nil, fmt.Errorf("bridge: encode resource annotations for server %q: %w", server.ID, err)
			}
			row.Annotations = annotations
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// close releases one dedicated runtime and drops it when it is still current.
func (r *upstreamRegistry) close(client core.Upstream) error {
	dedicated, ok := client.(*upstream.Dedicated)
	if !ok {
		return nil
	}
	r.mu.Lock()
	if current, held := r.clients[dedicated.ID()]; held && current == dedicated {
		delete(r.clients, dedicated.ID())
	}
	r.mu.Unlock()
	return dedicated.Close()
}

// embedder answers the missing-vector pass of a refresh with the configured
// provider. Every returned row carries the same model identity the tool surface
// serves with, so a vector is either reusable by both or by neither (plan §4.8).
func embedder(provider search.Provider, model search.ModelIdentity, settings config.EmbeddingSettings, indexedTextMaxChars int) func([]search.Document) ([]storage.Embedding, error) {
	return func(documents []search.Document) ([]storage.Embedding, error) {
		if len(documents) == 0 {
			return nil, nil
		}
		inputs := make([]string, len(documents))
		for i, document := range documents {
			inputs[i] = search.FormatIndexedTextWithVocabulary(document.RawName, document.Description, document.InputSchema, document.Vocabulary, indexedTextMaxChars)
		}
		ctx, cancel := context.WithTimeout(context.Background(), settings.Timeout)
		defer cancel()
		vectors, err := provider.Embed(ctx, inputs)
		if err != nil {
			return nil, err
		}
		if len(vectors) != len(documents) {
			return nil, fmt.Errorf("embedding provider returned %d vectors for %d documents", len(vectors), len(documents))
		}
		rows := make([]storage.Embedding, 0, len(documents))
		for i, document := range documents {
			identity := storage.ToolIdentity(document.ServerID, document.RawName)
			if document.Kind == search.KindPrompt {
				identity = storage.PromptIdentity(document.ServerID, document.RawName)
			}
			rows = append(rows, storage.Embedding{
				ToolIdentity:        identity,
				ContentHash:         search.ContentHashWithVocabulary(document.RawName, document.Description, document.InputSchema, document.Vocabulary, indexedTextMaxChars),
				ModelIdentityDigest: model.Digest(),
				Dimensions:          settings.Dimensions,
				FormatVersion:       search.FormatVersion,
				Vector:              vectors[i],
			})
		}
		return rows, nil
	}
}

// newEmbeddingProvider resolves the operator's embedding document into the
// provider the refresh path and the tool surface both use. The resolved
// credential never reaches a log, a snapshot, or a tool result.
func newEmbeddingProvider(cfg *config.Config, settings config.EmbeddingSettings) (search.ModelIdentity, search.Provider, error) {
	model := search.ModelIdentity{
		Provider:      settings.Provider,
		BaseURL:       settings.BaseURL,
		Model:         settings.Model,
		Revision:      settings.ModelRevision,
		Dimensions:    settings.Dimensions,
		FormatVersion: search.FormatVersion,
	}
	credential, err := cfg.EmbeddingCredential()
	if err != nil {
		return search.ModelIdentity{}, nil, err
	}
	provider, err := search.NewProvider(search.ProviderOptions{
		Provider:         settings.Provider,
		BaseURL:          settings.BaseURL,
		Model:            settings.Model,
		APIKey:           credential,
		Dimensions:       settings.Dimensions,
		Timeout:          settings.Timeout,
		MaxConcurrency:   settings.MaxConcurrency,
		BatchSize:        settings.BatchSize,
		MaxResponseBytes: settings.MaxResponseBytes,
	})
	if err != nil {
		return search.ModelIdentity{}, nil, err
	}
	return model, provider, nil
}

// searchSettings maps the operator's search document onto the search layer's
// configuration; fields the document does not express keep that layer's own
// defaults.
func searchSettings(settings config.SearchSettings, metrics *observe.Metrics) search.Config {
	return search.Config{
		Metrics:             metrics,
		TopKDefault:         settings.DefaultTopK,
		TopKMax:             settings.MaxTopK,
		KeywordWeight:       settings.KeywordWeight,
		VectorWeight:        settings.EmbeddingWeight,
		RRFConstant:         float64(settings.RRFConstant),
		CacheEntries:        settings.QueryCacheEntries,
		CacheTTL:            settings.QueryCacheTTL,
		EmbedTimeout:        settings.Timeout,
		IndexedTextMaxChars: settings.IndexedTextMaxChars,
	}
}

// localChecks tracks the process-local readiness conditions the operations
// endpoint reports (plan §4.12): the store's exclusive writer lock, the storage
// write path, and whether a generation has been published.
type localChecks struct {
	mu              sync.Mutex
	state           *service.ReadinessState
	writerLock      bool
	storageWritable bool
	routerReady     bool
	rejection       error
}

func newLocalChecks(state *service.ReadinessState, writerLock bool) *localChecks {
	return &localChecks{state: state, writerLock: writerLock, storageWritable: true}
}

func (c *localChecks) storage(writable bool) { c.update(func() { c.storageWritable = writable }) }

func (c *localChecks) router(ready bool) { c.update(func() { c.routerReady = ready }) }

func (c *localChecks) rejected(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rejection = err
}

func (c *localChecks) takeRejection() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.rejection
	c.rejection = nil
	return err
}

func (c *localChecks) update(change func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change()
	c.state.SetLocal(true, c.writerLock, c.storageWritable, c.routerReady)
}

// publishObserver reports one published generation or rejected refresh to the
// readiness state and metric surface, and commits only admitted configurations.
func publishObserver(holder *configHolder, checks *localChecks, state *service.ReadinessState, metrics *observe.Metrics) func(*service.Assembly) {
	return func(assembly *service.Assembly) {
		if assembly == nil {
			if checks != nil && state != nil {
				state.RecordRejectedRefresh(checks.takeRejection())
			}
			return
		}
		holder.commit()
		snapshot := assembly.Snapshot()
		tools := make(map[string]int, len(assembly.ServerIDs()))
		if snapshot != nil {
			for _, row := range snapshot.Tools {
				tools[row.ServerID]++
			}
		}
		now := time.Now()
		for _, serverID := range assembly.ServerIDs() {
			health, ok := assembly.Health(serverID)
			if !ok {
				continue
			}
			complete := health.Status == storage.StatusFresh
			connected := health.Availability == service.AvailabilityAvailable
			state.SetServer(serverID, connected, complete, health.Reason)
			metrics.SetCatalogTools(serverID, tools[serverID])
			if counts := assembly.ResourceCounts(); counts != nil {
				count := counts[serverID]
				metrics.SetCatalogResources(serverID, count.Static, count.Template)
			}
			if complete && !health.LastSuccessAt.IsZero() {
				metrics.SetCatalogAge(serverID, now.Sub(health.LastSuccessAt).Seconds())
			}
			level := observe.ReadinessUnavailable
			switch {
			case connected && complete:
				level = observe.ReadinessReady
			case complete:
				level = observe.ReadinessDegraded
			}
			metrics.SetReadiness(serverID, level)
		}
		checks.router(true)
	}
}

// operatorLog renders one operator-facing lifecycle result as a single envelope.
func operatorLog(output io.Writer) func(string, ...any) {
	var mu sync.Mutex
	return func(format string, args ...any) {
		var diagnostics *config.Diagnostics
		var configRevision, trigger string
		publicationFailed := false
		for _, arg := range args {
			if fields, ok := arg.(map[string]string); ok {
				configRevision = fields["config_revision"]
				trigger = fields["trigger"]
				continue
			}
			err, ok := arg.(error)
			if !ok {
				continue
			}
			var foundDiagnostics *config.Diagnostics
			if errors.As(err, &foundDiagnostics) {
				diagnostics = foundDiagnostics
			}
			if errors.Is(err, service.ErrPublicationFailed) {
				publicationFailed = true
			}
		}

		var envelope observe.Envelope
		destination := output
		switch {
		case diagnostics != nil:
			envelope = configValidationFailureEnvelope(diagnostics)
			envelope.Level = "warn"
			envelope.Event = "config_reload_rejected"
			envelope.Operation = "reload"
			envelope.Outcome = "failure"
			envelope.ConfigRevision = configRevision
			envelope.Trigger = trigger
		case publicationFailed:
			envelope = internalOperatorEnvelope(
				"reload_publication_failed",
				"configuration reload publication failed",
				"publish",
				"failure",
			)
		case format == "configuration reload applied":
			envelope = observe.NewEnvelope(
				"info",
				"config_reload_applied",
				"configuration reload applied",
				"reload",
				"success",
			)
			envelope.ConfigRevision = configRevision
			envelope.Trigger = trigger
			destination = os.Stdout
		case format == "startup_snapshot_rejected: %v":
			envelope = observe.NewEnvelope("warn", "startup_snapshot_rejected", "startup snapshot unavailable", "startup", "degraded")
			envelope.Error = &observe.ErrorInfo{
				Code:        "snapshot_unavailable",
				Kind:        "resource",
				Retryable:   true,
				Remediation: "verify the durable snapshot and storage permissions, then retry",
			}
		case format == "prompt publication rejected: %s":
			envelope = internalOperatorEnvelope(
				"prompt_publication_failed",
				"prompt publication failed",
				"publish",
				"failure",
			)
		case format == "configuration reload rejected: %v":
			envelope = internalOperatorEnvelope(
				"reload_rejected",
				"configuration reload rejected",
				"reload",
				"failure",
			)
		default:
			envelope = internalOperatorEnvelope(
				"internal_warning",
				"bridge encountered an internal warning",
				"reload",
				"failure",
			)
		}

		mu.Lock()
		defer mu.Unlock()
		if err := observe.WriteJSONLine(destination, envelope); err != nil {
			observe.WriteLoggingFailureFallback(destination)
		}
	}
}

func internalOperatorEnvelope(event, message, operation, outcome string) observe.Envelope {
	envelope := observe.NewEnvelope("warn", event, message, operation, outcome)
	envelope.Error = observe.RuntimeErrorInfo("internal_error")
	return envelope
}

// isSafeServerID mirrors the observe logger's safe-server rule: the finite
// vocabulary of configured server ids (lowercase lead, lowercase/digits/dashes).
func isSafeServerID(value string) bool {
	if len(value) == 0 || len(value) > 32 {
		return false
	}
	if value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, r := range value[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// pumpReloads turns each SIGHUP into one reload request. A burst coalesces into
// one pending request, because the loop already collapses a storm into one
// active pass plus one pending pass (plan §4.7).
func pumpReloads(ctx context.Context, hup <-chan os.Signal, reloads chan<- struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-hup:
			select {
			case reloads <- struct{}{}:
			default:
			}
		}
	}
}

// durableLoader supplies the snapshot of the previous run. A store that holds
// no snapshot is a cold start, not a refusal, so startup proceeds with no
// cached state instead of reporting a rejected snapshot.
func durableLoader(store *storage.Store) func() (*storage.Snapshot, error) {
	return func() (*storage.Snapshot, error) {
		snapshot, err := store.Load()
		if errors.Is(err, storage.ErrNoSnapshot) {
			return nil, nil
		}
		return snapshot, err
	}
}

// promptLoader reads the durable prompt snapshot. A missing file is not an
// error: a bridge that has never persisted a prompt simply has none.
func promptLoader(store *storage.Store) func() (*storage.PromptSnapshot, error) {
	return func() (*storage.PromptSnapshot, error) {
		snapshot, err := store.LoadPrompts()
		if errors.Is(err, storage.ErrNoSnapshot) {
			return nil, nil
		}
		return snapshot, err
	}
}

// resourceLoader reads the durable resource snapshot. A missing file is not
// an error: a bridge that has never persisted a resource simply has none.
func resourceLoader(store *storage.Store) func() (*storage.ResourceSnapshot, error) {
	return func() (*storage.ResourceSnapshot, error) {
		snapshot, err := store.LoadResources()
		if errors.Is(err, storage.ErrNoSnapshot) {
			return nil, nil
		}
		return snapshot, err
	}
}

// configuredServerIDs lists the server identities a document configures, so
// every admitted server stays observable from the first pass.
func configuredServerIDs(cfg *config.Config) []string {
	ids := make([]string, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		ids = append(ids, server.ID)
	}
	return ids
}

// orNone keeps the metric labels inside their finite vocabulary: a success has
// no failure reason.
func orNone(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "none"
	}
	return reason
}
