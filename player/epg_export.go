// SPDX-License-Identifier: MPL-2.0

package player

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// XMLTV 导出（对外 EPG 接口）：
//
//	/api/player/epg.xml     完整 XMLTV（含当前订阅频道与已加载 EPG 数据）
//	/api/player/epg.xml.gz  同一内容 gzip 压缩（可直接填到 M3U 的 x-tvg-url）
//
// 可选参数：
//
//	ch=/name=<频道名或tvg-id>  只导出指定频道（走与 /api/player/epg?ch= 相同的查询链，
//	                          兼容模板源与整份 XMLTV 源；date 缺省今天）
//	date=YYYYMMDD / YYYY-MM-DD / YYYY/MM/DD 限定某一天（完整导出时省略则输出全部已加载日期）

type xmltvDocument struct {
	XMLName       xml.Name         `xml:"tv"`
	GeneratorName string           `xml:"generator-info-name,attr,omitempty"`
	GeneratorURL  string           `xml:"generator-info-url,attr,omitempty"`
	Channels      []xmltvChannel   `xml:"channel"`
	Programmes    []xmltvProgramme `xml:"programme"`
}

type epgXMLCacheKey struct {
	base, date    string
	gzip          bool
	channels, epg uint64
}

type epgXMLCacheEntry struct {
	key  epgXMLCacheKey
	body []byte
	at   time.Time
}

const (
	epgXMLCacheTTL     = 2 * time.Minute
	epgXMLCacheEntries = 8
	epgXMLCacheBytes   = 32 << 20
)

// ServeEPGXML GET /api/player/epg.xml 与 /api/player/epg.xml.gz
func (h *Handler) ServeEPGXML(w http.ResponseWriter, r *http.Request) {
	if !h.requireToken(w, r) {
		return
	}
	q := r.URL.Query()
	channel := firstNonEmpty(strings.TrimSpace(q.Get("ch")), strings.TrimSpace(q.Get("name")))
	date := strings.TrimSpace(q.Get("date"))
	if date != "" {
		var day time.Time
		var err error
		for _, layout := range []string{"20060102", "2006-01-02", "2006/01/02"} {
			if day, err = time.Parse(layout, date); err == nil {
				break
			}
		}
		if err != nil {
			http.Error(w, "invalid date", http.StatusBadRequest)
			return
		}
		date = day.Format("20060102")
	}

	gzipOut := strings.HasSuffix(r.URL.Path, ".gz")
	var body []byte
	var err error
	if channel == "" {
		body, err = h.fullXMLTV(r, date, gzipOut)
	} else {
		body, err = encodeXMLTV(h.buildXMLTV(r.Context(), r, channel, date), gzipOut)
	}
	if err != nil {
		http.Error(w, "build xmltv failed", http.StatusInternalServerError)
		return
	}
	writeEPGXMLResponse(w, gzipOut, body)
}

// 只串行构建整表，同一时刻的重复请求直接复用结果。单台查询可能回源，不能占这把锁。
// 频道重载、EPG 更新（包括首次加载完成）都使原缓存失效；写客户端前已释放锁。
func (h *Handler) fullXMLTV(r *http.Request, date string, gzipOut bool) ([]byte, error) {
	h.epgXMLCacheMu.Lock()
	defer h.epgXMLCacheMu.Unlock()
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	key := epgXMLCacheKey{base: requestBaseURL(r), date: date, gzip: gzipOut}
	h.mgr.mu.RLock()
	key.channels = h.mgr.channelRevision
	h.mgr.mu.RUnlock()
	bank := h.mgr.EPG()
	bank.mu.RLock()
	key.epg = bank.revision
	bank.mu.RUnlock()

	size := 0
	for _, entry := range h.epgXMLCache {
		if entry.key == key && time.Since(entry.at) < epgXMLCacheTTL {
			return entry.body, nil
		}
		size += cap(entry.body)
	}
	doc := h.buildXMLTV(r.Context(), r, "", date)
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	body, err := encodeXMLTV(doc, gzipOut)
	if err != nil || cap(body) > epgXMLCacheBytes {
		return body, err
	}
	// 按实际占用字节及条数限制缓存，最早写入的优先淘汰。
	for len(h.epgXMLCache) > 0 {
		old := h.epgXMLCache[0]
		if len(h.epgXMLCache) < epgXMLCacheEntries && size+cap(body) <= epgXMLCacheBytes &&
			old.key.channels == key.channels && old.key.epg == key.epg && time.Since(old.at) < epgXMLCacheTTL {
			break
		}
		size -= cap(old.body)
		h.epgXMLCache[0] = epgXMLCacheEntry{}
		h.epgXMLCache = h.epgXMLCache[1:]
	}
	h.epgXMLCache = append(h.epgXMLCache, epgXMLCacheEntry{key: key, body: body, at: time.Now()})
	return body, nil
}

// gzip 输出直接编码到压缩流，避免同时保留整份明文与压缩结果。
func encodeXMLTV(doc *xmltvDocument, gzipOut bool) ([]byte, error) {
	var buf bytes.Buffer
	var dst io.Writer = &buf
	var zw *gzip.Writer
	if gzipOut {
		zw = gzip.NewWriter(&buf)
		dst = zw
	}
	if _, err := io.WriteString(dst, xml.Header); err != nil {
		return nil, err
	}
	if err := xml.NewEncoder(dst).Encode(doc); err != nil {
		return nil, err
	}
	if zw != nil {
		if err := zw.Close(); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

func writeEPGXMLResponse(w http.ResponseWriter, gzipOut bool, body []byte) {
	w.Header().Set("Cache-Control", "private, no-cache")
	if gzipOut {
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", `inline; filename="epg.xml.gz"`)
	} else {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Content-Disposition", `inline; filename="epg.xml"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// buildXMLTV 组装 XMLTV 文档：单频道过滤走 serveEPGQuery（模板 + XMLTV 互补）；
// 完整导出以当前订阅频道为骨架逐个匹配已加载 XMLTV 数据，不批量访问模板源，
// 并补上 XMLTV 中未被订阅覆盖的频道。
func (h *Handler) buildXMLTV(ctx context.Context, r *http.Request, chFilter, dateFilter string) *xmltvDocument {
	doc := &xmltvDocument{
		GeneratorName: "TV Shuttle",
		GeneratorURL:  requestBaseURL(r),
	}
	if chFilter != "" {
		name := chFilter
		id := name
		names := []string{name}
		var tvgID, tvgName string
		if ch := h.mgr.FindChannel(name); ch != nil {
			tvgID, tvgName = ch.TVGID, ch.TVGName
			id = firstNonEmpty(ch.TVGID, ch.TVGName, ch.Name, name)
			name = firstNonEmpty(ch.Name, ch.TVGName, name)
			names = uniqueNonEmpty([]string{name, ch.TVGName})
		}
		date := dateFilter
		if date == "" {
			date = time.Now().Format("20060102")
		}
		progs := h.serveEPGQuery(ctx, tvgID, name, date, tvgName)
		if isPlaceholderSchedule(progs) {
			progs = nil
		}
		doc.Channels = append(doc.Channels, xmltvChannel{ID: id, Names: names})
		doc.Programmes = append(doc.Programmes, convertProgrammes(id, date, progs)...)
		return doc
	}

	usedIDs := map[string]bool{}
	matchedNorm := map[string]bool{}
	addChannel := func(id string, names []string, date string, progs []Program) {
		if id == "" {
			id = firstNonEmpty(names...)
		}
		if id == "" || usedIDs[id] {
			return
		}
		usedIDs[id] = true
		if len(names) == 0 {
			names = []string{id}
		}
		doc.Channels = append(doc.Channels, xmltvChannel{ID: id, Names: names})
		doc.Programmes = append(doc.Programmes, convertProgrammes(id, date, progs)...)
	}

	chans := h.mgr.Channels()
	for _, c := range chans {
		if ctx.Err() != nil {
			return nil
		}
		keys := channelEPGKeys(c.TVGID, c.Name, c.TVGName)
		for _, n := range keys {
			if nn := normalizeChannelName(n); nn != "" {
				matchedNorm[nn] = true
			}
		}
		id := firstNonEmpty(c.TVGID, c.TVGName, c.Name)
		if usedIDs[id] {
			id = firstNonEmpty(c.Name, c.TVGName, c.TVGID, c.Key)
		}
		// 完整导出只使用已加载的 XMLTV 库（已合并多源），不在请求路径上按频道批量
		// 请求模板源：公共接口不能因一次请求放大成上千次外网抓取。模板源通过
		// ?ch= 单频道导出按需查询（serveEPGQuery 支持模板 + XMLTV 互补）。
		progs := h.mgr.EPG().ProgramsAny(keys, dateFilter)
		addChannel(id, uniqueNonEmpty([]string{c.Name, c.TVGName}), dateFilter, progs)
	}

	// 补上已加载 XMLTV 中未被订阅覆盖的频道（对外 EPG 服务可查询更多频道）。
	for _, bc := range h.mgr.EPG().Channels() {
		if ctx.Err() != nil {
			return nil
		}
		if bc.ID == "" || usedIDs[bc.ID] {
			continue
		}
		covered := false
		for _, n := range bc.Names {
			if nn := normalizeChannelName(n); nn != "" && matchedNorm[nn] {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		progs := h.mgr.EPG().Programs(bc.ID, dateFilter)
		if len(progs) == 0 {
			continue
		}
		addChannel(bc.ID, bc.Names, dateFilter, progs)
	}
	return doc
}

func channelEPGKeys(id, name string, aliases ...string) []string {
	keys := append([]string{id}, aliases...)
	return append(keys, name, stripQualitySuffix(name))
}

func convertProgrammes(channelID, date string, progs []Program) []xmltvProgramme {
	if len(progs) == 0 {
		return nil
	}
	out := make([]xmltvProgramme, 0, len(progs))
	// 同一频道内若同时有完整日期与当天时刻，按转换后的开始时间排序。
	for _, p := range progs {
		start, stop := xmltvProgrammeTimes(date, p)
		// 部分单台模板忽略 date 并返回多天数据，按节目开始日期筛选，保留跨夜节目。
		if date != "" && !strings.HasPrefix(start, date) {
			continue
		}
		item := xmltvProgramme{
			Channel: channelID,
			Start:   start,
			Stop:    stop,
			Title:   []xmltvTitle{{Value: p.Title}},
		}
		if p.Desc != "" {
			item.Desc = []xmltvTitle{{Value: p.Desc}}
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

var xmltvClockRe = regexp.MustCompile(`^(\d{1,2}):(\d{2})(?::(\d{2}))?$`)
var xmltvDigitsRe = regexp.MustCompile(`^(\d{8,14})(?:\s*([+-]\d{2}:?\d{2}|Z))?$`)

// xmltvProgrammeTimes 把内部 Program 的起止时间规范为 XMLTV 时间串
// （YYYYMMDDHHMMSS ±hhmm）。模板源常见的 "HH:MM" 结合 date 补全日期与时区；
// 只有时刻且 stop <= start 时按跨天处理（次日）。
func xmltvProgrammeTimes(date string, p Program) (start, stop string) {
	sStr, st, okS := normalizeXMLTVTime(p.Start, date)
	eStr, et, okE := normalizeXMLTVTime(p.Stop, date)
	if okS && okE && !et.After(st) && xmltvClockRe.MatchString(strings.TrimSpace(p.Stop)) {
		et = time.Date(et.Year(), et.Month(), et.Day()+1, et.Hour(), et.Minute(), et.Second(), 0, et.Location())
		eStr = et.Format("20060102150405 -0700")
	}
	return sStr, eStr
}

func normalizeXMLTVTime(raw, date string) (string, time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", time.Time{}, false
	}
	if m := xmltvClockRe.FindStringSubmatch(s); m != nil {
		d := date
		if len(d) != 8 {
			d = time.Now().Format("20060102")
		}
		hh, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		ss := 0
		if m[3] != "" {
			ss, _ = strconv.Atoi(m[3])
		}
		t := time.Date(
			atoiDefault(d[0:4]), time.Month(atoiDefault(d[4:6])), atoiDefault(d[6:8]),
			hh, mm, ss, 0, time.Local,
		)
		return t.Format("20060102150405 -0700"), t, true
	}
	if m := xmltvDigitsRe.FindStringSubmatch(s); m != nil {
		digits := m[1]
		for len(digits) < 14 {
			digits += "0"
		}
		tz := m[2]
		if tz == "" {
			if t, err := time.ParseInLocation("20060102150405", digits, time.Local); err == nil {
				return t.Format("20060102150405 -0700"), t, true
			}
			return digits, time.Time{}, false
		}
		normTZ := tz
		if normTZ == "Z" {
			normTZ = "+0000"
		}
		normTZ = strings.ReplaceAll(normTZ, ":", "")
		if t, err := time.Parse("20060102150405 -0700", digits+" "+normTZ); err == nil {
			return digits + " " + normTZ, t, true
		}
		return digits + " " + normTZ, time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.In(time.Local).Format("20060102150405 -0700"), t, true
		}
	}
	return s, time.Time{}, false
}

func atoiDefault(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// requestBaseURL 返回请求侧协议+主机（scheme://host），用于拼对外绝对地址。
func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); p == "http" || p == "https" {
		scheme = p
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}
