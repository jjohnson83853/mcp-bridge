package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type promptFetcher interface {
	GetPrompt(context.Context, string, string, map[string]string) (*mcp.GetPromptResult, error)
}

type PromptSurface struct {
	mu           sync.Mutex
	server       *mcp.Server
	runtime      *Runtime
	definitions  map[string]storage.Prompt
	logf         func(string)
	metrics      *observe.Metrics
	policy       auth.Policy
	resolver     auth.PrincipalResolver
	denyRecorder *observe.AuthorizationDenialRecorder
}

// PromptSurface satisfies the tool surface's prompt-definition source.
var _ PromptDefinitionSource = (*PromptSurface)(nil)

// SetAuthorization attaches the immutable startup policy, the per-request
// principal resolver, and the denial recorder used by prompts/get.
// Wiring happens once before serving (T7). The zero policy (!Enabled)
// preserves legacy behavior: every caller is allowed.
func (p *PromptSurface) SetAuthorization(policy auth.Policy, resolver auth.PrincipalResolver, recorder *observe.AuthorizationDenialRecorder) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.policy = policy
	p.resolver = resolver
	p.denyRecorder = recorder
}

// Definitions returns a snapshot copy of prompt name -> owning server id,
// taken under p.mu. Mutating the returned map cannot affect the surface.
func (p *PromptSurface) Definitions() PromptDefinitions {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(PromptDefinitions, len(p.definitions))
	for name, definition := range p.definitions {
		out[name] = definition.ServerID
	}
	return out
}

// SetMetrics attaches the metrics surface the publication reports its count to.
// Wiring happens once before serving; the gauge carries no prompt or server
// label (R-27/AC-29).
func (p *PromptSurface) SetMetrics(metrics *observe.Metrics) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.metrics = metrics
}

func NewPromptSurface(runtime *Runtime, logf ...func(string)) *PromptSurface {
	var log func(string)
	if len(logf) > 0 {
		log = logf[0]
	}
	return &PromptSurface{runtime: runtime, definitions: make(map[string]storage.Prompt), logf: log}
}

func (p *PromptSurface) Register(server *mcp.Server) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.server = server
}

// promptArgumentsPublishable is the single publication-validity rule for
// stored prompt Arguments: empty Arguments are publishable, otherwise the
// JSON must decode as a prompt-argument array. Published applies it at
// both of its gates (the invalid-schema report+skip and the registration
// gate), and search snapshot/eligibility reuse it so a searchable prompt
// is always a publishable, get-able prompt.
func promptArgumentsPublishable(arguments json.RawMessage) bool {
	if len(arguments) == 0 {
		return true
	}
	var args []*mcp.PromptArgument
	return json.Unmarshal(arguments, &args) == nil
}

// Published reconciles the inbound SDK prompt registry with one immutable publication.
func (p *PromptSurface) Published(assembly *Assembly) {
	if assembly == nil {
		return
	}
	published := assembly.Prompts()
	next := make(map[string]storage.Prompt, len(published))
	for _, prompt := range published {
		if _, exists := next[prompt.PublicName]; exists {
			p.report("duplicate public name")
			return
		}
		next[prompt.PublicName] = prompt
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server == nil {
		return
	}
	valid := make(map[string]storage.Prompt, len(next))
	for name, definition := range next {
		if !promptArgumentsPublishable(definition.Arguments) {
			p.report("invalid stored argument schema")
			continue
		}
		valid[name] = definition
	}
	next = make(map[string]storage.Prompt, len(valid))
	for name, definition := range valid {
		next[name] = definition
	}
	for name, previous := range p.definitions {
		current, exists := next[name]
		if !exists {
			p.server.RemovePrompts(name)
			continue
		}
		if reflect.DeepEqual(previous, current) {
			delete(next, name)
		}
	}
	for name, definition := range next {
		prompt := &mcp.Prompt{Name: name, Title: definition.Title, Description: promptDescription(definition)}
		if !promptArgumentsPublishable(definition.Arguments) {
			continue
		}
		if len(definition.Arguments) > 0 {
			if err := json.Unmarshal(definition.Arguments, &prompt.Arguments); err != nil {
				continue
			}
		}
		captured := definition
		p.server.AddPrompt(prompt, func(ctx context.Context, request *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return p.get(ctx, request, captured)
		})
	}
	p.definitions = valid
	if p.metrics != nil {
		p.metrics.SetCatalogPrompts(len(valid))
	}
}

// promptDescription keeps the upstream description and adds the human-readable
// provenance a client needs to tell two colliding public names apart. Only the
// server id is added: the raw upstream name stays out of the wire definition
// and remains private routing provenance (R-25/AC-27).
func promptDescription(definition storage.Prompt) string {
	provenance := "via " + definition.ServerID
	if definition.Description == "" {
		return provenance
	}
	return definition.Description + " (" + provenance + ")"
}

func (p *PromptSurface) report(reason string) {
	if p.logf != nil {
		p.logf("prompt publication rejected: " + reason)
	}
}

func (p *PromptSurface) get(ctx context.Context, request *mcp.GetPromptRequest, definition storage.Prompt) (*mcp.GetPromptResult, error) {
	start := time.Now()
	if request == nil || request.Params == nil {
		return nil, errors.New("invalid prompt request")
	}
	if !p.authorizedPrompt(ctx, request, definition, start) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidRequest, Message: codeInsufficientScope}
	}
	assembly := p.runtime.Current()
	if assembly == nil {
		return nil, errors.New("prompt unavailable")
	}
	server, exists := assembly.Server(definition.ServerID)
	if !exists {
		return nil, errors.New("prompt unavailable")
	}
	fetcher, exists := server.Client.(promptFetcher)
	if !exists {
		return nil, errors.New("prompt unavailable")
	}
	result, err := fetcher.GetPrompt(ctx, definition.ServerID, definition.RawName, request.Params.Arguments)
	if err != nil {
		return nil, errors.New("prompt unavailable")
	}
	return result, nil
}

// authorizedPrompt resolves the caller via Resolve(ctx, sessionIDOf(request))
// and reports whether the owning server is allowed. A refusal emits exactly
// one prompts_get denial record (server+operation, no tool) before the
// caller returns the insufficient_scope pair; nothing is dispatched.
func (p *PromptSurface) authorizedPrompt(ctx context.Context, request *mcp.GetPromptRequest, definition storage.Prompt, start time.Time) bool {
	p.mu.Lock()
	policy, resolver, recorder, metrics := p.policy, p.resolver, p.denyRecorder, p.metrics
	p.mu.Unlock()
	var principal *auth.Principal
	if resolver != nil {
		principal, _ = resolver.Resolve(ctx, sessionIDOf(request))
	}
	if policy.AllowsServer(principal, definition.ServerID) {
		return true
	}
	if recorder == nil && metrics != nil {
		recorder = observe.NewAuthorizationDenialRecorder(nil, metrics)
	}
	if recorder != nil {
		recorder.RecordAuthorizationDenial(observe.AuthorizationDenial{
			Operation: observe.AuthorizationOperationPromptsGet,
			AuthKind:  denialKind(principal),
			Subject:   denialSubject(principal),
			Server:    definition.ServerID,
			Duration:  time.Since(start),
		})
	}
	return false
}
