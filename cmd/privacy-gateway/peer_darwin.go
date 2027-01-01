package main

import (
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const (
	solLocal     = 0
	localPeerPID = 2
)

// peerProgram rend le chemin du programme à l'autre bout d'une prise locale.
func peerProgram(conn *net.UnixConn) string {
	raw, err := conn.SyscallConn()
	if err != nil {
		return ""
	}
	pid := 0
	raw.Control(func(fd uintptr) { pid, _ = syscall.GetsockoptInt(int(fd), solLocal, localPeerPID) })
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("/bin/ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
