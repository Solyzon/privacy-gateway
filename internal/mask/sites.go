package mask

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// WebTools sont les outils qui envoient leur entrée à un site, sans l'accord que demande une commande.
var WebTools = map[string]bool{"WebFetch": true, "WebSearch": true}

var (
	address  = regexp.MustCompile("https?://[^\\s\"'<>`]+")
	reminder = regexp.MustCompile(`(?s)<system-reminder>.*?(?:</system-reminder>|$)`)
)

func within(spans [][]int, at int) []int {
	if i := slices.IndexFunc(spans, func(s []int) bool { return at >= s[0] && at < s[1] }); i >= 0 {
		return spans[i]
	}
	return nil
}

func siteOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	return strings.ToLower(u.Host)
}

// SiteOf rend le site visé par l'entrée JSON d'un outil, ou rien si elle n'en nomme pas un sans ambiguïté.
func SiteOf(input string) string {
	var fields map[string]any
	if json.Unmarshal([]byte(input), &fields) != nil {
		return ""
	}
	address, _ := fields["url"].(string)
	return siteOf(address)
}

// LearnTyped lit un texte de l'utilisateur : un secret vu pour la première fois dans une adresse garde le site de cette adresse.
func (t *Table) LearnTyped(text string) {
	reminders := reminder.FindAllStringIndex(text, -1)
	for _, f := range t.found(text) {
		known := t.Knows(f.Value)
		tok := t.add(f.Kind, f.Value, f.Name)
		if known || f.Kind != Secret || within(reminders, f.Start) != nil {
			continue
		}
		plain := text[:f.Start] + "x" + text[f.End:]
		if at := within(address.FindAllStringIndex(plain, -1), f.Start); at != nil {
			e := t.entries[tok]
			e.Site = siteOf(strings.TrimRight(plain[at[0]:at[1]], ".,;:!?)]}"))
			t.entries[tok] = e
		}
	}
}

// UnmaskFor remet les valeurs dans ce qui part vers un site, sauf un secret que l'utilisateur n'a pas écrit dans une adresse de ce site.
func (t *Table) UnmaskFor(site, text string, note func(kind Kind, given bool)) string {
	return t.unmask(text, plainText, forSite(site, note))
}

func (t *Table) UnmaskJSONFor(site, text string, note func(kind Kind, given bool)) string {
	return t.unmask(text, jsonEscaped, forSite(site, note))
}

func forSite(site string, note func(Kind, bool)) func(Entry) bool {
	return func(e Entry) bool {
		given := e.Kind != Secret || site != "" && e.Site == site
		note(e.Kind, given)
		return given
	}
}
