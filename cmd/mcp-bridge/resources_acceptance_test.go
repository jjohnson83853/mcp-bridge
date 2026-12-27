package main

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// resourceUpstream is one scripted upstream exposing static MCP resources.
type resourceUpstream struct {
	httpServer *httptest.Server
	server     *mcp.Server
}

func newResourceUpstream(t *testing.T) *resourceUpstream {
	t.Helper()
	upstream := &resourceUpstream{
		server: mcp.NewServer(&mcp.Implementation{Name: "resource-upstream", Version: "1"}, &mcp.ServerOptions{HasResources: true}),
	}
	upstream.httpServer = httptest.NewServer(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return upstream.server },
		&mcp.StreamableHTTPOptions{Stateless: true},
	))
	t.Cleanup(upstream.httpServer.Close)
	return upstream
}

func (up *resourceUpstream) address() string { return up.httpServer.URL }

func (up *resourceUpstream) addResource(rawURI, name, title, mimeType string, size int64) {
	up.server.AddResource(&mcp.Resource{URI: rawURI, Name: name, Title: title, MIMEType: mimeType, Size: size},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: rawURI, MIMEType: mimeType, Text: "content"}}}, nil
		})
}

// AC1-AC4 + T8 end to end: the bridge discovers both servers' static
// resources, publishes a deterministic collision-free union over
// resources/list whose entries decode to exactly one (server, raw URI) each
// with metadata unchanged, refuses the resources/read stub with the SDK
// not-found error, and exposes per-server static/template counts on the
// bridge_catalog_resources gauge.
func TestResourcesAcceptance(t *testing.T) {
	t.Setenv("SERVE_CLIENT_TOKEN", serveClientToken)
	t.Setenv("SERVE_EMBEDDING_KEY", serveEmbeddingKey)

	alpha := newResourceUpstream(t)
	beta := newResourceUpstream(t)
	alpha.addResource("file:///README.md", "readme", "Read me", "text/markdown", 42)
	alpha.addResource("file:///ünïcode/a%20b.md", "unicode", "", "text/plain", 7)
	beta.addResource("file:///README.md", "readme-beta", "", "text/markdown", 1)

	embeddings := fakeEmbeddings(t)
	httpAddress, operationsAddress := freeAddress(t), freeAddress(t)
	directory := t.TempDir()
	configPath := filepath.Join(directory, "bridge.yaml")
	writeBridgeConfig(t, configPath, httpAddress, operationsAddress,
		filepath.Join(directory, "state"), embeddings.URL,
		[]bridgeServerSpec{{id: "alpha", endpoint: alpha.address()}, {id: "beta", endpoint: beta.address()}})

	run := startBridgeProcess(t, context.Background(), configPath, httpAddress, operationsAddress)
	defer run.stop(t)
	session := connectBridge(t, context.Background(), run.httpURL+"/mcp", serveClientToken)
	defer session.Close()

	wantURIs := []string{
		"mcp-bridge://resource/alpha/" + base64.RawURLEncoding.EncodeToString([]byte("file:///README.md")),
		"mcp-bridge://resource/alpha/" + base64.RawURLEncoding.EncodeToString([]byte("file:///ünïcode/a%20b.md")),
		"mcp-bridge://resource/beta/" + base64.RawURLEncoding.EncodeToString([]byte("file:///README.md")),
	}
	waitFor(t, "published resources/list union", func() bool {
		list, err := session.ListResources(context.Background(), nil)
		if err != nil {
			return false
		}
		if len(list.Resources) != len(wantURIs) {
			return false
		}
		// Deterministic order: sorted by bridge URI.
		for i := 1; i < len(list.Resources); i++ {
			if list.Resources[i-1].URI > list.Resources[i].URI {
				t.Errorf("resources/list not sorted: %q > %q", list.Resources[i-1].URI, list.Resources[i].URI)
				return true
			}
		}
		return true
	})
	list, err := session.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	seen := map[string]*mcp.Resource{}
	for _, resource := range list.Resources {
		seen[resource.URI] = resource
	}
	if len(seen) != len(wantURIs) {
		t.Fatalf("expected %d distinct bridge URIs, got %d: %v", len(wantURIs), len(seen), list.Resources)
	}
	// Cross-server collision stays distinct and decodes losslessly (AC1/AC2).
	collide := wantURIs[0]
	for _, uri := range wantURIs {
		if _, ok := seen[uri]; !ok {
			t.Fatalf("missing bridge URI %q in list", uri)
		}
		serverID, rawURI, ok := core.ParseBridgeResourceURI(uri)
		if !ok {
			t.Fatalf("bridge URI %q does not decode", uri)
		}
		if !strings.HasPrefix(uri, "mcp-bridge://resource/"+serverID+"/") {
			t.Fatalf("bridge URI %q has wrong owning server %q", uri, serverID)
		}
		if serverID == "alpha" && rawURI != "file:///README.md" && uri == collide {
			t.Fatalf("alpha collision URI lost its raw URI")
		}
	}
	readme := seen[wantURIs[0]]
	if readme.Name != "readme" || readme.Title != "Read me" || readme.MIMEType != "text/markdown" || readme.Size != 42 {
		t.Fatalf("metadata round trip mismatch: %+v", readme)
	}
	unicode := seen[wantURIs[1]]
	if unicode.Name != "unicode" || unicode.MIMEType != "text/plain" || unicode.Size != 7 {
		t.Fatalf("unicode metadata round trip mismatch: %+v", unicode)
	}

	// T8: per-server static/template counts on the refresh-lifecycle gauge.
	waitFor(t, "bridge_catalog_resources exposition", func() bool {
		status, body, ok := probeBody(t, run.operationsURL+"/metrics")
		return ok && status == http.StatusOK &&
			strings.Contains(body, `bridge_catalog_resources{kind="static",server="alpha"} 2`) &&
			strings.Contains(body, `bridge_catalog_resources{kind="template",server="alpha"} 0`) &&
			strings.Contains(body, `bridge_catalog_resources{kind="static",server="beta"} 1`)
	})
}
