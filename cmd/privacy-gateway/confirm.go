package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	panelWait  = 3 * time.Second
	answerWait = 2 * time.Minute
)

// question est ce que l'utilisateur doit confirmer. Lengths liste les durées proposées, vide quand il n'y a rien à choisir.
type question struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail,omitempty"`
	Note    string   `json:"note"`
	Yes     string   `json:"yes"`
	Lengths []string `json:"lengths,omitempty"`
	Chosen  string   `json:"chosen,omitempty"`
}

type asker struct {
	home string
	app  string
}

// confirm pose la question dans le panneau de la barre des menus, sinon dans une fenêtre de macOS, et dans le terminal ailleurs. Sans réponse, c'est non.
func (a asker) confirm(q question) (length string, ok bool) {
	if runtime.GOOS != "darwin" {
		return q.Chosen, a.terminal(q)
	}
	if length, ok, asked := a.panel(q); asked {
		return length, ok
	}
	return q.Chosen, dialog(q)
}

// panel laisse l'app de la barre des menus venir chercher la question sur une prise locale : rien n'est écrit sur le disque.
func (a asker) panel(q question) (length string, ok, asked bool) {
	folder := filepath.Join(a.home, "consent")
	if os.MkdirAll(folder, 0o700) != nil {
		return "", false, false
	}
	name := make([]byte, 6)
	rand.Read(name)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(folder, hex.EncodeToString(name)+".sock"), Net: "unix"})
	if err != nil {
		return "", false, false
	}
	defer l.Close()
	l.SetDeadline(time.Now().Add(panelWait))
	var conn *net.UnixConn
	for {
		if conn, err = l.AcceptUnix(); err != nil {
			return "", false, false
		}
		if peerProgram(conn) == a.app {
			break
		}
		conn.Close()
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(answerWait))
	if json.NewEncoder(conn).Encode(q) != nil {
		return "", false, false
	}
	var answer struct {
		OK     bool   `json:"ok"`
		Length string `json:"length"`
	}
	if json.NewDecoder(conn).Decode(&answer) != nil {
		return "", false, true
	}
	return answer.Length, answer.OK, true
}

const script = `on run argv
	set answer to display dialog (item 1 of argv) with title "Passerelle Solyzon" buttons {"Refuser", item 2 of argv} default button "Refuser" cancel button "Refuser" with icon caution giving up after 120
	if gave up of answer then return "no"
	return button returned of answer
end run`

func (q question) text() string {
	parts := []string{q.Title}
	if q.Detail != "" {
		parts = append(parts, q.Detail)
	}
	for _, l := range lengths {
		if l.key == q.Chosen {
			parts = append(parts, "En clair "+l.text+".")
		}
	}
	return strings.Join(append(parts, q.Note), "\n\n")
}

func dialog(q question) bool {
	out, err := exec.Command("osascript", "-e", script, q.text(), q.Yes).Output()
	return err == nil && strings.TrimSpace(string(out)) == q.Yes
}

func (a asker) terminal(q question) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer tty.Close()
	tty.WriteString(q.text() + "\n\n" + q.Yes + " ? (oui/non) ")
	line, _ := bufio.NewReader(tty).ReadString('\n')
	return strings.TrimSpace(strings.ToLower(line)) == "oui"
}
