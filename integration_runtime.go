package main

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"marcatempo/internal/integration"
)

//go:embed api/openapi/marcatempo-integration-v1.yaml
var integrationContract []byte

func initIntegration() (http.Handler, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("INTEGRATION_ENABLED"))) {
	case "", "false", "0":
		return http.NotFoundHandler(), nil
	case "true", "1":
	default:
		return nil, errors.New("INTEGRATION_ENABLED must be true or false")
	}
	if !badgeHistoryActive() {
		return nil, errors.New("integration requires verified BADGE_HISTORY_MODE=active")
	}
	scope := integration.Scope{Environment: strings.TrimSpace(os.Getenv("INTEGRATION_ENVIRONMENT")), SourceID: strings.TrimSpace(os.Getenv("INTEGRATION_SOURCE_ID")), Issuer: strings.TrimSpace(os.Getenv("INTEGRATION_ISSUER_URL"))}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := integration.Validate(ctx, DB, scope); err != nil {
		return nil, err
	}
	keyFile, err := os.Open(strings.TrimSpace(os.Getenv("INTEGRATION_CURSOR_KEY_FILE")))
	if err != nil {
		return nil, errors.New("integration cursor key file is required")
	}
	defer keyFile.Close()
	key, err := integration.ReadCursorKey(keyFile)
	if err != nil {
		return nil, err
	}
	client, err := integration.HTTPSClient(strings.TrimSpace(os.Getenv("INTEGRATION_CA_CERT_FILE")))
	if err != nil {
		return nil, err
	}
	clients := strings.Split(os.Getenv("INTEGRATION_ALLOWED_CLIENT_IDS"), ",")
	for i := range clients {
		clients[i] = strings.TrimSpace(clients[i])
	}
	verifier, err := integration.NewTokenVerifier(ctx, scope, strings.TrimSpace(os.Getenv("INTEGRATION_AUDIENCE")), clients, client)
	if err != nil {
		return nil, err
	}
	ids := []uint32{}
	for _, device := range configuredAnvizDevices() {
		ids = append(ids, device.ID)
	}
	return integration.NewHandler(ctx, DB, integration.Config{Scope: scope, CursorKey: key, DeviceIDs: ids, SyncEnabled: anvizSyncEnabled(), Contract: integrationContract}, verifier)
}
