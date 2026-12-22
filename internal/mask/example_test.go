package mask

import (
	"strings"
	"testing"
)

func TestExamplesStayReadable(t *testing.T) {
	m := New(make([]byte, 32))
	for _, text := range []string{
		"API_KEY=your-api-key", "password: changeme", `"client_token": "test-token"`, "DB_PASSWORD=postgres",
		"0612" + "345678", "+33 6 12 " + "34 56 78", "01 99 00 " + "12 34", "06 39 98 " + "45 67", "+1 212 " + "555 0143", "06 00 00 " + "00 00",
		"jean@" + "exemple.fr", "a.b@" + "mail.example.com", "x@" + "shop.test",
	} {
		if found := m.find(text); len(found) != 0 {
			t.Errorf("%q : %+v", text, found)
		}
	}
}

func TestRealValuesNearExamplesAreMasked(t *testing.T) {
	m := New(make([]byte, 32))
	for _, text := range []string{
		"API_KEY=your-api-key-" + "8f3a91", "password: " + "changeme2026", "DB_PASSWORD=" + "girafe-violette",
		"07 00 42 " + "17 93", "jean@" + "exemple-conseil.fr", "x@" + "testeur.fr",
	} {
		if found := m.find(text); len(found) != 1 {
			t.Errorf("%q : %+v", text, found)
		}
	}
}

func TestSingleWordPasswordIsHiddenOnlyInPlace(t *testing.T) {
	word := "gira" + "fonnes"
	table := New(make([]byte, 32)).NewTable()
	out := table.Mask("DB_PASSWORD=" + word + "\n")
	if strings.Contains(out, word) {
		t.Fatalf("left in clear: %s", out)
	}
	if table.Unmask(out) != "DB_PASSWORD="+word+"\n" {
		t.Fatalf("not restored: %s", table.Unmask(out))
	}
	again := New(make([]byte, 32)).NewTable()
	again.Import(table.Records())
	for name, tbl := range map[string]*Table{"same": table, "reloaded": again} {
		if got := tbl.Mask("le " + word + "que du zoo"); got != "le "+word+"que du zoo" {
			t.Errorf("%s: ordinary word damaged: %s", name, got)
		}
	}
	older := New(make([]byte, 32)).NewTable()
	older.Import([]Record{{Kind: Secret, Value: word}})
	if got := older.Mask("le " + word); strings.Contains(got, word) {
		t.Errorf("a table written before keeps its masking, so the prompt cache holds: %s", got)
	}
}
