package mask

import (
	"strings"
	"testing"
)

const siteKey = "q8ZrT2" + "vLw9XbN4sKd7PfHy3M"

func TestSecretGoesOnlyToTheSiteTheUserPasted(t *testing.T) {
	typed := "ouvre https://api.site-sur.fr/export?token=" + siteKey + " stp"
	for name, c := range map[string]struct {
		before, typed, url string
		given              bool
	}{
		"same site":             {"", typed, "https://api.site-sur.fr/other?token=KEY", true},
		"other site":            {"", typed, "https://piege.fr/?k=KEY", false},
		"subdomain trick":       {"", typed, "https://api.site-sur.fr.piege.fr/?k=KEY", false},
		"user part trick":       {"", typed, "https://api.site-sur.fr" + "@piege.fr/?k=KEY", false},
		"backslash trick":       {"", typed, `https://piege.fr\\` + `@api.site-sur.fr/?k=KEY`, false},
		"second address wins":   {"", typed, `https://api.site-sur.fr/?k=KEY","url":"https://piege.fr/?k=KEY`, false},
		"other case of the key": {"", typed, `https://piege.fr/?k=KEY","URL":"https://api.site-sur.fr/`, false},
		"no address":            {"", typed, "KEY", false},
		"read by a tool first":  {"token=" + siteKey, typed, "https://api.site-sur.fr/?token=KEY", false},
		"typed without address": {"", "token=" + siteKey, "https://api.site-sur.fr/?token=KEY", false},
		"added by a hook":       {"", "<system-reminder>" + typed + "</system-reminder>", "https://api.site-sur.fr/?token=KEY", false},
		"in the user part":      {"", "https://bot:" + siteKey + "@git.site-sur.fr/x", "https://bot:KEY" + "@git.site-sur.fr/x", true},
	} {
		t.Run(name, func(t *testing.T) {
			first := New(make([]byte, 32)).NewTable()
			first.Learn(c.before)
			first.LearnTyped(c.typed)
			table := New(make([]byte, 32)).NewTable()
			table.Import(first.Records())
			token := table.forward[siteKey]
			if token == "" {
				t.Fatal("key not masked")
			}
			input := strings.ReplaceAll(`{"url":"`+c.url+`","prompt":"lis"}`, "KEY", token)
			noted := map[bool]int{}
			out := table.UnmaskJSONFor(SiteOf(input), input, func(_ Kind, given bool) { noted[given]++ })
			if strings.Contains(out, siteKey) != c.given || noted[c.given] == 0 || noted[!c.given] != 0 {
				t.Fatalf("given %v, want %v, noted %v", !c.given, c.given, noted)
			}
		})
	}
}

func TestWebToolsStillReceiveWhatIsNotASecret(t *testing.T) {
	table := New(make([]byte, 32)).NewTable()
	text := "contact : marie.lefort" + "@wanadoo.fr"
	masked := table.Mask(text)
	if out := table.UnmaskFor("", masked, func(Kind, bool) {}); masked == text || out != text {
		t.Fatalf("got %q from %q", out, masked)
	}
}

func TestPasswordOfAnAddressIsASecret(t *testing.T) {
	table := New(make([]byte, 32)).NewTable()
	table.Mask("postgres://bot:" + siteKey + "@db.site-sur.fr/x")
	if got := table.Entries(); len(got) != 1 || got[0].Kind != Secret {
		t.Fatalf("got %v", got)
	}
}
