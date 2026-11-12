package main

import (
	_ "embed"
	"net/http"
)

//go:embed api/openapi/marcatempo-auth-v1.yaml
var authContract []byte

func handleAuthContract(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		oidcProblem(w, 405, "METHOD_NOT_ALLOWED", "Metodo non consentito")
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(authContract)
}
