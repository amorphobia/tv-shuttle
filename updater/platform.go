package updater

import (
	_ "embed"
	"fmt"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

// 同一份清单驱动构建和客户端选包，每个目标只发布一个 ZIP。
//
//go:embed platforms.txt
var platforms string

type ArchInfo struct {
	GOOS, GOARCH, GOARM string
	Platform            string
	ZipName             string
	Executable          string
}

func GetArchInfo() (*ArchInfo, error) {
	// 运行时环境中的 GOARM 可能未设置，或与实际编译目标不同。
	var goarm string
	if runtime.GOARCH == "arm" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "GOARM" {
					goarm, _, _ = strings.Cut(setting.Value, ",")
					break
				}
			}
		}
	}
	return archInfoFor(runtime.GOOS, runtime.GOARCH, goarm)
}

func archInfoFor(goos, goarch, goarm string) (*ArchInfo, error) {
	platform := goos + "-" + goarch
	if goarch == "arm" {
		platform += "v" + goarm
	}
	if !slices.Contains(strings.Fields(platforms), platform) {
		return nil, fmt.Errorf("不支持的升级平台 %s", platform)
	}
	exe := "tv-shuttle"
	if goos == "windows" {
		exe += ".exe"
	}
	return &ArchInfo{
		GOOS: goos, GOARCH: goarch, GOARM: goarm,
		Platform: platform, ZipName: "tv-shuttle-" + platform + ".zip", Executable: exe,
	}, nil
}
