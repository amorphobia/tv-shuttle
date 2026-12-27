package server

import (
	"testing"

	"golang.org/x/sys/unix"
)

// SO_PROTOCOL is available on Linux. An MPTCP socket would report 262.
func TestMPTCPDisabledRegressionProtocol(t *testing.T) {
	proto := listenerSocketOption(t, unix.SO_PROTOCOL)
	if proto != 0 && proto != unix.IPPROTO_TCP {
		t.Errorf("监听 socket 协议异常: %d (期望 0/TCP，262/MPTCP 为漏洞状态)", proto)
	}
}
