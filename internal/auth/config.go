// Package auth provides configuration and JWT claim helpers for the
// MCP bridge's Pocket ID based authentication flow.
package auth

import (
	"os"
	"strings"
)

// Config holds the authentication settings resolved from the environment.
type Config struct {
	PocketIDIssuer          string
	PocketIDJWKSURL         string
	MCPResourceURL          string
	MCPRequiredScope        string
	SystemScope             string
	PocketIDGroupsClaim     string
	SessionAdmissionEnabled bool
}

// Default values applied when the corresponding environment variables are unset.
const (
	DefaultPocketIDIssuer      = "https://id.bullprog.com"
	DefaultPocketIDJWKSURL     = "https://id.bullprog.com/.well-known/jwks.json"
	DefaultMCPResourceURL      = "https://mcp.bullprog.com/mcp"
	DefaultMCPRequiredScope    = ""
	DefaultSystemScope         = "mcp-system"
	DefaultPocketIDGroupsClaim = "groups"
)

// NewConfigFromEnv builds a Config from environment variables, falling back
// to the package defaults for any variable that is unset or empty.
func NewConfigFromEnv() Config {
	return Config{
		PocketIDIssuer:          envOr("POCKET_ID_ISSUER", DefaultPocketIDIssuer),
		PocketIDJWKSURL:         envOr("POCKET_ID_JWKS_URL", DefaultPocketIDJWKSURL),
		MCPResourceURL:          envOr("MCP_RESOURCE_URL", DefaultMCPResourceURL),
		MCPRequiredScope:        envOr("MCP_REQUIRED_SCOPE", DefaultMCPRequiredScope),
		SystemScope:             envOr("MCP_SYSTEM_SCOPE", DefaultSystemScope),
		PocketIDGroupsClaim:     envOr("POCKET_ID_GROUPS_CLAIM", DefaultPocketIDGroupsClaim),
		SessionAdmissionEnabled: envBool("MCP_SESSION_ADMISSION_ENABLED"),
	}
}

// envBool returns true when the named environment variable is set to
// "true" (case-insensitive) or "1"; it returns false otherwise, including
// when the variable is unset.
func envBool(name string) bool {
	value, ok := lookupEnv(name)
	if !ok {
		return false
	}
	return strings.EqualFold(value, "true") || value == "1"
}

// envOr returns the value of the named environment variable, or the fallback
// when the variable is unset or empty.
func envOr(name, fallback string) string {
	if value, ok := lookupEnv(name); ok && value != "" {
		return value
	}
	return fallback
}

// lookupEnv is a small indirection so tests can inject values via t.Setenv
// while keeping the lookup logic in one place.
func lookupEnv(name string) (string, bool) {
	return os.LookupEnv(name)
}
