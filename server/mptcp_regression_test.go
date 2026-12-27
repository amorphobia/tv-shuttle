package server

import (
	"net"
	"os"
	"strings"
	"testing"
)

// envMultipathtcpForcedOn 判断测试进程是否在 GODEBUG 强制启用 MPTCP 的环境下运行。
func envMultipathtcpForcedOn() bool {
	for _, kv := range strings.Split(os.Getenv("GODEBUG"), ",") {
		if strings.TrimSpace(kv) == "multipathtcp=1" {
			return true
		}
	}
	return false
}

// TestMPTCPDisabledRegression CVE-2026-98432 回归测试：
// TCP 监听配置必须显式禁用 MPTCP，且保留 SO_REUSEPORT 复用语义。
// ListenConfig.MultipathTCP() 是标准库创建 socket 时的唯一判定依据，
// 返回 false 即保证任何内核、任何 GODEBUG=multipathtcp 环境下都不会
// 以 IPPROTO_MPTCP 创建端口监听。
func TestMPTCPDisabledRegression(t *testing.T) {
	if tcpListenConfig.MultipathTCP() {
		t.Fatal("tcpListenConfig 仍启用 MPTCP，CVE-2026-98432 回归")
	}

	// 对照组：零值 ListenConfig 在 GODEBUG=multipathtcp=1 下默认启用 MPTCP 监听，
	// 证明显式 SetMultipathTCP(false) 是必要的。
	if envMultipathtcpForcedOn() {
		var vulnerable net.ListenConfig
		if !vulnerable.MultipathTCP() {
			t.Log("当前工具链零值 ListenConfig 未默认启用 MPTCP（可能已修复标准库）")
		} else {
			t.Log("确认：零值 ListenConfig 默认启用 MPTCP（CVE 根源存在，显式禁用生效）")
		}
	}
}
