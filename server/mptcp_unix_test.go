//go:build linux || darwin

package server

import (
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func listenerSocketOption(t *testing.T, option int) int {
	t.Helper()
	ln, err := tcpListenConfig.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	raw, err := ln.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var value int
	if err := raw.Control(func(fd uintptr) {
		value, err = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, option)
	}); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestMPTCPDisabledRegressionReusePort(t *testing.T) {
	if listenerSocketOption(t, unix.SO_REUSEPORT) != 1 {
		t.Error("SO_REUSEPORT 未设置，与原 reuseport.Listen 行为不一致")
	}
}
