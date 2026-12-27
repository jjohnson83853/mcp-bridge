package service

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"

	"github.com/jjohnson83853/mcp-bridge/internal/storage"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ResourceCounts is one server's per-kind resource count for the publication
// lifecycle (R9/T14): the template kind stays 0 until #75 lands but is always
// written so zero is explicit.
type ResourceCounts struct {
	Static   int
	Template int
}

// ResourceDefinitions maps a bridge resource URI to its owning server id.
type ResourceDefinitions map[string]string

// ResourceDefinitionSource supplies a snapshot of bridge resource URI ->
// server definitions for the resources/list server filter.
type ResourceDefinitionSource interface {
	Definitions() ResourceDefinitions
}

// ResourceSurface registers and reconciles the bridge's published static
// resources on the inbound SDK server, mirroring the PromptSurface lifecycle.
// The read handler is a deliberate stub: resources/read forwarding is #76,
// so every registered resource answers not found and disabled/unregistered
// rows are unreadable.
type ResourceSurface struct {
	mu      sync.Mutex
	server  *mcp.Server
	runtime *Runtime
	rows    map[string]storage.Resource
	logf    func(string)
}

var _ ResourceDefinitionSource = (*ResourceSurface)(nil)

// NewResourceSurface builds the surface; the optional logf receives bounded
// publication reports with no URI, name, or title.
func NewResourceSurface(runtime *Runtime, logf ...func(string)) *ResourceSurface {
	var log func(string)
	if len(logf) > 0 {
		log = logf[0]
	}
	return &ResourceSurface{runtime: runtime, rows: make(map[string]storage.Resource), logf: log}
}

// Register attaches the SDK server the surface publishes onto.
func (r *ResourceSurface) Register(server *mcp.Server) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.server = server
}

// Definitions returns a snapshot copy of bridge URI -> owning server id,
// taken under r.mu. Mutating the returned map cannot affect the surface.
func (r *ResourceSurface) Definitions() ResourceDefinitions {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(ResourceDefinitions, len(r.rows))
	for uri, row := range r.rows {
		out[uri] = row.ServerID
	}
	return out
}

// Published reconciles the inbound SDK resource registry with one immutable
// publication: added/changed rows are (re-)registered with all stored
// metadata fields copied unchanged (R3), dropped rows are removed, and the
// definition map is replaced atomically.
func (r *ResourceSurface) Published(assembly *Assembly) {
	if assembly == nil {
		return
	}
	published := assembly.Resources()
	next := make(map[string]storage.Resource, len(published))
	for _, row := range published {
		uri := row.BridgeURI()
		if _, exists := next[uri]; exists {
			r.report("duplicate bridge resource URI")
			return
		}
		next[uri] = row
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.server == nil {
		return
	}
	for uri := range r.rows {
		if _, exists := next[uri]; !exists {
			r.server.RemoveResources(uri)
		}
	}
	registered := make(map[string]storage.Resource, len(next))
	for uri, row := range next {
		if previous, exists := r.rows[uri]; exists && reflect.DeepEqual(previous, row) {
			registered[uri] = row
			continue
		}
		resource, err := resourceFromRow(uri, row)
		if err != nil {
			r.report("invalid stored resource metadata")
			continue
		}
		captured := uri
		r.server.AddResource(resource, func(ctx context.Context, request *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			// resources/read forwarding is the #74 non-goal (#76): a
			// published resource stays listed but unreadable.
			return nil, mcp.ResourceNotFoundError(captured)
		})
		registered[uri] = row
	}
	r.rows = registered
}

// resourceFromRow copies every stored metadata field unchanged into the SDK
// resource definition, unmarshalling the optional icons and annotations
// payloads.
func resourceFromRow(uri string, row storage.Resource) (*mcp.Resource, error) {
	resource := &mcp.Resource{
		URI:         uri,
		Name:        row.Name,
		Title:       row.Title,
		Description: row.Description,
		MIMEType:    row.MIMEType,
		Size:        row.Size,
	}
	if len(row.Icons) > 0 {
		if err := json.Unmarshal(row.Icons, &resource.Icons); err != nil {
			return nil, err
		}
	}
	if len(row.Annotations) > 0 {
		if err := json.Unmarshal(row.Annotations, &resource.Annotations); err != nil {
			return nil, err
		}
	}
	return resource, nil
}

func (r *ResourceSurface) report(reason string) {
	if r.logf != nil {
		r.logf("resource publication rejected: " + reason)
	}
}
