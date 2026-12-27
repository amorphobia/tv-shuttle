package load

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/internal/rtspreplay"
	"gopkg.in/yaml.v3"
)

var (
	replayAlias = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	hostLabel   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

func validRedirectHost(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || len(host) > 253 || net.JoinHostPort(host, port) != addr {
		return false
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || port[0] == '0' {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// Validate the entire private file before publishing any new channels. Never
// return parser or filesystem errors that can include signed URLs or paths.
func loadReplayCatalog(configPath string, cfg *config.RTSPReplayConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if cfg.FirstMediaTimeout < 0 {
		return errors.New("rtsp_replay.first_media_timeout 不能为负数")
	}
	for _, addr := range cfg.RedirectHosts {
		if !validRedirectHost(addr) {
			return errors.New("rtsp_replay.redirect_hosts 必须是明确的主机名或 IP 加端口")
		}
	}
	networks, err := rtspreplay.ParseRedirectNetworks(cfg.RedirectNetworks)
	if err != nil {
		return errors.New("rtsp_replay.redirect_networks 必须逐项指定 IPv4 网段和 TCP 端口，格式为 CIDR:端口[,端口]")
	}
	path := cfg.Catalog
	if strings.TrimSpace(path) == "" {
		return errors.New("启用 RTSP 回看时必须配置 rtsp_replay.catalog")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(configPath), path)
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("无法打开 rtsp_replay.catalog")
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	var entries map[string]*string
	if dec.Decode(&entries) != nil || len(entries) == 0 || dec.Decode(new(yaml.Node)) != io.EOF {
		return errors.New("rtsp_replay.catalog 必须是单个非空 YAML 映射")
	}
	channels := make(map[string]string, len(entries))
	for alias, source := range entries {
		if !replayAlias.MatchString(alias) || source == nil || !rtspreplay.ValidSource(*source) {
			return errors.New("rtsp_replay.catalog 含无效频道名或 RTSP 地址")
		}
		channels[alias] = *source
	}
	cfg.Channels = channels
	if len(networks) > 0 {
		cfg.RedirectAllowed = networks.Allows
	}
	return nil
}
