package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/updater"
	tsync "github.com/amorphobia/tv-shuttle/utils/sync"
)

var (
	githubWg       tsync.WaitGroup
	githubUpdateMu sync.Mutex
)

func githubUpdateConfig() config.GithubConfig {
	config.CfgMu.RLock()
	defer config.CfgMu.RUnlock()
	return config.Cfg.Github
}

// 注册 GitHub 升级接口
func RegisterGithubRoutes(mux *http.ServeMux, webPath string, cookieAuth func(http.HandlerFunc) http.HandlerFunc) {
	if webPath == "" {
		webPath = "/web/"
	}
	if webPath[len(webPath)-1] != '/' {
		webPath += "/"
	}
	githubPath := webPath + "github/"

	mux.HandleFunc(githubPath+"releases", cookieAuth(handleGithubReleases))
	mux.HandleFunc(githubPath+"update", cookieAuth(handleGithubUpdate))
	mux.HandleFunc(githubPath+"status", cookieAuth(handleGithubStatus))
}

// 获取 GitHub Releases 列表
func handleGithubReleases(w http.ResponseWriter, r *http.Request) {
	cfg := githubUpdateConfig()
	releases, err := updater.FetchGithubReleases(cfg)
	if err != nil {
		http.Error(w, fmt.Sprintf("获取版本列表失败: %v", err), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(releases)
}

// 异步升级指定版本
func handleGithubUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "需要 POST 请求", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Version string `json:"version"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !updater.ValidReleaseTag(req.Version) {
		http.Error(w, "请求参数错误", http.StatusBadRequest)
		return
	}

	// 未配置签名公钥的平台或构建仍可查询发布列表。
	if !updater.Updatable() {
		http.Error(w, "当前平台或构建未启用在线升级，请手动验证并安装发布包", http.StatusForbidden)
		return
	}

	if !githubUpdateMu.TryLock() {
		http.Error(w, "已有升级任务正在执行", http.StatusConflict)
		return
	}
	updater.SetStatus("running", fmt.Sprintf("正在升级到版本 %s", req.Version))
	updater.SetTargetVersion(req.Version)

	version := req.Version
	githubWg.Go(func() {
		defer githubUpdateMu.Unlock()
		// ⛑ 防止升级 panic 杀死整个进程
		defer func() {
			if rec := recover(); rec != nil {
				updater.SetStatus("panic", "升级过程中发生异常")
			}
		}()

		err := updater.UpdateFromGithub(githubUpdateConfig(), version)
		if err != nil {
			updater.SetStatus("error", err.Error())
			return
		}
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"message": "开始升级",
	})
}

// 获取升级状态（附带可升级标记，前端据此禁用升级操作）
func handleGithubStatus(w http.ResponseWriter, r *http.Request) {
	status := updater.GetStatus()
	resp := make(map[string]interface{}, len(status)+1)
	for k, v := range status {
		resp[k] = v
	}
	resp["updatable"] = updater.Updatable()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
