// oidc-check reads public discovery metadata with normal TLS verification.
// It neither authenticates users nor creates or modifies provider resources.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

func run() error {
	issuer := flag.String("issuer", "", "Exact HTTPS corporate realm issuer")
	caFile := flag.String("ca", "", "Optional trusted corporate CA PEM bundle")
	flag.Parse()
	u, err := url.Parse(*issuer)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("an exact HTTPS issuer is required")
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return err
	}
	if *caFile != "" {
		content, err := os.ReadFile(*caFile)
		if err != nil || !roots.AppendCertsFromPEM(content) {
			return errors.New("trusted CA file is missing or invalid")
		}
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), *issuer)
	if err != nil {
		var certificateError *tls.CertificateVerificationError
		if errors.As(err, &certificateError) {
			for _, certificate := range certificateError.UnverifiedCertificates {
				_ = json.NewEncoder(os.Stderr).Encode(map[string]any{
					"certificateVerified": false, "subject": certificate.Subject.String(),
					"issuer": certificate.Issuer.String(), "dnsNames": certificate.DNSNames,
					"ipAddresses": certificate.IPAddresses, "expiresAt": certificate.NotAfter,
				})
			}
		}
		return fmt.Errorf("public discovery failed: %w", err)
	}
	var metadata struct {
		Issuer string `json:"issuer"`
		JWKS   string `json:"jwks_uri"`
	}
	if err = provider.Claims(&metadata); err != nil || metadata.Issuer != *issuer {
		return errors.New("discovery issuer does not match expected issuer")
	}
	for _, endpoint := range []string{provider.Endpoint().AuthURL, provider.Endpoint().TokenURL, metadata.JWKS} {
		e, err := url.Parse(endpoint)
		if err != nil || e.Scheme != "https" || e.Host != u.Host || e.User != nil {
			return errors.New("discovery endpoints do not belong to the expected HTTPS issuer")
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"issuer": metadata.Issuer, "authorizationEndpoint": provider.Endpoint().AuthURL,
		"tokenEndpoint": provider.Endpoint().TokenURL, "jwksUri": metadata.JWKS, "tlsVerified": true,
	})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
