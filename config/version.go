package config

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

//go:embed version
var versionFile string

// Version 默认取自 version 文件。通过 -ldflags -X 显式指定的版本保持原样。
var Version string

func init() {
	if Version != "" {
		return
	}
	Version = strings.TrimSpace(versionFile)
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				Version = versionWithRevision(Version, setting.Value)
				break
			}
		}
	}
}

// 直接 go build 时使用 Go 记录的提交号，格式与 scripts/version.sh 一致。
func versionWithRevision(version, revision string) string {
	if !strings.HasSuffix(version, "-dev") || strings.Contains(version, "+") ||
		len(revision) < 7 || strings.Trim(revision, "0123456789abcdefABCDEF") != "" {
		return version
	}
	return version + "+" + strings.ToLower(revision[:7])
}
