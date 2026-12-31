// SPDX-License-Identifier: MPL-2.0

package player

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// 对外台标接口：按频道名 / tvg-id / key 解析台标，输出图片（本地文件直出、外链 302）
// 或 JSON。优先直出本地文件，外链按频道自带地址、订阅和配置模板的顺序探测。

type logoResolution struct {
	localFile string // 本地台标文件名（位于当前 logo_dir）
	url       string // 外部台标地址
	name      string // 回显频道名
}

// ServeLogo GET /api/player/logo?ch=<频道名或tvg-id>&format=json
// 支持 ch / name / id / tvg-id 参数及 key 参数（与 /api/player/epg 一致）。
func (h *Handler) ServeLogo(w http.ResponseWriter, r *http.Request) {
	if !h.requireToken(w, r) {
		return
	}
	q := r.URL.Query()
	key := strings.TrimSpace(q.Get("key"))
	name := firstNonEmpty(
		strings.TrimSpace(q.Get("ch")),
		strings.TrimSpace(q.Get("name")),
		strings.TrimSpace(q.Get("id")),
		strings.TrimSpace(q.Get("tvg-id")),
	)
	if key == "" && name == "" {
		http.Error(w, "ch/name/key required", http.StatusBadRequest)
		return
	}
	h.serveLogo(w, r, key, name, q.Get("format"))
}

// ServeLogoPath GET /api/player/logo/<频道名>[.png] → 与 /api/player/logo?ch= 等价，
// 兼容外部播放器把台标模板写成 http://<host>/api/player/logo/{name}.png 的用法。
func (h *Handler) ServeLogoPath(w http.ResponseWriter, r *http.Request) {
	if !h.requireToken(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/player/logo/")
	rest = strings.Trim(rest, "/")
	if rest == "" {
		http.Error(w, "ch required", http.StatusBadRequest)
		return
	}
	// URL.Path 已由 net/http 解码，保留频道名里字面的 %xx。
	name := stripLogoExt(strings.TrimSpace(rest))
	if name == "" {
		http.Error(w, "ch required", http.StatusBadRequest)
		return
	}
	h.serveLogo(w, r, "", name, r.URL.Query().Get("format"))
}

// stripLogoExt 去掉路径式接口末尾的常见图片扩展名（CCTV1.png → CCTV1）。
func stripLogoExt(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".ico", ".bmp":
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	return name
}

// ServeLogos GET /api/player/logos → 当前订阅全部频道台标清单（JSON 批量接口）。
func (h *Handler) ServeLogos(w http.ResponseWriter, r *http.Request) {
	if !h.requireToken(w, r) {
		return
	}
	chans := h.mgr.Channels()
	base := requestBaseURL(r)
	type logoItem struct {
		Key     string `json:"key"`
		Name    string `json:"name"`
		Group   string `json:"group"`
		TVGID   string `json:"tvgId"`
		TVGName string `json:"tvgName"`
		Logo    string `json:"logo"` // 频道已解析出的台标（本地路径或外部地址）
		API     string `json:"api"`  // 对外台标接口地址（按频道名查询，外部可直接引用）
	}
	out := make([]logoItem, 0, len(chans))
	for _, c := range chans {
		out = append(out, logoItem{
			Key:     c.Key,
			Name:    c.Name,
			Group:   c.Group,
			TVGID:   c.TVGID,
			TVGName: c.TVGName,
			Logo:    c.TVGLogo,
			API:     base + "/api/player/logo?ch=" + url.QueryEscape(c.Name),
		})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, map[string]interface{}{"list": out})
}

// serveLogo 公共解析/输出逻辑；format=json 时返回解析结果 JSON，否则本地图片直出、
// 外链 302 跳转。
func (h *Handler) serveLogo(w http.ResponseWriter, r *http.Request, key, name, format string) {
	if len(name) > 512 {
		http.Error(w, "channel name too long", http.StatusBadRequest)
		return
	}
	var channel *Channel
	if key != "" {
		channel = h.mgr.GetByKey(key)
		if channel == nil {
			http.Error(w, "channel not found", http.StatusForbidden)
			return
		}
		if name == "" {
			name = channel.Name
		}
	} else {
		channel = h.mgr.FindChannel(name)
	}
	ctx, cancel := context.WithTimeout(r.Context(), logoProbeTimeout)
	defer cancel()
	res, ok := h.resolveLogo(ctx, channel, name)
	if !ok {
		http.Error(w, "logo not found", http.StatusNotFound)
		return
	}
	if strings.EqualFold(format, "json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		logo := res.url
		if res.localFile != "" {
			logo = requestBaseURL(r) + "/player/logo/" + url.PathEscape(res.localFile)
		}
		writeJSON(w, map[string]interface{}{
			"name": res.name,
			"logo": logo,
		})
		return
	}
	if res.localFile != "" {
		h.serveLocalLogo(w, r, res.localFile)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=14400, must-revalidate")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, res.url, http.StatusFound)
}

// resolveLogo 先匹配本地图片，再按顺序探测外链。
func (h *Handler) resolveLogo(ctx context.Context, channel *Channel, reqName string) (logoResolution, bool) {
	display := reqName
	if channel != nil && channel.Name != "" {
		display = channel.Name
	}
	res := logoResolution{name: display}
	p := readPlayerCfg()

	// 候选频道名（本地目录/模板填充用）：用户传入名优先，其次频道正式名/tvg 属性。
	names := make([]string, 0, 5)
	addName := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	addName(reqName)
	if channel != nil {
		addName(channel.Name)
		addName(stripQualitySuffix(channel.Name))
		addName(channel.TVGName)
		addName(channel.TVGID)
	}
	if len(names) == 0 {
		return res, false
	}
	primary := firstNonEmpty(display, names[0])
	var tvgID string
	if channel != nil {
		tvgID = channel.TVGID
	}

	// 外部候选按优先级排列：频道自带 tvg-logo → 多台标模板。
	var external []string
	seen := make(map[string]bool)
	addExternal := func(u string) {
		u = strings.TrimSpace(u)
		if len(u) > 8192 || seen[u] {
			return
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return
		}
		seen[u] = true
		external = append(external, u)
	}

	// 1) 频道自身 tvg-logo（本地路由直出，外链候选）
	if channel != nil && channel.TVGLogo != "" {
		logo := channel.TVGLogo
		if strings.HasPrefix(logo, "/player/logo/") {
			file := strings.TrimPrefix(logo, "/player/logo/")
			if f, err := url.PathUnescape(file); err == nil {
				if fileExistsInLogoDir(p.LogoDir, f) {
					res.localFile = f
					return res, true
				}
			}
		} else {
			addExternal(logo)
		}
	}

	// 2) 本地 logo_dir：<频道名>.<图片扩展>
	if file := findLocalLogo(p.LogoDir, names); file != "" {
		res.localFile = file
		return res, true
	}

	// 3) 多台标模板：订阅内嵌 logo=（TXT/多文件）+ 配置 player.logo / player.logos，
	//    按序探测，当前来源缺失自动回退下一个。
	tpls := h.mgr.LogoTemplates()
	if len(tpls) == 0 {
		tpls = logoSources(p)
	}
	for _, tpl := range tpls {
		// 外部查询只能填充固定来源的路径和参数，不允许频道名控制目标主机。
		if source, err := url.Parse(tpl); err != nil || source.Hostname() == "" {
			continue
		}
		addExternal(fillLogoTemplate(tpl, primary, tvgID))
	}

	// 探测选择：命中/确认存在优先；404/410 跳过并回退下一个；不确定（403/5xx/网络）
	// 作为兜底候选，避免因源站风控对服务端 IP 的差异对待而把可用台标判死。
	var fallback string
	for _, u := range external {
		exists, decided := h.mgr.logoCache.state(ctx, u)
		if decided {
			if exists {
				res.url = u
				return res, true
			}
			continue
		}
		if fallback == "" {
			fallback = u
		}
		if ctx.Err() != nil {
			break
		}
	}
	if fallback != "" {
		res.url = fallback
		return res, true
	}
	return res, false
}

// 复用订阅已有结论。外部查询名不受频道表限制，另用有界内存缓存，
// 避免任意查询增长订阅缓存或每次探测都重写整个磁盘文件。
type logoQueryCache struct {
	mu      sync.Mutex
	entries map[string]logoProbeEntry
}

const maxLogoQueryEntries = 2048

var logoQuerySlots = make(chan struct{}, logoProbeConcurrency)

func (c *logoQueryCache) state(ctx context.Context, u string) (exists, decided bool) {
	loadLogoProbeCache()
	if e, ok := logoProbeCache.Load(u); ok {
		if ent, ok2 := e.(logoProbeEntry); ok2 && time.Since(ent.At) < logoProbeTTL(ent.Exists) {
			return ent.Exists, true
		}
	}
	c.mu.Lock()
	entry, ok := c.entries[u]
	c.mu.Unlock()
	if ok && time.Since(entry.At) < logoProbeTTL(entry.Exists) {
		return entry.Exists, true
	}
	select {
	case logoQuerySlots <- struct{}{}:
		defer func() { <-logoQuerySlots }()
	case <-ctx.Done():
		return false, false
	}
	exists, decided = probeLogoExistsContext(ctx, getLogoProbeClient(), "", u)
	if decided {
		c.mu.Lock()
		if c.entries == nil {
			c.entries = make(map[string]logoProbeEntry)
		}
		if len(c.entries) >= maxLogoQueryEntries {
			for key := range c.entries {
				delete(c.entries, key)
				break
			}
		}
		c.entries[u] = logoProbeEntry{Exists: exists, At: time.Now()}
		c.mu.Unlock()
	}
	return exists, decided
}

// findLocalLogo 在 logo_dir 中按候选频道名查找 <名称>.<图片扩展>，返回实际文件名。
func findLocalLogo(dir string, names []string) string {
	if dir == "" {
		return ""
	}
	// 请求时只检查固定数量的候选文件，不重新遍历整个台标目录。
	for _, n := range names {
		for _, ext := range logoExtensions {
			if f := n + ext; fileExistsInLogoDir(dir, f) {
				return f
			}
		}
	}
	return ""
}

// fileExistsInLogoDir 校验 logo_dir 下的文件名存在且为普通文件（拒绝路径穿越）。
func fileExistsInLogoDir(dir, name string) bool {
	if dir == "" || !filepath.IsLocal(name) || !slices.Contains(logoExtensions, strings.ToLower(filepath.Ext(name))) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return false
	}
	st, err := os.Lstat(filepath.Join(dir, name))
	return err == nil && st.Mode().IsRegular()
}

// serveLocalLogo 输出 logo_dir 下的本地台标文件，带 4h 缓存与条件校验。
func (h *Handler) serveLocalLogo(w http.ResponseWriter, r *http.Request, name string) {
	p := readPlayerCfg()
	if !fileExistsInLogoDir(p.LogoDir, name) {
		http.Error(w, "logo not found", http.StatusNotFound)
		return
	}
	f, err := os.OpenInRoot(p.LogoDir, name)
	if err != nil {
		http.Error(w, "logo not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.Error(w, "logo not found", http.StatusNotFound)
		return
	}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=14400, must-revalidate")
	http.ServeContent(w, r, name, st.ModTime(), f)
}
