package service_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/service"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

func TestInboundHandlerMatchesOnlyExactMCPRoute(t *testing.T) {
	reached := false
	handler := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusNoContent) }), tokenHash("client-token"))
	for _, path := range []string{"/mcp/alpha", "/mcp/", "/other"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer client-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNotFound {
			t.Fatalf("path=%q status=%d, want 404", path, response.Code)
		}
	}
	if reached {
		t.Fatal("non-exact route reached MCP handler")
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer client-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusNoContent || !reached {
		t.Fatalf("/mcp status=%d reached=%v", response.Code, reached)
	}
}

func TestInboundAuthenticationProtectsEveryRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []string
	}{{"missing", nil}, {"non bearer", []string{"Basic token"}}, {"duplicate", []string{"Bearer client-token", "Bearer client-token"}}, {"comma list", []string{"Bearer client-token, Bearer client-token"}}} {
		t.Run(tc.name, func(t *testing.T) {
			handler := service.NewInboundHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unauthenticated request reached MCP handler") }), tokenHash("client-token"))
			for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
				req := httptest.NewRequest(method, "/mcp", nil)
				for _, value := range tc.values {
					req.Header.Add("Authorization", value)
				}
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, req)
				if response.Code != http.StatusUnauthorized {
					t.Fatalf("method=%s status=%d, want 401", method, response.Code)
				}
				if response.Header().Get("WWW-Authenticate") != "Bearer" {
					t.Fatalf("method=%s challenge=%q", method, response.Header().Get("WWW-Authenticate"))
				}
			}
		})
	}
}

func TestAuthenticationCoversDiscoverAndInitialize(t *testing.T) {
	server := httptest.NewServer(service.NewInboundHandler(service.NewStreamableHandler(service.NewMCPServer()), tokenHash("token")))
	defer server.Close()
	probes := []struct {
		name, body, methodHeader string
	}{
		{"discover", `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"wire-client","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`, "server/discover"},
		{"initialize", `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2026-07-28","capabilities":{},"clientInfo":{"name":"wire-client","version":"1"}}}`, ""},
	}
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", bytes.NewBufferString(probe.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			if probe.methodHeader != "" {
				req.Header.Set("Mcp-Method", probe.methodHeader)
			}
			req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized {
				t.Fatalf("unauthenticated %s status=%d", probe.name, response.StatusCode)
			}
			if response.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("challenge=%q", response.Header.Get("WWW-Authenticate"))
			}
		})
	}
}

func TestSessionBoundToTokenFingerprint(t *testing.T) {
	server := httptest.NewServer(service.NewInboundHandler(service.NewStreamableHandler(service.NewMCPServer()), tokenHash("token-one", "token-two")))
	defer server.Close()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"wire-client","version":"1"}}}`
	req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer token-one")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initialize status=%d", response.StatusCode)
	}
	sessionID := response.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("initialize omitted session ID")
	}
	notify := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	for _, tc := range []struct {
		token string
		want  int
	}{{"token-two", http.StatusNotFound}, {"token-one", http.StatusAccepted}} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", bytes.NewBufferString(notify))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
		req.Header.Set("Mcp-Session-Id", sessionID)
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != tc.want {
			t.Fatalf("token=%q status=%d, want %d", tc.token, response.StatusCode, tc.want)
		}
	}
}

func TestInboundSessionTokenRenewal(t *testing.T) {
	initializeBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"wire-client","version":"1"}}}`
	notificationBody := `{"jsonrpc":"2.0","method":"notifications/initialized"}`

	for _, tc := range []struct {
		name       string
		renewed    *auth.Claims
		wantStatus int
	}{
		{
			name: "matching identity renews token binding",
			renewed: &auth.Claims{
				Subject: "oidc-user", Issuer: "https://issuer.example",
			},
			wantStatus: http.StatusAccepted,
		},
		{
			name: "conflicting subject rejected",
			renewed: &auth.Claims{
				Subject: "other-user", Issuer: "https://issuer.example",
			},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "conflicting issuer rejected",
			renewed: &auth.Claims{
				Subject: "oidc-user", Issuer: "https://other-issuer.example",
			},
			wantStatus: http.StatusUnauthorized,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			originalClaims := &auth.Claims{Subject: "oidc-user", Issuer: "https://issuer.example"}
			claimsByToken := map[string]*auth.Claims{
				"token-one": originalClaims,
				"token-two": tc.renewed,
			}
			claimsMiddleware := func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
					next.ServeHTTP(w, r.WithContext(auth.ContextWithClaims(r.Context(), claimsByToken[token])))
				})
			}
			inbound := service.NewInboundHandler(
				service.NewStreamableHandler(service.NewMCPServer()),
				tokenHash("token-one", "token-two"),
			)
			server := httptest.NewServer(claimsMiddleware(inbound))
			defer server.Close()

			request := func(token, sessionID, body string) (int, string) {
				t.Helper()
				req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
				if sessionID != "" {
					req.Header.Set("Mcp-Session-Id", sessionID)
				}
				response, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, response.Body)
				_ = response.Body.Close()
				return response.StatusCode, response.Header.Get("Mcp-Session-Id")
			}

			status, sessionID := request("token-one", "", initializeBody)
			if status != http.StatusOK || sessionID == "" {
				t.Fatalf("initialize status=%d session=%q", status, sessionID)
			}
			status, _ = request("token-two", sessionID, notificationBody)
			if status != tc.wantStatus {
				t.Fatalf("renewal status=%d, want %d", status, tc.wantStatus)
			}
		})
	}
}

func TestInboundSessionAuthorizationCeilingAndRenewal(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	claims := &auth.Claims{Subject: "session-user", Issuer: "https://issuer.example"}
	claimsByToken := map[string]*auth.Claims{
		"token-one": claims,
		"token-two": claims,
	}
	inbound := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Session-Id") == "" {
			w.Header().Set("Mcp-Session-Id", "deadline-session")
		}
		w.WriteHeader(http.StatusAccepted)
	}), tokenHash("token-one", "token-two"), service.InboundOptions{
		Now: func() time.Time { return now },
	})
	claimsMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var admittedClaims *auth.Claims
			var ok bool
			if authorization := r.Header.Get("Authorization"); authorization != "" {
				admittedClaims, ok = claimsByToken[strings.TrimPrefix(authorization, "Bearer ")]
			} else {
				admittedClaims, ok = inbound.SessionClaims(r.Header.Get("Mcp-Session-Id"))
			}
			if !ok || admittedClaims == nil {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.ContextWithClaims(r.Context(), admittedClaims)))
		})
	}
	server := httptest.NewServer(claimsMiddleware(inbound))
	defer server.Close()

	initialize := requestInboundTest(t, server, http.MethodPost, "token-one", "", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	if initialize.StatusCode != http.StatusAccepted {
		t.Fatalf("initialize status=%d, want 202", initialize.StatusCode)
	}
	sessionID := initialize.Header.Get("Mcp-Session-Id")
	if sessionID != "deadline-session" {
		t.Fatalf("initialize session ID=%q, want deadline-session", sessionID)
	}

	now = now.Add(8*time.Hour + time.Second)
	expired := requestInboundTest(t, server, http.MethodPost, "", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if expired.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tokenless request after ceiling status=%d, want 401", expired.StatusCode)
	}

	renewed := requestInboundTest(t, server, http.MethodPost, "token-two", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if renewed.StatusCode != http.StatusAccepted {
		t.Fatalf("fresh bearer renewal status=%d, want 202", renewed.StatusCode)
	}

	now = time.Date(2026, time.January, 2, 19, 4, 5, 0, time.UTC)
	afterRenewal := requestInboundTest(t, server, http.MethodPost, "", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if afterRenewal.StatusCode != http.StatusAccepted {
		t.Fatalf("tokenless request after renewal status=%d, want 202", afterRenewal.StatusCode)
	}
}

func TestInboundHandlerLogsAndCountsWithoutLoggingCredentials(t *testing.T) {
	var logs bytes.Buffer
	metrics := observe.NewMetrics([]string{"alpha"})
	handler := service.NewInboundHandler(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Request-ID") != "0123456789abcdef0123456789abcdef" {
				t.Errorf("request id was not validated and forwarded")
			}
			w.WriteHeader(http.StatusNoContent)
		}),
		tokenHash("sensitive-token"),
		service.InboundOptions{Logger: observe.NewLogger(&logs, &logs), Metrics: metrics},
	)
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer sensitive-token")
	req.Header.Set("X-Request-ID", "0123456789abcdef0123456789abcdef")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Header().Get("X-Request-ID") != req.Header.Get("X-Request-ID") {
		t.Fatal("validated request ID was not returned")
	}
	if strings.Contains(logs.String(), "sensitive-token") {
		t.Fatal("request log leaked bearer credential")
	}
	metricsResponse := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(metricsResponse, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(metricsResponse.Body.String(), `bridge_requests_total{operation="request",outcome="success",server="_bridge"} 1`) {
		t.Fatalf("inbound request metric missing: %s", metricsResponse.Body.String())
	}
}
func TestInboundInitializeHandshakeSessionEvidence(t *testing.T) {
	tests := []struct {
		name           string
		sessionID      string
		newSessionRef  func() (string, error)
		expectedFields []string
	}{
		{
			name:      "stateful session created",
			sessionID: "stateful-session",
			newSessionRef: func() (string, error) {
				return "0123456789abcdef0123456789abcdef", nil
			},
			expectedFields: []string{
				`"session_state":"created"`,
				`"binding_relation":"not_evaluated"`,
				`"session_ref_state":"available"`,
				`"session_ref":"0123456789abcdef0123456789abcdef"`,
				`"session_binding":"unavailable"`,
			},
		},
		{
			name: "stateless session",
			expectedFields: []string{
				`"session_state":"not_supplied"`,
				`"binding_relation":"not_evaluated"`,
				`"session_ref_state":"not_applicable"`,
				`"session_binding":"unavailable"`,
			},
		},
		{
			name:          "session reference generation unavailable",
			sessionID:     "unavailable-ref-session",
			newSessionRef: func() (string, error) { return "", io.EOF },
			expectedFields: []string{
				`"session_state":"created"`,
				`"binding_relation":"not_evaluated"`,
				`"session_ref_state":"unavailable"`,
				`"session_binding":"unavailable"`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if test.sessionID != "" {
					w.Header().Set("Mcp-Session-Id", test.sessionID)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"inbound-test","version":"1"}}}`)
			})
			handler := service.NewInboundHandler(next, tokenHash("token"), service.InboundOptions{
				Logger:        observe.NewLogger(&logs, &logs),
				NewSessionRef: test.newSessionRef,
			})
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"inbound-test","version":"1"}}}`))
			request.Header.Set("Authorization", "Bearer token")
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("initialize status=%d body=%s", response.Code, response.Body)
			}
			if got := response.Header().Get("Mcp-Session-Id"); got != test.sessionID {
				t.Errorf("initialize session ID=%q, want %q", got, test.sessionID)
			}
			record := strings.TrimSpace(logs.String())
			if lines := strings.Split(record, "\n"); len(lines) != 1 {
				t.Fatalf("got %d completion records, want exactly one: %s", len(lines), record)
			}
			for _, field := range test.expectedFields {
				if !strings.Contains(record, field) {
					t.Errorf("completion record does not contain %s: %s", field, record)
				}
			}
		})
	}
}

func TestInboundResponseWriterPreservesStreamingFlush(t *testing.T) {
	handler := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("inbound wrapper hid streaming Flush support")
			return
		}
		flusher.Flush()
	}), tokenHash("token"))
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer token")
	handler.ServeHTTP(httptest.NewRecorder(), req)
}

func TestInboundHandlerContextClaimsBypass(t *testing.T) {
	// claimsMiddleware stands in for AuthMiddleware: it injects validated
	// claims into the request context before the inbound edge sees the request.
	claimsMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(auth.ContextWithClaims(r.Context(), &auth.Claims{Subject: "oidc-user", Issuer: "https://issuer.example"}))
			next.ServeHTTP(w, r)
		})
	}

	t.Run("admits when static tokens are empty", func(t *testing.T) {
		reached := false
		handler := claimsMiddleware(service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			w.WriteHeader(http.StatusNoContent)
		}), nil))
		req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
		req.Header.Set("Authorization", "Bearer token-not-in-allowlist")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNoContent || !reached {
			t.Fatalf("context-authenticated status=%d reached=%v", response.Code, reached)
		}
	})

	t.Run("admits when bearer token does not match static tokens", func(t *testing.T) {
		reached := false
		handler := claimsMiddleware(service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			w.WriteHeader(http.StatusNoContent)
		}), tokenHash("published-token")))
		req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
		req.Header.Set("Authorization", "Bearer token-not-in-allowlist")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusNoContent || !reached {
			t.Fatalf("context-authenticated status=%d reached=%v", response.Code, reached)
		}
	})

	t.Run("still requires a well-formed bearer header", func(t *testing.T) {
		reached := false
		handler := claimsMiddleware(service.NewInboundHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			reached = true
		}), nil))
		req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("missing bearer header status=%d, want 401", response.Code)
		}
		if response.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("challenge=%q, want Bearer", response.Header().Get("WWW-Authenticate"))
		}
		if reached {
			t.Fatal("context claims bypassed bearer header requirement")
		}
	})

	t.Run("creates and validates sessions from the context-authenticated token", func(t *testing.T) {
		inner := service.NewInboundHandler(service.NewStreamableHandler(service.NewMCPServer()), nil)
		server := httptest.NewServer(claimsMiddleware(inner))
		defer server.Close()
		post := func(client *http.Client, url, token, sessionID string) (*http.Response, error) {
			req, err := http.NewRequest(http.MethodPost, url+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
			if sessionID != "" {
				req.Header.Set("Mcp-Session-Id", sessionID)
			}
			return client.Do(req)
		}
		client := &http.Client{}

		// initialize creates the session bound to the bearer token fingerprint
		// that accompanied the context-authenticated request.
		initReq, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"wire-client","version":"1"}}}`))
		if err != nil {
			t.Fatal(err)
		}
		initReq.Header.Set("Authorization", "Bearer context-token")
		initReq.Header.Set("Content-Type", "application/json")
		initReq.Header.Set("Accept", "application/json, text/event-stream")
		response, err := client.Do(initReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("initialize status=%d", response.StatusCode)
		}
		sessionID := response.Header.Get("Mcp-Session-Id")
		if sessionID == "" {
			t.Fatal("initialize omitted session ID")
		}

		// A follow-up request carrying the same context claims and the same
		// bearer token fingerprint is admitted through the session.
		response, err = post(client, server.URL, "context-token", sessionID)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("session follow-up status=%d, want %d", response.StatusCode, http.StatusAccepted)
		}

		// A request without context claims is still subject to the static
		// token check, and no static token is published here, so even the
		// session-owning bearer token is rejected on that path.
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
		req.Header.Set("Authorization", "Bearer context-token")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
		req.Header.Set("Mcp-Session-Id", sessionID)
		recorder := httptest.NewRecorder()
		inner.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("non-claims request status=%d, want 401", recorder.Code)
		}

		// With context claims restored, the same subject can renew its token
		// fingerprint for the retained session.
		response, err = post(client, server.URL, "other-token", sessionID)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusAccepted {
			t.Fatalf("token renewal status=%d, want %d", response.StatusCode, http.StatusAccepted)
		}
	})
}

func tokenHash(values ...string) [][32]byte {
	hashes := make([][32]byte, 0, len(values))
	for _, value := range values {
		hashes = append(hashes, sha256.Sum256([]byte(value)))
	}
	return hashes
}

func TestInboundHandler_SessionAdmission_DeadlineBoundary(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	oauthMiddleware, token := inboundOAuthTestMiddleware(t)
	inbound := service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()),
		tokenHash("static-token", token),
		service.InboundOptions{Now: func() time.Time { return now }},
	)

	unauthenticatedServer := newInboundHTTPServer(t, inbound)
	unauthenticatedSessionID := initializeInboundTestSession(t, unauthenticatedServer, "static-token")
	authenticatedServer := newInboundHTTPServer(t, oauthMiddleware(inbound))
	authenticatedSessionID := initializeInboundTestSession(t, authenticatedServer, token)

	deadline := now.Add(8 * time.Hour)
	for _, tc := range []struct {
		name       string
		sessionID  string
		now        time.Time
		wantReason auth.SessionAdmissionReason
		admitted   bool
	}{
		{name: "nonexistent", sessionID: "missing-session", now: now, wantReason: auth.AdmissionNotFound},
		{name: "nil claims", sessionID: unauthenticatedSessionID, now: now, wantReason: auth.AdmissionUnauthenticated},
		{name: "before deadline", sessionID: authenticatedSessionID, now: deadline.Add(-time.Nanosecond), wantReason: auth.AdmissionAdmitted, admitted: true},
		{name: "at deadline", sessionID: authenticatedSessionID, now: deadline, wantReason: auth.AdmissionExpired},
		{name: "after deadline", sessionID: authenticatedSessionID, now: deadline.Add(time.Nanosecond), wantReason: auth.AdmissionExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now = tc.now
			outcome := inbound.SessionAdmission(tc.sessionID)
			if outcome.Reason != tc.wantReason {
				t.Fatalf("SessionAdmission reason = %q, want %q", outcome.Reason, tc.wantReason)
			}
			if (outcome.Claims != nil) != tc.admitted {
				t.Fatalf("SessionAdmission claims present = %t, want %t", outcome.Claims != nil, tc.admitted)
			}

			claims, ok := inbound.SessionClaims(tc.sessionID)
			if ok != tc.admitted || (claims != nil) != tc.admitted {
				t.Fatalf("SessionClaims = (%p, %t), admitted = %t", claims, ok, tc.admitted)
			}
			if tc.admitted && claims != outcome.Claims {
				t.Fatalf("SessionClaims claims = %p, want SessionAdmission claims %p", claims, outcome.Claims)
			}
		})
	}
}

func TestInboundSessionAdmissionDiscoveryBurst(t *testing.T) {
	oauthMiddleware, token := inboundOAuthTestMiddleware(t)
	inbound := service.NewInboundHandler(service.NewStreamableHandler(service.NewMCPServer()), nil)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			if claims, ok := inbound.SessionClaims(r.Header.Get("Mcp-Session-Id")); ok {
				inbound.ServeHTTP(w, r.WithContext(auth.ContextWithClaims(r.Context(), claims)))
				return
			}
		}
		oauthMiddleware(inbound).ServeHTTP(w, r)
	})
	server := newInboundHTTPServer(t, handler)
	sessionID := initializeInboundTestSession(t, server, token)
	if claims, ok := inbound.SessionClaims(sessionID); !ok || claims == nil {
		t.Fatal("OAuth initialize did not retain session claims")
	}

	post := func(body, bearer, sessionID string) inboundTestResponse {
		t.Helper()
		request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
		if sessionID != "" {
			request.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return inboundTestResponse{
			StatusCode: resp.StatusCode,
			Header:     resp.Header.Clone(),
			Body:       respBody,
		}
	}

	notification := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", sessionID)
	if notification.StatusCode != http.StatusAccepted {
		t.Fatalf("tokenless initialized notification status=%d, want 202", notification.StatusCode)
	}

	list := post(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, "", sessionID)
	if list.StatusCode != http.StatusOK {
		t.Fatalf("tokenless tools/list status=%d, want 200", list.StatusCode)
	}
	requireMCPResult(t, list, "2")

	unknown := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", "unknown-session")
	if unknown.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown tokenless session status=%d, want 401", unknown.StatusCode)
	}

	if _, ok := inbound.SessionClaims("unknown-session"); ok {
		t.Fatal("unknown tokenless session was admitted")
	}

	unauthenticated := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	unauthenticated.Header.Set("Content-Type", "application/json")
	unauthenticated.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	unauthenticated.Header.Set("Mcp-Session-Id", "unknown-session")
	unauthenticatedResponse := httptest.NewRecorder()
	inbound.ServeHTTP(unauthenticatedResponse, unauthenticated)
	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("direct unknown session without Authorization status=%d, want 401", unauthenticatedResponse.Code)
	}

	rehydrated := post(`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, token, "unknown-session")
	if rehydrated.StatusCode != http.StatusOK {
		t.Fatalf("authenticated rehydration after anonymous request status=%d, want 200", rehydrated.StatusCode)
	}
	requireMCPResult(t, rehydrated, "3")

	if _, ok := inbound.SessionClaims("unknown-session"); !ok {
		t.Fatal("authenticated rehydration did not retain session claims")
	}
}

func TestInboundRehydratesAuthenticatedUnknownSession(t *testing.T) {
	t.Run("valid OAuth token", func(t *testing.T) {
		authMiddleware, token := inboundOAuthTestMiddleware(t)
		first := newInboundHTTPServer(t, authMiddleware(service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), nil,
		)))
		sessionID := initializeInboundTestSession(t, first, token)

		sink := &bytes.Buffer{}
		diag := observe.NewHTTPDiagnostics(observe.NewLogger(sink, sink), observe.HTTPDiagnosticsOptions{
			NewID: func() string { return "0123456789abcdef0123456789abcdef" },
		})
		sdkSessions := &inboundSDKSessionRecorder{next: service.NewStreamableHandler(service.NewMCPServer()), initialized: make(chan string, 2)}
		restarted := service.NewInboundHandler(sdkSessions, nil, service.InboundOptions{Diagnostics: diag})
		second := newInboundHTTPServer(t, diag.Wrap(authMiddleware(restarted)))
		response := requestInboundTest(t, second, http.MethodPost, token, sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		requireMCPResult(t, response, "1")
		sdkID := <-sdkSessions.initialized
		if sdkID == "" || sdkID == sessionID || response.Header.Get("Mcp-Session-Id") != "" {
			t.Fatalf("rehydrated client ID %q, SDK ID %q, response ID header %q", sessionID, sdkID, response.Header.Get("Mcp-Session-Id"))
		}
		secondResponse := requestInboundTest(t, second, http.MethodPost, token, sessionID, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
		requireMCPResult(t, secondResponse, "2")
		if secondResponse.Header.Get("Mcp-Session-Id") != "" {
			t.Fatalf("second request rewrote the client-visible session ID: %q", secondResponse.Header.Get("Mcp-Session-Id"))
		}
		select {
		case repeatedSDKID := <-sdkSessions.initialized:
			t.Fatalf("second request bootstrapped another SDK session %q", repeatedSDKID)
		default:
		}
		requireRehydratedDiagnostic(t, sink, "oauth_protected")
	})

	t.Run("inbound_direct route", func(t *testing.T) {
		first := newInboundHTTPServer(t, service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
		))
		sessionID := initializeInboundTestSession(t, first, "client-token")

		sink := &bytes.Buffer{}
		diag := observe.NewHTTPDiagnostics(observe.NewLogger(sink, sink), observe.HTTPDiagnosticsOptions{
			NewID: func() string { return "0123456789abcdef0123456789abcdef" },
		})
		restarted := service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
			service.InboundOptions{Diagnostics: diag},
		)
		second := newInboundHTTPServer(t, diag.Wrap(restarted))
		response := requestInboundTest(t, second, http.MethodPost, "client-token", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		requireMCPResult(t, response, "1")
		requireRehydratedDiagnostic(t, sink, "inbound_direct")
	})
}

func TestInboundRehydratesInitializeHeaderPreservation(t *testing.T) {
	first := newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
	))
	clientID := initializeInboundTestSession(t, first, "client-token")

	sdkSessions := &inboundSDKSessionRecorder{
		next:        service.NewStreamableHandler(service.NewMCPServer()),
		initialized: make(chan string, 2),
	}
	restarted := newInboundHTTPServer(t, service.NewInboundHandler(sdkSessions, tokenHash("client-token")))
	initialize := requestInboundTest(t, restarted, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"inbound-test","version":"1"}}}`)
	requireMCPResult(t, initialize, "1")
	if got := initialize.Header.Get("Mcp-Session-Id"); got != clientID {
		t.Fatalf("initialize response session ID = %q, want client ID %q", got, clientID)
	}

	sdkID := <-sdkSessions.initialized
	if sdkID == "" {
		t.Fatalf("rehydrated client ID %q, SDK-issued ID %q", clientID, sdkID)
	}
	list := requestInboundTest(t, restarted, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	requireMCPResult(t, list, "2")
	if list.Header.Get("Mcp-Session-Id") != "" {
		t.Fatalf("tools/list rewrote the client-visible session ID: %q", list.Header.Get("Mcp-Session-Id"))
	}
	select {
	case extraID := <-sdkSessions.initialized:
		t.Fatalf("initialize created an unexpected extra SDK session %q", extraID)
	default:
	}
}

func TestInboundRehydratesLargeInitialize(t *testing.T) {
	first := newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
	))
	clientID := initializeInboundTestSession(t, first, "client-token")

	restarted := newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
	))
	body := `{"jsonrpc":"2.0","id":99,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"` +
		strings.Repeat("x", 8192) + `","version":"1"}}}`
	initialize := requestInboundTest(t, restarted, http.MethodPost, "client-token", clientID, body)
	requireMCPResult(t, initialize, "99")
	list := requestInboundTest(t, restarted, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":100,"method":"tools/list","params":{}}`)
	requireMCPResult(t, list, "100")
}

func TestInboundSyntheticBootstrapFailureRollsBack(t *testing.T) {
	var initializeCalls, deleteCalls, forwardedCalls int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleteCalls++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("Mcp-Session-Id") == "" {
			initializeCalls++
			w.Header().Set("Mcp-Session-Id", "sdk-failed")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"rehydrate","error":{"code":-32603,"message":"failed"}}`))
			return
		}
		forwardedCalls++
		w.WriteHeader(http.StatusNotFound)
	})
	clientID := "client-session-after-restart"
	server := newInboundHTTPServer(t, service.NewInboundHandler(next, tokenHash("client-token")))
	for _, requestID := range []string{"1", "2"} {
		body := `{"jsonrpc":"2.0","id":` + requestID + `,"method":"tools/list","params":{}}`
		response := requestInboundTest(t, server, http.MethodPost, "client-token", clientID, body)
		if response.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("bootstrap failure status=%d, want 503", response.StatusCode)
		}
	}
	if initializeCalls != 2 || deleteCalls != 2 || forwardedCalls != 0 {
		t.Fatalf("bootstrap calls=%d SDK deletes=%d forwarded requests=%d; want 2, 2, 0",
			initializeCalls, deleteCalls, forwardedCalls)
	}
}

func TestInboundChunkedOversizedUnknownSessionRejectedBeforeDispatch(t *testing.T) {
	dispatches := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dispatches++
		w.WriteHeader(http.StatusOK)
	})
	handler := service.NewInboundHandler(next, tokenHash("client-token"), service.InboundOptions{
		Bound: func() service.InboundBounds {
			return service.InboundBounds{MaxRequestBytes: 8}
		},
	})
	server := newInboundHTTPServer(t, handler)
	request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(strings.Repeat("x", 32)))
	if err != nil {
		t.Fatalf("build chunked request: %v", err)
	}
	request.ContentLength = -1
	request.Header.Set("Authorization", "Bearer client-token")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Session-Id", "unknown-after-restart")
	request.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("send chunked request: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked oversized request status=%d, want 413", response.StatusCode)
	}
	if dispatches != 0 {
		t.Fatalf("oversized request reached SDK %d times, want zero", dispatches)
	}
}

func TestInboundRehydratesAfterMappedSDKSessionDisappears(t *testing.T) {
	first := newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
	))
	clientID := initializeInboundTestSession(t, first, "client-token")

	sink := &bytes.Buffer{}
	diag := observe.NewHTTPDiagnostics(observe.NewLogger(sink, sink), observe.HTTPDiagnosticsOptions{
		NewID: func() string { return "0123456789abcdef0123456789abcdef" },
	})
	sdkSessions := &inboundSDKSessionRecorder{
		next:        service.NewStreamableHandler(service.NewMCPServer()),
		initialized: make(chan string, 3),
	}
	restarted := service.NewInboundHandler(sdkSessions, tokenHash("client-token"), service.InboundOptions{Diagnostics: diag})
	server := newInboundHTTPServer(t, diag.Wrap(restarted))

	firstList := requestInboundTest(t, server, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	requireMCPResult(t, firstList, "1")
	firstSDKID := <-sdkSessions.initialized

	remove := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	remove.Header.Set("Mcp-Session-Id", firstSDKID)
	remove.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	removed := httptest.NewRecorder()
	sdkSessions.next.ServeHTTP(removed, remove)
	if removed.Code >= http.StatusBadRequest {
		t.Fatalf("SDK session DELETE status=%d", removed.Code)
	}

	missing := requestInboundTest(t, server, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing SDK session status=%d, want 404", missing.StatusCode)
	}
	recovered := requestInboundTest(t, server, http.MethodPost, "client-token", clientID,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`)
	requireMCPResult(t, recovered, "3")
	secondSDKID := <-sdkSessions.initialized
	if secondSDKID == "" || secondSDKID == firstSDKID {
		t.Fatalf("SDK session was not replaced after disappearance: first=%q second=%q", firstSDKID, secondSDKID)
	}

	records := strings.Split(strings.TrimSpace(sink.String()), "\n")
	if len(records) == 0 || !strings.Contains(records[len(records)-1], `"session_state":"rehydrated"`) ||
		!strings.Contains(records[len(records)-1], `"failure_stage":"none"`) {
		t.Fatalf("recovered request diagnostics did not report successful rehydration: %s", sink.String())
	}
}

func TestInboundDoesNotRehydrateBeforeOAuthAuthentication(t *testing.T) {
	authMiddleware, _ := inboundOAuthTestMiddleware(t)
	for _, authorization := range []string{"", "Bearer invalid"} {
		t.Run(map[bool]string{true: "missing", false: "invalid"}[authorization == ""], func(t *testing.T) {
			forwarded := false
			inbound := service.NewInboundHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				forwarded = true
			}), nil)
			handler := authMiddleware(inbound)
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
			request.Header.Set("Mcp-Session-Id", "pre-restart-session")
			if authorization != "" {
				request.Header.Set("Authorization", authorization)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized || forwarded {
				t.Fatalf("status=%d forwarded=%v, want 401 without forwarding", response.Code, forwarded)
			}
		})
	}
}

func TestInboundUnknownSessionDeleteIsIdempotent(t *testing.T) {
	forwarded := false
	next := service.NewStreamableHandler(service.NewMCPServer())
	inbound := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = true
		next.ServeHTTP(w, r)
	}), tokenHash("client-token"))
	server := newInboundHTTPServer(t, inbound)

	response := requestInboundTest(t, server, http.MethodDelete, "client-token", "pre-restart-session", "")
	if response.StatusCode != http.StatusNoContent || forwarded {
		t.Fatalf("status=%d forwarded=%v, want 204 without forwarding", response.StatusCode, forwarded)
	}
}

func TestInboundRehydratedSessionRemainsBearerBound(t *testing.T) {
	first := newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("token-one", "token-two"),
	))
	sessionID := initializeInboundTestSession(t, first, "token-one")

	sink := &bytes.Buffer{}
	diag := observe.NewHTTPDiagnostics(observe.NewLogger(sink, sink), observe.HTTPDiagnosticsOptions{
		NewID: func() string { return "0123456789abcdef0123456789abcdef" },
	})
	forwarded := 0
	next := service.NewStreamableHandler(service.NewMCPServer())
	inbound := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded++
		next.ServeHTTP(w, r)
	}), tokenHash("token-one", "token-two"), service.InboundOptions{Diagnostics: diag})
	restarted := newInboundHTTPServer(t, diag.Wrap(inbound))

	firstBearer := requestInboundTest(t, restarted, http.MethodPost, "token-one", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	requireMCPResult(t, firstBearer, "1")
	requireRehydratedDiagnostic(t, sink, "inbound_direct")
	forwardedBeforeMismatch := forwarded
	secondBearer := requestInboundTest(t, restarted, http.MethodPost, "token-two", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if secondBearer.StatusCode != http.StatusNotFound || forwarded != forwardedBeforeMismatch {
		t.Fatalf("second bearer status=%d forwarded=%d, want 404 without forwarding", secondBearer.StatusCode, forwarded)
	}
	if !strings.Contains(sink.String(), `"failure_reason":"session_fingerprint_mismatch"`) {
		t.Fatal("second bearer was not diagnosed as a session fingerprint mismatch")
	}
}

func TestInboundRehydrationHonorsSessionCapacity(t *testing.T) {
	handler := service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
		service.InboundOptions{MaxSessions: 1},
	)
	server := newInboundHTTPServer(t, handler)
	sessionID := initializeInboundTestSession(t, server, "client-token")
	atCapacity := requestInboundTest(t, server, http.MethodPost, "client-token", "another-session", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if atCapacity.StatusCode != http.StatusServiceUnavailable || sessionID == "" {
		t.Fatalf("at-capacity status=%d initialized session=%q, want 503 with one live session", atCapacity.StatusCode, sessionID)
	}
}

type inboundTestResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func newInboundHTTPServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

type inboundSDKSessionRecorder struct {
	next        http.Handler
	initialized chan string
}

func (h *inboundSDKSessionRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bootstrap := r.Method == http.MethodPost && r.Header.Get("Mcp-Session-Id") == ""
	h.next.ServeHTTP(w, r)
	if bootstrap {
		h.initialized <- w.Header().Get("Mcp-Session-Id")
	}
}

func initializeInboundTestSession(t *testing.T, server *httptest.Server, token string) string {
	t.Helper()
	response := requestInboundTest(t, server, http.MethodPost, token, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"inbound-test","version":"1"}}}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initialize status=%d body=%s", response.StatusCode, response.Body)
	}
	sessionID := response.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("initialize response did not include Mcp-Session-Id")
	}
	initialized := requestInboundTest(t, server, http.MethodPost, token, sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if initialized.StatusCode != http.StatusAccepted {
		t.Fatalf("initialized notification status=%d body=%s", initialized.StatusCode, initialized.Body)
	}
	return sessionID
}

func requestInboundTest(t *testing.T, server *httptest.Server, method, token, sessionID, body string) inboundTestResponse {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatalf("build MCP request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if sessionID != "" {
		request.Header.Set("Mcp-Session-Id", sessionID)
		request.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("send MCP request: %v", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read MCP response: %v", err)
	}
	return inboundTestResponse{StatusCode: response.StatusCode, Header: response.Header.Clone(), Body: responseBody}
}

func requireMCPResult(t *testing.T, response inboundTestResponse, requestID string) {
	t.Helper()
	body := string(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"id":`+requestID) ||
		!strings.Contains(body, `"result"`) || strings.Contains(body, `"error"`) {
		t.Fatalf("MCP response status=%d body=%s, want successful result for request ID %s", response.StatusCode, response.Body, requestID)
	}
}

func requireRehydratedDiagnostic(t *testing.T, sink *bytes.Buffer, route string) {
	t.Helper()
	record := sink.String()
	for _, field := range []string{
		`"session_state":"rehydrated"`,
		`"binding_relation":"not_evaluated"`,
		`"failure_stage":"none"`,
		`"failure_reason":"none"`,
		`"route_outcome":"` + route + `"`,
	} {
		if !strings.Contains(record, field) {
			t.Errorf("diagnostic record does not contain %s: %s", field, record)
		}
	}
	if !strings.Contains(record, `"session_ref_state":"available"`) || !strings.Contains(record, `"session_ref":"`) {
		t.Errorf("rehydrated diagnostic omitted session-reference evidence: %s", record)
	}
}

func inboundOAuthTestMiddleware(t *testing.T) (func(http.Handler) http.Handler, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate OAuth signing key: %v", err)
	}
	public, err := jwk.FromRaw(&key.PublicKey)
	if err != nil {
		t.Fatalf("create OAuth public JWK: %v", err)
	}
	if err := public.Set(jwk.KeyIDKey, "inbound-test-key"); err != nil {
		t.Fatalf("set OAuth key ID: %v", err)
	}
	if err := public.Set(jwk.AlgorithmKey, jwa.RS256); err != nil {
		t.Fatalf("set OAuth key algorithm: %v", err)
	}
	keys := jwk.NewSet()
	if err := keys.AddKey(public); err != nil {
		t.Fatalf("add OAuth public key: %v", err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	token := jwt.New()
	for name, value := range map[string]any{
		jwt.SubjectKey:  "inbound-test-user",
		jwt.IssuerKey:   "https://issuer.test",
		jwt.AudienceKey: []string{"https://resource.test"},
		jwt.IssuedAtKey: now,
		// Far-future exp: these harnesses pin the 8h authDeadline bound, not
		// token expiry (covered by TestPrincipalResolver).
		jwt.ExpirationKey: now.AddDate(10, 0, 0),
		"scope":           "mcp:connect",
	} {
		if err := token.Set(name, value); err != nil {
			t.Fatalf("set OAuth claim %q: %v", name, err)
		}
	}
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.RS256, key))
	if err != nil {
		t.Fatalf("sign OAuth token: %v", err)
	}
	config := auth.Config{
		PocketIDIssuer:   "https://issuer.test",
		MCPResourceURL:   "https://resource.test",
		MCPRequiredScope: "mcp:connect",
	}
	return auth.NewAuthMiddleware(config, auth.StaticKeySet{Set: keys}, auth.WithNow(func() time.Time { return now })), string(signed)
}
func TestInboundOperationClassification(t *testing.T) {
	tests := []struct {
		name, method, body, accept, wantOperation string
	}{
		{name: "initialize", method: http.MethodPost, body: `{"method":"initialize"}`, wantOperation: "initialize"},
		{name: "initialized", method: http.MethodPost, body: `{"method":"notifications/initialized"}`, wantOperation: "initialized"},
		{name: "tools list", method: http.MethodPost, body: `{"method":"tools/list"}`, wantOperation: "tools_list"},
		{name: "tools call", method: http.MethodPost, body: `{"method":"tools/call"}`, wantOperation: "tools_call"},
		{name: "resources list", method: http.MethodPost, body: `{"method":"resources/list"}`, wantOperation: "resources_list"},
		{name: "resources read", method: http.MethodPost, body: `{"method":"resources/read"}`, wantOperation: "resources_read"},
		{name: "ping", method: http.MethodPost, body: `{"method":"ping"}`, wantOperation: "ping"},
		{name: "prompts list", method: http.MethodPost, body: `{"method":"prompts/list"}`, wantOperation: "prompts_list"},
		{name: "prompts get", method: http.MethodPost, body: `{"method":"prompts/get"}`, wantOperation: "prompts_get"},
		{name: "SSE GET", method: http.MethodGet, accept: "text/event-stream", wantOperation: "sse_stream"},
		{name: "malformed body", method: http.MethodPost, body: `{"method":`, wantOperation: "request"},
		{name: "empty body", method: http.MethodPost, wantOperation: "request"},
		{name: "unknown method", method: http.MethodPost, body: `{"method":"other"}`, wantOperation: "request"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metrics := observe.NewMetrics(nil)
			handler := service.NewInboundHandler(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.ReadAll(r.Body)
					w.WriteHeader(http.StatusNoContent)
				}),
				tokenHash("client-token"),
				service.InboundOptions{Metrics: metrics},
			)
			request := httptest.NewRequest(test.method, "/mcp", strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer client-token")
			if test.accept != "" {
				request.Header.Set("Accept", test.accept)
			}
			handler.ServeHTTP(httptest.NewRecorder(), request)

			scrape := httptest.NewRecorder()
			metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			if !strings.Contains(scrape.Body.String(), `operation="`+test.wantOperation+`"`) {
				t.Errorf("metrics did not record operation %q:\n%s", test.wantOperation, scrape.Body.String())
			}
		})
	}
}

func hashOfToken(token string) [32]byte { return sha256.Sum256([]byte(token)) }

// newPrincipalTestHandler builds an inbound handler whose dummy downstream
// issues issueID as the SDK session id, plus a middleware mapping bearer
// tokens to OAuth claims and admitting tokenless static/OAuth sessions via
// SessionAdmission (mirroring the serve wiring the resolver relies on).
func newPrincipalTestHandler(t *testing.T, now *time.Time, issueID string, claimsByToken map[string]*auth.Claims, pair service.CredentialPair) (*service.InboundHandler, http.Handler) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Mcp-Session-Id", issueID)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"rehydrate","result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"dummy","version":"1"}}}`))
	})
	var inbound *service.InboundHandler
	inbound = service.NewInboundHandler(next, pair.Hashes, service.InboundOptions{
		Now:         func() time.Time { return *now },
		Credentials: func() service.CredentialPair { return pair },
	})
	middleware := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authorization := r.Header.Get("Authorization"); authorization != "" {
			token := strings.TrimPrefix(authorization, "Bearer ")
			if claims := claimsByToken[token]; claims != nil {
				r = r.WithContext(auth.ContextWithClaims(r.Context(), claims))
			}
			inbound.ServeHTTP(w, r)
			return
		}
		outcome := inbound.SessionAdmission(r.Header.Get("Mcp-Session-Id"))
		if outcome.Reason != auth.AdmissionAdmitted {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if outcome.Claims != nil {
			r = r.WithContext(auth.ContextWithClaims(r.Context(), outcome.Claims))
		}
		inbound.ServeHTTP(w, r)
	})
	return inbound, middleware
}

func principalTestRequest(handler http.Handler, token, sessionID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

const principalNotifyBody = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
const principalInitBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func TestPrincipalResolver(t *testing.T) {
	base := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	now := base
	oauthClaims := &auth.Claims{Subject: "user-1", Issuer: "https://issuer.example", Scopes: []string{"read", "write"}, ExpiresAt: base.Add(time.Hour)}
	reducedClaims := &auth.Claims{Subject: "user-1", Issuer: "https://issuer.example", Scopes: []string{"read"}, ExpiresAt: base.Add(2 * time.Hour)}
	pair := service.CredentialPair{
		Hashes: tokenHash("oauth-one", "oauth-two", "static-a", "static-a2", "static-b", "static-noid"),
		CredentialIDs: map[[32]byte]string{
			hashOfToken("static-a"):  "cred-a",
			hashOfToken("static-a2"): "cred-a",
			hashOfToken("static-b"):  "cred-b",
		},
	}
	claimsByToken := map[string]*auth.Claims{"oauth-one": oauthClaims, "oauth-two": reducedClaims}
	inbound, handler := newPrincipalTestHandler(t, &now, "issued-1", claimsByToken, pair)

	// Ordinary issued OAuth session: record keyed by the issued id only.
	if rec := principalTestRequest(handler, "oauth-one", "", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("oauth bind status=%d", rec.Code)
	}
	p, ok := inbound.Resolve(contextBackground(), "issued-1")
	if !ok || p == nil || p.Kind != auth.PrincipalOAuth || p.Subject != "user-1" || len(p.Scopes) != 2 {
		t.Fatalf("identity-fallback Resolve = %+v ok=%v, want oauth user-1 with 2 scopes", p, ok)
	}
	// Renewal with reduced scopes: live record must win over creation ctx.
	now = base.Add(10 * time.Minute)
	if rec := principalTestRequest(handler, "oauth-two", "issued-1", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("oauth renewal status=%d", rec.Code)
	}
	p, ok = inbound.Resolve(contextBackground(), "issued-1")
	if !ok || len(p.Scopes) != 1 || p.Scopes[0] != "read" {
		t.Fatalf("post-renewal Resolve scopes=%v ok=%v, want [read]", p, ok)
	}
	// No ctx fallback when an explicit id has no record.
	ctxOAuth := auth.ContextWithClaims(contextBackground(), oauthClaims)
	if p, ok := inbound.Resolve(ctxOAuth, "missing-session"); ok || p != nil {
		t.Fatalf("Resolve(missing id) = %+v ok=%v, want none (no ctx fallback)", p, ok)
	}
	// Branch (0): empty id uses this request's ctx only.
	if p, ok := inbound.Resolve(ctxOAuth, ""); !ok || p.Subject != "user-1" {
		t.Fatalf("branch0 claims Resolve = %+v ok=%v", p, ok)
	}
	ctxStatic := auth.ContextWithPrincipal(contextBackground(), auth.StaticPrincipal("cred-a"))
	if p, ok := inbound.Resolve(ctxStatic, ""); !ok || p.Kind != auth.PrincipalStatic || p.CredentialID != "cred-a" {
		t.Fatalf("branch0 static Resolve = %+v ok=%v", p, ok)
	}
	if p, ok := inbound.Resolve(contextBackground(), ""); ok || p != nil {
		t.Fatalf("branch0 empty Resolve = %+v ok=%v, want none", p, ok)
	}
	// Binding defense: a ctx principal mismatched with the record lends nothing.
	otherClaims := &auth.Claims{Subject: "other-user", Issuer: "https://issuer.example"}
	ctxOther := auth.ContextWithClaims(contextBackground(), otherClaims)
	if p, ok := inbound.Resolve(ctxOther, "issued-1"); ok || p != nil {
		t.Fatalf("binding-mismatch Resolve = %+v ok=%v, want none", p, ok)
	}
	// Token-expiry bound: the renewal replaced tokenExpiry with base+2h, so
	// admission expires at/after that exp even inside the 8h deadline.
	now = base.Add(2*time.Hour + time.Minute)
	if outcome := inbound.SessionAdmission("issued-1"); outcome.Reason != auth.AdmissionExpired {
		t.Fatalf("SessionAdmission past token exp = %q, want expired", outcome.Reason)
	}
	now = base.Add(90 * time.Minute)
	if outcome := inbound.SessionAdmission("issued-1"); outcome.Reason != auth.AdmissionAdmitted {
		t.Fatalf("SessionAdmission before token exp = %q, want admitted", outcome.Reason)
	}
}

func contextBackground() context.Context { return context.Background() }

func TestInboundStaticBindingAndAdmission(t *testing.T) {
	base := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	now := base
	oauthClaims := &auth.Claims{Subject: "user-1", Issuer: "https://issuer.example", Scopes: []string{"read"}}
	pair := service.CredentialPair{
		Hashes: tokenHash("oauth-one", "static-a", "static-a2", "static-b", "static-noid"),
		CredentialIDs: map[[32]byte]string{
			hashOfToken("static-a"):  "cred-a",
			hashOfToken("static-a2"): "cred-a",
			hashOfToken("static-b"):  "cred-b",
		},
	}
	inbound, handler := newPrincipalTestHandler(t, &now, "static-sess", map[string]*auth.Claims{"oauth-one": oauthClaims}, pair)

	if rec := principalTestRequest(handler, "static-a", "", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("static bind status=%d", rec.Code)
	}
	outcome := inbound.SessionAdmission("static-sess")
	if outcome.Reason != auth.AdmissionAdmitted || outcome.CredentialID != "cred-a" || outcome.Claims != nil {
		t.Fatalf("static SessionAdmission = %+v, want admitted cred-a without claims", outcome)
	}
	p, ok := inbound.Resolve(contextBackground(), "static-sess")
	if !ok || p.Kind != auth.PrincipalStatic || p.CredentialID != "cred-a" {
		t.Fatalf("static Resolve = %+v ok=%v, want cred-a", p, ok)
	}
	// Tokenless visit reaches downstream and preserves the stored id (CR24).
	if rec := principalTestRequest(handler, "", "static-sess", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("tokenless static status=%d", rec.Code)
	}
	if outcome := inbound.SessionAdmission("static-sess"); outcome.CredentialID != "cred-a" {
		t.Fatalf("tokenless visit dropped credential id: %+v", outcome)
	}
	// Same-credential rotated value rebinds.
	if rec := principalTestRequest(handler, "static-a2", "static-sess", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("same-credential rebind status=%d, want 200", rec.Code)
	}
	// Cross-credential static bearer: 401 identityConflict, record unchanged.
	if rec := principalTestRequest(handler, "static-b", "static-sess", principalNotifyBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("cross-credential status=%d, want 401", rec.Code)
	}
	// Guard-dropped presented bearer (accepted hash, no credential id): 401, record unchanged.
	if rec := principalTestRequest(handler, "static-noid", "static-sess", principalNotifyBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("guard-dropped bearer status=%d, want 401", rec.Code)
	}
	// OAuth bearer on a static-bound record: 401, record unchanged.
	if rec := principalTestRequest(handler, "oauth-one", "static-sess", principalNotifyBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("oauth-on-static status=%d, want 401", rec.Code)
	}
	if p, ok := inbound.Resolve(contextBackground(), "static-sess"); !ok || p.CredentialID != "cred-a" {
		t.Fatalf("record changed after conflicts: %+v ok=%v, want cred-a", p, ok)
	}
	// Static bearer on an OAuth-bound record: 401, record unchanged.
	_, handler2 := newPrincipalTestHandler(t, &now, "oauth-sess", map[string]*auth.Claims{"oauth-one": oauthClaims}, pair)
	if rec := principalTestRequest(handler2, "oauth-one", "", principalNotifyBody); rec.Code != http.StatusOK {
		t.Fatalf("oauth bind status=%d", rec.Code)
	}
	if rec := principalTestRequest(handler2, "static-a", "oauth-sess", principalNotifyBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("static-on-oauth status=%d, want 401", rec.Code)
	}
	// Bind-relative 8h deadline for the static session.
	now = base.Add(8*time.Hour + time.Second)
	if outcome := inbound.SessionAdmission("static-sess"); outcome.Reason != auth.AdmissionExpired {
		t.Fatalf("static past deadline = %q, want expired", outcome.Reason)
	}
}

func TestInboundReverseIndexRehydration(t *testing.T) {
	base := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	now := base
	pair := service.CredentialPair{
		Hashes:        tokenHash("static-a"),
		CredentialIDs: map[[32]byte]string{hashOfToken("static-a"): "cred-a"},
	}
	inbound, handler := newPrincipalTestHandler(t, &now, "sdk-issued-9", nil, pair)
	// Unknown client session id + initialize: rehydration bind, downstream
	// issues sdk-issued-9 which lands in sdkSessions/sdkToClient.
	if rec := principalTestRequest(handler, "static-a", "client-9", principalInitBody); rec.Code != http.StatusOK {
		t.Fatalf("rehydration initialize status=%d", rec.Code)
	}
	p, ok := inbound.Resolve(contextBackground(), "sdk-issued-9")
	if !ok || p.CredentialID != "cred-a" {
		t.Fatalf("reverse Resolve(sdk-issued-9) = %+v ok=%v, want cred-a", p, ok)
	}
}

// TestInboundRequestDurationHistogram pins the producer side of R1: the
// measured interval spans the inbound-handler lifetime, a fast rejection and
// a slow upstream call land in different buckets, and a timeout-shaped
// failure is observed exactly once as outcome=failure.
func TestInboundRequestDurationHistogram(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	handler := service.NewInboundHandler(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			time.Sleep(120 * time.Millisecond)
			w.WriteHeader(http.StatusNoContent)
		}),
		tokenHash("client-token"),
		service.InboundOptions{Metrics: metrics},
	)
	scrape := func() string {
		rec := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		return rec.Body.String()
	}

	// Slow successful tools_call: lands above the 0.05 bucket, below 1.
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"method":"tools/call"}`))
	req.Header.Set("Authorization", "Bearer client-token")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	exp := scrape()
	if !strings.Contains(exp, `bridge_request_duration_seconds_bucket{operation="tools_call",outcome="success",server="_bridge",le="1"} 1`) {
		t.Fatalf("slow tools_call observation missing from the le=1 bucket:\n%s", exp)
	}
	if !strings.Contains(exp, `bridge_request_duration_seconds_bucket{operation="tools_call",outcome="success",server="_bridge",le="0.05"} 0`) {
		t.Fatalf("120ms handler wrongly counted in the 0.05 bucket:\n%s", exp)
	}

	// Fast auth rejection: distinct fast bucket, failure outcome.
	fast := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"method":"tools/call"}`))
	handler.ServeHTTP(httptest.NewRecorder(), fast)
	exp = scrape()
	if !strings.Contains(exp, `bridge_request_duration_seconds_bucket{operation="request",outcome="failure",server="_bridge",le="0.005"} 1`) {
		t.Fatalf("fast rejection missing from the 0.005 bucket:\n%s", exp)
	}
}

// TestInboundRequestDurationObservedExactlyOnceOnTimeout pins that a
// timeout-shaped downstream failure produces exactly one failure observation
// through the idempotent finish.
func TestInboundRequestDurationObservedExactlyOnceOnTimeout(t *testing.T) {
	metrics := observe.NewMetrics(nil)
	handler := service.NewInboundHandler(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusGatewayTimeout)
		}),
		tokenHash("client-token"),
		service.InboundOptions{Metrics: metrics},
	)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"method":"tools/call"}`))
	req.Header.Set("Authorization", "Bearer client-token")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	exp := func() string {
		rec := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		return rec.Body.String()
	}()
	if !strings.Contains(exp, `bridge_request_duration_seconds_count{operation="tools_call",outcome="failure",server="_bridge"} 1`) {
		t.Fatalf("timeout failure not observed exactly once:\n%s", exp)
	}
}

// TestInboundFailureStagesRecordBridgeErrors pins the R4 stage producers at
// the inbound session seams: session-capacity refusals record
// admission/admission_failed and session fingerprint mismatches record
// session/none, each exactly once under the aggregate label.
func TestInboundFailureStagesRecordBridgeErrors(t *testing.T) {
	t.Run("session_capacity_admission", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		handler := service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"),
			service.InboundOptions{MaxSessions: 1, Metrics: metrics},
		)
		server := newInboundHTTPServer(t, handler)
		sessionID := initializeInboundTestSession(t, server, "client-token")
		admission := []string{`server="_bridge"`, `stage="admission"`, `reason="admission_failed"`}
		before := inboundErrorCount(t, metrics, admission...)
		atCapacity := requestInboundTest(t, server, http.MethodPost, "client-token", "another-session", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if atCapacity.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("at-capacity status=%d, want 503", atCapacity.StatusCode)
		}
		if got := inboundErrorCount(t, metrics, admission...) - before; got != 1 {
			t.Fatalf("session-capacity refusal recorded %v admission series, want exactly 1", got)
		}
		_ = sessionID
	})

	t.Run("fingerprint_mismatch_session_stage", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		first := newInboundHTTPServer(t, service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), tokenHash("token-one", "token-two"),
		))
		sessionID := initializeInboundTestSession(t, first, "token-one")

		sink := &bytes.Buffer{}
		diag := observe.NewHTTPDiagnostics(observe.NewLogger(sink, sink), observe.HTTPDiagnosticsOptions{
			NewID: func() string { return "0123456789abcdef0123456789abcdef" },
		})
		next := service.NewStreamableHandler(service.NewMCPServer())
		inbound := service.NewInboundHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
		}), tokenHash("token-one", "token-two"), service.InboundOptions{Diagnostics: diag, Metrics: metrics})
		restarted := newInboundHTTPServer(t, diag.Wrap(inbound))

		firstBearer := requestInboundTest(t, restarted, http.MethodPost, "token-one", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		requireMCPResult(t, firstBearer, "1")
		sessionStage := []string{`server="_bridge"`, `stage="session"`}
		before := inboundErrorCount(t, metrics, sessionStage...)
		secondBearer := requestInboundTest(t, restarted, http.MethodPost, "token-two", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if secondBearer.StatusCode != http.StatusNotFound {
			t.Fatalf("mismatched bearer status=%d, want 404", secondBearer.StatusCode)
		}
		if got := inboundErrorCount(t, metrics, sessionStage...) - before; got != 1 {
			t.Fatalf("fingerprint mismatch recorded %v session series, want exactly 1", got)
		}
	})
}

// inboundErrorCount sums bridge_errors_total series whose labels contain all
// the given substrings.
func inboundErrorCount(t *testing.T, metrics *observe.Metrics, labels ...string) float64 {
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

// counterFamilySum sums counter series of the given exposition family whose
// line contains all the given label substrings.
func counterFamilySum(t *testing.T, metrics *observe.Metrics, prefix string, labels ...string) float64 {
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

// authRejectionSum sums bridge_auth_rejections_total series for one reason.
func authRejectionSum(t *testing.T, metrics *observe.Metrics, reason string) float64 {
	t.Helper()
	return counterFamilySum(t, metrics, "bridge_auth_rejections_total", `reason="`+reason+`"`)
}

// sessionEventSum sums bridge_session_events_total series for one event.
func sessionEventSum(t *testing.T, metrics *observe.Metrics, event string) float64 {
	t.Helper()
	return counterFamilySum(t, metrics, "bridge_session_events_total", `event="`+event+`"`)
}

// inboundTestServer builds a streamable MCP inbound edge with metrics wired.
func inboundTestServer(t *testing.T, metrics *observe.Metrics, options ...service.InboundOptions) *httptest.Server {
	t.Helper()
	opts := service.InboundOptions{Metrics: metrics}
	for _, extra := range options {
		if extra.MaxSessions != 0 {
			opts.MaxSessions = extra.MaxSessions
		}
		if extra.Mode != "" {
			opts.Mode = extra.Mode
		}
		if extra.SessionIdle != 0 {
			opts.SessionIdle = extra.SessionIdle
		}
		if extra.Now != nil {
			opts.Now = extra.Now
		}
		opts.AllowedHosts = append(opts.AllowedHosts, extra.AllowedHosts...)
		opts.AllowedOrigins = append(opts.AllowedOrigins, extra.AllowedOrigins...)
	}
	return newInboundHTTPServer(t, service.NewInboundHandler(
		service.NewStreamableHandler(service.NewMCPServer()), tokenHash("client-token"), opts))
}

// TestInboundAuthRejectionCounters pins the R5/AD3 producers at the inbound
// HTTP-level gates: host/origin rejections record host_origin_rejected,
// static-credential and missing-credential rejections record their distinct
// reasons, and fingerprint mismatches record unknown_session, each exactly
// once, without changing rejection behavior.
func TestInboundAuthRejectionCounters(t *testing.T) {
	t.Run("host_gate", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{AllowedHosts: []string{"allowed.example"}})
		rejected := requestInboundTest(t, server, http.MethodPost, "client-token", "", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if rejected.StatusCode != http.StatusForbidden {
			t.Fatalf("host gate status=%d, want 403", rejected.StatusCode)
		}
		if got := authRejectionSum(t, metrics, "host_origin_rejected"); got != 1 {
			t.Fatalf("host gate recorded %v host_origin_rejected series, want exactly 1", got)
		}
	})

	t.Run("origin_gate", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{AllowedOrigins: []string{"https://allowed.example"}})
		request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		if err != nil {
			t.Fatalf("build MCP request: %v", err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Authorization", "Bearer client-token")
		request.Header.Set("Origin", "https://forbidden.example")
		response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
		if err != nil {
			t.Fatalf("send MCP request: %v", err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("origin gate status=%d, want 403", response.StatusCode)
		}
		if got := authRejectionSum(t, metrics, "host_origin_rejected"); got != 1 {
			t.Fatalf("origin gate recorded %v host_origin_rejected series, want exactly 1", got)
		}
	})

	t.Run("static_credential_rejected", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics)
		rejected := requestInboundTest(t, server, http.MethodPost, "wrong-token", "", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if rejected.StatusCode != http.StatusUnauthorized {
			t.Fatalf("wrong credential status=%d, want 401", rejected.StatusCode)
		}
		if got := authRejectionSum(t, metrics, "jwt_invalid"); got != 1 {
			t.Fatalf("static_invalid rejection recorded %v jwt_invalid series, want exactly 1", got)
		}
	})

	t.Run("missing_credential_subcase", func(t *testing.T) {
		// Reachable live path: a tokenless request whose supplied session was
		// reaped at the sweep inside the session switch. The record was
		// created by an earlier static bearer (credential id bound), so the
		// tokenless leg still authenticated at the gate before the sweep.
		clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		metrics := observe.NewMetrics(nil)
		pair := service.CredentialPair{
			Hashes:        tokenHash("client-token"),
			CredentialIDs: map[[32]byte]string{hashOfToken("client-token"): "cred-a"},
		}
		server := newInboundHTTPServer(t, service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), pair.Hashes,
			service.InboundOptions{Metrics: metrics, Credentials: func() service.CredentialPair { return pair }, SessionIdle: time.Minute, Now: func() time.Time { return clock }}))
		sessionID := initializeInboundTestSession(t, server, "client-token")
		clock = clock.Add(time.Minute + time.Second)
		rejected := requestInboundTest(t, server, http.MethodPost, "", sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		if rejected.StatusCode != http.StatusUnauthorized {
			t.Fatalf("tokenless reaped session status=%d, want 401", rejected.StatusCode)
		}
		if got := authRejectionSum(t, metrics, "missing_token"); got != 1 {
			t.Fatalf("missing-credential subcase recorded %v missing_token series, want exactly 1", got)
		}
	})

	t.Run("fingerprint_mismatch", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := newInboundHTTPServer(t, service.NewInboundHandler(
			service.NewStreamableHandler(service.NewMCPServer()), tokenHash("token-one", "token-two"),
			service.InboundOptions{Metrics: metrics}))
		sessionID := initializeInboundTestSession(t, server, "token-one")
		mismatched := requestInboundTest(t, server, http.MethodPost, "token-two", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if mismatched.StatusCode != http.StatusNotFound {
			t.Fatalf("mismatched bearer status=%d, want 404", mismatched.StatusCode)
		}
		if got := authRejectionSum(t, metrics, "unknown_session"); got != 1 {
			t.Fatalf("fingerprint mismatch recorded %v unknown_session series, want exactly 1", got)
		}
	})
}

// TestInboundSessionEventCounters pins the R5/AD12 session-event producers:
// server-issued new sessions record created, supplied unknown-session
// rehydration records rehydrated (never swapped, each exactly once), idle
// expiry records expired, and BOTH capacity-refusal branches record rejected
// exactly once while evicted stays zero (no eviction exists).
func TestInboundSessionEventCounters(t *testing.T) {
	t.Run("created_once", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics)
		sessionID := initializeInboundTestSession(t, server, "client-token")
		if sessionID == "" {
			t.Fatal("no session issued")
		}
		if got := sessionEventSum(t, metrics, "created"); got != 1 {
			t.Fatalf("server-issued session recorded %v created events, want exactly 1", got)
		}
		if got := sessionEventSum(t, metrics, "rehydrated"); got != 0 {
			t.Fatalf("server-issued session wrongly recorded rehydrated (%v)", got)
		}
	})

	t.Run("rehydrated_once", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		first := inboundTestServer(t, metrics)
		sessionID := initializeInboundTestSession(t, first, "client-token")

		restartedMetrics := observe.NewMetrics(nil)
		restarted := inboundTestServer(t, restartedMetrics)
		response := requestInboundTest(t, restarted, http.MethodPost, "client-token", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		requireMCPResult(t, response, "1")
		if got := sessionEventSum(t, restartedMetrics, "rehydrated"); got != 1 {
			t.Fatalf("supplied unknown session recorded %v rehydrated events, want exactly 1", got)
		}
		if got := sessionEventSum(t, restartedMetrics, "created"); got != 0 {
			t.Fatalf("rehydration wrongly recorded created events (%v)", got)
		}
	})

	t.Run("capacity_rejected_both_branches_never_evicted", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{MaxSessions: 1})
		sessionID := initializeInboundTestSession(t, server, "client-token")
		_ = sessionID

		// Supplied-session capacity branch.
		supplied := requestInboundTest(t, server, http.MethodPost, "client-token", "another-session", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if supplied.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("supplied-session at capacity status=%d, want 503", supplied.StatusCode)
		}
		// No-supplied-session capacity branch.
		nosupplied := requestInboundTest(t, server, http.MethodPost, "client-token", "", `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"inbound-test","version":"1"}}}`)
		if nosupplied.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("no-supplied-session at capacity status=%d, want 503", nosupplied.StatusCode)
		}
		if got := sessionEventSum(t, metrics, "rejected"); got != 2 {
			t.Fatalf("capacity refusals recorded %v rejected events, want exactly 2 (one per branch)", got)
		}
		if got := sessionEventSum(t, metrics, "evicted"); got != 0 {
			t.Fatalf("capacity refusals wrongly recorded evicted events (%v)", got)
		}
	})

	t.Run("idle_expiry", func(t *testing.T) {
		clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{
			SessionIdle: time.Minute, Now: func() time.Time { return clock },
		})
		sessionID := initializeInboundTestSession(t, server, "client-token")
		clock = clock.Add(time.Minute + time.Second)
		response := requestInboundTest(t, server, http.MethodPost, "client-token", sessionID, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		requireMCPResult(t, response, "1")
		if got := sessionEventSum(t, metrics, "expired"); got != 1 {
			t.Fatalf("idle expiry recorded %v expired events, want exactly 1", got)
		}
		if got := sessionEventSum(t, metrics, "created"); got != 1 {
			t.Fatalf("idle expiry sweep wrongly recorded extra created events (%v)", got)
		}
	})
}

// TestInboundActiveSessionsGaugeByMode pins R6/AC27: the gauge is set from the
// authoritative store count under the handler's stored explicit mode on
// create, idle expiry, and DELETE; there is no eviction decrement (consistent
// with AC23).
func TestInboundActiveSessionsGaugeByMode(t *testing.T) {
	t.Run("default_stateful_create_delete", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics)
		sessionID := initializeInboundTestSession(t, server, "client-token")
		if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateful"`); got != 1 {
			t.Fatalf("active sessions after create = %v, want 1", got)
		}
		response := requestInboundTest(t, server, http.MethodDelete, "client-token", sessionID, "")
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE status=%d", response.StatusCode)
		}
		if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateful"`); got != 0 {
			t.Fatalf("active sessions after DELETE = %v, want 0", got)
		}
	})

	t.Run("idle_expiry", func(t *testing.T) {
		clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{
			SessionIdle: time.Minute, Now: func() time.Time { return clock },
		})
		sessionID := initializeInboundTestSession(t, server, "client-token")
		if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateful"`); got != 1 {
			t.Fatalf("active sessions after create = %v, want 1", got)
		}
		clock = clock.Add(time.Minute + time.Second)
		// A supplied-session DELETE sweeps the expired record before the
		// (then-unknown) DELETE, so the expiry decrement is observable
		// without a replacement session being created.
		response := requestInboundTest(t, server, http.MethodDelete, "client-token", sessionID, "")
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("post-expiry DELETE status=%d", response.StatusCode)
		}
		if got := sessionEventSum(t, metrics, "expired"); got != 1 {
			t.Fatalf("expiry recorded %v expired events, want exactly 1", got)
		}
		if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateful"`); got != 0 {
			t.Fatalf("active sessions after expiry = %v, want 0", got)
		}
	})

	t.Run("explicit_stateless_mode", func(t *testing.T) {
		metrics := observe.NewMetrics(nil)
		server := inboundTestServer(t, metrics, service.InboundOptions{Mode: observe.SessionModeStateless})
		// A DELETE of a supplied unknown session mutates the store and
		// publishes the stateless-mode series at value 0.
		response := requestInboundTest(t, server, http.MethodDelete, "client-token", "unknown-session", "")
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("unknown-session DELETE status=%d", response.StatusCode)
		}
		if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateless"`); got != 0 {
			t.Fatalf("stateless gauge = %v, want 0", got)
		}
		if counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateful"`) != 0 {
			t.Fatal("stateless handler published a stateful-mode series")
		}
		// A created session is counted under the stored stateless mode.
		if sessionID := initializeInboundTestSession(t, server, "client-token"); sessionID != "" {
			if got := counterFamilySum(t, metrics, "bridge_active_sessions", `mode="stateless"`); got != 1 {
				t.Fatalf("stateless active sessions after create = %v, want 1", got)
			}
		}
	})
}
