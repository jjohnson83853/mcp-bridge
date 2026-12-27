package service

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
)

func NewMCPServer() *mcp.Server {
	return NewMCPServerWithPageSize(0)
}

// NewMCPServerWithPageSize constructs the bridge server with the shared SDK
// page bound. A non-positive bound normalizes to 0, which the SDK treats as
// its default page size; negative values must never reach the SDK, which
// panics on them.
func NewMCPServerWithPageSize(pageSize int) *mcp.Server {
	if pageSize < 0 {
		pageSize = 0
	}
	return mcp.NewServer(&mcp.Implementation{Name: "mcp-bridge", Version: "1"}, &mcp.ServerOptions{
		HasPrompts:   true,
		HasResources: true,
		PageSize:     pageSize,
		SetCacheable: func(_ context.Context, req mcp.Request, c *mcp.Cacheable) {
			if req == nil || c == nil {
				return
			}
			if _, ok := req.GetParams().(*mcp.ListToolsParams); ok {
				c.TTLMs = 0
				c.CacheScope = "private"
			}
		},
	})
}
func NewStreamableHandler(server *mcp.Server, opts ...*mcp.StreamableHTTPOptions) http.Handler {
	var streamableOpts *mcp.StreamableHTTPOptions
	if len(opts) > 0 && opts[0] != nil {
		streamableOpts = opts[0]
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, streamableOpts)
}
