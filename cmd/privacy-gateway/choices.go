package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Solyzon/privacy-gateway/internal/doubts"
	"github.com/Solyzon/privacy-gateway/internal/gateway"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/service"
)

const (
	shortestValue = 3
	longestValue  = 300
	usualLength   = "1h"
)

type length struct {
	key   string
	lasts time.Duration
	text  string
}

// lengths sont les durées proposées pour un bypass, la plus courte d'abord.
var lengths = []length{
	{"15m", 15 * time.Minute, "pendant 15 minutes"},
	{usualLength, time.Hour, "pendant 1 heure"},
	{"session", 0, "jusqu'à la fin de la session"},
}

var errRefused = errors.New("refusé, rien n'a changé")

// choose range une décision de l'utilisateur. Ce qui affaiblit le masquage demande sa confirmation hors du terminal de l'agent.
func choose(svc service.Service, command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	home := fs.String("home", svc.Home, "state folder")
	lasts := fs.String("for", usualLength, "15m, 1h or session")
	all := fs.Bool("all", false, "every value")
	kind := fs.String("kind", "", "kind the value was wrongly masked as")
	pictured := fs.Bool("image", false, "value read in an image")
	var words []string
	for fs.Parse(args); fs.NArg() > 0; fs.Parse(args) {
		words, args = append(words, fs.Arg(0)), fs.Args()[1:]
	}
	list, err := gateway.OpenChoices(*home)
	if err != nil {
		return err
	}
	ask := asker{home: *home, app: svc.MenuBarProgram()}
	value := strings.TrimSpace(strings.Join(words, " "))
	switch command {
	case "bypass":
		if err := bypass(ask, list, svc.UserHome, value, *lasts); err != nil || value == "off" {
			return err
		}
		noteDoubt(*home, doubts.Entry{Reason: doubts.Bypass, Session: os.Getenv("CLAUDE_CODE_SESSION_ID")})
		return nil
	case "list":
		return printChoices(list)
	case "forget":
		return forget(ask, list, value, *all)
	}
	if err := checkValue(value); err != nil {
		return err
	}
	note := doubts.Entry{Reason: doubts.Hidden, Kind: string(mask.Private), Shape: mask.Shape(value), Sample: mask.Invented(value)}
	if *pictured {
		note.Label = "image"
	}
	choice := mask.Choice{Value: value, Added: time.Now().UnixMilli()}
	if command == "show" {
		if _, ok := ask.confirm(question{Title: "Ne plus masquer ?", Detail: value, Note: "Cette valeur partira telle quelle à Anthropic, dans toutes les sessions. Un mot de passe ou une clé reste caché.", Yes: "Ne plus masquer"}); !ok {
			return errRefused
		}
		choice.Clear, note.Reason, note.Kind = true, doubts.Shown, *kind
	}
	if err := list.Add(choice); err != nil {
		return err
	}
	noteDoubt(*home, note)
	fmt.Println(always(choice))
	return nil
}

func always(c mask.Choice) string {
	if c.Clear {
		return "jamais masqué : " + c.Value
	}
	return "toujours masqué : " + c.Value
}

func checkValue(value string) error {
	if n := utf8.RuneCountInString(value); n < shortestValue || n > longestValue || strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("une valeur de %d à %d caractères, sur une ligne, est attendue", shortestValue, longestValue)
	}
	if mask.Placeholder.MatchString(value) {
		return errors.New("ce repère n'est pas connu ici, donner la valeur elle-même")
	}
	return nil
}

func bypass(ask asker, list *gateway.Choices, userHome, word, lasts string) error {
	session := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if session == "" {
		return errors.New("à lancer depuis une session de Claude Code, par exemple avec « ! privacy-gateway bypass »")
	}
	if word == "off" {
		return stopBypass(list, session)
	}
	at := slices.IndexFunc(lengths, func(l length) bool { return l.key == lasts })
	if at < 0 || word != "" {
		return errors.New("usage : privacy-gateway bypass [--for 15m|1h|session] | bypass off")
	}
	q := question{
		Title:  "Session en clair ?",
		Detail: sessionName(userHome, session),
		Note:   "Noms, e-mails, téléphones et adresses partiront tels quels à Anthropic. Mots de passe, clés et valeurs toujours masquées restent cachés.",
		Yes:    "Activer le bypass",
		Chosen: lasts,
	}
	for _, l := range lengths {
		q.Lengths = append(q.Lengths, l.key)
	}
	chosen, ok := ask.confirm(q)
	at = slices.IndexFunc(lengths, func(l length) bool { return l.key == chosen })
	if !ok || at < 0 {
		return errRefused
	}
	now := time.Now()
	choice := mask.Choice{Session: session, Added: now.UnixMilli()}
	if lengths[at].lasts > 0 {
		choice.Until = now.Add(lengths[at].lasts).UnixMilli()
	}
	if err := list.Add(choice); err != nil {
		return err
	}
	fmt.Printf("bypass de cette session %s, fin anticipée par privacy-gateway bypass off\n", lengths[at].text)
	return nil
}

func stopBypass(list *gateway.Choices, session string) error {
	now := time.Now()
	active, err := list.Active(now)
	if err != nil {
		return err
	}
	for _, c := range active {
		if c.Bypass() && c.Session == session {
			if err := list.Forget(c, now); err != nil {
				return err
			}
		}
	}
	fmt.Println("masquage complet dans cette session")
	return nil
}

// sessionName rend le nom donné par Claude Code à une session, sinon son dossier.
func sessionName(userHome, id string) string {
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		root = filepath.Join(userHome, ".claude")
	}
	files, _ := filepath.Glob(filepath.Join(root, "sessions", "*.json"))
	for _, path := range files {
		var s struct {
			ID   string `json:"sessionId"`
			Name string `json:"name"`
		}
		if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &s) == nil && s.ID == id && s.Name != "" {
			return s.Name
		}
	}
	folder, _ := os.Getwd()
	return "Session dans " + filepath.Base(folder)
}

func forget(ask asker, list *gateway.Choices, which string, all bool) error {
	if all {
		if _, ok := ask.confirm(question{Title: "Oublier toutes les valeurs ?", Note: "Les valeurs à toujours masquer ne seront plus reconnues.", Yes: "Oublier"}); !ok {
			return errRefused
		}
		return list.Reset()
	}
	now := time.Now()
	active, err := list.Active(now)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(which)
	if err != nil || n < 1 || n > len(active) {
		return errors.New("numéro attendu, donné par privacy-gateway list")
	}
	choice := active[n-1]
	if !choice.Bypass() && !choice.Clear {
		if _, ok := ask.confirm(question{Title: "Ne plus masquer ?", Detail: choice.Value, Note: "Cette valeur ne sera plus cachée que si elle est reconnue.", Yes: "Ne plus masquer"}); !ok {
			return errRefused
		}
	}
	return list.Forget(choice, now)
}

func printChoices(list *gateway.Choices) error {
	active, err := list.Active(time.Now())
	if err != nil {
		return err
	}
	if len(active) == 0 {
		fmt.Println("aucune valeur, aucun bypass")
	}
	for i, c := range active {
		switch {
		case !c.Bypass():
			fmt.Printf("%d. %s\n", i+1, always(c))
		case c.Until > 0:
			fmt.Printf("%d. bypass de la session %.8s jusqu'à %s\n", i+1, c.Session, time.UnixMilli(c.Until).Format("15:04"))
		default:
			fmt.Printf("%d. bypass de la session %.8s\n", i+1, c.Session)
		}
	}
	return nil
}
