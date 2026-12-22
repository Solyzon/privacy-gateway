package mask

import (
	"fmt"
	"testing"
)

func withLuhn(body string) string {
	for digit := range 10 {
		if number := body + fmt.Sprint(digit); luhn(number) {
			return number
		}
	}
	return ""
}

func TestCompanyAndIdentityNumbers(t *testing.T) {
	m := New(make([]byte, 32))
	siren := withLuhn("83" + "214567")
	siret := withLuhn(siren + "0001")
	spaced := siren[:3] + " " + siren[3:6] + " " + siren[6:]
	var number int
	fmt.Sscan(siren, &number)
	vat := fmt.Sprintf("FR%02d%s", (12+3*(number%97))%97, siren)
	bic := "AGRI" + "FRPP882"
	for _, c := range []struct {
		text, value string
		kind        Kind
	}{
		{"SIREN : " + siren, siren, Siren},
		{`"siren": "` + siren + `"`, siren, Siren},
		{"N° SIREN " + spaced, spaced, Siren},
		{"RCS Paris B " + spaced, spaced, Siren},
		{"RCS de Bourg-en-Bresse " + spaced, spaced, Siren},
		{spaced + " RCS Nanterre", spaced, Siren},
		{"siret=" + siret, siret, Siret},
		{"Siège : " + spaced + " " + siret[9:], spaced + " " + siret[9:], Siret},
		{"TVA intracommunautaire : " + vat, vat, VAT},
		{"facture " + vat + ".", vat, VAT},
		{"VAT number: DE" + "811907980", "DE" + "811907980", VAT},
		{"BIC : " + bic, bic, BIC},
		{"BIC/SWIFT: " + bic, bic, BIC},
		{"née le 04/07/1991 à Lyon", "04/07/1991", Birth},
		{"né le 4 juillet 1991", "4 juillet 1991", Birth},
		{`"birth_date": "1991-07-04"`, "1991-07-04", Birth},
		{"passeport n° 14" + "AB12345", "14" + "AB12345", ID},
	} {
		found := m.find(c.text)
		if len(found) != 1 || found[0].Kind != c.kind || found[0].Value != c.value {
			t.Errorf("%q : %+v", c.text, found)
		}
	}
}

func TestIdentityLookalikesStayReadable(t *testing.T) {
	m := New(make([]byte, 32))
	siren := withLuhn("83" + "214567")
	for _, text := range []string{
		"id " + siren, "20261222021003", "20261222021000", "siren: string", "siret: 12345678901234", "const vat = 0.2",
		"tva: 20", "vat_rate: 5500000000", "FR 2026 12 22 101", "arabic: UTF8TEXT", "bic: string", "BIC: required", "birth_date: date",
		"publié le 04/07/2026", "passport: jwt", "passport.authenticate", "sha FR12345678901", "siren := false",
	} {
		if found := m.find(text); len(found) != 0 {
			t.Errorf("%q : %+v", text, found)
		}
	}
}
