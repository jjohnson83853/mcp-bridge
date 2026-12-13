package auth

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func enabledTestPolicy() Policy {
	return Policy{
		Enabled:     true,
		SystemScope: "mcp-system",
		Scopes: map[string]Grant{
			"notes:read": {
				Servers: []string{"second-brain"},
				Tools:   []ToolGrant{{Server: "second-brain", Tool: "wiki_search_notes"}},
			},
			"files:write": {
				Tools: []ToolGrant{{Server: "files", Tool: "upload"}},
			},
		},
		Credentials: map[string]Grant{
			"laptop-static": {
				Servers: []string{"second-brain"},
			},
			"exact-static": {
				Tools: []ToolGrant{{Server: "files", Tool: "download"}},
			},
		},
	}
}

func TestPolicyAllowsTruthTable(t *testing.T) {
	pol := enabledTestPolicy()
	cases := []struct {
		name string
		p    *Principal
		srv  string
		tool string
		want bool
	}{
		{name: "server grant any tool", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"notes:read"}}, srv: "second-brain", tool: "anything_new", want: true},
		{name: "server grant other server", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"notes:read"}}, srv: "files", tool: "download", want: false},
		{name: "exact tool grant", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"files:write"}}, srv: "files", tool: "upload", want: true},
		{name: "exact tool grant wrong tool", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"files:write"}}, srv: "files", tool: "delete", want: false},
		{name: "union additive", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"notes:read", "files:write"}}, srv: "files", tool: "upload", want: true},
		{name: "unknown scope", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"nope"}}, srv: "second-brain", tool: "wiki_search_notes", want: false},
		{name: "system scope all", p: &Principal{Kind: PrincipalOAuth, Subject: "u", Scopes: []string{"mcp-system"}}, srv: "any", tool: "any", want: true},
		{name: "static server grant", p: &Principal{Kind: PrincipalStatic, Subject: "laptop-static", CredentialID: "laptop-static"}, srv: "second-brain", tool: "wipe", want: true},
		{name: "static exact grant", p: &Principal{Kind: PrincipalStatic, Subject: "exact-static", CredentialID: "exact-static"}, srv: "files", tool: "download", want: true},
		{name: "static exact wrong tool", p: &Principal{Kind: PrincipalStatic, Subject: "exact-static", CredentialID: "exact-static"}, srv: "files", tool: "upload", want: false},
		{name: "static system scope never", p: &Principal{Kind: PrincipalStatic, Subject: "laptop-static", CredentialID: "laptop-static", Scopes: []string{"mcp-system"}}, srv: "files", tool: "upload", want: false},
		{name: "static unknown credential", p: &Principal{Kind: PrincipalStatic, Subject: "ghost", CredentialID: "ghost"}, srv: "second-brain", tool: "wiki_search_notes", want: false},
		{name: "nil principal enabled denies", p: nil, srv: "second-brain", tool: "wiki_search_notes", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pol.Allows(tc.p, tc.srv, tc.tool); got != tc.want {
				t.Errorf("Allows(%v,%q,%q)=%v want %v", tc.p, tc.srv, tc.tool, got, tc.want)
			}
		})
	}
}

func TestPolicyDisabledAllowsAll(t *testing.T) {
	pol := Policy{Enabled: false, SystemScope: "mcp-system"}
	if !pol.Allows(nil, "any", "any") {
		t.Error("!Enabled Allows(nil) = false, want true (legacy)")
	}
	if !pol.AllowsServer(nil, "any") {
		t.Error("!Enabled AllowsServer(nil) = false, want true")
	}
}

func TestPolicyAllowsServer(t *testing.T) {
	pol := enabledTestPolicy()
	cases := []struct {
		name string
		p    *Principal
		srv  string
		want bool
	}{
		{name: "oauth server grant", p: &Principal{Kind: PrincipalOAuth, Scopes: []string{"notes:read"}}, srv: "second-brain", want: true},
		{name: "oauth exact-only no server", p: &Principal{Kind: PrincipalOAuth, Scopes: []string{"files:write"}}, srv: "files", want: false},
		{name: "oauth system", p: &Principal{Kind: PrincipalOAuth, Scopes: []string{"mcp-system"}}, srv: "files", want: true},
		{name: "static server grant", p: &Principal{Kind: PrincipalStatic, CredentialID: "laptop-static"}, srv: "second-brain", want: true},
		{name: "static exact-only no server", p: &Principal{Kind: PrincipalStatic, CredentialID: "exact-static"}, srv: "files", want: false},
		{name: "unknown scope", p: &Principal{Kind: PrincipalOAuth, Scopes: []string{"nope"}}, srv: "second-brain", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pol.AllowsServer(tc.p, tc.srv); got != tc.want {
				t.Errorf("AllowsServer(%v,%q)=%v want %v", tc.p, tc.srv, got, tc.want)
			}
		})
	}
}

func TestPrincipalFromClaimsAndContext(t *testing.T) {
	claims := &Claims{Subject: "user-1", Scopes: []string{"notes:read"}}
	p := PrincipalFromClaims(claims)
	if p == nil || p.Kind != PrincipalOAuth || p.Subject != "user-1" || len(p.Scopes) != 1 {
		t.Fatalf("PrincipalFromClaims = %+v", p)
	}
	if got := PrincipalFromContext(ContextWithClaims(context.Background(), claims)); got == nil || got.Subject != "user-1" {
		t.Fatalf("PrincipalFromContext(claims ctx) = %+v", got)
	}
	if got := PrincipalFromContext(context.Background()); got != nil {
		t.Fatalf("PrincipalFromContext(empty ctx) = %+v, want nil", got)
	}
	sp := StaticPrincipal("laptop-static")
	if sp.Subject != "laptop-static" || sp.CredentialID != "laptop-static" || sp.Kind != PrincipalStatic {
		t.Fatalf("StaticPrincipal = %+v", sp)
	}
	// Static enrichment on ctx is used when no claims.
	ctx := ContextWithPrincipal(context.Background(), sp)
	if got := PrincipalFromContext(ctx); got != sp {
		t.Fatalf("PrincipalFromContext(static ctx) = %+v, want %+v", got, sp)
	}
	// Claims take precedence over static enrichment.
	ctx = ContextWithPrincipal(ContextWithClaims(context.Background(), claims), sp)
	if got := PrincipalFromContext(ctx); got == nil || got.Kind != PrincipalOAuth {
		t.Fatalf("PrincipalFromContext(claims+static) = %+v, want oauth", got)
	}
}

// TestAuthHasNoAuthorizationRecorderDependency is the structural
// no-dependency assertion: Config and middleware options carry no
// metric/recorder field, so admission can never emit an authorization
// denial metric from this package.
func TestAuthHasNoAuthorizationRecorderDependency(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeOf(Config{}), reflect.TypeOf(middlewareOptions{})} {
		for i := range typ.NumField() {
			f := typ.Field(i)
			name := strings.ToLower(f.Name + " " + f.Type.String())
			if strings.Contains(name, "metric") || strings.Contains(name, "recorder") {
				t.Errorf("%s field %s is a metric/recorder dependency", typ.Name(), f.Name)
			}
		}
	}
}

func TestPrincipalResolverSeamCompiles(t *testing.T) {
	var _ PrincipalResolver = principalResolverFunc(
		func(ctx context.Context, sdkSessionID string) (*Principal, bool) {
			if p := PrincipalFromContext(ctx); p != nil {
				return p, true
			}
			return nil, false
		})
}
