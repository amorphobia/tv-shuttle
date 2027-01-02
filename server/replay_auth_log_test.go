package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amorphobia/tv-shuttle/auth"
	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/logger"
)

func TestReplayTCPSharedTokenLogs(t *testing.T) {
	if !logger.IsEnabled() {
		logger.SetupLogger(logger.LogConfig{Enabled: true})
		t.Cleanup(func() { logger.SetupLogger(logger.LogConfig{}) })
	}
	lines, stop := logger.Subscribe()
	t.Cleanup(stop)
	old := auth.GlobalTokenManager
	t.Cleanup(func() { auth.GlobalTokenManager = old })
	h := globalAuth(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

	const token = "shared-token-fixture"
	const replay = "/replay/private-channel"
	const replayIP = "127.0.0.45"
	request := func(t *testing.T, path, key string, want int) {
		t.Helper()
		r := httptest.NewRequest("HEAD", path+"?my_token="+key, nil)
		r.RemoteAddr = "127.0.0.1:8000"
		if path == replay {
			r.RemoteAddr = replayIP + ":8000"
			r.URL.RawQuery += "&playseek=20261219070100-20261219080000"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("authorization returned %d, want %d", w.Code, want)
		}
	}
	for _, tc := range []struct {
		name  string
		paths []string
	}{
		// Two player requests leave only OriginalURL pointing at replay.
		{"original_path", []string{replay, "/pp", "/pp"}},
		// OriginalURL is the player page, but the last IP belongs to replay.
		{"last_path", []string{"/pp", replay, "/pp"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Keep fixture sessions out of the process-wide static token cache.
			tm := auth.NewGlobalTokenManagerFromConfig(&config.AuthConfig{TokensEnabled: true})
			tm.StaticTokens[token] = &auth.SessionInfo{Token: token}
			auth.GlobalTokenManager = tm
			for _, path := range tc.paths {
				request(t, path, token, http.StatusNoContent)
			}
			request(t, replay, token+"-bad", http.StatusForbidden)
			request(t, "/pp", token+"-bad", http.StatusForbidden)
			if len(lines) == 0 {
				t.Fatal("expected an authorization denial log")
			}
			for len(lines) > 0 {
				line := <-lines
				for _, secret := range []string{"private-channel", replayIP, token, "playseek", "20261219"} {
					if strings.Contains(line, secret) {
						t.Error("replay data in shared token authorization log")
					}
				}
			}
		})
	}
}
