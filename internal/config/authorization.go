package config

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
)

// AuthorizationToolGrant names one exact (server, tool) function grant.
type AuthorizationToolGrant struct {
	Server string `yaml:"server"`
	Tool   string `yaml:"tool"`
}

// AuthorizationGrant is the server/tool grant set attached to one OAuth
// scope name or one static credential id.
type AuthorizationGrant struct {
	Servers []string                 `yaml:"servers"`
	Tools   []AuthorizationToolGrant `yaml:"tools"`
}

// Authorization is the decoded `authorization` block: scope name to grant.
type Authorization struct {
	Scopes map[string]AuthorizationGrant `yaml:"scopes"`
}

// bearerCredential is one parsed client_auth.bearer_tokens entry. Entries
// without an id carry no grants (id is required iff servers/tools present).
type bearerCredential struct {
	refKind  string
	refName  string
	id       string
	hasID    bool
	grant    AuthorizationGrant
	hasGrant bool
}

// authorizationSnapshot is the restart-only authorization state captured by
// Parse. It holds no secret refs, values, or hashes.
type authorizationSnapshot struct {
	blockPresent bool
	credentials  []bearerCredential
}

func validAuthorizationName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// parseBearerCredentials extracts every bearer_tokens entry from the parsed
// document node, in document order. Shape was already enforced by the
// validator; this reads the wider-entry fields the typed decode cannot type.
func parseBearerCredentials(document *yaml.Node) []bearerCredential {
	tokens := mappingChild(mappingChild(document, "client_auth"), "bearer_tokens")
	if tokens == nil || tokens.Kind != yaml.SequenceNode {
		return nil
	}
	entries := make([]bearerCredential, 0, len(tokens.Content))
	for _, entryNode := range tokens.Content {
		var entry bearerCredential
		if entryNode == nil || entryNode.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(entryNode.Content); i += 2 {
			key, value := entryNode.Content[i].Value, entryNode.Content[i+1]
			switch key {
			case "env", "file":
				entry.refKind, entry.refName = key, value.Value
			case "id":
				entry.id, entry.hasID = value.Value, true
			case "servers", "tools":
				entry.hasGrant = true
			}
		}
		entry.grant = parseGrantNode(entryNode)
		entries = append(entries, entry)
	}
	return entries
}

func parseGrantNode(node *yaml.Node) AuthorizationGrant {
	var grant AuthorizationGrant
	if node == nil || node.Kind != yaml.MappingNode {
		return grant
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		switch key {
		case "servers":
			if value.Kind == yaml.SequenceNode {
				for _, item := range value.Content {
					grant.Servers = append(grant.Servers, item.Value)
				}
			}
		case "tools":
			if value.Kind == yaml.SequenceNode {
				for _, item := range value.Content {
					grant.Tools = append(grant.Tools, AuthorizationToolGrant{
						Server: mappingScalar(item, "server"),
						Tool:   mappingScalar(item, "tool"),
					})
				}
			}
		}
	}
	return grant
}

func (e bearerCredential) reference() string {
	if e.refKind == "" {
		return ""
	}
	return e.refKind + ":" + e.refName
}

// resolveWiderBearerRefs resolves secret references inside wider
// bearer_tokens entries (entries carrying id/servers/tools alongside the
// ref). Pure {env:}/{file:} entries are left to the generic secret stage.
// It runs before that stage so cfg.resolved covers every client token.
func resolveWiderBearerRefs(document *yaml.Node, base, configPath string, resolved map[string]string) *Diagnostics {
	tokens := mappingChild(mappingChild(document, "client_auth"), "bearer_tokens")
	if tokens == nil || tokens.Kind != yaml.SequenceNode {
		return nil
	}
	w := &secretWalk{base: base, configPath: configPath, result: resolved, fileCache: make(map[string]string)}
	for index, entryNode := range tokens.Content {
		if entryNode == nil || entryNode.Kind != yaml.MappingNode {
			continue
		}
		if len(entryNode.Content) == 2 && (entryNode.Content[0].Value == "env" || entryNode.Content[0].Value == "file") {
			continue // pure reference: the generic secret stage resolves it
		}
		var kindNode, valueNode *yaml.Node
		for i := 0; i+1 < len(entryNode.Content); i += 2 {
			if k := entryNode.Content[i].Value; k == "env" || k == "file" {
				kindNode, valueNode = entryNode.Content[i], entryNode.Content[i+1]
			}
		}
		if kindNode == nil {
			continue // validator already rejected a ref-less entry
		}
		synthetic := &yaml.Node{Kind: yaml.MappingNode, Line: entryNode.Line, Column: entryNode.Column,
			Content: []*yaml.Node{kindNode, valueNode}}
		w.resolve(synthetic, fmt.Sprintf("client_auth.bearer_tokens[%d]", index), "")
	}
	if len(w.records) == 0 {
		return nil
	}
	return &Diagnostics{Records: w.records, Incomplete: w.incomplete, RemainingStages: stageNotChecked}
}

// widerBearerOccurrences returns overlap-stage occurrences for the wider
// bearer entries the generic collector cannot see (the ref is a scalar child
// of the wider entry mapping, not a two-key mapping of its own).
func widerBearerOccurrences(document *yaml.Node) []refOccurrence {
	tokens := mappingChild(mappingChild(document, "client_auth"), "bearer_tokens")
	if tokens == nil || tokens.Kind != yaml.SequenceNode {
		return nil
	}
	var occurrences []refOccurrence
	for index, entryNode := range tokens.Content {
		if entryNode == nil || entryNode.Kind != yaml.MappingNode {
			continue
		}
		if len(entryNode.Content) == 2 && (entryNode.Content[0].Value == "env" || entryNode.Content[0].Value == "file") {
			continue
		}
		for i := 0; i+1 < len(entryNode.Content); i += 2 {
			if k := entryNode.Content[i].Value; k == "env" || k == "file" {
				occurrences = append(occurrences, refOccurrence{
					reference: k + ":" + entryNode.Content[i+1].Value,
					location:  fmt.Sprintf("client_auth.bearer_tokens[%d]", index),
					line:      entryNode.Line, column: entryNode.Column,
				})
			}
		}
	}
	return occurrences
}

// canonicalGrant returns the grant with sorted, de-duplicated servers and
// tools sorted by (server, tool) and de-duplicated.
func canonicalGrant(g AuthorizationGrant) AuthorizationGrant {
	servers := slices.Clone(g.Servers)
	slices.Sort(servers)
	servers = slices.Compact(servers)
	tools := slices.Clone(g.Tools)
	slices.SortFunc(tools, func(a, b AuthorizationToolGrant) int {
		if a.Server != b.Server {
			return strings.Compare(a.Server, b.Server)
		}
		return strings.Compare(a.Tool, b.Tool)
	})
	tools = slices.Compact(tools)
	if servers == nil {
		servers = []string{}
	}
	if tools == nil {
		tools = []AuthorizationToolGrant{}
	}
	return AuthorizationGrant{Servers: servers, Tools: tools}
}

func grantsEqual(a, b AuthorizationGrant) bool {
	ca, cb := canonicalGrant(a), canonicalGrant(b)
	return slices.Equal(ca.Servers, cb.Servers) && slices.Equal(ca.Tools, cb.Tools)
}

// authorizationEnabledLocked is the presence-based Enabled rule: the
// authorization block key was present (including empty/null blocks), a
// directly constructed Authorization field is non-nil, or any credential
// entry carries servers/tools grants.
func (c *Config) authorizationEnabled() bool {
	if c.Authorization != nil {
		return true
	}
	if c.authorization != nil && c.authorization.blockPresent {
		return true
	}
	if c.authorization != nil {
		for _, entry := range c.authorization.credentials {
			if entry.hasGrant {
				return true
			}
		}
	}
	return false
}

// AuthorizationPolicy converts the parsed authorization snapshot to the
// immutable auth.Policy. systemScope is injected by serve wiring (the single
// startup source); Parse never reads MCP_SYSTEM_SCOPE.
func (c Config) AuthorizationPolicy(systemScope string) auth.Policy {
	policy := auth.Policy{
		Enabled:     c.authorizationEnabled(),
		SystemScope: systemScope,
		Scopes:      map[string]auth.Grant{},
		Credentials: map[string]auth.Grant{},
	}
	if c.Authorization != nil {
		for name, grant := range c.Authorization.Scopes {
			policy.Scopes[name] = toAuthGrant(canonicalGrant(grant))
		}
	}
	if c.authorization != nil {
		for _, entry := range c.authorization.credentials {
			if !entry.hasID {
				continue
			}
			if _, exists := policy.Credentials[entry.id]; exists {
				continue
			}
			policy.Credentials[entry.id] = toAuthGrant(canonicalGrant(entry.grant))
		}
	}
	return policy
}

// ClientTokenCredentialIDs maps each accepted client token hash to the
// static credential id of its bearer_tokens entry. Hashes are appended in
// bearer_tokens document order (the overlap stage sorts occurrences by
// entry index) and the snapshot credentials are parsed in the same order,
// so the two align by index. Entries without an id contribute nothing.
func (c Config) ClientTokenCredentialIDs() map[[32]byte]string {
	out := make(map[[32]byte]string)
	if c.authorization == nil {
		return out
	}
	hashes := c.ClientTokenHashes()
	for index, entry := range c.authorization.credentials {
		if !entry.hasID || index >= len(hashes) {
			continue
		}
		out[hashes[index]] = entry.id
	}
	return out
}

func toAuthGrant(g AuthorizationGrant) auth.Grant {
	tools := make([]auth.ToolGrant, 0, len(g.Tools))
	for _, t := range g.Tools {
		tools = append(tools, auth.ToolGrant{Server: t.Server, Tool: t.Tool})
	}
	return auth.Grant{Servers: slices.Clone(g.Servers), Tools: tools}
}

type digestGrant struct {
	Servers []string `json:"servers"`
	Tools   []struct {
		Server string `json:"server"`
		Tool   string `json:"tool"`
	} `json:"tools"`
}

type digestCredential struct {
	ID      string   `json:"id"`
	Servers []string `json:"servers"`
	Tools   []struct {
		Server string `json:"server"`
		Tool   string `json:"tool"`
	} `json:"tools"`
}

func toDigestGrant(g AuthorizationGrant) digestGrant {
	cg := canonicalGrant(g)
	out := digestGrant{Servers: cg.Servers}
	for _, t := range cg.Tools {
		out.Tools = append(out.Tools, struct {
			Server string `json:"server"`
			Tool   string `json:"tool"`
		}{Server: t.Server, Tool: t.Tool})
	}
	if out.Tools == nil {
		out.Tools = []struct {
			Server string `json:"server"`
			Tool   string `json:"tool"`
		}{}
	}
	return out
}

// AuthorizationDigest is SHA-256 over the canonical JSON of exactly
// {enabled, systemScope, scopes, credentials}: scope names sorted (Go map
// JSON), servers sorted lexicographically, tools sorted by (server,tool),
// duplicates removed, credentials by id (id-bearing entries only; grantless
// no-id entries excluded). Secret refs/values/hashes never participate.
func (c Config) AuthorizationDigest(systemScope string) [32]byte {
	scopes := map[string]digestGrant{}
	if c.Authorization != nil {
		for name, grant := range c.Authorization.Scopes {
			scopes[name] = toDigestGrant(grant)
		}
	}
	var credentials []digestCredential
	if c.authorization != nil {
		for _, entry := range c.authorization.credentials {
			if !entry.hasID {
				continue
			}
			dg := toDigestGrant(entry.grant)
			credentials = append(credentials, digestCredential{ID: entry.id, Servers: dg.Servers, Tools: dg.Tools})
		}
	}
	slices.SortStableFunc(credentials, func(a, b digestCredential) int {
		return strings.Compare(a.ID, b.ID)
	})
	if credentials == nil {
		credentials = []digestCredential{}
	}
	payload := struct {
		Enabled     bool                   `json:"enabled"`
		SystemScope string                 `json:"systemScope"`
		Scopes      map[string]digestGrant `json:"scopes"`
		Credentials []digestCredential     `json:"credentials"`
	}{
		Enabled:     c.authorizationEnabled(),
		SystemScope: systemScope,
		Scopes:      scopes,
		Credentials: credentials,
	}
	data, _ := json.Marshal(payload)
	return sha256.Sum256(data)
}

// validateBearerToken validates one client_auth.bearer_tokens entry: exactly
// one secret reference (env xor file) plus optional id/servers/tools grants.
// Pure {env: NAME} entries keep the legacy reference diagnostics.
func (v *docValidator) validateBearerToken(node *yaml.Node, path, server string) *Diagnostics {
	if node.Kind != yaml.MappingNode {
		return v.fail(Diagnostic{
			Key: path, Server: server, Code: "reference_required", Property: "reference", Shape: shapeOf(node),
			Reason: "secret must be a reference",
		})
	}
	seen := map[string]bool{}
	var kindNode, valueNode *yaml.Node
	refCount := 0
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Value == "<<" {
			return v.fail(Diagnostic{
				Key: path, Line: key.Line, Column: key.Column,
				Code: "yaml_key_invalid", Property: "key", Shape: "non_string",
				Reason: "aliases, merge keys, and non-string keys are not allowed",
			})
		}
		if seen[key.Value] {
			return v.fail(Diagnostic{
				Key: joinKey(path, key.Value), Line: key.Line, Column: key.Column,
				Code: "yaml_key_duplicate", Property: "key", Shape: "duplicate",
				Reason: "duplicate key",
			})
		}
		seen[key.Value] = true
		if !fields["bearer_token"][key.Value] {
			return v.fail(Diagnostic{
				Key: path, Line: key.Line, Column: key.Column,
				Code: "yaml_key_unknown", Property: "unknown_key", Shape: "unknown_key",
				Reason: "unknown key",
			})
		}
		if value.Kind == yaml.AliasNode {
			return v.fail(Diagnostic{
				Key: joinKey(path, key.Value), Code: "yaml_alias", Property: "value", Shape: "alias",
				Reason: "YAML aliases are not allowed",
			})
		}
		switch key.Value {
		case "env", "file":
			refCount++
			kindNode, valueNode = key, value
		case "id":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
				return v.fail(Diagnostic{
					Key: joinKey(path, key.Value), Server: server, Code: "yaml_type", Property: "type", Shape: shapeOf(value),
					Reason: "must be a string",
				})
			}
		case "servers", "tools":
			if diags := v.validateScalarType(joinKey(path, key.Value), "bearer_token", key.Value, value, server); diags != nil {
				return diags
			}
			if value.Kind == yaml.SequenceNode && key.Value == "tools" {
				for index, child := range value.Content {
					elemPath := fmt.Sprintf("%s[%d]", joinKey(path, key.Value), index)
					if child.Kind == yaml.AliasNode {
						return v.fail(Diagnostic{Key: elemPath, Code: "yaml_alias", Property: "value", Shape: "alias", Reason: "YAML aliases are not allowed"})
					}
					if child.Kind != yaml.MappingNode {
						return v.fail(Diagnostic{Key: elemPath, Code: "yaml_type", Property: "type", Shape: shapeOf(child), Reason: "expected mapping"})
					}
					if err := v.validateNode(child, elemPath, "tool_grant", server); err != nil {
						return err
					}
				}
			}
		}
	}
	if refCount != 1 {
		return v.fail(Diagnostic{
			Key: path, Server: server, Code: "reference_shape", Property: "reference", Shape: shapeOf(node),
			Reason: "secret must be exactly {env: NAME} or {file: PATH}",
		})
	}
	synthetic := &yaml.Node{Kind: yaml.MappingNode, Line: node.Line, Column: node.Column,
		Content: []*yaml.Node{kindNode, valueNode}}
	return v.validateSecretRef(synthetic, path, server)
}

// validateAuthorizationScopes validates authorization.scopes: each scope name
// is 1..128 non-whitespace/control characters mapping to a grant.
func (v *docValidator) validateAuthorizationScopes(node *yaml.Node, path, server string) *Diagnostics {
	if node.Kind != yaml.MappingNode {
		return v.fail(Diagnostic{
			Key: path, Code: "yaml_type", Property: "type", Shape: shapeOf(node),
			Reason: "must be a mapping",
		})
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, value := node.Content[i], node.Content[i+1]
		if name.Kind != yaml.ScalarNode || name.Tag != "!!str" || !validAuthorizationName(name.Value) {
			return v.fail(Diagnostic{
				Key: path, Line: name.Line, Column: name.Column,
				Code: "authorization_scope_invalid", Property: "scope", Shape: "invalid_name",
				Reason: "scope name must be 1..128 non-whitespace characters",
			})
		}
		if err := v.validateNode(value, joinKey(path, name.Value), "authorization_grant", server); err != nil {
			return err
		}
	}
	return nil
}

// bearerTokenIndex extracts the bearer_tokens[i] index from an overlap
// occurrence location for document-order merging; non-token locations sort last.
func bearerTokenIndex(location string) int {
	const marker = "bearer_tokens["
	start := strings.Index(location, marker)
	if start < 0 {
		return 1 << 30
	}
	rest := location[start+len(marker):]
	end := strings.IndexByte(rest, ']')
	if end < 0 {
		return 1 << 30
	}
	n := 0
	for _, r := range rest[:end] {
		if r < '0' || r > '9' {
			return 1 << 30
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// buildAuthorizationSnapshot validates the semantic authorization rules
// against the known server ids and resolved client-token values, then stores
// the snapshot on cfg. Unknown servers reject always; duplicate credential
// ids and ambiguous duplicate token values reject only when Enabled.
func buildAuthorizationSnapshot(document *yaml.Node, cfg *Config, resolved map[string]string) *Diagnostics {
	snapshot := &authorizationSnapshot{
		blockPresent: mappingChild(document, "authorization") != nil,
		credentials:  parseBearerCredentials(document),
	}
	cfg.authorization = snapshot

	known := make(map[string]bool, len(cfg.Servers))
	for _, server := range cfg.Servers {
		known[server.ID] = true
	}
	unknownServer := func(serverID, key string) *Diagnostics {
		return single(Diagnostic{
			Path: cfg.origin, Key: key, Code: "authorization_server_unknown",
			Property: "server", Shape: "unknown_server",
			Reason: "authorization grant references an unknown server",
		})
	}
	checkGrant := func(grant AuthorizationGrant, key string) *Diagnostics {
		for _, serverID := range grant.Servers {
			if !known[serverID] {
				return unknownServer(serverID, key)
			}
		}
		for _, tool := range grant.Tools {
			if !known[tool.Server] {
				return unknownServer(tool.Server, key)
			}
			if !pinToolNamePattern.MatchString(tool.Tool) {
				return single(Diagnostic{
					Path: cfg.origin, Key: key, Code: "authorization_tool_invalid",
					Property: "tool", Shape: "invalid_tool_name",
					Reason: "authorization tool grant has an invalid tool name",
				})
			}
		}
		return nil
	}
	if cfg.Authorization != nil {
		for name, grant := range cfg.Authorization.Scopes {
			if diags := checkGrant(grant, "authorization.scopes."+name); diags != nil {
				return diags
			}
		}
	}
	for index, entry := range snapshot.credentials {
		key := fmt.Sprintf("client_auth.bearer_tokens[%d]", index)
		if entry.hasGrant && !entry.hasID {
			return single(Diagnostic{
				Path: cfg.origin, Key: key, Code: "authorization_credential_id_required",
				Property: "id", Shape: "missing",
				Reason: "credential id is required when servers/tools grants are present",
			})
		}
		if entry.hasID && !validAuthorizationName(entry.id) {
			return single(Diagnostic{
				Path: cfg.origin, Key: key, Code: "authorization_credential_id_invalid",
				Property: "id", Shape: "invalid_name",
				Reason: "credential id must be 1..128 non-whitespace characters",
			})
		}
		if diags := checkGrant(entry.grant, key); diags != nil {
			return diags
		}
	}
	if !cfg.authorizationEnabled() {
		return nil
	}
	seenIDs := map[string]bool{}
	for _, entry := range snapshot.credentials {
		if !entry.hasID {
			continue
		}
		if seenIDs[entry.id] {
			return single(Diagnostic{
				Path: cfg.origin, Key: "client_auth.bearer_tokens", Code: "authorization_credential_duplicate",
				Property: "id", Shape: "duplicate",
				Reason: "duplicate credential id",
			})
		}
		seenIDs[entry.id] = true
	}
	type tokenGroup struct {
		id    string
		grant AuthorizationGrant
	}
	byValue := map[string]tokenGroup{}
	for _, entry := range snapshot.credentials {
		value, ok := resolved[entry.reference()]
		if !ok {
			continue
		}
		if first, exists := byValue[value]; exists {
			if first.id != entry.id || !grantsEqual(first.grant, entry.grant) {
				return single(Diagnostic{
					Path: cfg.origin, Key: "client_auth.bearer_tokens", Code: "authorization_credential_token_duplicate",
					Property: "identity", Shape: "ambiguous_duplicate",
					Reason: "duplicate client token value with differing credential id or grants",
				})
			}
			continue
		}
		byValue[value] = tokenGroup{id: entry.id, grant: entry.grant}
	}
	return nil
}
