// SPDX-License-Identifier: MPL-2.0

package player

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestServeEPGXMLExport(t *testing.T) {
	src := `<tv>` +
		`<channel id="a1"><display-name lang="zh">CCTV1</display-name></channel>` +
		`<channel id="a2"><display-name lang="zh">CCTV2</display-name></channel>` +
		`<programme channel="a1" start="20260901080000 +0800" stop="20260901090000 +0800"><title>朝闻天下</title><desc>早间新闻</desc></programme>` +
		`<programme channel="a1" start="20260901190000 +0800" stop="20260901200000 +0800"><title>新闻联播</title></programme>` +
		`<programme channel="a2" start="20260901100000 +0800" stop="20260901110000 +0800"><title>经济半小时</title></programme>` +
		`</tv>`
	bank := NewEPGBank()
	installXMLTV(t, bank, src)
	mgr := &Manager{
		epg:      bank,
		order:    []*Channel{{Key: "k1", Name: "CCTV1", TVGID: "a1", Group: "央视"}},
		channels: map[string]*Channel{"k1": {Key: "k1", Name: "CCTV1", TVGID: "a1", Group: "央视"}},
	}
	h := &Handler{mgr: mgr}

	// 完整 XML
	rr := httptest.NewRecorder()
	h.ServeEPGXML(rr, httptest.NewRequest("GET", "/api/player/epg.xml", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("epg.xml 应 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/xml") {
		t.Fatalf("Content-Type 不对: %q", ct)
	}
	xmlBody := rr.Body.String()
	for _, want := range []string{
		`<tv generator-info-name="TV Shuttle"`, `<channel id="a1">`, `<display-name>CCTV1</display-name>`,
		`<channel id="a2">`, `<display-name>CCTV2</display-name>`,
		`<programme channel="a1" start="20260901080000 +0800" stop="20260901090000 +0800"><title>朝闻天下</title><desc>早间新闻</desc></programme>`,
		`<programme channel="a2"`, `经济半小时`,
	} {
		if !strings.Contains(xmlBody, want) {
			t.Fatalf("XMLTV 缺少 %q:\n%s", want, xmlBody)
		}
	}
	// 导出的 XML 可被自身解析链重新解析
	if _, ok := parseEPGDataset([]byte(xmlBody)); !ok {
		t.Fatalf("导出的 XMLTV 无法重新解析: %s", xmlBody)
	}

	// gzip 接口
	rrGz := httptest.NewRecorder()
	h.ServeEPGXML(rrGz, httptest.NewRequest("GET", "/api/player/epg.xml.gz", nil))
	if rrGz.Code != http.StatusOK {
		t.Fatalf("epg.xml.gz 应 200, got %d", rrGz.Code)
	}
	if ct := rrGz.Header().Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("gzip Content-Type 不对: %q", ct)
	}
	zr, err := gzip.NewReader(bytes.NewReader(rrGz.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip 解压失败: %v", err)
	}
	plain, err := io.ReadAll(zr)
	zr.Close()
	if err != nil {
		t.Fatalf("gzip 读取失败: %v", err)
	}
	if string(plain) != xmlBody {
		t.Fatalf("gzip 内容应与明文一致")
	}

	// date 过滤
	rrDate := httptest.NewRecorder()
	h.ServeEPGXML(rrDate, httptest.NewRequest("GET", "/api/player/epg.xml?date=20260902", nil))
	if rrDate.Code != http.StatusOK {
		t.Fatalf("date 过滤应 200, got %d", rrDate.Code)
	}
	if strings.Contains(rrDate.Body.String(), "<programme") {
		t.Fatalf("9/2 无节目不应输出 programme: %s", rrDate.Body.String())
	}

	// 单频道查询（走模板源，时刻自动补日期与时区）
	tpl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("date") != "2026-09-01" {
			t.Errorf("模板 date 应 YYYY-MM-DD: %q", r.URL.Query().Get("date"))
		}
		w.Write([]byte(`<tv><programme start="08:00" stop="09:30" channel="1"><title>北京新闻</title></programme></tv>`))
	}))
	defer tpl.Close()
	mgr2 := &Manager{
		epgSource: EPGSource{Type: "template", URL: tpl.URL + "?ch={name}&date={date}"},
		epgTpls:   []string{tpl.URL + "?ch={name}&date={date}"},
		epg:       NewEPGBank(),
	}
	h2 := &Handler{mgr: mgr2, stream: tpl.Client()}
	rrCh := httptest.NewRecorder()
	h2.ServeEPGXML(rrCh, httptest.NewRequest("GET", "/api/player/epg.xml?ch="+url.QueryEscape("北京卫视")+"&date=20260901", nil))
	if rrCh.Code != http.StatusOK {
		t.Fatalf("单频道 xml 应 200, got %d body=%s", rrCh.Code, rrCh.Body.String())
	}
	bodyCh := rrCh.Body.String()
	// 时区随运行环境（CI 为 UTC，本地常为 +0800），只校验日期时刻与分隔符
	if !strings.Contains(bodyCh, `start="20260901080000 `) || !strings.Contains(bodyCh, `stop="20260901093000 `) ||
		!strings.Contains(bodyCh, `北京新闻`) || !strings.Contains(bodyCh, `<channel id="北京卫视">`) {
		t.Fatalf("单频道 XMLTV 时间/频道不对:\n%s", bodyCh)
	}
}

func TestXMLTVProgrammeTimesCrossDay(t *testing.T) {
	start, stop := xmltvProgrammeTimes("20260901", Program{Start: "23:30", Stop: "00:30", Title: "跨天"})
	if !strings.HasPrefix(start, "20260901233000 ") {
		t.Fatalf("start 不对: %q", start)
	}
	if !strings.HasPrefix(stop, "20260902003000") {
		t.Fatalf("跨天 stop 应为次日: %q", stop)
	}
}

// 完整导出不得在请求路径批量抓取模板源（公共接口防放大）；单频道 ?ch= 才按需查模板。
func TestEPGXMLFullExportNoTemplateAmplification(t *testing.T) {
	var hits int32
	tpl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Query().Get("ch") != "模板台" {
			t.Errorf("按 tvg-id 查询时模板应收到频道名，收到 %q", r.URL.Query().Get("ch"))
		}
		w.Write([]byte(`<tv><programme start="08:00" stop="09:00" channel="1"><title>模板节目</title></programme>` +
			`<programme start="20260902080000" stop="20260902090000" channel="1"><title>次日节目</title></programme></tv>`))
	}))
	defer tpl.Close()
	tplURL := tpl.URL + "?ch={name}&date={date}"
	mgr := &Manager{
		epgSource: EPGSource{Type: "template", URL: tplURL},
		epgTpls:   []string{tplURL},
		epg:       NewEPGBank(),
		order:     []*Channel{{Key: "k1", Name: "模板台", TVGID: "template-id", Group: "默认"}},
	}
	h := &Handler{mgr: mgr, stream: tpl.Client()}
	rr := httptest.NewRecorder()
	h.ServeEPGXML(rr, httptest.NewRequest("GET", "/api/player/epg.xml", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("全量导出应 200, got %d", rr.Code)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("完整导出不应批量请求模板源, hits=%d", hits)
	}
	rrCh := httptest.NewRecorder()
	h.ServeEPGXML(rrCh, httptest.NewRequest("GET", "/api/player/epg.xml?ch=template-id&date=20260901", nil))
	if rrCh.Code != http.StatusOK || atomic.LoadInt32(&hits) != 1 || !strings.Contains(rrCh.Body.String(), "模板节目") || strings.Contains(rrCh.Body.String(), "次日节目") {
		t.Fatalf("单频道导出应能查询模板源: code=%d hits=%d body=%s", rrCh.Code, hits, rrCh.Body.String())
	}
}

func TestEPGXMLDifferentSourceIDs(t *testing.T) {
	bank := NewEPGBank()
	installXMLTV(t, bank,
		`<tv><channel id="one"><display-name>News</display-name></channel>`+
			`<programme channel="one" start="20260901080000" stop="20260901090000"><title>早间</title></programme></tv>`,
		`<tv><channel id="two"><display-name>新闻台</display-name></channel>`+
			`<programme channel="two" start="20260901180000" stop="20260901190000"><title>晚间</title></programme></tv>`)
	ch := &Channel{Key: "k", TVGID: "sub-id", TVGName: "News", Name: "新闻台"}
	h := &Handler{mgr: &Manager{epg: bank, order: []*Channel{ch}, channels: map[string]*Channel{"k": ch}}}
	for _, query := range []string{"", "&ch=sub-id", "&name=News", "&ch=" + url.QueryEscape("新闻台")} {
		rec := httptest.NewRecorder()
		h.ServeEPGXML(rec, httptest.NewRequest("GET", "/api/player/epg.xml?date=2026/09/01"+query, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Count(body, `<programme channel="sub-id"`) != 2 ||
			strings.Count(body, "<programme ") != 2 || !strings.Contains(body, "早间") || !strings.Contains(body, "晚间") {
			t.Errorf("异源频道合并不符 (%s): %s", query, body)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeEPG(rec, httptest.NewRequest("GET", "/api/player/epg?key=k&date=20260901", nil))
	if !strings.Contains(rec.Body.String(), "早间") || !strings.Contains(rec.Body.String(), "晚间") {
		t.Errorf("内部查询与 XMLTV 不一致: %s", rec.Body)
	}
}

func TestEPGXMLCache(t *testing.T) {
	bank := NewEPGBank()
	mgr := &Manager{epg: bank}
	h := &Handler{mgr: mgr}
	get := func(target string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeEPGXML(rec, httptest.NewRequest("GET", target, nil))
		if rec.Code != want {
			t.Fatalf("%s: got %d, want %d", target, rec.Code, want)
		}
		if want == http.StatusOK && rec.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("不应允许共享缓存: %v", rec.Header())
		}
		return rec.Body.String()
	}
	const endpoint = "https://tv.example/api/player/epg.xml"
	get(endpoint+"?date=2026-02-29", http.StatusBadRequest)
	get(endpoint+"?date=invalid", http.StatusBadRequest)
	if len(h.epgXMLCache) != 0 {
		t.Fatal("非法日期不应进入缓存")
	}
	get(endpoint, http.StatusOK)
	installXMLTV(t, bank, `<tv><programme channel="a" start="20260901080000" stop="20260901090000"><title>新节目</title></programme></tv>`)
	if !strings.Contains(get(endpoint, http.StatusOK), "新节目") {
		t.Fatal("EPG 首次加载后仍命中空缓存")
	}
	mgr.mu.Lock()
	mgr.order = []*Channel{{TVGID: "a", Name: "新频道"}}
	mgr.channelRevision++
	mgr.mu.Unlock()
	got := get(endpoint, http.StatusOK)
	if !strings.Contains(got, "新频道") || get(endpoint, http.StatusOK) != got || len(h.epgXMLCache) != 1 {
		t.Fatalf("频道刷新或缓存复用失败: %s", got)
	}
	h.epgXMLCache[0].at = time.Now().Add(-epgXMLCacheTTL)
	get(endpoint, http.StatusOK)
	if len(h.epgXMLCache) != 1 || time.Since(h.epgXMLCache[0].at) >= epgXMLCacheTTL {
		t.Fatal("未刷新过期缓存")
	}
	if !strings.Contains(get("http://other.example/api/player/epg.xml", http.StatusOK), `generator-info-url="http://other.example"`) {
		t.Fatal("缓存混用主机")
	}
	for i := 0; i < epgXMLCacheEntries+2; i++ {
		get(endpoint+"?date="+time.Date(2026, 9, i+1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), http.StatusOK)
	}
	if len(h.epgXMLCache) > epgXMLCacheEntries {
		t.Fatal("缓存条数超限")
	}
}
