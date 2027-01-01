package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/doubts"
	"github.com/Solyzon/privacy-gateway/internal/gateway"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/service"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const (
	remoteWait = 5 * time.Minute
	// remoteRun reçoit ce binaire sur son entrée, l'exécute sur l'autre Mac et l'y efface : le rejeu y essaie une version pas encore publiée.
	remoteRun = `f=$(mktemp) && cat > "$f" && chmod 700 "$f" && "$f" doubts %s --json; code=$?; rm -f "$f"; exit $code`
)

var doubtNames = map[string]string{
	mask.ColumnDoubt:   "colonne lisible",
	mask.CellDoubt:     "case lisible",
	mask.SentenceDoubt: "nom en phrase",
	mask.ImageDoubt:    "lecture d'image",
	doubts.Hidden:      "caché à la main",
	doubts.Shown:       "masqué à tort",
	doubts.Bypass:      "bypass",
	doubts.Unknown:     "repère inconnu",
}

type hosts []string

func (h *hosts) String() string { return strings.Join(*h, ",") }

func (h *hosts) Set(v string) error {
	if v == "" || strings.HasPrefix(v, "-") {
		return errors.New("machine attendue, telle que ssh la connaît")
	}
	*h = append(*h, v)
	return nil
}

func showDoubts(svc service.Service, args []string) error {
	fs := flag.NewFlagSet("doubts", flag.ExitOnError)
	home := fs.String("home", svc.Home, "state folder")
	asJSON := fs.Bool("json", false, "machine output")
	var with hosts
	fs.Var(&with, "with", "other Mac to read through ssh, repeatable")
	replay := len(args) > 0 && args[0] == "replay"
	if replay {
		args = args[1:]
	}
	fs.Parse(args)
	if fs.NArg() > 0 {
		return errors.New("doubts [replay] [--with machine] [--json]")
	}
	machine, _ := os.Hostname()
	machine, _, _ = strings.Cut(machine, ".")
	if replay {
		return replayDoubts(svc, *home, machine, with, *asJSON)
	}
	all, err := doubts.Read(*home)
	if err != nil {
		return err
	}
	lines := doubts.Group(machine, all)
	for _, host := range with {
		var theirs []doubts.Line
		if err := askHost(host, "", &theirs); err != nil {
			return err
		}
		lines = doubts.Merge(lines, theirs)
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(lines)
	}
	if len(lines) == 0 {
		fmt.Println("aucun doute noté")
	}
	for _, l := range lines {
		printDoubt(l)
		for row := range strings.Lines(l.Sample) {
			fmt.Println("    " + strings.TrimRight(row, "\n"))
		}
	}
	return nil
}

func printDoubt(l doubts.Line) {
	title := l.Kind
	if l.Label != "" {
		title += " « " + l.Label + " »"
	}
	fmt.Printf("%-16s %-28s %-24s %d fois, %d endroits, %s, vu le %s en %s\n", doubtNames[l.Reason], title, l.Shape, l.Count, l.Places, strings.Join(l.Machines, " et "), time.UnixMilli(l.At).Format("02/01 15:04"), l.Version)
}

func replayDoubts(svc service.Service, home, machine string, with hosts, asJSON bool) error {
	ctx := context.Background()
	reader := vision.Beside(home)
	defer reader.Close()
	if reader.Available() {
		if err := reader.Warm(); err != nil {
			return err
		}
	}
	all, err := gateway.ReplayDoubts(ctx, home, machine, svc.ClaudeDirs(), reader)
	if err != nil {
		return err
	}
	for _, host := range with {
		var theirs []gateway.Replayed
		if err := askHost(host, "replay", &theirs); err != nil {
			return err
		}
		all = append(all, theirs...)
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(all)
	}
	fixed, still, gone, more := 0, 0, 0, 0
	for _, r := range all {
		printDoubt(r.Line)
		fmt.Printf("    corrigé %d, toujours là %d, texte disparu %d", r.Fixed, r.Still, r.Gone)
		if r.More > 0 {
			fmt.Printf(", %d masquages en plus à vérifier", r.More)
		}
		fmt.Println()
		fixed, still, gone, more = fixed+r.Fixed, still+r.Still, gone+r.Gone, more+r.More
	}
	fmt.Printf("version %s : %d corrigés, %d toujours là, %d disparus, %d masquages en plus à vérifier\n", version, fixed, still, gone, more)
	return nil
}

func askHost(host, action string, into any) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.Open(self)
	if err != nil {
		return err
	}
	defer program.Close()
	ctx, stop := context.WithTimeout(context.Background(), remoteWait)
	defer stop()
	command := exec.CommandContext(ctx, "ssh", "-o", "ConnectTimeout=8", "-o", "BatchMode=yes", host, fmt.Sprintf(remoteRun, action))
	var failure bytes.Buffer
	command.Stdin, command.Stderr = program, &failure
	out, err := command.Output()
	if err != nil {
		return fmt.Errorf("%s : %w %s", host, err, strings.TrimSpace(failure.String()))
	}
	return json.Unmarshal(out, into)
}

// noteDoubt garde la trace d'une décision de l'utilisateur, qui dit mieux que toute règle où la détection s'est trompée.
func noteDoubt(home string, e doubts.Entry) {
	now := time.Now()
	store, err := doubts.Open(home, now)
	if err == nil {
		e.At, e.Version, e.Count = now.UnixMilli(), version, 1
		err = store.Add(e)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "doutes :", err)
	}
}
