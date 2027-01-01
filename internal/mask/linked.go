package mask

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"
)

// linkedMark est la fiche, sans valeur, qui retient dans la table qu'une session a des repères comparables.
const linkedMark Kind = "LINKED"

// siteRule marque dans cette fiche une session prévenue, par sa consigne, qu'un secret ne part pas vers n'importe quel site.
const siteRule = "sites"

const unaccented = "aàáâãäåāăą cçćč dďđ eèéêëēėęě gğ iìíîïīį lł nñńň oòóôõöøō rř sśšş tťţț uùúûüūůű yýÿ zźżž"

var plainLetter = func() map[rune]rune {
	out := map[rune]rune{}
	for _, group := range strings.Fields(unaccented) {
		letters := []rune(group)
		for _, r := range letters[1:] {
			out[r] = letters[0]
		}
	}
	return out
}()

// sameForm rend la forme commune à toutes les écritures d'une valeur, ou rien si ce type n'a qu'une écriture.
func sameForm(kind Kind, value string) string {
	switch kind {
	case Phone:
		d := digitsOnly(value)
		if len(d) > 9 {
			d = d[len(d)-9:]
		}
		return d
	case IBAN, Card, NIR, Siren, Siret, VAT:
		return strings.ToUpper(strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, value))
	case Email, Name, Private:
		folded := strings.Map(func(r rune) rune {
			if p, ok := plainLetter[r]; ok {
				return p
			}
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, strings.NewReplacer("œ", "oe", "æ", "ae", "ß", "ss").Replace(strings.ToLower(value)))
		if kind == Email {
			return folded
		}
		if kind == Private {
			return strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return r
				}
				return -1
			}, folded)
		}
		words := strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) })
		slices.Sort(words)
		return strings.Join(words, " ")
	}
	return ""
}

// linkedToken donne les mêmes 8 premiers chiffres à toutes les écritures d'une valeur, et 4 chiffres propres à chacune.
func (m *Masker) linkedToken(kind Kind, value string) string {
	form := sameForm(kind, value)
	if form == "" {
		return m.token(kind, value)
	}
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte("same form\x00" + form))
	token := m.token(kind, value)
	head := len(token) - 12
	return token[:head] + hex.EncodeToString(mac.Sum(nil))[:8] + token[head:head+4]
}

// Link donne des repères comparables à une session neuve. Une session commencée sans eux garde les siens, sinon son historique ne se relirait plus.
func (t *Table) Link(start time.Time) { t.linked, t.sites, t.since = true, true, start.UnixMilli() }

// ToldOfSites dit que la consigne de la session parle des secrets gardés par WebFetch et WebSearch.
func (t *Table) ToldOfSites() bool { return t.sites }

// Since rend le début d'une session née avec des repères comparables, ou zéro.
func (t *Table) Since() int64 { return t.since }

func (t *Table) Linked() bool { return t.linked }

// tokenFor rend le repère d'une valeur ; deux écritures qui tomberaient sur le même repère se départagent par le repère simple, que la table retient.
func (t *Table) tokenFor(kind Kind, value string) string {
	if !t.linked {
		return t.m.token(kind, value)
	}
	tok := t.m.linkedToken(kind, value)
	if other, taken := t.backward[tok]; taken && other != value {
		return t.m.token(kind, value)
	}
	return tok
}
