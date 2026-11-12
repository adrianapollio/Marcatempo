package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

func validateScopeConfig(s Scope) error {
	u, e := url.Parse(s.Issuer)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(s.Issuer, "/") ||
		!regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`).MatchString(s.SourceID) || s.Environment == "" || len(s.Environment) > 64 {
		return errors.New("exact HTTPS issuer, environment and stable source ID are required")
	}
	return nil
}

// HTTPSClient always verifies TLS; a missing corporate CA never enables an
// insecure fallback. Tests supply a separate client trusting their synthetic CA.
func HTTPSClient(caFile string) (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if caFile != "" {
		pem, e := os.ReadFile(caFile)
		if e != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("integration CA must be a readable PEM certificate bundle")
		}
	}
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConns: 10, MaxIdleConnsPerHost: 5, IdleConnTimeout: 60 * time.Second}}, nil
}

type Principal struct {
	ClientID string
	Scopes   map[string]bool
}
type Authenticator interface {
	Authenticate(context.Context, string) (Principal, error)
}
type TokenVerifier struct {
	verifier *oidc.IDTokenVerifier
	allowed  map[string]bool
}

func NewTokenVerifier(ctx context.Context, scope Scope, audience string, clients []string, client *http.Client) (*TokenVerifier, error) {
	if err := validateScopeConfig(scope); err != nil {
		return nil, err
	}
	if strings.TrimSpace(audience) == "" || strings.TrimSpace(audience) != audience || len(clients) == 0 || len(clients) > 32 || client == nil {
		return nil, errors.New("audience, allowed clients and HTTPS client are required")
	}
	allowed := map[string]bool{}
	for _, id := range clients {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id || len(id) > 128 {
			return nil, errors.New("invalid allowed client")
		}
		allowed[id] = true
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), scope.Issuer)
	if err != nil {
		return nil, errors.New("integration OIDC discovery failed; verify issuer, CA and connectivity")
	}
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	issuerURL, _ := url.Parse(scope.Issuer)
	if err = provider.Claims(&metadata); err != nil {
		return nil, errors.New("invalid provider metadata")
	}
	keysURL, err := url.Parse(metadata.JWKS)
	if err != nil || keysURL.Scheme != "https" || keysURL.Host != issuerURL.Host || keysURL.User != nil || keysURL.RawQuery != "" || keysURL.Fragment != "" {
		return nil, errors.New("JWKS must use verified HTTPS on the configured issuer host")
	}
	return &TokenVerifier{verifier: provider.Verifier(&oidc.Config{ClientID: audience, SupportedSigningAlgs: []string{"RS256"}}), allowed: allowed}, nil
}

func (v *TokenVerifier) Authenticate(ctx context.Context, raw string) (Principal, error) {
	var p Principal
	if len(raw) == 0 || len(raw) > 16384 {
		return p, errors.New("invalid token")
	}
	token, err := v.verifier.Verify(ctx, raw)
	if err != nil {
		return p, errors.New("invalid token")
	}
	var c struct {
		Client    string `json:"azp"`
		Scope     string `json:"scope"`
		NotBefore int64  `json:"nbf"`
	}
	if token.Subject == "" || token.Claims(&c) != nil || !v.allowed[c.Client] || c.NotBefore > time.Now().Unix() {
		return p, errors.New("invalid caller")
	}
	p.ClientID = c.Client
	p.Scopes = map[string]bool{}
	for _, scope := range strings.Fields(c.Scope) {
		p.Scopes[scope] = true
	}
	return p, nil
}
