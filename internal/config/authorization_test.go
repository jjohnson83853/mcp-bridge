package config_test

import (
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
)

// authzBase is a minimal valid document with two servers. The authorization
// block and client entries are appended/replaced per case.
const authzBase = `schema_version: 1
servers:
  - id: alpha
    endpoint: https://alpha.invalid/mcp
  - id: beta
    endpoint: https://beta.invalid/mcp
`

func authzParse(t *testing.T, doc string) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(doc), ".")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

func TestAuthorizationParseValidScopesAndCredentials(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "client-a-value")
	doc := authzBase + `authorization:
  scopes:
    notes:read:
      servers: [alpha]
      tools:
        - {server: beta, tool: wiki_search_notes}
        - {server: alpha, tool: future_tool}
    notes:write:
      servers: [beta]
client_auth:
  bearer_tokens:
    - env: AUTHZ_CLIENT_A
      id: laptop-static
      servers: [alpha]
      tools: [{server: beta, tool: wiki_read_note}]
pins: []
`
	cfg := authzParse(t, doc)
	policy := cfg.AuthorizationPolicy("mcp-system")
	if !policy.Enabled {
		t.Fatal("policy.Enabled = false, want true")
	}
	if policy.SystemScope != "mcp-system" {
		t.Fatalf("SystemScope = %q, want injected mcp-system", policy.SystemScope)
	}
	read, ok := policy.Scopes["notes:read"]
	if !ok || len(read.Servers) != 1 || read.Servers[0] != "alpha" || len(read.Tools) != 2 {
		t.Fatalf("notes:read grant = %+v (present %t)", read, ok)
	}
	cred, ok := policy.Credentials["laptop-static"]
	if !ok || len(cred.Servers) != 1 || cred.Servers[0] != "alpha" ||
		len(cred.Tools) != 1 || cred.Tools[0].Server != "beta" || cred.Tools[0].Tool != "wiki_read_note" {
		t.Fatalf("laptop-static grant = %+v (present %t)", cred, ok)
	}
	if len(cfg.ClientTokenHashes()) != 1 {
		t.Fatalf("ClientTokenHashes len = %d, want 1", len(cfg.ClientTokenHashes()))
	}
}

func TestAuthorizationRejectsUnknownServer(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "client-a-value")
	cases := []struct{ name, doc string }{
		{"scope servers", authzBase + "authorization:\n  scopes:\n    s1:\n      servers: [ghost]\npins: []\n"},
		{"scope tools", authzBase + "authorization:\n  scopes:\n    s1:\n      tools: [{server: ghost, tool: t1}]\npins: []\n"},
		{"credential servers", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      id: c1\n      servers: [ghost]\npins: []\n"},
		{"credential tools", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      id: c1\n      tools: [{server: ghost, tool: t1}]\npins: []\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Parse([]byte(tc.doc), ".")
			if err == nil {
				t.Fatalf("Parse accepted unknown server (%s)", tc.name)
			}
			if !strings.Contains(err.Error(), "authorization_server_unknown") {
				t.Fatalf("error = %v, want authorization_server_unknown", err)
			}
		})
	}
}

func TestAuthorizationRejectsMalformedGrants(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "client-a-value")
	cases := []struct{ name, doc string }{
		{"credential grants without id", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      servers: [alpha]\npins: []\n"},
		{"credential env and file", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      file: /tmp/x\n      id: c1\n      servers: [alpha]\npins: []\n"},
		{"scope unknown key", authzBase + "authorization:\n  scopes:\n    s1:\n      bogus: [alpha]\npins: []\n"},
		{"tool grant missing tool", authzBase + "authorization:\n  scopes:\n    s1:\n      tools: [{server: alpha}]\npins: []\n"},
		{"tool grant bad name", authzBase + "authorization:\n  scopes:\n    s1:\n      tools: [{server: alpha, tool: 'bad tool'}]\npins: []\n"},
		{"scope name with space", authzBase + "authorization:\n  scopes:\n    'bad scope':\n      servers: [alpha]\npins: []\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := config.Parse([]byte(tc.doc), "."); err == nil {
				t.Fatalf("Parse accepted malformed grant (%s)", tc.name)
			}
		})
	}
}

func TestAuthorizationDuplicateCredentialIDOnlyWhenEnabled(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "value-a")
	t.Setenv("AUTHZ_CLIENT_B", "value-b")
	dupIDs := "client_auth:\n  bearer_tokens:\n" +
		"    - env: AUTHZ_CLIENT_A\n      id: same-id\n" +
		"    - env: AUTHZ_CLIENT_B\n      id: same-id\npins: []\n"
	// Not enabled: no authorization block, no grants anywhere.
	authzParse(t, authzBase+dupIDs)
	// Enabled by an empty authorization block: duplicate id rejected.
	if _, err := config.Parse([]byte(authzBase+"authorization: {}\n"+dupIDs), "."); err == nil {
		t.Fatal("Parse accepted duplicate credential id under Enabled")
	}
}

func TestAuthorizationDuplicateTokenValueRules(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "shared-value")
	t.Setenv("AUTHZ_CLIENT_B", "shared-value")
	// Grantless no-id entries sharing one value parse even when Enabled via scopes.
	grantless := authzBase + "authorization:\n  scopes:\n    s1:\n      servers: [alpha]\n" +
		"client_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\n    - {env: AUTHZ_CLIENT_B}\npins: []\n"
	authzParse(t, grantless)
	// Differing ids/grants sharing one value rejected when Enabled.
	differing := authzBase + "authorization:\n  scopes:\n    s1:\n      servers: [alpha]\n" +
		"client_auth:\n  bearer_tokens:\n" +
		"    - env: AUTHZ_CLIENT_A\n      id: one\n      servers: [alpha]\n" +
		"    - env: AUTHZ_CLIENT_B\n      id: two\n      servers: [beta]\npins: []\n"
	if _, err := config.Parse([]byte(differing), "."); err == nil {
		t.Fatal("Parse accepted ambiguous duplicate token value under Enabled")
	}
	// Same document without the authorization block: the credential grants
	// themselves enable the policy, so it must still be rejected.
	noBlock := authzBase + "client_auth:\n  bearer_tokens:\n" +
		"    - env: AUTHZ_CLIENT_A\n      id: one\n      servers: [alpha]\n" +
		"    - env: AUTHZ_CLIENT_B\n      id: two\n      servers: [beta]\npins: []\n"
	if _, err := config.Parse([]byte(noBlock), "."); err == nil {
		t.Fatal("Parse accepted ambiguous duplicate token value with grant-enabled policy")
	}
}

func TestAuthorizationEnabledPresenceRules(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "value-a")
	cases := []struct {
		name    string
		doc     string
		enabled bool
	}{
		{"absent block no grants", authzBase + "client_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\npins: []\n", false},
		{"empty block", authzBase + "authorization: {}\nclient_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\npins: []\n", true},
		{"null block", authzBase + "authorization:\nclient_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\npins: []\n", true},
		{"credential grants only", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      id: c1\n      servers: [alpha]\npins: []\n", true},
		{"id without grants", authzBase + "client_auth:\n  bearer_tokens:\n    - env: AUTHZ_CLIENT_A\n      id: c1\npins: []\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := authzParse(t, tc.doc)
			if got := cfg.AuthorizationPolicy("mcp-system").Enabled; got != tc.enabled {
				t.Fatalf("Enabled = %t, want %t", got, tc.enabled)
			}
		})
	}
}

func TestAuthorizationDigestCanonical(t *testing.T) {
	t.Setenv("AUTHZ_CLIENT_A", "value-a")
	t.Setenv("AUTHZ_CLIENT_B", "value-b")
	t.Setenv("AUTHZ_CLIENT_C", "value-c")
	docA := authzBase + `authorization:
  scopes:
    zscope:
      servers: [beta, alpha, alpha]
      tools:
        - {server: beta, tool: t2}
        - {server: alpha, tool: t1}
        - {server: alpha, tool: t1}
    ascope:
      servers: [alpha]
client_auth:
  bearer_tokens:
    - env: AUTHZ_CLIENT_A
      id: cred-b
      servers: [beta, alpha]
    - env: AUTHZ_CLIENT_B
      id: cred-a
      servers: [alpha]
pins: []
`
	// Same grant sets, reordered everywhere.
	docB := authzBase + `authorization:
  scopes:
    ascope:
      servers: [alpha]
    zscope:
      tools:
        - {server: alpha, tool: t1}
        - {server: beta, tool: t2}
      servers: [alpha, beta]
client_auth:
  bearer_tokens:
    - env: AUTHZ_CLIENT_B
      id: cred-a
      servers: [alpha]
    - env: AUTHZ_CLIENT_A
      id: cred-b
      servers: [alpha, beta]
pins: []
`
	digestA := authzParse(t, docA).AuthorizationDigest("mcp-system")
	if got := authzParse(t, docB).AuthorizationDigest("mcp-system"); got != digestA {
		t.Fatal("reordered grants produced a different digest")
	}
	// Added grant changes the digest.
	docC := strings.Replace(docA, "ascope:\n      servers: [alpha]", "ascope:\n      servers: [alpha, beta]", 1)
	if got := authzParse(t, docC).AuthorizationDigest("mcp-system"); got == digestA {
		t.Fatal("added grant kept the same digest")
	}
	// Different system scope changes the digest.
	if got := authzParse(t, docA).AuthorizationDigest("other-system"); got == digestA {
		t.Fatal("systemScope change kept the same digest")
	}
	// Grantless no-id entry excluded from digest credentials.
	docD := strings.Replace(docA, "    - env: AUTHZ_CLIENT_B\n", "    - {env: AUTHZ_CLIENT_C}\n    - env: AUTHZ_CLIENT_B\n", 1)
	if got := authzParse(t, docD).AuthorizationDigest("mcp-system"); got != digestA {
		t.Fatal("grantless no-id entry changed the digest")
	}
	// Absent vs empty block differ (enabled flips).
	plain := authzBase + "client_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\npins: []\n"
	empty := authzBase + "authorization: {}\nclient_auth:\n  bearer_tokens:\n    - {env: AUTHZ_CLIENT_A}\npins: []\n"
	if authzParse(t, plain).AuthorizationDigest("mcp-system") ==
		authzParse(t, empty).AuthorizationDigest("mcp-system") {
		t.Fatal("absent-block and empty-block digests collide")
	}
}
