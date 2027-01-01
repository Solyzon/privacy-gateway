//go:build !darwin

package main

import "net"

func peerProgram(*net.UnixConn) string { return "" }
