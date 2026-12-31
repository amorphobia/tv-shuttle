// SPDX-License-Identifier: MPL-2.0

package player

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amorphobia/tv-shuttle/auth"
	"github.com/amorphobia/tv-shuttle/config"
)

func setupLogoTest(t *testing.T) {
	t.Helper()
	setTestConfigPath(t)
	resetLogoProbeState(t)
	oldTLS, oldKeepAlive := config.Cfg.HTTP.InsecureSkipVerify, config.Cfg.HTTP.DisableKeepAlives
	t.Cleanup(func() {
		config.Cfg.HTTP.InsecureSkipVerify = oldTLS
		config.Cfg.HTTP.DisableKeepAlives = oldKeepAlive
	})
	no := false
	config.Cfg.HTTP.InsecureSkipVerify = &no
	config.Cfg.HTTP.DisableKeepAlives = &no
}

func TestGuideAndLogoAccess(t *testing.T) {
	cfg := config.AuthConfig{TokensEnabled: true, TokenParamName: "access",
		StaticTokens: config.StaticToken{EnableStatic: true, Token: "test-player-token"}}
	auth.ReloadGlobalTokenManager(&cfg)
	t.Cleanup(func() { auth.ReloadGlobalTokenManager(&config.AuthConfig{}) })
	h := &Handler{mgr: &Manager{epg: NewEPGBank(), logoTpls: []string{"https://example.org/{name}.png"}}}
	for path, handler := range map[string]http.HandlerFunc{
		"/api/player/channels":   h.ServeChannels,
		"/api/player/epg.xml":    h.ServeEPGXML,
		"/api/player/epg.xml.gz": h.ServeEPGXML,
		"/api/player/logo":       h.ServeLogo,
		"/api/player/logo/news":  h.ServeLogoPath,
		"/api/player/logos":      h.ServeLogos,
	} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("unauthenticated %s: %d", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeChannels(rec, httptest.NewRequest("GET", "/api/player/channels?access=test-player-token", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"logoFallback":true`) {
		t.Fatalf("authenticated channels: %d %s", rec.Code, rec.Body)
	}
}

func TestServeLogoMultiSourceFallback(t *testing.T) {
	setupLogoTest(t)
	var firstHits, secondHits atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstHits.Add(1)
		http.NotFound(w, r)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		if r.URL.Path == "/CCTV1" {
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("PNG2"))
			return
		}
		http.NotFound(w, r)
	}))
	defer second.Close()

	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("央视,#genre#\nCCTV1,rtsp://10.0.0.1/live/c1.smil\n"))
	}))
	defer sub.Close()

	setTestPlayer(config.PlayerConfig{
		Enabled:      true,
		Subscription: sub.URL,
		Logo:         first.URL + "/{name}",
		Logos:        []string{second.URL + "/{name}"},
	}, t)
	mgr := NewManager(&config.Cfg.Player)
	mgr.httpClient = sub.Client()
	mgr.Reload()
	h := NewHandler(mgr)

	// 第一个台标来源（404）回退到其他台标来源
	rr := httptest.NewRecorder()
	h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?ch=CCTV1", nil))
	if rr.Code != http.StatusFound {
		t.Fatalf("应回退到第二个来源并 302, got %d body=%s", rr.Code, rr.Body.String())
	}
	if loc := rr.Header().Get("Location"); loc != second.URL+"/CCTV1" {
		t.Fatalf("跳转地址不对: %q", loc)
	}
	if firstHits.Load() != 1 || secondHits.Load() != 1 {
		t.Fatalf("探测命中次数不符: first=%d second=%d", firstHits.Load(), secondHits.Load())
	}

	// 路径式接口
	rrPath := httptest.NewRecorder()
	h.ServeLogoPath(rrPath, httptest.NewRequest("GET", "/api/player/logo/CCTV1.png", nil))
	if rrPath.Code != http.StatusFound || rrPath.Header().Get("Location") != second.URL+"/CCTV1" {
		t.Fatalf("路径式台标接口不对: code=%d loc=%q", rrPath.Code, rrPath.Header().Get("Location"))
	}

	// JSON 模式
	rrJSON := httptest.NewRecorder()
	h.ServeLogo(rrJSON, httptest.NewRequest("GET", "/api/player/logo?ch=CCTV1&format=json", nil))
	if rrJSON.Code != http.StatusOK {
		t.Fatalf("JSON 模式应 200, got %d", rrJSON.Code)
	}
	var resp struct {
		Name string `json:"name"`
		Logo string `json:"logo"`
	}
	if err := json.Unmarshal(rrJSON.Body.Bytes(), &resp); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if resp.Name != "CCTV1" || resp.Logo != second.URL+"/CCTV1" {
		t.Fatalf("JSON 响应不对: %+v", resp)
	}
	if firstHits.Load() != 1 || secondHits.Load() != 1 {
		t.Fatal("路径式接口和 JSON 查询应复用命中和缺失结果")
	}
	if !mgr.HasLogoFallback() {
		t.Fatal("配置多模板后应启用台标回退")
	}

	// 不存在的频道 → 404
	rr404 := httptest.NewRecorder()
	h.ServeLogo(rr404, httptest.NewRequest("GET", "/api/player/logo?ch=NOTEXIST", nil))
	if rr404.Code != http.StatusNotFound {
		t.Fatalf("不存在台标应 404, got %d", rr404.Code)
	}
	// 参数缺失 → 400
	rr400 := httptest.NewRecorder()
	h.ServeLogo(rr400, httptest.NewRequest("GET", "/api/player/logo", nil))
	if rr400.Code != http.StatusBadRequest {
		t.Fatalf("缺参数应 400, got %d", rr400.Code)
	}
}

// TXT 订阅内嵌 logo= 模板（可多行）也作为对外台标接口的多来源：当前来源缺失自动
// 回退其他来源；即使频道不在订阅内，也能按外部查询名直接套用这些模板。
func TestServeLogoTxtInlineSources(t *testing.T) {
	setupLogoTest(t)

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/CCTV1" || r.URL.Path == "/未知台" {
			w.Write([]byte("PNG"))
			return
		}
		http.NotFound(w, r)
	}))
	defer second.Close()

	body := "央视,#genre#\n" +
		"logo=" + first.URL + "/{name}\n" +
		"logo=" + second.URL + "/{name}\n" +
		"CCTV1,rtsp://10.0.0.1/live/c1.smil\n"
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	defer sub.Close()

	setTestPlayer(config.PlayerConfig{Enabled: true, Subscription: sub.URL}, t)
	mgr := NewManager(&config.Cfg.Player)
	mgr.httpClient = sub.Client()
	mgr.Reload()
	h := NewHandler(mgr)

	// 订阅内频道：第一来源 404 → 第二来源命中
	rr := httptest.NewRecorder()
	h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?ch=CCTV1", nil))
	if rr.Code != http.StatusFound || rr.Header().Get("Location") != second.URL+"/CCTV1" {
		t.Fatalf("TXT 内嵌 logo 多源回退不对: code=%d loc=%q", rr.Code, rr.Header().Get("Location"))
	}
	// 订阅外频道：直接按查询名套用 TXT 的 logo= 模板
	rrOut := httptest.NewRecorder()
	h.ServeLogo(rrOut, httptest.NewRequest("GET", "/api/player/logo?ch="+url.QueryEscape("未知台"), nil))
	if rrOut.Code != http.StatusFound || rrOut.Header().Get("Location") != second.URL+"/"+url.PathEscape("未知台") {
		t.Fatalf("订阅外频道按 TXT logo 模板查询不对: code=%d loc=%q", rrOut.Code, rrOut.Header().Get("Location"))
	}
}

func TestServeLogoLocalDirAndList(t *testing.T) {
	setupLogoTest(t)

	logoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(logoDir, "CCTV1.png"), []byte("LOCALPNG"), 0644); err != nil {
		t.Fatal(err)
	}
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("央视,#genre#\nCCTV1,rtsp://10.0.0.1/live/c1.smil\n"))
	}))
	defer sub.Close()

	setTestPlayer(config.PlayerConfig{Enabled: true, Subscription: sub.URL, LogoDir: logoDir}, t)
	mgr := NewManager(&config.Cfg.Player)
	mgr.httpClient = sub.Client()
	mgr.Reload()
	h := NewHandler(mgr)

	rr := httptest.NewRecorder()
	h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?ch=CCTV1", nil))
	if rr.Code != http.StatusOK || rr.Body.String() != "LOCALPNG" {
		t.Fatalf("本地台标应直出图片: code=%d body=%q", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "image/png") {
		t.Fatalf("Content-Type 不对: %q", ct)
	}

	// 订阅里的频道按名命中本地 logo_dir
	rrOther := httptest.NewRecorder()
	h.ServeLogo(rrOther, httptest.NewRequest("GET", "/api/player/logo?ch="+url.QueryEscape("CCTV1")+"&format=json", nil))
	if rrOther.Code != http.StatusOK || !strings.Contains(rrOther.Body.String(), "/player/logo/CCTV1.png") {
		t.Fatalf("本地台标 JSON 响应不对: code=%d body=%s", rrOther.Code, rrOther.Body.String())
	}
	// 订阅之外的频道也能按文件名查询，URL 中的字面量 %20 不应再解码一次。
	if err := os.WriteFile(filepath.Join(logoDir, "A%20B.png"), []byte("PERCENT"), 0644); err != nil {
		t.Fatal(err)
	}
	path := httptest.NewRecorder()
	h.ServeLogoPath(path, httptest.NewRequest("GET", "/api/player/logo/A%2520B.png", nil))
	if path.Code != http.StatusOK || path.Body.String() != "PERCENT" {
		t.Fatalf("本地台标路径重复解码: %d %q", path.Code, path.Body.String())
	}

	// 批量清单
	rrList := httptest.NewRecorder()
	h.ServeLogos(rrList, httptest.NewRequest("GET", "/api/player/logos", nil))
	if rrList.Code != http.StatusOK {
		t.Fatalf("logos 应 200, got %d", rrList.Code)
	}
	var listResp struct {
		List []struct {
			Name string `json:"name"`
			API  string `json:"api"`
		} `json:"list"`
	}
	if err := json.Unmarshal(rrList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("logos JSON 解析失败: %v", err)
	}
	if len(listResp.List) != 1 || listResp.List[0].Name != "CCTV1" || !strings.Contains(listResp.List[0].API, "/api/player/logo?ch=CCTV1") {
		t.Fatalf("logos 清单不对: %+v", listResp)
	}
}

func TestLogoSourceOrderAndTemplate(t *testing.T) {
	first, second, third := "https://a/{id}", "https://b/{name}?ids=1,2", "https://c/{name}"
	_, txt := parseTXT([]byte("logo="+first+"\nlogo="+second), "test.txt")
	p := config.PlayerConfig{Logo: first + ";" + third, Logos: []string{second, third}}
	if got := logoSourcesWithInline(p, txt.Logos); !slices.Equal(got, []string{first, second, third}) {
		t.Fatalf("多台标来源应保序去重并保留参数中的逗号: %v", got)
	}
	if got := fillLogoTemplate(first, "CCTV/1", ""); got != "https://a/CCTV%2F1" {
		t.Fatalf("缺少 tvg-id 时应按频道名填充: %q", got)
	}
	if (&Manager{}).HasLogoFallback() {
		t.Fatal("未配置来源时不应提示前端回退")
	}
}

func TestServeLogoLookupAndUncertainSource(t *testing.T) {
	setupLogoTest(t)
	setTestPlayer(config.PlayerConfig{}, t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			w.WriteHeader(http.StatusGone)
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
		case "/image":
			if r.URL.Query().Get("id") != "sport+1" || r.URL.Query().Get("ch") != "A&B" {
				t.Errorf("台标查询参数有误: %s", r.URL)
			}
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer source.Close()
	ch := &Channel{Key: "stable", TVGID: "sport+1", Name: "A&B", TVGLogo: source.URL + "/gone"}
	m := &Manager{channels: map[string]*Channel{ch.Key: ch}, order: []*Channel{ch},
		logoTpls: []string{source.URL + "/blocked", source.URL + "/image?id={id}&ch={name}"}}
	h := NewHandler(m)
	for _, query := range []string{"key=stable", "tvg-id=sport%2B1", "id=sport%2B1", "name=A%26B"} {
		rr := httptest.NewRecorder()
		h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?"+query, nil))
		if rr.Code != http.StatusFound || rr.Header().Get("Location") != source.URL+"/image?id=sport%2B1&ch=A%26B" {
			t.Fatalf("应优先选用已探测成功的来源: %s → %d %q", query, rr.Code, rr.Header().Get("Location"))
		}
	}
	m.logoTpls = m.logoTpls[:1]
	rr := httptest.NewRecorder()
	h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?key=stable", nil))
	if rr.Header().Get("Location") != source.URL+"/blocked" {
		t.Fatalf("无已知有效来源时应保留未确定的台标: %q", rr.Header().Get("Location"))
	}
	rr = httptest.NewRecorder()
	h.ServeLogo(rr, httptest.NewRequest("GET", "/api/player/logo?key=missing", nil))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("未知频道 key 应被拒绝: %d", rr.Code)
	}
}

func TestLogoQueryCacheBoundAndCancellation(t *testing.T) {
	setupLogoTest(t)
	source := httptest.NewServer(http.NotFoundHandler())
	defer source.Close()
	cache := logoQueryCache{entries: make(map[string]logoProbeEntry)}
	for i := range maxLogoQueryEntries {
		cache.entries[fmt.Sprint(i)] = logoProbeEntry{Exists: true, At: time.Now()}
	}
	if exists, decided := cache.state(t.Context(), source.URL); exists || !decided || len(cache.entries) > maxLogoQueryEntries {
		t.Fatalf("台标缺失结果或缓存容量不符: exists=%t decided=%t len=%d", exists, decided, len(cache.entries))
	}
	if _, ok := logoProbeCache.Load(source.URL); ok {
		t.Fatal("外部查询结果不应无限增长订阅持久化缓存")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, decided := cache.state(ctx, source.URL+"/cancelled"); decided {
		t.Fatal("请求取消后不应写入探测结论")
	}
}
