package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcSeesAgentsThatGoAroundTheGateway(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	row := func(local, remote, state, inode string) string {
		return "   0: " + local + " " + remote + " " + state + " 00000000:00000000 00:00000000 00000000  1000        0 " + inode + " 1\n"
	}
	write("net/tcp", "header\n"+
		row("0100007F:2253", "00000000:0000", "0A", "1")+
		row("0200000A:C350", "0A684FA0:01BB", "01", "2")+
		row("0200000A:C351", "0A684FA0:01BB", "01", "3"))
	write("net/tcp6", "header\n"+
		row("0000000000000000FFFF00000200000A:C352", "0000000000000000FFFF00000B684FA0:01BB", "01", "4"))
	for pid, process := range map[string]struct {
		comm   string
		inodes []string
	}{"10": {"pg", []string{"1", "2"}}, "20": {"claude", []string{"3", "4"}}, "30": {"claude", []string{"9"}}} {
		write(pid+"/comm", process.comm+"\n")
		os.MkdirAll(filepath.Join(root, pid, "fd"), 0o700)
		for _, inode := range process.inodes {
			if err := os.Symlink("socket:["+inode+"]", filepath.Join(root, pid, "fd", inode)); err != nil {
				t.Fatal(err)
			}
		}
	}
	hidden := filepath.Join(root, "30", "fd")
	os.Chmod(hidden, 0)
	defer os.Chmod(hidden, 0o700)

	conns, listener, err := ProcConnections(root, "8787")
	if err != nil {
		t.Fatal(err)
	}
	e := healthy(t)
	e.GatewayPID = listener
	e.Connections = func() ([]Conn, error) { return conns, nil }
	e.AnthropicIPs = func() ([]string, error) { return []string{"160.79.104.10", "160.79.104.11"}, nil }
	var detail string
	for _, f := range Run(e) {
		if f.Check == "bypass" {
			detail = f.Detail
		}
	}
	seen := map[Conn]bool{}
	for _, c := range conns {
		seen[c] = true
	}
	if !seen[Conn{"20", "claude", "160.79.104.10"}] || !seen[Conn{"20", "claude", "160.79.104.11"}] {
		t.Fatalf("got %+v", conns)
	}
	if listener != "10" || !strings.Contains(detail, "Claude Code (pid 20)") || strings.Contains(detail, "pid 10") {
		t.Fatal(listener, detail)
	}
}
