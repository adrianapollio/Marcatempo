package main

import (
	"net/http/httptest"
	"testing"
)

func TestIntegrationDisabledDoesNotRequireDatabaseCAOrProvider(t *testing.T) {
	t.Setenv("INTEGRATION_ENABLED", "false")
	t.Setenv("INTEGRATION_ISSUER_URL", "invalid")
	t.Setenv("INTEGRATION_CURSOR_KEY_FILE", "missing")
	h, err := initIntegration()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/integration/v1/punches", nil))
	if w.Code != 404 {
		t.Fatalf("disabled export returned %d", w.Code)
	}
}

func TestIntegrationRejectsInvalidActivation(t *testing.T) {
	t.Setenv("INTEGRATION_ENABLED", "invalid")
	if _, err := initIntegration(); err == nil {
		t.Fatal("invalid opt-in accepted")
	}
	t.Setenv("INTEGRATION_ENABLED", "true")
	t.Setenv("BADGE_HISTORY_MODE", "off")
	if _, err := initIntegration(); err == nil {
		t.Fatal("unverified badge mode accepted")
	}
}
