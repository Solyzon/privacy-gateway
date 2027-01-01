package mask

import "testing"

func TestIdentityDocumentsAreRecognised(t *testing.T) {
	passport := "PASSEPORT   RÉPUBLIQUE FRANÇAISE\nNom / Surname\nQUINT\nPrénoms / Given names\nZoé, Marie\nP<FRAQUINT<<ZOE<MARIE<<<<<<<<<<<<<<<<<<<<<<<<\n12AB345671FRA9001011F3001018<<<<<<<<<<<<<<04\n"
	card := "RÉPUBLIQUE FRANÇAISE\nCARTE NATIONALE D'IDENTITÉ / IDENTITY CARD\nNOM / Surname\nQUINT\nPrénoms / Given names\nZoé\nSEXE / Sex   NATIONALITÉ / Nationality\nF   FRA\nDATE D'EXPIR. / Expiry date\n01 01 2030\n"
	for name, c := range map[string]struct {
		text       string
		want       bool
		band, held int
	}{
		"passport":          {passport, true, 2, 2},
		"card":              {card, true, 0, 2},
		"licence":           {"PERMIS DE CONDUIRE   RÉPUBLIQUE FRANÇAISE\n1. QUINT\n2. Zoé\n3. 01.01.1990 NANTES\n4a. 01.02.2020   4c. Préfet\n4b. 01.02.2035\n", true, 0, 0},
		"licence band":      {"1. QUINT 4b 01.02.2035 PERMIS DE CONDUIRE\nD1FRA12AB345671234567QUINT<<<3 4d.", true, 1, 1},
		"back of a card":    {"12345A678901\nQUINT<<ZOE<<<<• 9001011F3001019FRA• 01 01 2030", true, 2, 0},
		"upload form":       {"Vérifiez votre identité\nCarte nationale d'identité, passeport ou permis de conduire\nNom : Martin\nPrénom : Zoé\nDate de naissance\nNationalité\nEnvoyer", false, 0, 0},
		"ticket page":       {"Nuit étoilée 2\nRépublique française\nNom : Martin   Prénom : Zoé\nBillets vendus 1 135\nTotal 12 480 €", false, 0, 0},
		"code with a shift": {"PRINT<<VALUE<<1234567890ABCDEF\nif (A<<2) { return B<<3 }", false, 0, 0},
		"article":           {card + longArticle(), false, 0, 0},
	} {
		id, ok := ReadIdentity(c.text)
		if ok != c.want {
			t.Errorf("%s: %v", name, ok)
		}
		if held := id.Holder(c.text, id.Names); ok && (len(id.Band) != c.band || len(held) != c.held) {
			t.Errorf("%s: band %d, holder %d", name, len(id.Band), len(held))
		}
	}
}

func longArticle() string {
	s := ""
	for len(s) < longestCard {
		s += "Une carte se demande en mairie, avec une photo récente et un justificatif. "
	}
	return s
}
