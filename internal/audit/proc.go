// Lit les connexions TCP et leur processus dans /proc, sous Linux.
package audit

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	established = "01"
	Listening   = "0A"
)

type Socket struct {
	Local  netip.AddrPort
	Remote netip.AddrPort
	State  string
	UID    string
	Inode  string
}

func ProcSockets(root string) ([]Socket, error) {
	var sockets []Socket
	var missing error
	read := 0
	for _, name := range []string{"tcp", "tcp6"} {
		f, err := os.Open(filepath.Join(root, "net", name))
		if errors.Is(err, fs.ErrNotExist) {
			missing = err
			continue
		}
		if err != nil {
			return nil, err
		}
		read++
		lines := bufio.NewScanner(f)
		lines.Scan()
		for lines.Scan() {
			v := strings.Fields(lines.Text())
			if len(v) < 10 {
				continue
			}
			local, err := procAddr(v[1])
			remote, err2 := procAddr(v[2])
			if err := errors.Join(err, err2); err != nil {
				return nil, errors.Join(err, f.Close())
			}
			sockets = append(sockets, Socket{Local: local, Remote: remote, State: v[3], UID: v[7], Inode: v[9]})
		}
		if err := errors.Join(lines.Err(), f.Close()); err != nil {
			return nil, err
		}
	}
	if read == 0 {
		return nil, missing
	}
	return sockets, nil
}

func procAddr(field string) (netip.AddrPort, error) {
	host, port, _ := strings.Cut(field, ":")
	raw, err := hex.DecodeString(host)
	number, err2 := strconv.ParseUint(port, 16, 16)
	if err != nil || err2 != nil || len(raw) != 4 && len(raw) != 16 {
		return netip.AddrPort{}, fmt.Errorf("adresse illisible dans /proc/net : %q", field)
	}
	for i := 0; i < len(raw); i += 4 {
		binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	addr, _ := netip.AddrFromSlice(raw)
	return netip.AddrPortFrom(addr.Unmap(), uint16(number)), nil
}

func hidden(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

// ProcConnections rend les connexions établies des processus lisibles, et celui qui écoute sur port.
func ProcConnections(root, port string) (conns []Conn, listener string, err error) {
	sockets, err := ProcSockets(root)
	if err != nil {
		return nil, "", err
	}
	byInode := map[string]Socket{}
	for _, s := range sockets {
		if s.State == established || s.State == Listening {
			byInode[s.Inode] = s
		}
	}
	processes, err := os.ReadDir(root)
	if err != nil {
		return nil, "", err
	}
	for _, process := range processes {
		pid := process.Name()
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		folder := filepath.Join(root, pid, "fd")
		files, err := os.ReadDir(folder)
		if hidden(err) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		name, err := os.ReadFile(filepath.Join(root, pid, "comm"))
		if hidden(err) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		for _, file := range files {
			link, err := os.Readlink(filepath.Join(folder, file.Name()))
			if hidden(err) {
				continue
			}
			if err != nil {
				return nil, "", err
			}
			inode, isSocket := strings.CutPrefix(link, "socket:[")
			s, known := byInode[strings.TrimSuffix(inode, "]")]
			switch {
			case !isSocket || !known:
			case s.State == established:
				conns = append(conns, Conn{PID: pid, Command: strings.TrimSpace(string(name)), Remote: s.Remote.Addr().String()})
			case strconv.Itoa(int(s.Local.Port())) == port:
				listener = pid
			}
		}
	}
	return conns, listener, nil
}
