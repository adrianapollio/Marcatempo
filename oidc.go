package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"marcatempo/internal/identitylink"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

const oidcAttemptLifetime = 5 * time.Minute
const oidcRequestTimeout = 15 * time.Second
const oidcMaxAttempts = 512

var oidcAuth *oidcLogin

type oidcConfig struct {
	Enabled      bool
	Scope        identitylink.Scope
	ClientID     string
	ClientSecret string
	RedirectURL  string
	IdentityURL  string
	CACertFile   string
}

func absoluteHTTPS(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("an absolute HTTPS URL without credentials, query or fragment is required")
	}
	return u, nil
}

func loadOIDCConfig() (oidcConfig, error) {
	var cfg oidcConfig
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OIDC_ENABLED"))) {
	case "", "false", "0":
		return cfg, nil
	case "true", "1":
		cfg.Enabled = true
	default:
		return cfg, errors.New("OIDC_ENABLED must be true or false")
	}
	cfg.Scope = identitylink.Scope{
		Environment: strings.TrimSpace(os.Getenv("OIDC_ENVIRONMENT")),
		SourceID:    strings.TrimSpace(os.Getenv("OIDC_SOURCE_ID")),
		Issuer:      strings.TrimSpace(os.Getenv("OIDC_ISSUER_URL")),
	}
	cfg.ClientID = strings.TrimSpace(os.Getenv("OIDC_CLIENT_ID"))
	cfg.RedirectURL = strings.TrimSpace(os.Getenv("OIDC_REDIRECT_URL"))
	cfg.IdentityURL = strings.TrimSpace(os.Getenv("OIDC_ERP_CANONICAL_CONTEXT_URL"))
	cfg.CACertFile = strings.TrimSpace(os.Getenv("OIDC_CA_CERT_FILE"))
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`).MatchString(cfg.Scope.SourceID) ||
		cfg.Scope.Environment == "" || len(cfg.Scope.Environment) > 64 || cfg.ClientID == "" {
		return cfg, errors.New("OIDC environment, source identity and client ID are required")
	}
	issuer, err := absoluteHTTPS(cfg.Scope.Issuer)
	if err != nil || strings.HasSuffix(cfg.Scope.Issuer, "/") || issuer == nil {
		return cfg, errors.New("OIDC_ISSUER_URL must be the exact HTTPS issuer without trailing slash")
	}
	redirect, err := absoluteHTTPS(cfg.RedirectURL)
	if err != nil || redirect.Path != "/auth/oidc/callback" {
		return cfg, errors.New("OIDC_REDIRECT_URL must be the exact HTTPS /auth/oidc/callback URL")
	}
	if _, err = absoluteHTTPS(cfg.IdentityURL); err != nil {
		return cfg, errors.New("OIDC_ERP_CANONICAL_CONTEXT_URL must be an authorized HTTPS canonical context endpoint")
	}
	secretPath := strings.TrimSpace(os.Getenv("OIDC_CLIENT_SECRET_FILE"))
	if secretPath == "" || strings.TrimSpace(os.Getenv("OIDC_CLIENT_SECRET")) != "" {
		return cfg, errors.New("OIDC_CLIENT_SECRET_FILE is required; inline OIDC_CLIENT_SECRET is not supported")
	}
	secret, err := os.ReadFile(secretPath)
	if err != nil || len(secret) > 8192 || strings.TrimSpace(string(secret)) == "" {
		return cfg, errors.New("OIDC client secret file must be readable and nonempty")
	}
	cfg.ClientSecret = strings.TrimSpace(string(secret))
	return cfg, nil
}

func newOIDCHTTPClient(cfg oidcConfig) (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errors.New("system CA pool is not available")
	}
	if cfg.CACertFile != "" {
		certs, err := os.ReadFile(cfg.CACertFile)
		if err != nil || !roots.AppendCertsFromPEM(certs) {
			return nil, errors.New("OIDC CA file must contain valid PEM certificates")
		}
	}
	return &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
			MaxIdleConns:          10,
			MaxIdleConnsPerHost:   5,
			IdleConnTimeout:       60 * time.Second,
		},
	}, nil
}

type oidcAttempt struct {
	Nonce     string
	Verifier  string
	ExpiresAt time.Time
}

type oidcSession struct {
	Issuer    string
	Subject   string
	SessionID string
	IssuedAt  time.Time
	Link      identitylink.Link
}

type oidcLogin struct {
	config       oidcConfig
	client       *http.Client
	providerMu   sync.Mutex
	provider     *oidc.Provider
	verifier     *oidc.IDTokenVerifier
	oauth        oauth2.Config
	attemptMu    sync.Mutex
	attempts     map[string]oidcAttempt
	logoutMu     sync.Mutex
	logoutTokens map[string]time.Time
	revoked      map[string]time.Time
}

func newOIDCLogin(cfg oidcConfig, client *http.Client) *oidcLogin {
	return &oidcLogin{
		config: cfg, client: client,
		attempts:     make(map[string]oidcAttempt),
		logoutTokens: make(map[string]time.Time),
		revoked:      make(map[string]time.Time),
	}
}

func initOIDC() error {
	cfg, err := loadOIDCConfig()
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		oidcAuth = nil
		return nil
	}
	if !badgeHistoryActive() {
		return errors.New("OIDC requires verified BADGE_HISTORY_MODE=active; existing badge mode is not changed automatically")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = identitylink.Validate(ctx, DB, cfg.Scope); err != nil {
		return err
	}
	client, err := newOIDCHTTPClient(cfg)
	if err != nil {
		return err
	}
	// Discovery happens on login, so an identity-provider outage does not stop
	// the terminal workers or the existing local authentication.
	oidcAuth = newOIDCLogin(cfg, client)
	log.Println("[OIDC] accesso aziendale configurato; discovery su richiesta")
	return nil
}

func (login *oidcLogin) sessionCookieName() string {
	return "__Host-marcatempo_sso_" + login.config.Scope.SourceID
}

func (login *oidcLogin) stateCookieName() string {
	return "__Host-marcatempo_oidc_" + login.config.Scope.SourceID
}

func (login *oidcLogin) discover(ctx context.Context) error {
	login.providerMu.Lock()
	defer login.providerMu.Unlock()
	if login.provider != nil {
		return nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, login.client), login.config.Scope.Issuer)
	if err != nil {
		return errors.New("OIDC discovery is unavailable")
	}
	var metadata struct {
		JWKSURL string `json:"jwks_uri"`
	}
	if err = provider.Claims(&metadata); err != nil {
		return errors.New("invalid OIDC metadata")
	}
	issuer, _ := url.Parse(login.config.Scope.Issuer)
	for _, endpoint := range []string{provider.Endpoint().AuthURL, provider.Endpoint().TokenURL, metadata.JWKSURL} {
		u, err := absoluteHTTPS(endpoint)
		if err != nil || u.Host != issuer.Host {
			return errors.New("OIDC endpoints must belong to the configured HTTPS issuer origin")
		}
	}
	login.oauth = oauth2.Config{
		ClientID: login.config.ClientID, ClientSecret: login.config.ClientSecret,
		RedirectURL: login.config.RedirectURL, Endpoint: provider.Endpoint(),
		Scopes: []string{oidc.ScopeOpenID},
	}
	login.verifier = provider.Verifier(&oidc.Config{
		ClientID: login.config.ClientID, SupportedSigningAlgs: []string{oidc.RS256},
	})
	login.provider = provider
	return nil
}

func (login *oidcLogin) addAttempt(state string, attempt oidcAttempt) bool {
	login.attemptMu.Lock()
	defer login.attemptMu.Unlock()
	for key, item := range login.attempts {
		if !item.ExpiresAt.After(time.Now()) {
			delete(login.attempts, key)
		}
	}
	if len(login.attempts) >= oidcMaxAttempts {
		return false
	}
	login.attempts[state] = attempt
	return true
}

func (login *oidcLogin) consumeAttempt(state string) (oidcAttempt, bool) {
	login.attemptMu.Lock()
	defer login.attemptMu.Unlock()
	attempt, ok := login.attempts[state]
	delete(login.attempts, state)
	return attempt, ok && attempt.ExpiresAt.After(time.Now())
}

func oidcProblem(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status,
		"detail": message, "service": "marcatempo", "code": code, "requestId": uuid.NewString(),
	})
}

func oidcRedirectError(w http.ResponseWriter, r *http.Request, code string) {
	log.Printf("[OIDC] login rifiutato code=%s", code)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, "/?sso_error="+url.QueryEscape(code), http.StatusSeeOther)
}

func handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		oidcProblem(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"oidcEnabled": oidcAuth != nil, "loginPath": "/auth/oidc/login"})
}

func handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		oidcProblem(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	login := oidcAuth
	if login == nil {
		oidcProblem(w, 404, "OIDC_DISABLED", "Accesso aziendale non abilitato")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), oidcRequestTimeout)
	defer cancel()
	if err := login.discover(ctx); err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	state, err := newSessionToken()
	if err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	nonce, err := newSessionToken()
	if err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	verifier, err := newSessionToken()
	if err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	attempt := oidcAttempt{Nonce: nonce, Verifier: verifier, ExpiresAt: time.Now().Add(oidcAttemptLifetime)}
	if !login.addAttempt(state, attempt) {
		oidcProblem(w, 429, "OIDC_TOO_MANY_ATTEMPTS", "Troppi tentativi di accesso, riprova tra poco")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: login.stateCookieName(), Value: state, Path: "/", HttpOnly: true,
		Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: int(oidcAttemptLifetime.Seconds()),
		Expires: attempt.ExpiresAt,
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, login.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusSeeOther)
}

type canonicalPrincipal struct {
	AppUserUUID            string    `json:"appUserUuid"`
	ExternalSubject        string    `json:"externalSubject"`
	CanonicalStatus        string    `json:"canonicalStatus"`
	PrincipalType          string    `json:"principalType"`
	RoleSnapshotValidUntil time.Time `json:"roleSnapshotValidUntil"`
}

func (login *oidcLogin) resolveCanonical(ctx context.Context, token string, subject string) (canonicalPrincipal, error) {
	var principal canonicalPrincipal
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, login.config.IdentityURL, nil)
	if err != nil {
		return principal, errors.New("identity_unavailable")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	response, err := login.client.Do(req)
	if err != nil {
		return principal, errors.New("identity_unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode == 401 || response.StatusCode == 403 || response.StatusCode == 409 || response.StatusCode == 422 {
		return principal, errors.New("identity_unlinked")
	}
	if response.StatusCode != 200 || !strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "application/json") {
		return principal, errors.New("identity_unavailable")
	}
	var wrapper struct {
		Success bool               `json:"success"`
		Data    canonicalPrincipal `json:"data"`
	}
	reader := &io.LimitedReader{R: response.Body, N: 65537}
	decoder := json.NewDecoder(reader)
	if err = decoder.Decode(&wrapper); err != nil {
		return principal, errors.New("identity_unavailable")
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF || reader.N <= 0 {
		return principal, errors.New("identity_unavailable")
	}
	principal = wrapper.Data
	id, err := uuid.Parse(principal.AppUserUUID)
	if !wrapper.Success || err != nil || id == uuid.Nil || id.String() != principal.AppUserUUID ||
		principal.ExternalSubject != subject || principal.CanonicalStatus != "ACTIVE" ||
		principal.PrincipalType != "HUMAN" || !principal.RoleSnapshotValidUntil.After(time.Now()) {
		return principal, errors.New("identity_unlinked")
	}
	return principal, nil
}

func lookupOIDCEmployee(ctx context.Context, scope identitylink.Scope, appUserUUID string) (identitylink.Link, int, bool, error) {
	var link identitylink.Link
	if DB == nil {
		return link, 0, false, errors.New("local identity database is unavailable")
	}
	tx, err := DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return link, 0, false, err
	}
	defer tx.Rollback()
	var actual identitylink.Scope
	if err = tx.QueryRowContext(ctx, "SELECT environment, source_id, issuer FROM identity_link_metadata WHERE id=1").
		Scan(&actual.Environment, &actual.SourceID, &actual.Issuer); err != nil || actual != scope {
		return link, 0, false, errors.New("identity projection scope mismatch")
	}
	link, err = identitylink.Lookup(ctx, tx, appUserUUID)
	if err != nil {
		return link, 0, false, err
	}
	now := time.Now().Unix()
	var employeeID, assignments int
	// Pick the current local presentation, then prove that this hardware ID
	// belongs uniquely to this person at this instant.
	err = tx.QueryRowContext(ctx, `SELECT anviz_employee_id FROM person_badge_history
		WHERE person_id=? AND voided_at_utc IS NULL AND valid_from_utc <= ?
		AND (valid_to_utc IS NULL OR valid_to_utc > ?)
		ORDER BY valid_from_utc DESC, id DESC LIMIT 1`, link.PersonID, now, now).Scan(&employeeID)
	if err != nil {
		return link, 0, false, identitylink.ErrUnlinked
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM person_badge_history
		WHERE anviz_employee_id=? AND voided_at_utc IS NULL AND valid_from_utc <= ?
		AND (valid_to_utc IS NULL OR valid_to_utc > ?)`, employeeID, now, now).Scan(&assignments)
	if err != nil || assignments != 1 {
		return link, 0, false, errors.New("current badge identity is ambiguous")
	}
	var isAdmin bool
	if err = tx.QueryRowContext(ctx, "SELECT is_admin FROM employees WHERE id=?", employeeID).Scan(&isAdmin); err != nil {
		return link, 0, false, identitylink.ErrUnlinked
	}
	if err = tx.Commit(); err != nil {
		return link, 0, false, err
	}
	return link, employeeID, isAdmin, nil
}

func handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		oidcProblem(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	login := oidcAuth
	if login == nil {
		oidcProblem(w, 404, "OIDC_DISABLED", "Accesso aziendale non abilitato")
		return
	}
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(login.stateCookieName())
	if err != nil || len(state) != 64 || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	attempt, ok := login.consumeAttempt(state)
	http.SetCookie(w, &http.Cookie{Name: login.stateCookieName(), Path: "/", HttpOnly: true,
		Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(0, 0)})
	if !ok || r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" ||
		len(r.URL.Query()["state"]) != 1 || len(r.URL.Query()["code"]) != 1 {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), oidcRequestTimeout)
	defer cancel()
	if err = login.discover(ctx); err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	ctx = oidc.ClientContext(ctx, login.client)
	token, err := login.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(attempt.Verifier))
	if err != nil {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" || token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") ||
		token.Expiry.IsZero() || !token.Expiry.After(time.Now()) {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	idToken, err := login.verifier.Verify(ctx, rawIDToken)
	if err != nil || idToken.Subject == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(attempt.Nonce)) != 1 ||
		idToken.IssuedAt.IsZero() || idToken.IssuedAt.After(time.Now().Add(time.Minute)) ||
		idToken.IssuedAt.Before(time.Now().Add(-oidcAttemptLifetime)) {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	if idToken.AccessTokenHash != "" {
		if err = idToken.VerifyAccessToken(token.AccessToken); err != nil {
			oidcRedirectError(w, r, "invalid_login")
			return
		}
	}
	var claims struct {
		SessionID       string `json:"sid"`
		AuthorizedParty string `json:"azp"`
		NotBefore       int64  `json:"nbf"`
	}
	if err = idToken.Claims(&claims); err != nil ||
		(claims.AuthorizedParty != "" && claims.AuthorizedParty != login.config.ClientID) ||
		(len(idToken.Audience) > 1 && claims.AuthorizedParty == "") || claims.NotBefore > time.Now().Unix() {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	principal, err := login.resolveCanonical(ctx, token.AccessToken, idToken.Subject)
	if err != nil {
		oidcRedirectError(w, r, err.Error())
		return
	}
	link, employeeID, isAdmin, err := lookupOIDCEmployee(ctx, login.config.Scope, principal.AppUserUUID)
	if err != nil {
		code := "identity_conflict"
		if errors.Is(err, identitylink.ErrUnlinked) {
			code = "identity_unlinked"
		}
		oidcRedirectError(w, r, code)
		return
	}
	identity := oidcSession{Issuer: idToken.Issuer, Subject: idToken.Subject,
		SessionID: claims.SessionID, IssuedAt: idToken.IssuedAt, Link: link}
	expiry := idToken.Expiry
	for _, bound := range []time.Time{token.Expiry, principal.RoleSnapshotValidUntil, time.Now().Add(sessionLifetime)} {
		if bound.Before(expiry) {
			expiry = bound
		}
	}
	role := sessionRoleEmployee
	if isAdmin {
		role = sessionRoleAdmin
	}
	// Serialize with logout processing to prevent an already-revoked token
	// from creating a new session while a callback is completing.
	login.logoutMu.Lock()
	defer login.logoutMu.Unlock()
	if login.wasRevoked(identity) {
		oidcRedirectError(w, r, "invalid_login")
		return
	}
	clearRequestSession(w, r)
	session, err := authSessions.create(role, employeeID, "")
	if err != nil {
		oidcRedirectError(w, r, "unavailable")
		return
	}
	session.AuthMethod, session.OIDC, session.ExpiresAt = "oidc", &identity, expiry
	authSessions.mu.Lock()
	authSessions.sessions[session.Token] = session
	authSessions.mu.Unlock()
	writeSessionCookie(w, session)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (login *oidcLogin) validateSession(r *http.Request, session sessionData) (sessionData, bool) {
	if session.OIDC == nil || session.OIDC.Issuer != login.config.Scope.Issuer || !badgeHistoryActive() {
		return sessionData{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	link, employeeID, isAdmin, err := lookupOIDCEmployee(ctx, login.config.Scope, session.OIDC.Link.AppUserUUID)
	if err != nil || link != session.OIDC.Link {
		authSessions.delete(session.Token)
		log.Println("[OIDC] sessione rifiutata: collegamento locale assente, revocato o modificato")
		return sessionData{}, false
	}
	session.EmployeeID, session.Role = employeeID, sessionRoleEmployee
	if isAdmin {
		session.Role = sessionRoleAdmin
	}
	return session, true
}

func (login *oidcLogin) wasRevoked(identity oidcSession) bool {
	for _, key := range []string{"sub:" + identity.Subject, "sid:" + identity.SessionID} {
		if at, ok := login.revoked[key]; ok && !identity.IssuedAt.After(at) {
			return true
		}
	}
	return false
}

func handleOIDCBackchannelLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		oidcProblem(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	login := oidcAuth
	if login == nil {
		oidcProblem(w, 404, "OIDC_DISABLED", "Accesso aziendale non abilitato")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if err := r.ParseForm(); err != nil || len(r.PostForm["logout_token"]) != 1 || len(r.PostForm) != 1 {
		oidcProblem(w, 400, "INVALID_LOGOUT", "Richiesta logout non valida")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), oidcRequestTimeout)
	defer cancel()
	if err := login.discover(ctx); err != nil {
		oidcProblem(w, 503, "OIDC_UNAVAILABLE", "Provider non disponibile")
		return
	}
	logout, err := login.verifier.VerifyLogout(oidc.ClientContext(ctx, login.client), r.PostForm.Get("logout_token"))
	now := time.Now()
	if err != nil || logout.IssuedAt.IsZero() || logout.IssuedAt.After(now.Add(time.Minute)) ||
		logout.IssuedAt.Before(now.Add(-oidcAttemptLifetime)) || logout.Expiry.After(now.Add(10*time.Minute)) {
		oidcProblem(w, 401, "INVALID_LOGOUT", "Token logout non valido")
		return
	}
	login.logoutMu.Lock()
	defer login.logoutMu.Unlock()
	for key, expiry := range login.logoutTokens {
		if !expiry.After(now) {
			delete(login.logoutTokens, key)
		}
	}
	if _, replay := login.logoutTokens[logout.TokenID]; replay {
		w.WriteHeader(http.StatusOK)
		return
	}
	if len(login.logoutTokens) >= oidcMaxAttempts {
		oidcProblem(w, 503, "LOGOUT_CAPACITY", "Riprova il logout tra poco")
		return
	}
	for key, issuedAt := range login.revoked {
		if issuedAt.Before(now.Add(-oidcAttemptLifetime)) {
			delete(login.revoked, key)
		}
	}
	login.logoutTokens[logout.TokenID] = logout.Expiry
	key := "sub:" + logout.Subject
	if logout.SessionID != "" {
		key = "sid:" + logout.SessionID
	}
	if previous, exists := login.revoked[key]; !exists || previous.Before(logout.IssuedAt) {
		login.revoked[key] = logout.IssuedAt
	}
	authSessions.mu.Lock()
	for key, session := range authSessions.sessions {
		if session.OIDC == nil || session.OIDC.Issuer != logout.Issuer || session.OIDC.IssuedAt.After(logout.IssuedAt) {
			continue
		}
		if (logout.SessionID != "" && session.OIDC.SessionID == logout.SessionID) ||
			(logout.SessionID == "" && session.OIDC.Subject == logout.Subject) {
			delete(authSessions.sessions, key)
		}
	}
	authSessions.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func hasOIDCCookie(r *http.Request) bool {
	if oidcAuth == nil {
		return false
	}
	_, err := r.Cookie(oidcAuth.sessionCookieName())
	return err == nil
}

// Only SSO requests are affected. Existing PIN/header clients retain their
// existing protocol; they never become an automatic fallback from rejected SSO.
func oidcOriginGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasOIDCCookie(r) && strings.HasPrefix(r.URL.Path, "/api/") &&
			r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			callback, _ := url.Parse(oidcAuth.config.RedirectURL)
			if r.Header.Get("Origin") != callback.Scheme+"://"+callback.Host {
				oidcProblem(w, 403, "INVALID_ORIGIN", "Origine della richiesta non consentita")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func authenticateClockEmployee(w http.ResponseWriter, r *http.Request, data ClockData) (int, bool) {
	if hasOIDCCookie(r) {
		session, ok := getRequestSession(r)
		if !ok || (session.Role != sessionRoleEmployee && session.Role != sessionRoleAdmin) {
			unauthorizedJSON(w, "Sessione aziendale non valida", http.StatusUnauthorized)
			return 0, false
		}
		if data.EmployeeID != 0 && data.EmployeeID != session.EmployeeID {
			unauthorizedJSON(w, "Dipendente diverso dalla sessione autenticata", http.StatusForbidden)
			return 0, false
		}
		return session.EmployeeID, true
	}
	if !VerifyPIN(data.EmployeeID, data.PIN) {
		http.Error(w, "Credenziali o PIN errati", http.StatusUnauthorized)
		return 0, false
	}
	return data.EmployeeID, true
}
