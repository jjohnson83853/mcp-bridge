package auth

import (
	"bytes"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

// testConfig is the shared Config used by middleware tests.
var testConfig = Config{
	PocketIDIssuer:   "https://id.example.com",
	MCPResourceURL:   "https://mcp.example.com",
	MCPRequiredScope: "mcp:connect",
}

// mustSignToken signs tok with the given key using RS256 and returns the
// compact serialisation as a string.
func mustSignToken(t *testing.T, priv any, tok jwt.Token) string {
	t.Helper()
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.RS256, priv))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return string(signed)
}

// mustBuildToken builds a token with the given claims and returns it.
func mustBuildToken(t *testing.T, apply func(*jwt.Builder)) jwt.Token {
	t.Helper()
	b := jwt.NewBuilder()
	if apply != nil {
		apply(b)
	}
	tok, err := b.Build()
	if err != nil {
		t.Fatalf("build token: %v", err)
	}
	return tok
}

// mustPrivKeyJWK converts a raw RSA private key into a jwk.Key carrying the
// test-kid identifier and RS256 algorithm, so signed tokens automatically
// include the matching kid header.
func mustPrivKeyJWK(t *testing.T, priv *rsa.PrivateKey) jwk.Key {
	t.Helper()
	key, err := jwk.FromRaw(priv)
	if err != nil {
		t.Fatalf("convert private key: %v", err)
	}
	if err := key.Set(jwk.KeyIDKey, "test-kid"); err != nil {
		t.Fatalf("set kid: %v", err)
	}
	if err := key.Set(jwk.AlgorithmKey, jwa.RS256); err != nil {
		t.Fatalf("set alg: %v", err)
	}
	return key
}

// newAuthTest provides the middleware under test with an in-process key set.
func newAuthTest(t *testing.T, opts ...Option) (func(http.Handler) http.Handler, *rsaKeyPair) {
	t.Helper()
	priv, _, set := mustTestKey(t)
	mw := NewAuthMiddleware(testConfig, StaticKeySet{Set: set}, opts...)
	return mw, &rsaKeyPair{priv: mustPrivKeyJWK(t, priv)}
}

type rsaKeyPair struct {
	priv jwk.Key
}

// requestWithAuth issues a request through the middleware and returns the
// recorder for assertion.
func requestWithAuth(t *testing.T, mw func(http.Handler) http.Handler, next http.Handler, authHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	mw(next).ServeHTTP(rec, req)
	return rec
}

func TestCredentialPrecedenceOverSessionAdmission(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	validSessionClaims := &Claims{Subject: "session-user", Issuer: testConfig.PocketIDIssuer, Scopes: []string{testConfig.MCPRequiredScope}}
	sessionAdmissionCalls := 0
	mw, keys := newAuthTest(t, WithNow(func() time.Time { return now }), WithSessionAdmission(func(string) SessionAdmissionOutcome {
		sessionAdmissionCalls++
		return SessionAdmissionOutcome{Claims: validSessionClaims, Reason: AdmissionAdmitted}
	}))

	invalidToken := "not-a-jwt"
	expiredToken := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Subject("user")
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.Claim("scope", testConfig.MCPRequiredScope)
		_ = b.Expiration(now.Add(-time.Minute))
	}))
	insufficientScopeToken := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Subject("user")
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.Claim("scope", "other:scope")
		_ = b.Expiration(now.Add(time.Hour))
	}))

	for _, tc := range []struct {
		name               string
		token              string
		emptyAuthorization bool
		want               int
	}{
		{name: "malformed credentials", token: invalidToken, want: http.StatusUnauthorized},
		{name: "expired credentials", token: expiredToken, want: http.StatusUnauthorized},
		{name: "insufficient scope", token: insufficientScopeToken, want: http.StatusForbidden},
		{name: "empty explicit authorization", emptyAuthorization: true, want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nextCalled := false
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			if tc.emptyAuthorization {
				req.Header["Authorization"] = []string{""}
			} else {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			req.Header.Set("Mcp-Session-Id", "active-session")
			rec := httptest.NewRecorder()
			mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { nextCalled = true })).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d, want %d", rec.Code, tc.want)
			}
			if nextCalled {
				t.Fatal("request with rejected credentials reached downstream handler")
			}
			if sessionAdmissionCalls != 0 {
				t.Fatal("session admission was consulted despite an explicit Authorization header")
			}
		})
	}
}

func TestChallengeMetadataURL(t *testing.T) {
	// Arrange
	cases := []struct {
		name        string
		resourceURL string
		want        string
	}{
		{"plain url", "https://mcp.example.com", "https://mcp.example.com/.well-known/oauth-protected-resource"},
		{"trailing slash", "https://mcp.example.com/", "https://mcp.example.com/.well-known/oauth-protected-resource"},
		{"already has path", "https://mcp.example.com/api", "https://mcp.example.com/api/.well-known/oauth-protected-resource"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := challengeMetadataURL(tc.resourceURL)

			// Assert
			if got != tc.want {
				t.Errorf("challengeMetadataURL(%q) = %q, want %q", tc.resourceURL, got, tc.want)
			}
		})
	}
}

func TestIsBypassed(t *testing.T) {
	// Arrange
	bypassed := []string{
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource/mcp",
		"/mcp/.well-known/oauth-protected-resource",
		"/livez",
		"/readyz",
		"/healthz",
		"/livez/",
		"/readyz/",
	}
	notBypassed := []string{"/", "/mcp", "/api/mcp", "/healthz/extra"}

	// Act / Assert
	for _, path := range bypassed {
		if !isBypassed(path) {
			t.Errorf("isBypassed(%q) = false, want true", path)
		}
	}
	for _, path := range notBypassed {
		if isBypassed(path) {
			t.Errorf("isBypassed(%q) = true, want false", path)
		}
	}
}

func TestAudienceMatches(t *testing.T) {
	// Arrange
	target := "https://mcp.example.com"
	cases := []struct {
		name     string
		audience []string
		target   string
		want     bool
	}{
		{"exact match", []string{"https://mcp.example.com"}, target, true},
		{"trailing slash in token", []string{"https://mcp.example.com/"}, target, true},
		{"trailing slash in target", []string{"https://mcp.example.com"}, target + "/", true},
		{"multiple audiences match", []string{"other", target}, target, true},
		{"origin token vs endpoint target", []string{"https://mcp.example.com"}, "https://mcp.example.com/mcp", true},
		{"endpoint token vs origin target", []string{"https://mcp.example.com/mcp"}, "https://mcp.example.com", true},
		{"endpoint token vs endpoint target", []string{"https://mcp.example.com/mcp"}, "https://mcp.example.com/mcp", true},
		{"origin token and endpoint target with trailing slashes", []string{"https://mcp.example.com/"}, "https://mcp.example.com/mcp/", true},
		{"endpoint token and origin target with trailing slashes", []string{"https://mcp.example.com/mcp/"}, "https://mcp.example.com/", true},
		{"unrelated endpoint audience rejected", []string{"https://other.example.com/mcp"}, target, false},
		{"no match", []string{"https://other.example.com"}, target, false},
		{"empty audience", nil, target, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := audienceMatches(tc.audience, tc.target)

			// Assert
			if got != tc.want {
				t.Errorf("audienceMatches(%v, %q) = %v, want %v", tc.audience, tc.target, got, tc.want)
			}
		})
	}
}

func TestParseScopes(t *testing.T) {
	// Arrange
	cases := []struct {
		name  string
		claim string
		value any
		want  []string
	}{
		{"scope as space string", "scope", "read write", []string{"read", "write"}},
		{"scp as string array", "scp", []any{"read", "write"}, []string{"read", "write"}},
		{"scp as []string", "scp", []string{"read", "write"}, []string{"read", "write"}},
		{"missing both", "", nil, nil},
		{"unknown value type", "scope", 42, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			var tok jwt.Token
			if tc.claim == "" {
				tok = mustBuildToken(t, nil)
			} else {
				tok = mustBuildToken(t, func(b *jwt.Builder) {
					_ = b.Claim(tc.claim, tc.value)
				})
			}

			// Act
			got := parseScopes(tok)

			// Assert
			if tc.want == nil {
				if len(got) != 0 {
					t.Errorf("parseScopes() = %v, want empty", got)
				}
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("parseScopes() = %v (len %d), want %v (len %d)", got, len(got), tc.want, len(tc.want))
			}
			for i, v := range tc.want {
				if got[i] != v {
					t.Errorf("parseScopes()[%d] = %q, want %q", i, got[i], v)
				}
			}
		})
	}
}

func TestParseGroups(t *testing.T) {
	cases := []struct {
		name      string
		claimName string
		claims    map[string]any
		want      []string
	}{
		{"AC1-array-any", "groups", map[string]any{"groups": []any{"ops", "dev"}}, []string{"ops", "dev"}},
		{"AC1-array-string", "groups", map[string]any{"groups": []string{"ops"}}, []string{"ops"}},
		{"AC1-array-verbatim-elements", "groups", map[string]any{"groups": []any{"a,b", " c d "}}, []string{"a,b", " c d "}},
		{"AC1-array-mixed-empty", "groups", map[string]any{"groups": []any{"", "ops"}}, []string{"ops"}},
		{"AC1-array-all-empty", "groups", map[string]any{"groups": []any{""}}, nil},
		{"AC1-order-and-duplicates-preserved", "groups", map[string]any{"groups": []any{"b", "a", "b"}}, []string{"b", "a", "b"}},
		{"AC2-string-space", "groups", map[string]any{"groups": "ops dev"}, []string{"ops", "dev"}},
		{"AC2-string-comma", "groups", map[string]any{"groups": "ops,dev"}, []string{"ops", "dev"}},
		{"AC2-string-mixed-separators", "groups", map[string]any{"groups": "ops, dev,,qa  sec"}, []string{"ops", "dev", "qa", "sec"}},
		{"AC2-string-empty-fields-dropped", "groups", map[string]any{"groups": ",,ops,,dev,,"}, []string{"ops", "dev"}},
		{"AC3-custom-present", "tenant_groups", map[string]any{"tenant_groups": []any{"ops"}}, []string{"ops"}},
		{"AC3-custom-absent-no-fallback", "tenant_groups", map[string]any{"groups": []any{"ops"}}, nil},
		{"AC3-both-present-custom-only", "tenant_groups", map[string]any{"tenant_groups": []any{"custom"}, "groups": []any{"default"}}, []string{"custom"}},
		{"AC3-empty-name-default", "", map[string]any{"groups": []any{"ops"}}, []string{"ops"}},
		{"AC3-scope-collision-nil", "scope", map[string]any{"scope": "ops dev"}, nil},
		{"AC3-scp-collision-nil", "scp", map[string]any{"scp": []any{"ops"}}, nil},
		{"AC4-absent-nil", "groups", nil, nil},
		{"AC4-empty-string-nil", "groups", map[string]any{"groups": ""}, nil},
		{"AC4-separators-only-nil", "groups", map[string]any{"groups": " , ,  "}, nil},
		{"AC4-empty-array-nil", "groups", map[string]any{"groups": []any{}}, nil},
		{"AC5-scalar-number-nil", "groups", map[string]any{"groups": 42}, nil},
		{"AC5-bool-nil", "groups", map[string]any{"groups": true}, nil},
		{"AC5-object-nil", "groups", map[string]any{"groups": map[string]any{"name": "ops"}}, nil},
		{"AC5-mixed-array-reject-whole", "groups", map[string]any{"groups": []any{"ops", 42}}, nil},
		{"AC5-nested-array-nil", "groups", map[string]any{"groups": []any{[]any{"ops"}}}, nil},
		{"AC5-null-element-reject-whole", "groups", map[string]any{"groups": []any{"ops", nil}}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := mustBuildToken(t, func(b *jwt.Builder) {
				for name, value := range tc.claims {
					_ = b.Claim(name, value)
				}
			})

			got := parseGroups(tok, tc.claimName)

			if tc.want == nil {
				if got != nil {
					t.Errorf("parseGroups() = %v, want nil", got)
				}
				if (&Claims{Groups: got}).HasGroup("ops") {
					t.Errorf("HasGroup(ops) on nil groups = true, want false")
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("parseGroups() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMiddlewarePopulatesGroups(t *testing.T) {
	// The harness does not expose the emitted observe decision here, so
	// handler-reached + Groups assertions are the oracle for malformed rows
	// (decision neutrality limit recorded per spec).

	run := func(t *testing.T, cfg Config, useCustom bool, extra map[string]any, want []string) {
		t.Helper()
		var mw func(http.Handler) http.Handler
		var keys *rsaKeyPair
		if useCustom {
			mw, keys = newAuthTestCfg(t, cfg)
		} else {
			mw, keys = newAuthTest(t)
		}

		called := false
		var gotClaims *Claims
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			gotClaims = ClaimsFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})

		tok := mustBuildToken(t, func(b *jwt.Builder) {
			_ = b.Subject("user-123")
			_ = b.Issuer(testConfig.PocketIDIssuer)
			_ = b.Audience([]string{testConfig.MCPResourceURL})
			_ = b.IssuedAt(time.Now())
			_ = b.Expiration(time.Now().Add(time.Hour))
			_ = b.Claim("scope", fmt.Sprintf("openid %s", testConfig.MCPRequiredScope))
			for name, value := range extra {
				_ = b.Claim(name, value)
			}
		})
		token := mustSignToken(t, keys.priv, tok)

		rec := requestWithAuth(t, mw, next, "Bearer "+token)

		if !called {
			t.Fatalf("next not called, status = %d, want handler reached", rec.Code)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if gotClaims == nil {
			t.Fatal("expected claims in context, got nil")
		}
		if want == nil {
			if gotClaims.Groups != nil {
				t.Errorf("Groups = %v, want nil", gotClaims.Groups)
			}
			return
		}
		if !slices.Equal(gotClaims.Groups, want) {
			t.Errorf("Groups = %v, want %v", gotClaims.Groups, want)
		}
	}

	t.Run("well-formed", func(t *testing.T) {
		run(t, testConfig, false, map[string]any{"groups": []any{"", "ops", "dev"}}, []string{"ops", "dev"})
	})

	t.Run("absent", func(t *testing.T) {
		run(t, testConfig, false, nil, nil)
	})

	t.Run("custom-config", func(t *testing.T) {
		cfg := testConfig
		cfg.PocketIDGroupsClaim = "tenant_groups"
		run(t, cfg, true, map[string]any{
			"tenant_groups": []any{"ops"},
			"groups":        []any{"dev"},
		}, []string{"ops"})
	})

	t.Run("malformed-scalar-handler-reached", func(t *testing.T) {
		run(t, testConfig, false, map[string]any{"groups": 42}, nil)
	})

	t.Run("malformed-mixed-array-handler-reached", func(t *testing.T) {
		run(t, testConfig, false, map[string]any{"groups": []any{"ops", 42}}, nil)
		// run() already asserts Groups == nil; HasGroup(ops) on a nil-Groups
		// claim is pinned by TestParseGroups/AC5-mixed-array-reject-whole.
	})
}

func TestMiddlewareBypassedPaths(t *testing.T) {
	// Arrange
	mw, _ := newAuthTest(t)
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})
	handler := mw(next)

	paths := []string{
		"/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource/mcp",
		"/mcp/.well-known/oauth-protected-resource",
		"/livez",
		"/readyz",
		"/healthz",
		"/livez/",
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			// Arrange
			nextCalled = false
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()

			// Act
			handler.ServeHTTP(rec, req)

			// Assert
			if !nextCalled {
				t.Errorf("next not called for bypassed path %q", path)
			}
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
			}
		})
	}
}

func TestMiddlewareMissingAuthHeader(t *testing.T) {
	// Arrange
	mw, _ := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called without auth")
	})

	// Act
	rec := requestWithAuth(t, mw, next, "")

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	want := fmt.Sprintf(`Bearer realm="mcp", resource_metadata="%s"`, challengeMetadataURL(testConfig.MCPResourceURL))
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate = %q, want %q", got, want)
	}
}

func TestMiddlewareSessionAdmission(t *testing.T) {
	claims := &Claims{
		Subject: "session-user",
		Issuer:  "https://issuer.example",
		Scopes:  []string{"mcp:connect"},
	}
	middleware, _ := newAuthTest(t, WithSessionAdmission(func(sessionID string) SessionAdmissionOutcome {
		if sessionID == "existing" {
			return SessionAdmissionOutcome{Claims: claims, Reason: AdmissionAdmitted}
		}
		return SessionAdmissionOutcome{Reason: AdmissionNotFound}
	}))
	var acceptedLog bytes.Buffer
	diagnostics := observe.NewHTTPDiagnostics(observe.NewLogger(&acceptedLog, &acceptedLog), observe.HTTPDiagnosticsOptions{
		NewID: func() string { return "0123456789abcdef0123456789abcdef" },
	})
	nextCalled := false
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		nextCalled = true
		if got := ClaimsFromContext(r.Context()); got != claims {
			t.Errorf("context claims = %p, want %p", got, claims)
		}
	})
	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	request.Header.Set("Mcp-Session-Id", "existing")
	response := httptest.NewRecorder()
	diagnostics.Wrap(middleware(next)).ServeHTTP(response, request)
	if response.Code != http.StatusOK || !nextCalled {
		t.Fatalf("admitted request status=%d reached=%v, want 200 and handler call", response.Code, nextCalled)
	}
	if !strings.Contains(acceptedLog.String(), `"credential_state":"accepted"`) {
		t.Fatalf("session admission did not record accepted credentials: %s", acceptedLog.String())
	}

	for _, tc := range []struct {
		name          string
		validator     func(string) SessionAdmissionOutcome
		failureReason string
	}{
		{
			name: "unknown session",
			validator: func(string) SessionAdmissionOutcome {
				return SessionAdmissionOutcome{Reason: AdmissionNotFound}
			},
			failureReason: "session_absent",
		},
		{name: "nil validator", failureReason: "credentials_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logOutput bytes.Buffer
			diagnostics := observe.NewHTTPDiagnostics(observe.NewLogger(&logOutput, &logOutput), observe.HTTPDiagnosticsOptions{
				NewID: func() string { return "0123456789abcdef0123456789abcdef" },
			})
			middleware, _ := newAuthTest(t, WithSessionAdmission(tc.validator))
			request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			request.Header.Set("Mcp-Session-Id", "unknown")
			response := httptest.NewRecorder()
			diagnostics.Wrap(middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("handler called without valid session admission")
			}))).ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d, want 401", response.Code)
			}
			if !strings.Contains(logOutput.String(), tc.failureReason) {
				t.Fatalf("diagnostic reason %q not recorded: %s", tc.failureReason, logOutput.String())
			}
		})
	}
}

func TestMiddlewareSessionAdmissionRejectionDiagnostics(t *testing.T) {
	tests := []struct {
		name            string
		sessionID       string
		reason          SessionAdmissionReason
		failureReason   string
		credentialState string
		sessionHeader   string
		sessionState    string
	}{
		{
			name:            "unknown session",
			sessionID:       "unknown",
			reason:          AdmissionNotFound,
			failureReason:   "session_absent",
			credentialState: "missing",
			sessionHeader:   "present",
			sessionState:    "absent",
		},
		{
			name:            "unauthenticated session",
			sessionID:       "unauthenticated",
			reason:          AdmissionUnauthenticated,
			failureReason:   "session_fingerprint_mismatch",
			credentialState: "rejected",
			sessionHeader:   "present",
			sessionState:    "existing",
		},
		{
			name:            "expired session",
			sessionID:       "expired",
			reason:          AdmissionExpired,
			failureReason:   "jwt_expired",
			credentialState: "rejected",
			sessionHeader:   "present",
			sessionState:    "existing",
		},
		{
			name:            "no session ID",
			reason:          AdmissionNotFound,
			failureReason:   "credentials_missing",
			credentialState: "missing",
			sessionHeader:   "absent",
			sessionState:    "not_evaluated",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logOutput bytes.Buffer
			diagnostics := observe.NewHTTPDiagnostics(observe.NewLogger(&logOutput, &logOutput), observe.HTTPDiagnosticsOptions{
				NewID: func() string { return "0123456789abcdef0123456789abcdef" },
			})
			middleware, _ := newAuthTest(t, WithSessionAdmission(func(string) SessionAdmissionOutcome {
				return SessionAdmissionOutcome{Reason: tc.reason}
			}))
			request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			if tc.sessionID != "" {
				request.Header.Set("Mcp-Session-Id", tc.sessionID)
			}
			response := httptest.NewRecorder()
			diagnostics.Wrap(middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("handler called without valid session admission")
			}))).ServeHTTP(response, request)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d, want 401", response.Code)
			}
			if got := response.Body.String(); got != "unauthorized\n" {
				t.Fatalf("body=%q, want %q", got, "unauthorized\n")
			}
			wantChallenge := fmt.Sprintf(`Bearer realm="mcp", resource_metadata="%s"`, challengeMetadataURL(testConfig.MCPResourceURL))
			if got := response.Header().Get("WWW-Authenticate"); got != wantChallenge {
				t.Fatalf("WWW-Authenticate=%q, want %q", got, wantChallenge)
			}
			for _, evidence := range []string{
				`"failure_stage":"outer_oauth"`,
				`"failure_reason":"` + tc.failureReason + `"`,
				`"credential_state":"` + tc.credentialState + `"`,
				`"session_header":"` + tc.sessionHeader + `"`,
				`"session_state":"` + tc.sessionState + `"`,
			} {
				if !strings.Contains(logOutput.String(), evidence) {
					t.Errorf("diagnostic missing %s: %s", evidence, logOutput.String())
				}
			}
		})
	}
}

func TestMiddlewareSessionAdmissionRejectsInsufficientScope(t *testing.T) {
	claims := &Claims{
		Subject: "session-user",
		Issuer:  "https://issuer.example",
		Scopes:  []string{"openid"},
	}
	middleware, _ := newAuthTest(t, WithSessionAdmission(func(string) SessionAdmissionOutcome {
		return SessionAdmissionOutcome{Claims: claims, Reason: AdmissionAdmitted}
	}))
	var logOutput bytes.Buffer
	diagnostics := observe.NewHTTPDiagnostics(observe.NewLogger(&logOutput, &logOutput), observe.HTTPDiagnosticsOptions{
		NewID: func() string { return "0123456789abcdef0123456789abcdef" },
	})
	nextCalled := false
	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	request.Header.Set("Mcp-Session-Id", "existing")
	response := httptest.NewRecorder()
	diagnostics.Wrap(middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		nextCalled = true
	}))).ServeHTTP(response, request)

	if response.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("session admission status=%d reached=%v, want 403 without handler call", response.Code, nextCalled)
	}
	if got := strings.TrimSpace(response.Body.String()); got != "insufficient scope" {
		t.Fatalf("response body=%q, want insufficient scope", got)
	}
	wantChallenge := `Bearer error="insufficient_scope", scope="` + testConfig.MCPRequiredScope + `"`
	if got := response.Header().Get("WWW-Authenticate"); got != wantChallenge {
		t.Fatalf("WWW-Authenticate=%q, want %q", got, wantChallenge)
	}
	for _, evidence := range []string{
		`"failure_stage":"outer_oauth"`,
		`"failure_reason":"scope_insufficient"`,
		`"auth_mode":"oauth"`,
		`"credential_state":"accepted"`,
		`"scope_state":"rejected"`,
	} {
		if !strings.Contains(logOutput.String(), evidence) {
			t.Errorf("diagnostic missing %s: %s", evidence, logOutput.String())
		}
	}
}

func TestMiddlewareMalformedHeader(t *testing.T) {
	// Arrange
	mw, _ := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called for malformed header")
	})

	malformed := []string{"Basic abc", "bearer", "Token xyz", "Bearer"}

	for _, header := range malformed {
		t.Run(header, func(t *testing.T) {
			// Act
			rec := requestWithAuth(t, mw, next, header)

			// Assert
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("WWW-Authenticate header missing")
			}
		})
	}
}

func TestMiddlewareNonJWTToken(t *testing.T) {
	// Arrange
	mwNoFallback, _ := newAuthTest(t)
	mwFallback, _ := newAuthTest(t, WithStaticFallback(true))

	nextNoFallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called for non-JWT without fallback")
	})
	nextCalled := false
	nextFallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	// Act
	recNoFallback := requestWithAuth(t, mwNoFallback, nextNoFallback, "Bearer opaque-token")
	recFallback := requestWithAuth(t, mwFallback, nextFallback, "Bearer opaque-token")

	// Assert
	if recNoFallback.Code != http.StatusUnauthorized {
		t.Errorf("status without fallback = %d, want %d", recNoFallback.Code, http.StatusUnauthorized)
	}
	if !nextCalled {
		t.Error("next not called for non-JWT with static fallback")
	}
	if recFallback.Code != http.StatusOK {
		t.Errorf("status with fallback = %d, want %d", recFallback.Code, http.StatusOK)
	}
}

func TestMiddlewareInvalidSignature(t *testing.T) {
	// Arrange
	mw, _ := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called with invalid signature")
	})

	// Arrange: token signed by a different key than the keyset contains.
	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now())
		_ = b.Expiration(time.Now().Add(time.Hour))
	})
	// Sign with a fresh key so the signature cannot verify against our keyset.
	freshPriv, _, _ := mustTestKey(t)
	token := mustSignToken(t, mustPrivKeyJWK(t, freshPriv), tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("WWW-Authenticate header missing")
	}
}

func TestMiddlewareWrongIssuer(t *testing.T) {
	// Arrange
	mw, keys := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called with wrong issuer")
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer("https://evil.example.com")
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now())
		_ = b.Expiration(time.Now().Add(time.Hour))
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestMiddlewareWrongAudience(t *testing.T) {
	// Arrange
	mw, keys := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called with wrong audience")
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{"https://other.example.com"})
		_ = b.IssuedAt(time.Now())
		_ = b.Expiration(time.Now().Add(time.Hour))
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestMiddlewareExpiredToken(t *testing.T) {
	// Arrange
	mw, keys := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called with expired token")
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now().Add(-2 * time.Hour))
		_ = b.Expiration(time.Now().Add(-time.Hour))
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestMiddlewareClockSkewTolerance(t *testing.T) {
	// Arrange: token expired 30s ago passes under the 60s skew tolerance.
	mw, keys := newAuthTest(t)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now().Add(-2 * time.Minute))
		_ = b.Expiration(time.Now().Add(-30 * time.Second))
		_ = b.Claim("scope", fmt.Sprintf("openid %s", testConfig.MCPRequiredScope))
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if !called {
		t.Error("next not called for token within clock skew tolerance")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestMiddlewareMissingRequiredScope(t *testing.T) {
	// Arrange
	mw, keys := newAuthTest(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called without required scope")
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now())
		_ = b.Expiration(time.Now().Add(time.Hour))
		_ = b.Claim("scope", "read write")
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	want := fmt.Sprintf(`Bearer error="insufficient_scope", scope="%s"`, testConfig.MCPRequiredScope)
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate = %q, want %q", got, want)
	}
}

func TestMiddlewareValidTokenInjectsClaims(t *testing.T) {
	// Arrange
	mw, keys := newAuthTest(t)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		claims := ClaimsFromContext(r.Context())
		if claims == nil {
			t.Error("expected claims in context, got nil")
			return
		}
		if claims.Subject != "user-123" {
			t.Errorf("subject = %q, want %q", claims.Subject, "user-123")
		}
		if claims.Email != "user@example.com" {
			t.Errorf("email = %q, want %q", claims.Email, "user@example.com")
		}
		if claims.Issuer != testConfig.PocketIDIssuer {
			t.Errorf("issuer = %q, want %q", claims.Issuer, testConfig.PocketIDIssuer)
		}
		if len(claims.Audience) != 1 || claims.Audience[0] != testConfig.MCPResourceURL {
			t.Errorf("audience = %v, want [%q]", claims.Audience, testConfig.MCPResourceURL)
		}
		if len(claims.Scopes) != 2 {
			t.Errorf("scopes = %v, want 2 items", claims.Scopes)
		}
		w.WriteHeader(http.StatusOK)
	})

	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Subject("user-123")
		_ = b.Issuer(testConfig.PocketIDIssuer)
		_ = b.Audience([]string{testConfig.MCPResourceURL})
		_ = b.IssuedAt(time.Now())
		_ = b.Expiration(time.Now().Add(time.Hour))
		_ = b.Claim("email", "user@example.com")
		_ = b.Claim("scope", fmt.Sprintf("openid %s", testConfig.MCPRequiredScope))
	})
	token := mustSignToken(t, keys.priv, tok)

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer "+token)

	// Assert
	if !called {
		t.Error("next not called for valid token")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.Contains(rec.Body.String(), "unauthorized") {
		t.Error("unexpected unauthorized body for valid token")
	}
}

func authCfgSystemScope() Config {
	cfg := testConfig
	cfg.MCPRequiredScope = "absent:required"
	cfg.SystemScope = "mcp-system"
	return cfg
}

func newAuthTestCfg(t *testing.T, cfg Config, opts ...Option) (func(http.Handler) http.Handler, *rsaKeyPair) {
	t.Helper()
	priv, _, set := mustTestKey(t)
	mw := NewAuthMiddleware(cfg, StaticKeySet{Set: set}, opts...)
	return mw, &rsaKeyPair{priv: mustPrivKeyJWK(t, priv)}
}

func tokenlessRequest(mw func(http.Handler) http.Handler, next http.Handler) (int, bool) {
	called := false
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Mcp-Session-Id", "sess-1")
	rec := httptest.NewRecorder()
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		next.ServeHTTP(w, r)
	}))
	h.ServeHTTP(rec, req)
	return rec.Code, called
}

func TestTokenlessSystemScopeSatisfiesRequired(t *testing.T) {
	claims := &Claims{Subject: "sys-user", Scopes: []string{"mcp-system"}}
	mw, _ := newAuthTestCfg(t, authCfgSystemScope(), WithSessionAdmission(func(string) SessionAdmissionOutcome {
		return SessionAdmissionOutcome{Claims: claims, Reason: AdmissionAdmitted}
	}))
	code, called := tokenlessRequest(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if code != http.StatusOK || !called {
		t.Fatalf("tokenless system: code=%d called=%v want 200/true", code, called)
	}
}

func TestTokenlessStaticCredentialAdmittedWithoutRequired(t *testing.T) {
	mw, _ := newAuthTestCfg(t, authCfgSystemScope(), WithSessionAdmission(func(string) SessionAdmissionOutcome {
		return SessionAdmissionOutcome{CredentialID: "laptop-static", Reason: AdmissionAdmitted}
	}))
	code, called := tokenlessRequest(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if code != http.StatusOK || !called {
		t.Fatalf("tokenless static: code=%d called=%v want 200/true", code, called)
	}
}

func TestTokenlessAdmittedNeitherFailsClosed401(t *testing.T) {
	mw, _ := newAuthTestCfg(t, authCfgSystemScope(), WithSessionAdmission(func(string) SessionAdmissionOutcome {
		return SessionAdmissionOutcome{Reason: AdmissionAdmitted}
	}))
	code, called := tokenlessRequest(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if code != http.StatusUnauthorized || called {
		t.Fatalf("tokenless neither: code=%d called=%v want 401/false", code, called)
	}
}

func TestTokenlessOrdinaryLackingRequired403(t *testing.T) {
	claims := &Claims{Subject: "u", Scopes: []string{"other"}}
	mw, _ := newAuthTestCfg(t, authCfgSystemScope(), WithSessionAdmission(func(string) SessionAdmissionOutcome {
		return SessionAdmissionOutcome{Claims: claims, Reason: AdmissionAdmitted}
	}))
	code, called := tokenlessRequest(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if code != http.StatusForbidden || called {
		t.Fatalf("tokenless lacking required: code=%d called=%v want 403/false", code, called)
	}
}

func TestFreshSystemScopeSatisfiesRequiredAndSetsExpiry(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	exp := now.Add(2 * time.Hour)
	cfg := authCfgSystemScope()
	mw, keys := newAuthTestCfg(t, cfg, WithNow(func() time.Time { return now }))
	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(cfg.PocketIDIssuer)
		_ = b.Subject("sys-user")
		_ = b.Audience([]string{cfg.MCPResourceURL})
		_ = b.Expiration(exp)
		_ = b.Claim("scope", "mcp-system")
	})
	token := mustSignToken(t, keys.priv, tok)
	var gotClaims *Claims
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { gotClaims = ClaimsFromContext(r.Context()) })
	rec := requestWithAuth(t, mw, next, "Bearer "+token)
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh system scope: code=%d want 200 body=%s", rec.Code, rec.Body.String())
	}
	if gotClaims == nil {
		t.Fatal("no claims in ctx")
	}
	if !gotClaims.ExpiresAt.Equal(exp) {
		t.Errorf("Claims.ExpiresAt=%v want %v", gotClaims.ExpiresAt, exp)
	}
}

func TestFreshOrdinaryLackingRequired403(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	cfg := authCfgSystemScope()
	mw, keys := newAuthTestCfg(t, cfg, WithNow(func() time.Time { return now }))
	tok := mustBuildToken(t, func(b *jwt.Builder) {
		_ = b.Issuer(cfg.PocketIDIssuer)
		_ = b.Subject("u")
		_ = b.Audience([]string{cfg.MCPResourceURL})
		_ = b.Expiration(now.Add(time.Hour))
		_ = b.Claim("scope", "other")
	})
	rec := requestWithAuth(t, mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), "Bearer "+mustSignToken(t, keys.priv, tok))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("fresh lacking required: code=%d want 403", rec.Code)
	}
}

func TestMiddlewareKeySetProviderError(t *testing.T) {
	// Arrange
	mw := NewAuthMiddleware(testConfig, StaticKeySet{})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next should not be called when keyset provider fails")
	})

	// Act
	rec := requestWithAuth(t, mw, next, "Bearer a.b.c")

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("WWW-Authenticate header missing")
	}
}

// TestMiddlewareFailureStagesRecordBridgeErrors pins the R4 stage producers
// at the middleware: JWT/scope/static credential rejections before dispatch
// record stage auth exactly once under the aggregate label, via the
// process-scoped observe bind the bridge wiring installs. No rejection
// behavior changes.
func TestMiddlewareFailureStagesRecordBridgeErrors(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	authStage := []string{`server="_bridge"`, `stage="auth"`}
	observe.BindHTTPFailureStageRecorder(func(stage, reason string) {
		metrics.RecordError(observe.BridgeServerID, stage, reason)
	})
	t.Cleanup(func() { observe.BindHTTPFailureStageRecorder(nil) })

	t.Run("missing_credentials", func(t *testing.T) {
		mw, _ := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called without auth")
		})
		before := middlewareErrorCount(t, metrics, authStage...)
		rec := requestWithAuth(t, mw, next, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := middlewareErrorCount(t, metrics, authStage...) - before; got != 1 {
			t.Fatalf("missing credentials recorded %v auth series, want exactly 1", got)
		}
	})

	t.Run("expired_bearer", func(t *testing.T) {
		mw, keys := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called with an expired bearer")
		})
		bearer := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
			_ = b.Issuer(testConfig.PocketIDIssuer)
			_ = b.Audience([]string{testConfig.MCPResourceURL})
			_ = b.IssuedAt(time.Now().Add(-2 * time.Hour))
			_ = b.Expiration(time.Now().Add(-time.Hour))
			_ = b.Claim("scope", "read write")
		}))
		before := middlewareErrorCount(t, metrics, authStage...)
		rec := requestWithAuth(t, mw, next, "Bearer "+bearer)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := middlewareErrorCount(t, metrics, authStage...) - before; got != 1 {
			t.Fatalf("expired bearer recorded %v auth series, want exactly 1", got)
		}
	})
}

// counterSeriesSumFor sums counter series of the given exposition family whose
// line contains all the given label substrings.
func counterSeriesSumFor(t *testing.T, metrics *observe.Metrics, prefix string, labels ...string) float64 {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	value := 0.0
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, prefix+"{") {
			continue
		}
		matched := true
		for _, label := range labels {
			if !strings.Contains(line, label) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 {
			if parsed, err := strconv.ParseFloat(fields[1], 64); err == nil {
				value += parsed
			}
		}
	}
	return value
}

// middlewareErrorCount sums bridge_errors_total series whose labels contain
// all the given substrings.
func middlewareErrorCount(t *testing.T, metrics *observe.Metrics, labels ...string) float64 {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	value := 0.0
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, "bridge_errors_total{") {
			continue
		}
		matched := true
		for _, label := range labels {
			if !strings.Contains(line, label) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 {
			if parsed, err := strconv.ParseFloat(fields[1], 64); err == nil {
				value += parsed
			}
		}
	}
	return value
}

// TestMiddlewareAuthRejectionCounters pins the R5/AD3 auth rejection producers
// at the middleware: classified pre-dispatch rejections increment
// bridge_auth_rejections_total exactly once under the closed reason, via the
// process-scoped observe bind the bridge wiring installs. Excluded inputs
// (jwt_key_unavailable) record nothing.
func TestMiddlewareAuthRejectionCounters(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	observe.BindAuthRejectionRecorder(func(reason string) {
		metrics.RecordAuthRejection(reason)
	})
	t.Cleanup(func() { observe.BindAuthRejectionRecorder(nil) })
	authCount := func(reason string) float64 {
		return counterSeriesSumFor(t, metrics, "bridge_auth_rejections_total", `reason="`+reason+`"`)
	}

	t.Run("expired_bearer_maps_jwt_expired_not_jwt_invalid", func(t *testing.T) {
		mw, keys := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called with an expired bearer")
		})
		bearer := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
			_ = b.Issuer(testConfig.PocketIDIssuer)
			_ = b.Audience([]string{testConfig.MCPResourceURL})
			_ = b.IssuedAt(time.Now().Add(-2 * time.Hour))
			_ = b.Expiration(time.Now().Add(-time.Hour))
			_ = b.Claim("scope", "read write")
		}))
		rec := requestWithAuth(t, mw, next, "Bearer "+bearer)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := authCount("jwt_expired"); got != 1 {
			t.Fatalf("expired bearer recorded %v jwt_expired series, want exactly 1", got)
		}
		if got := authCount("jwt_invalid"); got != 0 {
			t.Fatalf("expired bearer wrongly classified jwt_invalid (%v series)", got)
		}
	})

	t.Run("invalid_bearer_maps_jwt_invalid", func(t *testing.T) {
		mw, keys := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called with an invalid bearer")
		})
		bearer := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
			_ = b.Issuer(testConfig.PocketIDIssuer)
			_ = b.Audience([]string{"https://other.example.com"})
			_ = b.IssuedAt(time.Now())
			_ = b.Expiration(time.Now().Add(time.Hour))
		}))
		rec := requestWithAuth(t, mw, next, "Bearer "+bearer)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := authCount("jwt_invalid"); got != 1 {
			t.Fatalf("invalid bearer recorded %v jwt_invalid series, want exactly 1", got)
		}
	})

	t.Run("missing_credentials_maps_missing_token", func(t *testing.T) {
		mw, _ := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called without auth")
		})
		rec := requestWithAuth(t, mw, next, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := authCount("missing_token"); got != 1 {
			t.Fatalf("missing credentials recorded %v missing_token series, want exactly 1", got)
		}
	})

	t.Run("insufficient_scope_maps_scope_denied", func(t *testing.T) {
		mw, keys := newAuthTest(t)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called without required scope")
		})
		bearer := mustSignToken(t, keys.priv, mustBuildToken(t, func(b *jwt.Builder) {
			_ = b.Issuer(testConfig.PocketIDIssuer)
			_ = b.Audience([]string{testConfig.MCPResourceURL})
			_ = b.IssuedAt(time.Now())
			_ = b.Expiration(time.Now().Add(time.Hour))
			_ = b.Claim("scope", "read write")
		}))
		rec := requestWithAuth(t, mw, next, "Bearer "+bearer)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
		if got := authCount("scope_denied"); got != 1 {
			t.Fatalf("insufficient scope recorded %v scope_denied series, want exactly 1", got)
		}
	})

	t.Run("unknown_session_maps_unknown_session", func(t *testing.T) {
		mw, _ := newAuthTest(t, WithSessionAdmission(func(string) SessionAdmissionOutcome {
			return SessionAdmissionOutcome{Reason: AdmissionNotFound}
		}))
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called with an unknown session")
		})
		request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		request.Header.Set("Mcp-Session-Id", "unknown")
		rec := httptest.NewRecorder()
		mw(next).ServeHTTP(rec, request)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if got := authCount("unknown_session"); got != 1 {
			t.Fatalf("unknown session recorded %v unknown_session series, want exactly 1", got)
		}
	})

	t.Run("key_unavailable_excluded", func(t *testing.T) {
		mw := NewAuthMiddleware(testConfig, StaticKeySet{})
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("next should not be called when keyset provider fails")
		})
		before := authCount("jwt_invalid") + authCount("jwt_expired") + authCount("missing_token")
		rec := requestWithAuth(t, mw, next, "Bearer a.b.c")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if after := authCount("jwt_invalid") + authCount("jwt_expired") + authCount("missing_token"); after != before {
			t.Fatalf("jwt_key_unavailable wrongly counted as a presented-token rejection (%v -> %v)", before, after)
		}
	})
}
