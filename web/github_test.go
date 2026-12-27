package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amorphobia/tv-shuttle/updater"
)

func TestGithubUpdateAuthorization(t *testing.T) {
	mux := http.NewServeMux()
	RegisterGithubRoutes(mux, "/admin", func(h http.HandlerFunc) http.HandlerFunc { return h })
	resp := httptest.NewRecorder()
	mux.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/admin/github/status", nil))
	var result struct {
		Updatable *bool `json:"updatable"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil || result.Updatable == nil || *result.Updatable != updater.Updatable() {
		t.Fatal("missing or inconsistent updater status")
	}
	for _, tc := range []struct {
		method, version string
		status          int
	}{
		{http.MethodGet, "v1.0.0", http.StatusMethodNotAllowed},
		{http.MethodPost, "v1.0.0/../other", http.StatusBadRequest},
		{http.MethodPost, "v1.0.0", http.StatusForbidden},
	} {
		if tc.status == http.StatusForbidden && updater.Updatable() {
			// 签名构建中不发起任何真正的升级。
			continue
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, "/admin/github/update", strings.NewReader(`{"version":"`+tc.version+`"}`)))
		if w.Code != tc.status {
			t.Errorf("status %d, want %d", w.Code, tc.status)
		}
	}
}
