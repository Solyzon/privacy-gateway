package mask

import (
	"testing"
	"time"
)

func linkedTable() *Table {
	t := testMasker().NewTable()
	t.Link(time.Now())
	return t
}

func head(tok string) string { return tok[:len(tok)-4] }

func TestSameValueWrittenDifferentlySharesItsFirstDigits(t *testing.T) {
	table := linkedTable()
	for _, c := range []struct {
		kind Kind
		same []string
		not  string
	}{
		{Name, []string{"Lefèvre", "LEFEVRE", "lefèvre", "Lefe\u0300vre"}, "Lefort"},
		{Name, []string{"Jean-Pierre Lefèvre", "LEFEVRE Jean Pierre"}, "Jean Lefèvre"},
		{Email, []string{"A.Lefevre" + "@orange.fr", "a.lefevre" + "@orange.fr"}, "b.lefevre" + "@orange.fr"},
		{Phone, []string{"06 98 76 54 31", "+33 6 98 76 54 31", "33698765431", "698765431"}, "06 98 76 54 32"},
	} {
		first := table.add(c.kind, c.same[0], "")
		seen := map[string]bool{}
		for _, v := range c.same {
			tok := table.add(c.kind, v, "")
			if head(tok) != head(first) || seen[tok] {
				t.Errorf("%s: %q gives %s, %q gives %s", c.kind, c.same[0], first, v, tok)
			}
			seen[tok] = true
			if got := table.Unmask(tok); got != v {
				t.Errorf("%q came back as %q", v, got)
			}
		}
		if head(table.add(c.kind, c.not, "")) == head(first) {
			t.Errorf("%q and %q look the same", c.same[0], c.not)
		}
	}
}

func TestLinkedTableKeepsItsTokensOnceReloaded(t *testing.T) {
	table := linkedTable()
	text := "nom;prenom;email\nLEFORT;Maëlle;m" + "@orange.fr\nLefort;Maelle;n" + "@orange.fr\n"
	first := table.Mask(text)
	again := testMasker().NewTable()
	again.Import(table.Records())
	if !again.Linked() || again.Mask(text) != first || again.Unmask(first) != text {
		t.Errorf("tokens changed after reload:\n%s\n%s", first, again.Mask(text))
	}
	old := testMasker().NewTable()
	before := old.Mask(text)
	reloaded := testMasker().NewTable()
	reloaded.Import(old.Records())
	if reloaded.Linked() || reloaded.Mask(text) != before {
		t.Error("a session started before keeps its own tokens")
	}
}

func TestTwoValuesNeverShareAToken(t *testing.T) {
	table := linkedTable()
	tok := table.m.linkedToken(Name, "Lefort")
	table.keep(tok, Name, "LEFORT", "", true)
	if got := table.add(Name, "Lefort", ""); got == tok || table.Unmask(got) != "Lefort" {
		t.Errorf("collision not separated: %s", got)
	}
}
