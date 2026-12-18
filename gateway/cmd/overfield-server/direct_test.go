package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"overfield-launchers/internal/auth"
	"path/filepath"
	"testing"
)

func TestDirectRoutes(t *testing.T) {
	root := t.TempDir()
	accounts := filepath.Join(root, "accounts.json")
	if err := os.WriteFile(accounts, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	service, err := auth.New(accounts)
	if err != nil {
		t.Fatal(err)
	}
	packs, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer packs.Close()
	public := publicHandler(packs, service, "")
	private := verifierHandler(service)
	for _, route := range []string{"/api/connection/pc", "/api/connection/android"} {
		for _, tc := range []struct {
			h      http.Handler
			method string
			status int
		}{
			{public, "POST", 401}, {public, "GET", 405}, {private, "POST", 404},
		} {
			w := httptest.NewRecorder()
			tc.h.ServeHTTP(w, httptest.NewRequest(tc.method, route, nil))
			if w.Code != tc.status {
				t.Fatalf("route %s status %d expected %d", route, w.Code, tc.status)
			}
		}
	}
}
