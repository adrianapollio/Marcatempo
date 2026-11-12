package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"marcatempo/internal/identitylink"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

const testAppUserUUID = "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fd"
const testERPLinkUUID = "69bb5f8f-7ae0-4f69-8d43-edab028b4a1b"

type testAuthorizationCode struct {
	Nonce     string
	Challenge string
}

type testOIDCProvider struct {
	server          *httptest.Server
	signer          jose.Signer
	publicKey       jose.JSONWebKey
	mu              sync.Mutex
	codes           map[string]testAuthorizationCode
	claims          map[string]any
	canonicalStatus int
	principal       canonicalPrincipal
	tokenRequests   int
	badSigner       jose.Signer
}

func newTestOIDCProvider(t *testing.T) *testOIDCProvider {
	t.Helper()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: privateKey},
		(&jose.SignerOptions{}).WithHeader("kid", "synthetic-key"))
	if err != nil {
		t.Fatal(err)
	}
	p := &testOIDCProvider{
		signer: signer, publicKey: jose.JSONWebKey{Key: &privateKey.PublicKey, KeyID: "synthetic-key", Algorithm: "RS256", Use: "sig"},
		codes: make(map[string]testAuthorizationCode), claims: make(map[string]any),
		canonicalStatus: 200,
		principal: canonicalPrincipal{AppUserUUID: testAppUserUUID, ExternalSubject: "synthetic-subject",
			CanonicalStatus: "ACTIVE", PrincipalType: "HUMAN", RoleSnapshotValidUntil: time.Now().Add(time.Hour)},
	}
	p.server = httptest.NewTLSServer(http.HandlerFunc(p.serveHTTP))
	t.Cleanup(p.server.Close)
	return p
}

func (p *testOIDCProvider) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	token, err := p.signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	result, err := token.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (p *testOIDCProvider) serveHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.server.URL, "authorization_endpoint": p.server.URL + "/authorize",
			"token_endpoint": p.server.URL + "/token", "jwks_uri": p.server.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	case "/keys":
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{p.publicKey}})
	case "/token":
		p.tokenRequests++
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(400)
			return
		}
		clientID, secret, ok := r.BasicAuth()
		if !ok || clientID != "marcatempo-napoli-web" || secret != "isolated-test-secret" {
			w.WriteHeader(401)
			return
		}
		code := r.PostForm.Get("code")
		attempt, ok := p.codes[code]
		delete(p.codes, code)
		if !ok || r.PostForm.Get("grant_type") != "authorization_code" ||
			r.PostForm.Get("redirect_uri") != "https://192.168.1.254/auth/oidc/callback" ||
			oauth2.S256ChallengeFromVerifier(r.PostForm.Get("code_verifier")) != attempt.Challenge {
			w.WriteHeader(400)
			return
		}
		claims := map[string]any{
			"iss": p.server.URL, "aud": []string{"marcatempo-napoli-web"}, "sub": "synthetic-subject",
			"exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Add(-30 * time.Second).Unix(),
			"nonce": attempt.Nonce, "sid": "synthetic-sid", "azp": "marcatempo-napoli-web",
		}
		for key, value := range p.claims {
			claims[key] = value
		}
		payload, _ := json.Marshal(claims)
		signer := p.signer
		if p.badSigner != nil {
			signer = p.badSigner
		}
		token, err := signer.Sign(payload)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		signed, err := token.CompactSerialize()
		if err != nil {
			w.WriteHeader(500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "synthetic-access-token", "token_type": "Bearer", "expires_in": 300, "id_token": signed,
		})
	case "/me/canonical-context":
		if r.Header.Get("Authorization") != "Bearer synthetic-access-token" {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(p.canonicalStatus)
		// ERP admin capabilities must never elevate Marcatempo privileges.
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
			"appUserUuid": p.principal.AppUserUUID, "externalSubject": p.principal.ExternalSubject,
			"canonicalStatus": p.principal.CanonicalStatus, "principalType": p.principal.PrincipalType,
			"roleSnapshotValidUntil": p.principal.RoleSnapshotValidUntil, "capabilities": []string{"ADMIN"},
		}})
	default:
		w.WriteHeader(404)
	}
}

func setupOIDCTest(t *testing.T) (*testOIDCProvider, identitylink.Decision) {
	t.Helper()
	provider := newTestOIDCProvider(t)
	db := openBadgeHistoryActiveTestDB(t)
	withActiveBadgeHistoryDB(t, db)
	_, err := db.Exec(`ALTER TABLE employees ADD COLUMN pin TEXT;
		UPDATE employees SET is_admin=0, pin='synthetic-pin';
		CREATE TABLE pending_validations (
			id INTEGER PRIMARY KEY AUTOINCREMENT, employee_id INTEGER, employee_name TEXT,
			timestamp TEXT, action TEXT, status_code INTEGER, latitude REAL, longitude REAL,
			status TEXT DEFAULT 'pending', created_at TEXT, reviewed_by INTEGER, reviewed_at TEXT
		);`)
	if err != nil {
		t.Fatal(err)
	}
	cfg := oidcConfig{Enabled: true, Scope: identitylink.Scope{Environment: "test", SourceID: "napoli-prod", Issuer: provider.server.URL},
		ClientID: "marcatempo-napoli-web", ClientSecret: "isolated-test-secret",
		RedirectURL: "https://192.168.1.254/auth/oidc/callback", IdentityURL: provider.server.URL + "/me/canonical-context"}
	if err = identitylink.Migrate(context.Background(), db, cfg.Scope); err != nil {
		t.Fatal(err)
	}
	decision := identitylink.Decision{ERPLinkUUID: testERPLinkUUID, PersonKey: "PERSON-A", AppUserUUID: testAppUserUUID,
		Version: 1, Status: "CONFIRMED", ConfirmedByAppUserUUID: "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fe",
		ConfirmedAt: time.Now().UTC().Truncate(time.Second), Reason: "Synthetic identity owner confirmation"}
	if _, err = identitylink.Apply(context.Background(), db, cfg.Scope,
		identitylink.Manifest{Scope: cfg.Scope, Decisions: []identitylink.Decision{decision}}); err != nil {
		t.Fatal(err)
	}
	previousAuth, previousSessions := oidcAuth, authSessions
	client := provider.server.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = 2 * time.Second
	oidcAuth = newOIDCLogin(cfg, client)
	authSessions = &sessionStore{sessions: make(map[string]sessionData)}
	t.Cleanup(func() { oidcAuth, authSessions = previousAuth, previousSessions })
	return provider, decision
}

func beginTestLogin(t *testing.T, provider *testOIDCProvider) (*http.Request, *http.Cookie) {
	t.Helper()
	w := httptest.NewRecorder()
	handleOIDCLogin(w, httptest.NewRequest("GET", "https://192.168.1.254/auth/oidc/login", nil))
	if w.Code != 303 {
		t.Fatalf("start login status=%d", w.Code)
	}
	target, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	query := target.Query()
	if query.Get("code_challenge_method") != "S256" || query.Get("nonce") == "" || query.Get("client_id") != oidcAuth.config.ClientID {
		t.Fatal("missing PKCE, nonce or client binding")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly ||
		cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("unsafe transaction cookie")
	}
	code := uuid.NewString()
	provider.mu.Lock()
	provider.codes[code] = testAuthorizationCode{Nonce: query.Get("nonce"), Challenge: query.Get("code_challenge")}
	provider.mu.Unlock()
	callback := httptest.NewRequest("GET", "https://192.168.1.254/auth/oidc/callback?"+
		url.Values{"state": {query.Get("state")}, "code": {code}}.Encode(), nil)
	callback.AddCookie(cookies[0])
	return callback, cookies[0]
}

func completeTestLogin(t *testing.T, provider *testOIDCProvider) (*http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	request, _ := beginTestLogin(t, provider)
	response := httptest.NewRecorder()
	handleOIDCCallback(response, request)
	var cookie *http.Cookie
	for _, item := range response.Result().Cookies() {
		if item.Name == oidcAuth.sessionCookieName() && item.MaxAge > 0 {
			cookie = item
		}
	}
	return cookie, response
}

func sessionRequest(cookie *http.Cookie) *http.Request {
	r := httptest.NewRequest("GET", "https://192.168.1.254/api/auth/session", nil)
	r.AddCookie(cookie)
	return r
}

func TestOIDCLoginPreservesEmployeeAndDoesNotImportERPRoles(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	cookie, response := completeTestLogin(t, provider)
	if cookie == nil || response.Header().Get("Location") != "/" || !cookie.Secure || !cookie.HttpOnly || cookie.Domain != "" {
		t.Fatal("SSO session was not created securely")
	}
	session, ok := getRequestSession(sessionRequest(cookie))
	if !ok || session.EmployeeID != 20 || session.Role != sessionRoleEmployee ||
		session.OIDC.Link.PersonKey != "PERSON-A" || session.OIDC.Link.AppUserUUID != testAppUserUUID ||
		time.Until(session.ExpiresAt) > 5*time.Minute {
		t.Fatal("wrong local identity, privileges or lifetime")
	}
	DB.Exec("UPDATE employees SET is_admin=1 WHERE id=20")
	session, ok = getRequestSession(sessionRequest(cookie))
	if !ok || session.Role != sessionRoleAdmin {
		t.Fatal("explicit local privilege not honored")
	}
	w := httptest.NewRecorder()
	handleSessionInfo(w, sessionRequest(cookie))
	if strings.Contains(w.Body.String(), "synthetic-access-token") || strings.Contains(w.Body.String(), "isolated-test-secret") {
		t.Fatal("credentials exposed in session response")
	}
}

func TestOIDCRejectsInvalidTokens(t *testing.T) {
	for _, test := range []struct {
		name  string
		claim string
		value any
	}{
		{"nonce", "nonce", "wrong"}, {"audience", "aud", []string{"marcatempo-ferrara-web"}},
		{"issuer", "iss", "https://other.example.test"}, {"expiry", "exp", time.Now().Add(-time.Hour).Unix()},
		{"authorized party", "azp", "other-client"}, {"future issued at", "iat", time.Now().Add(time.Hour).Unix()},
		{"not before", "nbf", time.Now().Add(time.Hour).Unix()}, {"access token hash", "at_hash", "wrong"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider, _ := setupOIDCTest(t)
			provider.mu.Lock()
			provider.claims[test.claim] = test.value
			provider.mu.Unlock()
			cookie, response := completeTestLogin(t, provider)
			if cookie != nil || response.Header().Get("Location") != "/?sso_error=invalid_login" {
				t.Fatalf("invalid token accepted, redirect=%s", response.Header().Get("Location"))
			}
		})
	}
	t.Run("signature", func(t *testing.T) {
		provider, _ := setupOIDCTest(t)
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
			(&jose.SignerOptions{}).WithHeader("kid", "synthetic-key"))
		if err != nil {
			t.Fatal(err)
		}
		provider.mu.Lock()
		provider.badSigner = signer
		provider.mu.Unlock()
		cookie, response := completeTestLogin(t, provider)
		if cookie != nil || response.Header().Get("Location") != "/?sso_error=invalid_login" {
			t.Fatal("forged signature accepted")
		}
	})
}

func TestOIDCStateCookieExpiryAndReplay(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	request, cookie := beginTestLogin(t, provider)
	bad := request.Clone(context.Background())
	bad.Header.Del("Cookie")
	bad.AddCookie(&http.Cookie{Name: cookie.Name, Value: strings.Repeat("a", 64)})
	w := httptest.NewRecorder()
	handleOIDCCallback(w, bad)
	provider.mu.Lock()
	count := provider.tokenRequests
	provider.mu.Unlock()
	if count != 0 || w.Header().Get("Location") != "/?sso_error=invalid_login" {
		t.Fatal("bad state reached token endpoint")
	}
	w = httptest.NewRecorder()
	handleOIDCCallback(w, request)
	if w.Header().Get("Location") != "/" {
		t.Fatal("valid callback failed")
	}
	w = httptest.NewRecorder()
	handleOIDCCallback(w, request)
	if w.Header().Get("Location") != "/?sso_error=invalid_login" {
		t.Fatal("callback replay accepted")
	}
	request, _ = beginTestLogin(t, provider)
	state := request.URL.Query().Get("state")
	oidcAuth.attemptMu.Lock()
	item := oidcAuth.attempts[state]
	item.ExpiresAt = time.Now().Add(-time.Second)
	oidcAuth.attempts[state] = item
	oidcAuth.attemptMu.Unlock()
	w = httptest.NewRecorder()
	handleOIDCCallback(w, request)
	if w.Header().Get("Location") != "/?sso_error=invalid_login" {
		t.Fatal("expired login transaction accepted")
	}
}

func TestOIDCRequiresVerifiedCanonicalAndLocalIdentity(t *testing.T) {
	for _, kind := range []string{"canonical missing", "different subject", "service principal", "inactive", "snapshot expired", "unmapped", "wrong source", "dependency unavailable"} {
		t.Run(kind, func(t *testing.T) {
			provider, _ := setupOIDCTest(t)
			provider.mu.Lock()
			switch kind {
			case "canonical missing":
				provider.principal.AppUserUUID = ""
			case "different subject":
				provider.principal.ExternalSubject = "other-subject"
			case "service principal":
				provider.principal.PrincipalType = "SERVICE"
			case "inactive":
				provider.principal.CanonicalStatus = "INACTIVE"
			case "snapshot expired":
				provider.principal.RoleSnapshotValidUntil = time.Now().Add(-time.Second)
			case "unmapped":
				provider.principal.AppUserUUID = "5c73e73b-a6fa-42ce-8b72-b01f2bd0e7fe"
			case "wrong source":
				oidcAuth.config.Scope.SourceID = "ferrara-prod"
			case "dependency unavailable":
				provider.canonicalStatus = 503
			}
			provider.mu.Unlock()
			cookie, response := completeTestLogin(t, provider)
			if cookie != nil || !strings.HasPrefix(response.Header().Get("Location"), "/?sso_error=identity_") {
				t.Fatal("unverified identity accepted")
			}
		})
	}
}

func TestOIDCRevocationAndBadgeChangeKeepPersonIdentity(t *testing.T) {
	provider, decision := setupOIDCTest(t)
	cookie, _ := completeTestLogin(t, provider)
	if cookie == nil {
		t.Fatal("missing session")
	}
	now := time.Now().Unix()
	_, err := DB.Exec(`UPDATE person_badge_history SET valid_to_utc=? WHERE person_id=1 AND anviz_employee_id=20;
		INSERT INTO employees(id,name,is_admin,pin) VALUES (30,'Persona A',0,'synthetic-pin');
		INSERT INTO person_badge_history(id,person_id,anviz_employee_id,valid_from_utc,valid_to_utc,voided_at_utc)
			VALUES (9,1,30,?,NULL,NULL);`, now-1, now-1)
	if err != nil {
		t.Fatal(err)
	}
	session, ok := getRequestSession(sessionRequest(cookie))
	if !ok || session.EmployeeID != 30 || session.OIDC.Link.PersonKey != "PERSON-A" {
		t.Fatal("session lost the person after a badge change")
	}
	decision.Status, decision.Version, decision.Reason = "REVOKED", 2, "Synthetic revocation"
	if _, err = identitylink.Apply(context.Background(), DB, oidcAuth.config.Scope,
		identitylink.Manifest{Scope: oidcAuth.config.Scope, Decisions: []identitylink.Decision{decision}}); err != nil {
		t.Fatal(err)
	}
	request := sessionRequest(cookie)
	request.Header.Set("X-Employee-ID", "30")
	request.Header.Set("X-Employee-PIN", "synthetic-pin")
	if _, ok = authenticatedEmployeeID(request); ok {
		t.Fatal("revoked SSO fell back to PIN headers")
	}
	var records int
	DB.QueryRow("SELECT COUNT(*) FROM records").Scan(&records)
	if records != 4 {
		t.Fatal("attendance changed")
	}
}

func TestOIDCClockCannotImpersonateAnotherEmployeeAndChecksOrigin(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	cookie, _ := completeTestLogin(t, provider)
	if cookie == nil {
		t.Fatal("missing session")
	}
	for _, test := range []struct {
		body   string
		origin string
		status int
	}{
		{`{"employeeId":10,"pin":"synthetic-pin","action":"in"}`, "https://192.168.1.254", 403},
		{`{"employeeId":20,"action":"in"}`, "https://other.example.test", 403},
		{`{"employeeId":20,"action":"in"}`, "https://192.168.1.254", 201},
	} {
		request := httptest.NewRequest("POST", "https://192.168.1.254/api/clock", strings.NewReader(test.body))
		request.AddCookie(cookie)
		request.Header.Set("Origin", test.origin)
		request.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		oidcOriginGuard(http.HandlerFunc(handleClock)).ServeHTTP(w, request)
		if w.Code != test.status {
			t.Fatalf("clock status=%d expected=%d body=%s", w.Code, test.status, w.Body.String())
		}
	}
	var count, employee int
	DB.QueryRow("SELECT COUNT(*), MAX(employee_id) FROM pending_validations").Scan(&count, &employee)
	if count != 1 || employee != 20 {
		t.Fatal("unapproved identity clock write")
	}
}

func TestOIDCBackchannelLogoutAndReplay(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	cookie, _ := completeTestLogin(t, provider)
	if cookie == nil {
		t.Fatal("missing session")
	}
	local, err := authSessions.create(sessionRoleEmployee, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	logout := map[string]any{
		"iss": provider.server.URL, "aud": []string{"marcatempo-napoli-web"}, "sid": "synthetic-sid",
		"iat": time.Now().Add(-2 * time.Second).Unix(), "exp": time.Now().Add(2 * time.Minute).Unix(),
		"jti": uuid.NewString(), "events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}},
	}
	token := provider.sign(t, logout)
	deliver := func(token string) int {
		request := httptest.NewRequest("POST", "https://192.168.1.254/auth/oidc/backchannel-logout",
			strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		handleOIDCBackchannelLogout(w, request)
		return w.Code
	}
	badLogout := make(map[string]any)
	for key, value := range logout {
		badLogout[key] = value
	}
	badLogout["aud"] = []string{"marcatempo-ferrara-web"}
	if deliver(provider.sign(t, badLogout)) != 401 {
		t.Fatal("another client could log out this instance")
	}
	if _, ok := getRequestSession(sessionRequest(cookie)); !ok {
		t.Fatal("invalid logout revoked session")
	}
	if deliver(token) != 200 {
		t.Fatal("valid logout rejected")
	}
	if _, ok := getRequestSession(sessionRequest(cookie)); ok {
		t.Fatal("logout did not revoke session")
	}
	if _, ok := authSessions.get(local.Token); !ok {
		t.Fatal("SSO logout revoked a local PIN session")
	}
	olderLogout := make(map[string]any)
	for key, value := range logout {
		olderLogout[key] = value
	}
	olderLogout["jti"] = uuid.NewString()
	olderLogout["iat"] = time.Now().Add(-5 * time.Second).Unix()
	if deliver(provider.sign(t, olderLogout)) != 200 {
		t.Fatal("out-of-order logout delivery rejected")
	}
	provider.mu.Lock()
	provider.claims["iat"] = time.Now().Add(-4 * time.Second).Unix()
	provider.mu.Unlock()
	staleCookie, _ := completeTestLogin(t, provider)
	if staleCookie != nil {
		t.Fatal("older logout delivery allowed an already-revoked token to create a session")
	}
	provider.mu.Lock()
	provider.claims["iat"] = time.Now().Add(-time.Second).Unix()
	provider.mu.Unlock()
	newCookie, _ := completeTestLogin(t, provider)
	if newCookie == nil {
		t.Fatal("fresh login rejected")
	}
	if deliver(token) != 200 {
		t.Fatal("duplicate logout delivery not idempotent")
	}
	if _, ok := getRequestSession(sessionRequest(newCookie)); !ok {
		t.Fatal("replayed logout revoked a fresh session")
	}
}

func TestOIDCDisabledKeepsLocalLoginAndDoesNotRequireProvider(t *testing.T) {
	setupOIDCTest(t)
	oidcAuth = nil
	t.Setenv("OIDC_ENABLED", "false")
	t.Setenv("OIDC_ISSUER_URL", "invalid-but-unused")
	if cfg, err := loadOIDCConfig(); err != nil || cfg.Enabled {
		t.Fatal("disabled OIDC requires configuration")
	}
	w := httptest.NewRecorder()
	handleOIDCLogin(w, httptest.NewRequest("GET", "/auth/oidc/login", nil))
	if w.Code != 404 {
		t.Fatal("disabled SSO still accessible")
	}
	w = httptest.NewRecorder()
	handleLogin(w, httptest.NewRequest("POST", "/api/login",
		strings.NewReader(`{"employeeId":20,"pin":"synthetic-pin"}`)))
	if w.Code != 200 {
		t.Fatal("local login no longer works")
	}
	var cookie *http.Cookie
	for _, item := range w.Result().Cookies() {
		if item.Name == sessionCookieName && item.MaxAge > 0 {
			cookie = item
		}
	}
	if cookie == nil {
		t.Fatal("missing local session")
	}
	request := httptest.NewRequest("GET", "/api/auth/session", nil)
	request.AddCookie(cookie)
	if session, ok := getRequestSession(request); !ok || session.EmployeeID != 20 || session.AuthMethod != "local" {
		t.Fatal("wrong local session")
	}
}

func TestOIDCConfigurationRejectsInsecureOrIncompleteActivation(t *testing.T) {
	t.Setenv("OIDC_ENABLED", "true")
	t.Setenv("OIDC_ENVIRONMENT", "test")
	t.Setenv("OIDC_SOURCE_ID", "napoli-prod")
	t.Setenv("OIDC_CLIENT_ID", "marcatempo-napoli-web")
	t.Setenv("OIDC_ISSUER_URL", "https://auth.example.test/realms/BRT")
	t.Setenv("OIDC_REDIRECT_URL", "https://192.168.1.254/auth/oidc/callback")
	t.Setenv("OIDC_ERP_CANONICAL_CONTEXT_URL", "https://identity.example.test/me/canonical-context")
	t.Setenv("OIDC_CLIENT_SECRET", "")
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("isolated-test-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OIDC_CLIENT_SECRET_FILE", secret)
	if _, err := loadOIDCConfig(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ key, value string }{
		{"OIDC_ISSUER_URL", "http://auth.example.test/realms/BRT"},
		{"OIDC_REDIRECT_URL", "https://192.168.1.254/*"},
		{"OIDC_CLIENT_SECRET_FILE", filepath.Join(t.TempDir(), "missing")},
		{"OIDC_CLIENT_SECRET", "inline-value"},
		{"OIDC_SOURCE_ID", "../another-source"},
	} {
		t.Run(test.key, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := loadOIDCConfig(); err == nil {
				t.Fatal("insecure configuration accepted")
			}
		})
	}
}

func TestOIDCSessionTokenCannotUseLegacyCookie(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	cookie, _ := completeTestLogin(t, provider)
	if cookie == nil {
		t.Fatal("missing session")
	}
	request := httptest.NewRequest("GET", "/api/auth/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie.Value})
	if _, ok := getRequestSession(request); ok {
		t.Fatal("SSO token bypassed identity validation through the legacy cookie")
	}
}

func TestOIDCExpiredSessionNeverFallsBackToLocalSession(t *testing.T) {
	provider, _ := setupOIDCTest(t)
	cookie, _ := completeTestLogin(t, provider)
	if cookie == nil {
		t.Fatal("missing session")
	}
	local, err := authSessions.create(sessionRoleEmployee, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	authSessions.mu.Lock()
	session := authSessions.sessions[cookie.Value]
	session.ExpiresAt = time.Now().Add(-time.Second)
	authSessions.sessions[cookie.Value] = session
	authSessions.mu.Unlock()
	request := sessionRequest(cookie)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: local.Token})
	request.Header.Set("X-Employee-ID", "10")
	request.Header.Set("X-Employee-PIN", "synthetic-pin")
	if _, ok := authenticatedEmployeeID(request); ok {
		t.Fatal("expired SSO fell back to an existing local session or PIN")
	}
}
