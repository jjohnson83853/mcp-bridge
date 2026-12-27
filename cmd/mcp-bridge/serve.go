package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// readHeaderTimeout bounds the header phase of every listener; shutdownTimeout
// bounds the listener drain once the run context ends (plan §4.12).
const (
	readHeaderTimeout = 15 * time.Second
	shutdownTimeout   = 10 * time.Second
)

var testServeNow func() time.Time
var serveListenerFn = serveListener

// serveReloadDepsInput carries the collaborators of the one production
// ReloadDeps construction in serve, plus the settings whose raw
// indexed-text budget the durable rows render at.
type serveReloadDepsInput struct {
	registry         *upstreamRegistry
	persist          func(snapshot *storage.Snapshot) error
	loadPrompts      func() (*storage.PromptSnapshot, error)
	persistPrompts   func(snapshot *storage.PromptSnapshot) error
	loadResources    func() (*storage.ResourceSnapshot, error)
	persistResources func(snapshot *storage.ResourceSnapshot) error
	embed            func(documents []search.Document) ([]storage.Embedding, error)
	modelDigest      string
	systemScope      string
	logger           *observe.Logger
	settings         config.Command
	metrics          *observe.Metrics
}

// newServeReloadDeps is the sole production service.ReloadDeps construction
// in serve.go. The indexed-text budget passes through raw from settings:
// absent (0) keeps the formatter's effective default, a configured value
// renders rows, snapshot, and embedder at that budget.
func newServeReloadDeps(input serveReloadDepsInput) service.ReloadDeps {
	return service.ReloadDeps{
		Discover:            input.registry.discover,
		DiscoverPrompts:     input.registry.discoverPrompts,
		DiscoverResources:   input.registry.discoverResources,
		NewClient:           input.registry.newClient,
		Persist:             input.persist,
		LoadPrompts:         input.loadPrompts,
		PersistPrompts:      input.persistPrompts,
		LoadResources:       input.loadResources,
		PersistResources:    input.persistResources,
		Embed:               input.embed,
		Close:               input.registry.close,
		Now:                 time.Now,
		ModelIdentityDigest: input.modelDigest,
		IndexedTextMaxChars: input.settings.Search.IndexedTextMaxChars,
		SystemScope:         input.systemScope,
		Logger:              input.logger,
		Metrics:             input.metrics,
	}
}

func sessionAdmissionEnabled(value string) bool {
	return strings.EqualFold(value, "true") || value == "1"
}

func quarantineEnabled(value string) bool {
	return !strings.EqualFold(value, "off")
}

func emitRecoveryRecords(logger *observe.Logger, stateDir string, result *storage.RecoveryResult) {
	if result == nil {
		return
	}
	for _, recovery := range result.Recoveries {
		logger.Log(observe.Entry{
			Level:     "warn",
			Event:     "startup_snapshot_rejected",
			Operation: "startup",
			Outcome:   "degraded",
			Error:     observe.RuntimeErrorInfo("snapshot_unavailable"),
			Fields: map[string]any{
				"failure_reason":  string(recovery.Reason),
				"quarantine_path": recovery.QuarantinePath,
				"resource.path":   stateDir,
			},
		})
	}
	for _, failure := range result.RetentionFailures {
		logger.Log(observe.Entry{
			Level:     "warn",
			Event:     "snapshot_retention_failed",
			Operation: "startup",
			Outcome:   "failure",
			Error:     observe.RuntimeErrorInfo("state_directory"),
			Fields: map[string]any{
				"quarantine_path": failure.QuarantinePath,
				"resource.path":   stateDir,
			},
		})
	}
}

// serve is the composition root: it turns one operator document into the
// serving bridge of plan §4.2 — the inbound edge with its bounds and tokens,
// the local catalog, the operations listener, the refresh/reload loop, and the
// reload signal edge.
func serve(ctx context.Context, path string, stdout, stderr io.Writer) error {
	return serveWithToolPageSize(ctx, path, stdout, stderr, 0)
}

func serveWithToolPageSize(ctx context.Context, path string, stdout, stderr io.Writer, pageSize int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	logger := observe.NewLogger(stdout, stderr)
	holder := newConfigHolder()
	load := func() (*config.Config, error) {
		candidate, err := config.ParseFile(path)
		if err != nil {
			return nil, err
		}
		settings, err := candidate.Command()
		if err != nil {
			return nil, err
		}
		if published := holder.publishedSettings(); published != nil {
			if field := restartOnlyField(*published, settings); field != "" {
				// The restart-only guard is a typed record (spec §3.1 E), so
				// operatorLog attributes it on reload: the candidate path, the
				// full dotted key, the restart_required class, and a static
				// reason — never a setting value. The rejected reload keeps
				// the working generation staged.
				return nil, &config.Diagnostics{Records: []config.Diagnostic{{
					Path:     path,
					Key:      field,
					Code:     "restart_required",
					Property: "setting",
					Shape:    "immutable",
					Reason:   "setting can only change across a restart",
				}}}
			}
		}
		holder.stage(candidate, settings)
		return candidate, nil
	}
	candidate, err := load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	settings := holder.settings()
	authCfg := auth.NewConfigFromEnv()
	// Restart-only authorization snapshot, built once from the initial
	// candidate with the single-source startup SystemScope.
	authPolicy, err := startupAuthorization(candidate, authCfg.SystemScope)
	if err != nil {
		return err
	}
	diagnostics := observe.NewHTTPDiagnostics(logger, observe.HTTPDiagnosticsOptions{
		Now:   diagnosticNowFromContext(ctx),
		NewID: diagnosticNewIDFromContext(ctx),
		Provenance: buildDiagnosticProvenance(
			authCfg, len(candidate.ClientTokenHashes()) > 0,
		),
	})
	metrics := observe.NewMetrics(configuredServerIDs(candidate))
	observe.BindLogOperationViolationCounter(metrics.RecordLogOperationViolation)

	store, err := storage.Open(settings.StorageDirectory)
	if err != nil {
		return stateDirectoryFailure(settings.StorageDirectory)
	}
	// R9/AC42: bind the observability recorder so every catalog snapshot
	// publish is counted; prompt publishes stay excluded by construction.
	store.SetMetrics(metrics)
	storeClosed := false
	closeStore := func() {
		if storeClosed {
			return
		}
		storeClosed = true
		_ = store.Close()
	}
	defer closeStore()

	if quarantineEnabled(os.Getenv("MCP_SNAPSHOT_QUARANTINE")) {
		result, recoveryErr := store.RecoverRejected()
		emitRecoveryRecords(logger, settings.StorageDirectory, result)
		if recoveryErr != nil {
			if errors.Is(recoveryErr, storage.ErrSnapshotUnrecoverable) {
				return snapshotRecoveryFailure(settings.StorageDirectory)
			}
			return recoveryErr
		}
	}

	jwksCache, err := auth.NewJWKSCache(ctx, authCfg.PocketIDJWKSURL)
	if err != nil {
		return jwksCacheFailure()
	}

	runtime := service.NewRuntime()
	readiness := service.NewReadinessState(true, true, true, false)
	checks := newLocalChecks(readiness, true)

	model, provider, err := newEmbeddingProvider(candidate, settings.Embedding)
	if err != nil {
		return embeddingProviderFailure()
	}
	operatorLogf := operatorLog(stderr)
	// PromptSurface is created BEFORE NewToolSurface and injected as the
	// prompt-definition source; its SetMetrics/Register order is unchanged.
	promptSurface := service.NewPromptSurface(runtime, func(message string) { operatorLogf("prompt publication rejected: %s", message) })
	resourceSurface := service.NewResourceSurface(runtime, func(message string) { operatorLogf("resource publication rejected: %s", message) })
	resolverCell := &principalResolverCell{}
	denialRecorder := observe.NewAuthorizationDenialRecorder(logger, metrics)
	surface, err := service.NewToolSurface(runtime, service.ToolSurfaceConfig{
		Search:          searchSettings(settings.Search, metrics),
		Provider:        provider,
		Model:           model,
		PageSize:        pageSize,
		RetainedResults: func() config.RetainedResultBounds { return liveRetainedResultBounds(holder) },
		Metrics:         metrics,
		Logger:          logger,
		Policy:          authPolicy,
		Resolver:        resolverCell,
		DenialRecorder:  denialRecorder,
		PromptSource:    promptSurface,
		ResourceSource:  resourceSurface,
		TransitionStore: store,
	})
	if err != nil {
		return toolSurfaceFailure()
	}
	server := service.NewMCPServerWithPageSize(pageSize)
	if err := surface.Register(server); err != nil {
		return toolSurfaceFailure()
	}
	promptSurface.SetMetrics(metrics)
	promptSurface.Register(server)
	resourceSurface.Register(server)

	registry := newUpstreamRegistry(holder, logger)
	published := publishObserver(holder, checks, readiness, metrics)
	persist := func(snapshot *storage.Snapshot) error {
		if err := store.Save(snapshot); err != nil {
			checks.storage(false)
			return err
		}
		checks.storage(true)
		return nil
	}
	persistPrompts := func(snapshot *storage.PromptSnapshot) error {
		if err := store.SavePrompts(snapshot); err != nil {
			checks.storage(false)
			return err
		}
		checks.storage(true)
		return nil
	}
	persistResources := func(snapshot *storage.ResourceSnapshot) error {
		if err := store.SaveResources(snapshot); err != nil {
			checks.storage(false)
			return err
		}
		checks.storage(true)
		return nil
	}
	// R6/AC27: MCP_STATELESS is evaluated exactly once and the same boolean
	// decision feeds the streamable options and the inbound handler's
	// explicit session mode.
	stateless := strings.EqualFold(os.Getenv("MCP_STATELESS"), "true")
	sessionMode := observe.SessionModeStateful
	if stateless {
		sessionMode = observe.SessionModeStateless
	}
	streamableOpts := &mcp.StreamableHTTPOptions{Stateless: stateless}
	inbound := service.NewInboundHandler(service.NewStreamableHandler(server, streamableOpts), candidate.ClientTokenHashes(), service.InboundOptions{
		Logger:          logger,
		Mode:            sessionMode,
		Now:             testServeNow,
		Metrics:         metrics,
		ToolSurface:     surface,
		Diagnostics:     diagnostics,
		MaxRequestBytes: settings.MaxRequestBytes,
		MaxSessions:     settings.MaxSessions,
		SessionIdle:     settings.SessionIdle,
		AllowedHosts:    settings.AllowedHosts,
		AllowedOrigins:  settings.AllowedOrigins,
		Bound:           holder.bounds,
		Tokens: func() [][32]byte {
			assembly := runtime.Current()
			if assembly == nil {
				return nil
			}
			return assembly.ClientTokenHashes()
		},
		// One accepted-generation pair per request snapshot (single
		// runtime.Current() load inside CredentialPair).
		Credentials: runtime.CredentialPair,
	})
	resolverCell.handler = inbound
	promptSurface.SetAuthorization(authPolicy, inbound, denialRecorder)

	inboundMux := http.NewServeMux()
	prHandler := auth.NewProtectedResourceHandler(authCfg)
	inboundMux.Handle("/.well-known/oauth-protected-resource", prHandler)
	inboundMux.Handle("/.well-known/oauth-protected-resource/mcp", prHandler)
	inboundMux.Handle("/mcp/.well-known/oauth-protected-resource", prHandler)
	inboundMux.HandleFunc("/livez", func(w http.ResponseWriter, r *http.Request) {
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{RouteOutcome: "health"})
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("live\n"))
	})
	inboundMux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		observe.ContributeHTTP(r.Context(), observe.HTTPDecision{RouteOutcome: "health"})
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	inboundMux.Handle("/readyz", service.NewOperationsHandler(readiness, nil))
	authOptions := []auth.Option{
		auth.WithStaticFallback(true),
		auth.WithNow(diagnosticNowFromContext(ctx)),
	}
	if authCfg.SessionAdmissionEnabled || candidate.SessionAdmissionEnabled() {
		authOptions = append(authOptions, auth.WithSessionAdmission(inbound.SessionAdmission))
	}
	authMiddleware := auth.NewAuthMiddleware(authCfg, jwksCache, authOptions...)
	inboundMux.Handle("/mcp", authMiddleware(inbound))
	inboundMux.Handle("/mcp/", authMiddleware(inbound))
	// A root discovery probe gets an authenticated challenge rather than a
	// silent 404 while other root traffic stays on the catch-all handler.
	inboundMux.Handle("POST /{$}", authMiddleware(inbound))
	inboundMux.Handle("/", inbound)

	reloads := make(chan struct{}, 1)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go pumpReloads(ctx, hup, reloads)

	loop, err := service.NewLoop(runtime, service.LoopOptions{
		Load:    load,
		Durable: durableLoader(store),
		Deps: service.RefreshDeps{
			OnRejected: func(err error) {
				checks.rejected(err)
				published(nil)
			},
			ReloadDeps: newServeReloadDeps(serveReloadDepsInput{
				registry:         registry,
				persist:          persist,
				loadPrompts:      promptLoader(store),
				persistPrompts:   persistPrompts,
				loadResources:    resourceLoader(store),
				persistResources: persistResources,
				embed:            embedder(provider, model, settings.Embedding, settings.Search.IndexedTextMaxChars),
				modelDigest:      model.Digest(),
				systemScope:      authCfg.SystemScope,
				logger:           logger,
				settings:         settings,
				metrics:          metrics,
			})},
		Interval:      settings.RefreshInterval,
		Signals:       reloads,
		Metrics:       func(serverID, status, reason string) { metrics.RecordRefresh(serverID, status, reason) },
		ReloadMetrics: func(outcome, reason string) { metrics.RecordReload(outcome, orNone(reason)) },
		Published: func(assembly *service.Assembly) error {
			return publishAcceptedAssembly(assembly, promptSurface.Published, resourceSurface.Published, surface.Published, published)
		},
		Logf:   operatorLogf,
		Logger: logger,
	})
	if err != nil {
		return catalogLoopFailure()
	}

	inboundListener, err := net.Listen("tcp", settings.HTTPListen)
	if err != nil {
		return listenerBindFailure("inbound", settings.HTTPListen)
	}
	defer inboundListener.Close()
	operationsListener, err := net.Listen("tcp", settings.OperationsListen)
	if err != nil {
		return listenerBindFailure("operations", settings.OperationsListen)
	}
	defer operationsListener.Close()

	inboundServer := &http.Server{Handler: diagnostics.Wrap(inboundMux), ReadHeaderTimeout: readHeaderTimeout}
	operationsServer := &http.Server{
		Handler: service.RateLimit(
			service.NewOperationsHandler(readiness, metrics.Handler()),
			settings.OpsRequestsPerSecond,
			settings.OpsBurst,
		),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	loopErr := make(chan error, 1)
	go func() { loopErr <- carryStartupStage(loop.Start(ctx), startupStageCatalogLoopStart, "", "") }()
	listenerErr := make(chan error, 2)
	for _, running := range []struct {
		name     string
		server   *http.Server
		listener net.Listener
		address  string
	}{
		{name: "inbound", server: inboundServer, listener: inboundListener, address: settings.HTTPListen},
		{name: "operations", server: operationsServer, listener: operationsListener, address: settings.OperationsListen},
	} {
		go func(running struct {
			name     string
			server   *http.Server
			listener net.Listener
			address  string
		}) {
			listenerErr <- carryStartupStage(serveListenerFn(running.server, running.listener), startupStageListenerServe, running.name, running.address)
		}(running)
	}

	var failure error
	loopJoined := false
	select {
	case failure = <-loopErr:
		loopJoined = true
	case failure = <-listenerErr:
	case <-ctx.Done():
	}
	cancel()

	// Drain the listeners and the loop concurrently under one budget: an open
	// bridged stream can keep Shutdown waiting, and serializing the two would
	// spend the whole budget on the listener before the loop is observed.
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelDrain()
	var draining sync.WaitGroup
	draining.Add(1)
	go func() {
		defer draining.Done()
		var servers sync.WaitGroup
		for _, current := range []*http.Server{inboundServer, operationsServer} {
			servers.Add(1)
			go func(server *http.Server) {
				defer servers.Done()
				// A bridged session holds a long-lived stream, so waiting for the
				// listener to go idle would never finish: Close stops accepting and
				// releases those streams first, and Shutdown then drains whatever
				// request was still in flight.
				_ = server.Close()
				_ = server.Shutdown(drainCtx)
			}(current)
		}
		servers.Wait()
	}()
	if !loopJoined {
		select {
		case err := <-loopErr:
			failure = firstError(failure, err)
			loopJoined = true
		case <-drainCtx.Done():
			failure = firstError(failure, carryStartupStage(errors.New("the catalog loop did not drain"), startupStageCatalogLoopDrain, "", ""))
		}
	}
	draining.Wait()
	if !loopJoined {
		failure = firstError(failure, <-loopErr)
	}
	closeStore()
	if failure == nil {
		return nil
	}
	var configFailure *config.Diagnostics
	if errors.As(failure, &configFailure) {
		return failure
	}
	return startupFailureForError(failure)
}

// serveListener serves one listener and reports whether it stopped for a reason
// other than the process shutting it down.
func serveListener(server *http.Server, listener net.Listener) error {
	err := server.Serve(listener)
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// firstError reports the first non-nil error so the shutdown path never hides
// the failure that ended the process.
func firstError(first, second error) error {
	if first != nil {
		return first
	}
	return second
}
func publishAcceptedAssembly(
	assembly *service.Assembly,
	publishPrompts func(*service.Assembly),
	publishResources func(*service.Assembly),
	publishProjection func(*service.Assembly) error,
	publishObserver func(*service.Assembly),
) error {
	publishPrompts(assembly)
	publishResources(assembly)
	err := publishProjection(assembly)
	publishObserver(assembly)
	return err
}

// liveRetainedResultBounds mirrors configHolder.bounds for the retained-result
// ceilings: the published generation once one exists, the staged candidate
// before the first admission. It lives here because cmd/mcp-bridge/serve.go is
// the declared write root for the surface construction.
func liveRetainedResultBounds(holder *configHolder) config.RetainedResultBounds {
	holder.mu.Lock()
	defer holder.mu.Unlock()
	if holder.published != nil {
		return holder.published.RetainedResultBounds
	}
	return holder.staged.RetainedResultBounds
}
