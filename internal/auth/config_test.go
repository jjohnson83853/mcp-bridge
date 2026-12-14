package auth

import (
	"os"
	"testing"
)

func TestNewConfigFromEnvDefaults(t *testing.T) {
	t.Setenv("POCKET_ID_ISSUER", "")
	t.Setenv("POCKET_ID_JWKS_URL", "")
	t.Setenv("MCP_RESOURCE_URL", "")
	t.Setenv("MCP_REQUIRED_SCOPE", "")
	t.Setenv("MCP_SYSTEM_SCOPE", "")

	config := NewConfigFromEnv()

	if config.PocketIDIssuer != DefaultPocketIDIssuer {
		t.Errorf("PocketIDIssuer = %q, want default %q", config.PocketIDIssuer, DefaultPocketIDIssuer)
	}
	if config.PocketIDJWKSURL != DefaultPocketIDJWKSURL {
		t.Errorf("PocketIDJWKSURL = %q, want default %q", config.PocketIDJWKSURL, DefaultPocketIDJWKSURL)
	}
	if config.MCPResourceURL != DefaultMCPResourceURL {
		t.Errorf("MCPResourceURL = %q, want default %q", config.MCPResourceURL, DefaultMCPResourceURL)
	}
	if config.MCPRequiredScope != DefaultMCPRequiredScope {
		t.Errorf("MCPRequiredScope = %q, want default %q", config.MCPRequiredScope, DefaultMCPRequiredScope)
	}
	if config.SystemScope != DefaultSystemScope {
		t.Errorf("SystemScope = %q, want default %q", config.SystemScope, DefaultSystemScope)
	}
}

func TestNewConfigFromEnvOverrides(t *testing.T) {
	const (
		issuer       = "https://issuer.example.com"
		jwks         = "https://issuer.example.com/jwks.json"
		wantResource = "https://mcp.example.com"
		scope        = "mcp:tools"
	)

	t.Setenv("POCKET_ID_ISSUER", issuer)
	t.Setenv("POCKET_ID_JWKS_URL", jwks)
	t.Setenv("MCP_RESOURCE_URL", wantResource)
	t.Setenv("MCP_REQUIRED_SCOPE", scope)
	t.Setenv("MCP_SYSTEM_SCOPE", "sys-scope")

	config := NewConfigFromEnv()

	if config.PocketIDIssuer != issuer {
		t.Errorf("PocketIDIssuer = %q, want %q", config.PocketIDIssuer, issuer)
	}
	if config.PocketIDJWKSURL != jwks {
		t.Errorf("PocketIDJWKSURL = %q, want %q", config.PocketIDJWKSURL, jwks)
	}
	if config.MCPResourceURL != wantResource {
		t.Errorf("MCPResourceURL = %q, want %q", config.MCPResourceURL, wantResource)
	}
	if config.MCPRequiredScope != scope {
		t.Errorf("MCPRequiredScope = %q, want %q", config.MCPRequiredScope, scope)
	}
	if config.SystemScope != "sys-scope" {
		t.Errorf("SystemScope = %q, want %q", config.SystemScope, "sys-scope")
	}
}

func TestNewConfigFromEnvGroupsClaim(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		orig, had := os.LookupEnv("POCKET_ID_GROUPS_CLAIM")
		if err := os.Unsetenv("POCKET_ID_GROUPS_CLAIM"); err != nil {
			t.Fatalf("unset env: %v", err)
		}
		t.Cleanup(func() {
			if had {
				_ = os.Setenv("POCKET_ID_GROUPS_CLAIM", orig)
			} else {
				_ = os.Unsetenv("POCKET_ID_GROUPS_CLAIM")
			}
		})

		config := NewConfigFromEnv()
		if config.PocketIDGroupsClaim != DefaultPocketIDGroupsClaim {
			t.Errorf("PocketIDGroupsClaim = %q, want default %q", config.PocketIDGroupsClaim, DefaultPocketIDGroupsClaim)
		}
		if config.PocketIDGroupsClaim != "groups" {
			t.Errorf("PocketIDGroupsClaim = %q, want %q", config.PocketIDGroupsClaim, "groups")
		}
	})

	t.Run("empty", func(t *testing.T) {
		t.Setenv("POCKET_ID_GROUPS_CLAIM", "")

		config := NewConfigFromEnv()
		if config.PocketIDGroupsClaim != DefaultPocketIDGroupsClaim {
			t.Errorf("PocketIDGroupsClaim = %q, want default %q", config.PocketIDGroupsClaim, DefaultPocketIDGroupsClaim)
		}
	})

	t.Run("custom", func(t *testing.T) {
		t.Setenv("POCKET_ID_GROUPS_CLAIM", "tenant_groups")

		config := NewConfigFromEnv()
		if config.PocketIDGroupsClaim != "tenant_groups" {
			t.Errorf("PocketIDGroupsClaim = %q, want %q", config.PocketIDGroupsClaim, "tenant_groups")
		}
	})
}

func TestNewConfigFromEnvPartialOverrides(t *testing.T) {
	const issuer = "https://partial.example.com"

	t.Setenv("POCKET_ID_ISSUER", issuer)
	t.Setenv("POCKET_ID_JWKS_URL", "")
	t.Setenv("MCP_RESOURCE_URL", "")
	t.Setenv("MCP_REQUIRED_SCOPE", "")

	config := NewConfigFromEnv()

	if config.PocketIDIssuer != issuer {
		t.Errorf("PocketIDIssuer = %q, want %q", config.PocketIDIssuer, issuer)
	}
	if config.PocketIDJWKSURL != DefaultPocketIDJWKSURL {
		t.Errorf("PocketIDJWKSURL = %q, want default %q", config.PocketIDJWKSURL, DefaultPocketIDJWKSURL)
	}
	if config.MCPResourceURL != DefaultMCPResourceURL {
		t.Errorf("MCPResourceURL = %q, want default %q", config.MCPResourceURL, DefaultMCPResourceURL)
	}
	if config.MCPRequiredScope != DefaultMCPRequiredScope {
		t.Errorf("MCPRequiredScope = %q, want default %q", config.MCPRequiredScope, DefaultMCPRequiredScope)
	}
}
