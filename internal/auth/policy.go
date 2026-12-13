package auth

import (
	"context"
	"slices"
)

// PrincipalKind distinguishes OAuth-token principals from static-credential
// principals.
type PrincipalKind string

const (
	PrincipalOAuth  PrincipalKind = "oauth"
	PrincipalStatic PrincipalKind = "static"
)

// Principal is the resolved caller identity consulted by the policy
// evaluator. OAuth principals carry the token subject and scopes; static
// principals carry the credential id as subject (system scope never applies
// to them).
type Principal struct {
	Kind         PrincipalKind
	Subject      string
	Scopes       []string
	CredentialID string
}

// ToolGrant names one exact (server, tool) function.
type ToolGrant struct {
	Server string
	Tool   string
}

// Grant is a set of server grants (all current and future tools/prompts of
// the server) plus exact tool grants.
type Grant struct {
	Servers []string
	Tools   []ToolGrant
}

// ScopeGrant is the grant attached to an OAuth scope name.
type ScopeGrant = Grant

// CredentialGrant is the allowlist attached to a static credential id.
type CredentialGrant = Grant

// Policy is the immutable startup authorization snapshot.
type Policy struct {
	Enabled     bool
	SystemScope string
	Scopes      map[string]Grant
	Credentials map[string]Grant
}

// PrincipalFromClaims builds an OAuth principal from claims, or nil when
// claims is nil.
func PrincipalFromClaims(claims *Claims) *Principal {
	if claims == nil {
		return nil
	}
	return &Principal{Kind: PrincipalOAuth, Subject: claims.Subject, Scopes: claims.Scopes}
}

// StaticPrincipal builds a static principal for a credential id.
func StaticPrincipal(credentialID string) *Principal {
	return &Principal{Kind: PrincipalStatic, Subject: credentialID, CredentialID: credentialID}
}

type principalContextKey struct{}

// ContextWithPrincipal returns a context carrying a (typically static)
// principal enrichment for branch-(0) resolution.
func ContextWithPrincipal(ctx context.Context, p *Principal) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext resolves the branch-(0) principal: OAuth claims in
// ctx take precedence, otherwise a principal enriched on the context, else
// nil.
func PrincipalFromContext(ctx context.Context) *Principal {
	if ctx == nil {
		return nil
	}
	if p := PrincipalFromClaims(ClaimsFromContext(ctx)); p != nil {
		return p
	}
	p, _ := ctx.Value(principalContextKey{}).(*Principal)
	return p
}

// PrincipalResolver resolves the principal for a seam. Every seam passes its
// handler request ctx AND the explicit SDK session id (from the guarded
// sessionIDOf helper); the id is never read from ctx, and ctx supplies
// identity only for the empty-id branch.
type PrincipalResolver interface {
	Resolve(ctx context.Context, sdkSessionID string) (*Principal, bool)
}

type principalResolverFunc func(ctx context.Context, sdkSessionID string) (*Principal, bool)

func (f principalResolverFunc) Resolve(ctx context.Context, sdkSessionID string) (*Principal, bool) {
	return f(ctx, sdkSessionID)
}

func (g Grant) allows(serverID, tool string) bool {
	if slices.Contains(g.Servers, serverID) {
		return true
	}
	for _, tg := range g.Tools {
		if tg.Server == serverID && tg.Tool == tool {
			return true
		}
	}
	return false
}

func (g Grant) allowsServer(serverID string) bool {
	return slices.Contains(g.Servers, serverID)
}

func (p Policy) isSystem(pn *Principal) bool {
	return pn != nil && pn.Kind == PrincipalOAuth && p.SystemScope != "" &&
		slices.Contains(pn.Scopes, p.SystemScope)
}

// Allows reports whether the principal may use rawTool on serverID. When the
// policy is disabled (no authorization configuration) every caller is
// allowed, preserving legacy behavior; the system-scope admission exception
// lives in the middleware, not here.
func (p Policy) Allows(pn *Principal, serverID, rawTool string) bool {
	if !p.Enabled {
		return true
	}
	if pn == nil {
		return false
	}
	if p.isSystem(pn) {
		return true
	}
	switch pn.Kind {
	case PrincipalStatic:
		g, ok := p.Credentials[pn.CredentialID]
		return ok && g.allows(serverID, rawTool)
	case PrincipalOAuth:
		for _, scope := range pn.Scopes {
			if g, ok := p.Scopes[scope]; ok && g.allows(serverID, rawTool) {
				return true
			}
		}
		return false
	default:
		// Unknown kind: decide by credential presence, never by scopes.
		if pn.CredentialID != "" {
			g, ok := p.Credentials[pn.CredentialID]
			return ok && g.allows(serverID, rawTool)
		}
		for _, scope := range pn.Scopes {
			if g, ok := p.Scopes[scope]; ok && g.allows(serverID, rawTool) {
				return true
			}
		}
		return false
	}
}

// AllowsServer reports whether the principal may use server-level surfaces
// (prompts) of serverID: a server grant or the system scope only.
func (p Policy) AllowsServer(pn *Principal, serverID string) bool {
	if !p.Enabled {
		return true
	}
	if pn == nil {
		return false
	}
	if p.isSystem(pn) {
		return true
	}
	switch pn.Kind {
	case PrincipalStatic:
		g, ok := p.Credentials[pn.CredentialID]
		return ok && g.allowsServer(serverID)
	case PrincipalOAuth:
		for _, scope := range pn.Scopes {
			if g, ok := p.Scopes[scope]; ok && g.allowsServer(serverID) {
				return true
			}
		}
		return false
	default:
		if pn.CredentialID != "" {
			g, ok := p.Credentials[pn.CredentialID]
			return ok && g.allowsServer(serverID)
		}
		for _, scope := range pn.Scopes {
			if g, ok := p.Scopes[scope]; ok && g.allowsServer(serverID) {
				return true
			}
		}
		return false
	}
}
