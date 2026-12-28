package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/amorphobia/tv-shuttle/config"
)

const (
	releaseRepo  = "amorphobia/tv-shuttle"
	releasesAPI  = "https://api.github.com/repos/" + releaseRepo + "/releases"
	downloadBase = "https://github.com/" + releaseRepo + "/releases/download/"
	userAgent    = "TVShuttle-Updater"
)

type Release struct {
	TagName string `json:"tag_name"`
}

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// ValidReleaseTag 只允许版本标签，禁止把请求中的路径或查询参数带到下载地址。
func ValidReleaseTag(tag string) bool {
	return len(tag) <= 128 && releaseTag.MatchString(tag)
}

func BuildURL(base, target string) string {
	if len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}
	if len(target) > 0 && target[0] == '/' {
		target = target[1:]
	}
	return base + "/" + target
}

func releaseURLs(cfg config.GithubConfig, target string, officialFirst bool) []string {
	var urls []string
	if officialFirst {
		urls = append(urls, target)
	}
	if cfg.Enabled {
		if cfg.URL != "" {
			urls = append(urls, BuildURL(cfg.URL, target))
		}
		for _, base := range cfg.BackupURLs {
			if base != "" {
				urls = append(urls, BuildURL(base, target))
			}
		}
	}
	if !officialFirst {
		urls = append(urls, target)
	}
	return urls
}

func releaseGet(url string, timeout time.Duration) (*http.Response, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	client := &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		// 允许 GitHub 的附件 CDN 和加速服务跳转，拒绝切换到其他 GitHub 仓库。
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		switch strings.ToLower(req.URL.Hostname()) {
		case "github.com":
			if !strings.HasPrefix(req.URL.Path, "/"+releaseRepo+"/releases/download/") {
				return http.ErrUseLastResponse
			}
		case "api.github.com":
			if req.URL.Path != "/repos/"+releaseRepo+"/releases" {
				return http.ErrUseLastResponse
			}
		}
		return nil
	}}
	// URL 中可能包含加速令牌或临时签名，不把底层 HTTP 错误原样发回页面。
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("升级源地址无效")
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接升级源")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("升级源返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func readReleaseData(url string, timeout time.Duration, limit int64) ([]byte, error) {
	resp, err := releaseGet(url, timeout)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("升级源响应读取失败或过大")
	}
	return data, nil
}

func FetchGithubReleases(cfg config.GithubConfig) ([]Release, error) {
	var lastErr error
	for _, url := range releaseURLs(cfg, releasesAPI, false) {
		data, err := readReleaseData(url, cfg.Timeout, 8<<20)
		if err != nil {
			lastErr = err
			continue
		}
		var entries []struct {
			Release
			Prerelease bool `json:"prerelease"`
			Draft      bool `json:"draft"`
		}
		if json.Unmarshal(data, &entries) != nil || entries == nil {
			lastErr = errors.New("发布版本列表格式无效")
			continue
		}
		releases := make([]Release, 0, len(entries))
		valid := true
		for _, entry := range entries {
			// latest 是滚动开发版，即使镜像省略预发布标记也不列为升级目标。
			if entry.TagName == "latest" || entry.Prerelease || entry.Draft {
				continue
			}
			if !ValidReleaseTag(entry.TagName) {
				valid = false
				break
			}
			releases = append(releases, entry.Release)
		}
		if !valid {
			lastErr = errors.New("发布版本标签无效")
			continue
		}
		// 没有可选版本时仍返回空数组，区别于查询失败。
		return releases, nil
	}
	return nil, lastErr
}
