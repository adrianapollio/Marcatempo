package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVendorAssetsAreAvailableWithoutWorkingDirectoryFiles(t *testing.T) {
	handler := vendorAssetsHandler()
	for _, path := range []string{
		"/vendor/jspdf-4.2.1/jspdf.umd.min.js",
		"/vendor/jspdf-autotable-5.0.9/jspdf.plugin.autotable.min.js",
		"/vendor/flatpickr-4.6.13/flatpickr.min.js",
		"/vendor/flatpickr-4.6.13/it.js",
		"/vendor/flatpickr-4.6.13/flatpickr.min.css",
		"/vendor/flatpickr-4.6.13/airbnb.css",
	} {
		t.Run(path, func(t *testing.T) {
			r := httptest.NewRecorder()
			handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
			if r.Code != http.StatusOK || r.Body.Len() < 100 {
				t.Fatalf("asset unavailable: status=%d length=%d", r.Code, r.Body.Len())
			}
			if strings.HasSuffix(path, ".css") && !strings.Contains(r.Header().Get("Content-Type"), "text/css") {
				t.Fatalf("wrong CSS content type: %s", r.Header().Get("Content-Type"))
			}
		})
	}
}

func TestVendorAssetsCannotExposeApplicationFiles(t *testing.T) {
	for _, path := range []string{"/vendor/.env", "/vendor/../go.mod", "/vendor/../../data/attendance.db"} {
		r := httptest.NewRecorder()
		vendorAssetsHandler().ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("unexpected application file response for %s: %d", path, r.Code)
		}
	}
}
