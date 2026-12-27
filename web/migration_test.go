// SPDX-License-Identifier: MPL-2.0
package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShuttleSessionIsolation(t *testing.T) {
	h := NewConfigHandler(WebConfig{Enabled: true, Username: "tester", Password: "synthetic-example", Path: "panel"})
	post := func(fn http.HandlerFunc, name string, ttl int) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest("POST", "https://example.invalid/panel/", strings.NewReader(`{"username":"tester","password":"synthetic-example"}`))
		w := httptest.NewRecorder()
		fn(w, req)
		cookies := w.Result().Cookies()
		if w.Code != 200 || len(cookies) != 1 {
			t.Fatalf("cookie not issued, status %d", w.Code)
		}
		c := cookies[0]
		if c.Name != name || c.Path != "/panel/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.MaxAge != ttl {
			t.Fatal("cookie attributes changed")
		}
		return c
	}
	auth := post(h.handleLogin, "tv_shuttle_auth", 2592000)
	elevate := post(h.handleElevate, "tv_shuttle_elevate", 600)
	req := httptest.NewRequest("GET", "https://example.invalid/panel/", nil)
	req.AddCookie(&http.Cookie{Name: "tvgate_auth", Value: auth.Value})
	req.AddCookie(&http.Cookie{Name: "tvgate_elevate", Value: elevate.Value})
	if h.isAuthenticated(req) || h.isElevated(req) {
		t.Fatal("accepted legacy cookies")
	}
	req.AddCookie(auth)
	if !h.isAuthenticated(req) || h.isElevated(req) {
		t.Fatal("login must require separate elevation")
	}
	req.AddCookie(elevate)
	if !h.isElevated(req) {
		t.Fatal("missing elevation")
	}
	if h.validateSessionCookie(elevateCookieName, auth.Value, elevateTTLSeconds) {
		t.Fatal("wrong cookie purpose")
	}
	w := httptest.NewRecorder()
	h.handleLogout(w, req)
	expired := map[string]bool{}
	for _, c := range w.Result().Cookies() {
		if c.MaxAge >= 0 || c.Path != "/panel/" || c.Value != "" {
			t.Fatal("cookie not expired")
		}
		expired[c.Name] = true
	}
	if len(expired) != 2 || !expired[authCookieName] || !expired[elevateCookieName] {
		t.Fatal("unexpected logout scope")
	}
}

func TestShuttleConfigLocation(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := filepath.Join(t.TempDir(), "settings")
	path := filepath.Join(dir, "config.yaml")
	if got, err := EnsureConfigFile(path); err != nil || got != path {
		t.Fatal("wrong config path")
	}
	if _, err := os.Stat("config.yaml"); !os.IsNotExist(err) {
		t.Fatal("created config in working directory")
	}
	if data, err := os.ReadFile(path); err != nil || len(data) == 0 {
		t.Fatal("missing embedded template")
	}
	if err := os.WriteFile(path, []byte("web: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureConfigFile(dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "web: {}" {
		t.Fatal("overwrote config")
	}
	if got, err := EnsureConfigFile(""); err != nil || got != "config.yaml" {
		t.Fatal("default config path changed")
	}
}
