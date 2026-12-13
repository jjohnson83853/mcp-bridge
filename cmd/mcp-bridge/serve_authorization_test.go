package main

import (
	"context"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
)

const serveAuthConfig = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
    credentials:
      bearer: {env: SERVE_AUTH_ALPHA_SECRET}
client_auth:
  bearer_tokens:
    - {env: SERVE_AUTH_TOKEN, id: cred-a, servers: [alpha]}
authorization:
  scopes:
    notes:read: {servers: [alpha]}
pins: []
`

func TestServeAuthorizationSnapshotWiring(t *testing.T) {
	t.Setenv("SERVE_AUTH_ALPHA_SECRET", "alpha-secret")
	t.Setenv("SERVE_AUTH_TOKEN", "token-a")
	t.Setenv("MCP_SYSTEM_SCOPE", "custom-system")
	cfg, err := config.Parse([]byte(serveAuthConfig), ".")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	authCfg := auth.NewConfigFromEnv()
	policy, err := startupAuthorization(cfg, authCfg.SystemScope)
	if err != nil {
		t.Fatalf("startupAuthorization: %v", err)
	}
	if !policy.Enabled || policy.SystemScope != "custom-system" {
		t.Fatalf("policy = %+v; want Enabled with custom-system", policy)
	}
	if _, ok := policy.Credentials["cred-a"]; !ok {
		t.Fatalf("policy credentials = %v; want cred-a", policy.Credentials)
	}
	if cfg.AuthorizationDigest(authCfg.SystemScope) != cfg.AuthorizationDigest("custom-system") {
		t.Fatal("digest does not use injected system scope")
	}
	for _, bad := range []string{"has space", "tab\ttab", strings.Repeat("x", 129), ""} {
		if _, err := startupAuthorization(cfg, bad); err == nil {
			t.Fatalf("startupAuthorization(%q) accepted invalid scope", bad)
		}
	}
}

func TestPrincipalResolverCellDelegates(t *testing.T) {
	cell := &principalResolverCell{}
	if p, ok := cell.Resolve(context.Background(), "sdk-1"); p != nil || ok {
		t.Fatal("unset cell resolved a principal")
	}
}
