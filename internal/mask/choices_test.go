package mask

import (
	"strings"
	"testing"
	"time"
)

func chosen(list ...Choice) *Table {
	table := linkedTable()
	c := NewChoices(list)
	table.Choose(c, c)
	return table
}

func TestABypassLetsEverythingThroughButSecretsAndHiddenValues(t *testing.T) {
	table := chosen(Choice{Session: "s1"}, Choice{Value: "Nébuleuse"})
	text := "nom;email;tel\nQuint;zoe.quint@exemple-client.fr;+33612345987\nprojet Nébuleuse\npassword: Tr4in-bleu9x"
	got := table.Mask(text)
	for _, clear := range []string{"Quint", "zoe.quint@exemple-client.fr", "+33612345987"} {
		if !strings.Contains(got, clear) {
			t.Errorf("%s hidden in a bypass: %s", clear, got)
		}
	}
	if strings.Contains(got, "Tr4in-bleu9x") || strings.Contains(got, "Nébuleuse") {
		t.Errorf("a secret or a hidden value left in clear: %s", got)
	}
	if passed := table.Passed(); passed[Email] != 1 || passed[Phone] != 1 || passed[Secret]+passed[Private] != 0 {
		t.Errorf("counted %v", passed)
	}
}

func TestHiddenValuesAreFoundHoweverTheyAreWritten(t *testing.T) {
	table := chosen(Choice{Value: "Projet Étoile-Noire"}, Choice{Value: "Zoé Quint"})
	for _, text := range []string{"le projet étoile noire avance", "PROJET ETOILE-NOIRE", "projetEtoileNoire", "avec zoe quint hier", "zoe.quint"} {
		got := table.Mask(text)
		if !strings.Contains(got, "SZ_PRIVATE_") {
			t.Errorf("%q left in clear: %s", text, got)
		}
		if back := table.Unmask(got); back != text {
			t.Errorf("%q came back as %q", text, back)
		}
	}
	for _, text := range []string{"la nuit étoilée", "projet étoile noirement", "zoé quinté"} {
		if got := table.Mask(text); got != text {
			t.Errorf("%q changed: %s", text, got)
		}
	}
}

func TestTheSystemPromptKeepsTheChoicesOfTheStart(t *testing.T) {
	table := linkedTable()
	table.Choose(nil, NewChoices([]Choice{{Session: "s1"}}))
	text := "écrire à zoe.quint@exemple-client.fr"
	table.Scope(true)
	system := table.Mask(text)
	table.Scope(false)
	messages := table.Mask(text)
	table.Scope(true)
	if system == text || messages != text || table.Mask(text) != system {
		t.Errorf("system %q, messages %q", system, messages)
	}
}

func TestChoicesEnd(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		choice Choice
		want   bool
	}{
		"always":        {Choice{}, true},
		"over":          {Choice{Until: now.Add(-time.Minute).UnixMilli()}, false},
		"forgotten":     {Choice{Ended: now.Add(-time.Minute).UnixMilli()}, false},
		"this session":  {Choice{Session: "s1"}, true},
		"other session": {Choice{Session: "s2"}, false},
		"later":         {Choice{Added: now.Add(time.Minute).UnixMilli()}, false},
	} {
		if got := c.choice.Active(now, "s1"); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestMisspelledLabelsStillNameASecret(t *testing.T) {
	for _, text := range []string{"pasword: Tr4in-bleu9", "PASSWROD=Tr4in-bleu9", "motdepasse: Tr4in-bleu9", "mot de pase : Tr4in-bleu9", "secrett: Tr4in-bleu9", "api_kye=Tr4inbleu9xx", "db_tokn=Tr4inbleu9xx"} {
		if got := testMasker().NewTable().Mask(text); !strings.Contains(got, "SZ_SECRET_") {
			t.Errorf("%q left in clear", text)
		}
	}
	for _, text := range []string{"mot de passe oublié : cliquez ici", "motdepasse: string", "tokn = nextToken()", "secrett: true", "pasword: required"} {
		if got := testMasker().NewTable().Mask(text); got != text {
			t.Errorf("%q changed: %s", text, got)
		}
	}
}

func TestEverythingWrittenOnACardIsHiddenButItsLabels(t *testing.T) {
	card := "RÉPUBLIQUE FRANÇAISE\nCARTE NATIONALE D'IDENTITE / IDENTITY CARD\nNOM/Sumame\nQUINTARD\nPrenoms / Given names\nZoé, Marie\nLIEU DE NAISSANCE / Place of birth\nNANTES\nDATED'EXPIR / Expiry date\nT7X62TZ79 27 01 2031\n"
	id, ok := ReadIdentity(card)
	if !ok {
		t.Fatal("card not recognised")
	}
	var got []string
	for _, f := range id.Values(card, nil) {
		got = append(got, string(f.Kind)+" "+f.Value)
	}
	if want := "PRIVATE QUINTARD|PRIVATE Zoé, Marie|PRIVATE NANTES|ID T7X62TZ79|BIRTH 27 01 2031"; strings.Join(got, "|") != want {
		t.Errorf("got %v", got)
	}
}

func TestAValueMaskedByMistakeStaysReadable(t *testing.T) {
	table := chosen(Choice{Value: "Zoé Quint", Clear: true}, Choice{Value: "Nébuleuse"}, Choice{Value: "Tr4in-bleu9x", Clear: true})
	sheet := "prenom;nom;email\nZoé;Quint;zoe.quint@fake.test\nAxel;Brandt;axel.brandt@fake.test\n"
	got := table.Mask(sheet + "Zoé Quint et Axel Brandt jouent.\nprojet Nébuleuse\npassword: Tr4in-bleu9x")
	if !strings.Contains(got, "\nZoé Quint et SZ_NAME_") {
		t.Errorf("the corrected name is still hidden, or another one is readable: %s", got)
	}
	if strings.Contains(got, "Tr4in-bleu9x") || strings.Contains(got, "Nébuleuse") {
		t.Errorf("a correction uncovered something else: %s", got)
	}
	if n := len(table.Passed()); n != 0 {
		t.Errorf("a correction counted as a bypass: %v", table.Passed())
	}
}
