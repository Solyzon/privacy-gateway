package mask

import (
	"regexp"
	"strings"
)

var (
	wordBreak = regexp.MustCompile(`[^\p{L}]+`)
	camelCase = regexp.MustCompile(`(\p{Ll})(\p{Lu})`)
	plainWord = regexp.MustCompile(`^\p{L}{1,11}$`)
)

var exampleWords = wordSet(`
	test tests testing dev development local localhost example exemple dummy fake mock demo sample placeholder stub fixture
	change changeme replace replaceme me your my the a an todo fixme here insert enter
	secret secrets token tokens password passwords passwd pass pwd key keys credential credentials passphrase
	api client server service app access private public auth user username root admin guest default
	none nil null true false string str text required optional value valeur undefined unknown invalid valid wrong bad
	postgres postgresql mysql mariadb redis valkey minio mongo rabbitmq
	jwt oauth oidc sso bearer refresh session signing encryption master license webhook
	mot de passe contraseña contrasena clave senha palavra passwort kennwort parola chiave jeton
	obligatoire requis erforderlich obligatorio obligatoria requerido requerida obrigatório obrigatória obbligatorio obbligatoria richiesto richiesta
	id name new old not real unused ignored only for in to from and or with
`)

func wordSet(list string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(list) {
		set[w] = true
	}
	return set
}

// exampleSecret reconnaît « your-api-key » ou « test-token » : rien que des mots de remplissage, sans un chiffre.
func exampleSecret(v string) bool {
	if hasDigit(v) {
		return false
	}
	words := strings.Fields(wordBreak.ReplaceAllString(camelCase.ReplaceAllString(v, "$1 $2"), " "))
	for _, w := range words {
		if !exampleWords[strings.ToLower(w)] {
			return false
		}
	}
	return len(words) > 0
}

// commonWord vaut pour un mot de passe fait d'un seul mot : masqué à sa place, il reste lisible ailleurs, sinon « docker » abîmerait « dockerfile ».
func commonWord(kind Kind, v string) bool { return kind == Secret && plainWord.MatchString(v) }

// reservedPhones sont les tranches que l'Arcep réserve aux œuvres audiovisuelles.
var reservedPhones = []string{"19900", "26191", "35301", "46571", "53649", "63998"}

func examplePhone(v string) bool {
	d := digitsOnly(v)
	if d == "0123456789" || d == "1234567890" {
		return true
	}
	if strings.HasPrefix(strings.TrimSpace(v), "+1") && len(d) == 11 {
		return d[4:9] == "55501"
	}
	switch {
	case strings.HasPrefix(v, "+33"):
		d = d[2:]
	case strings.HasPrefix(d, "0033"):
		d = d[4:]
	}
	d = strings.TrimPrefix(d, "0")
	if len(d) != 9 {
		return false
	}
	if d[1:] == "12345678" {
		return true
	}
	for _, p := range reservedPhones {
		if strings.HasPrefix(d, p) {
			return true
		}
	}
	return d[1:3] == d[3:5] && d[3:5] == d[5:7] && d[5:7] == d[7:9]
}

// exampleCards et exampleIBANs sont les numéros d'essai publics des prestataires de paiement et des banques, présents dans les maquettes et les tests.
var exampleCards = wordSet(`
	4242424242424242 4000056655665556 4000000000000002 4000000000009995 4000002500003155 4000000000003220 4111111111111111 4012888888881881
	4000000000000077 4000000000000341 5555555555554444 5200828282828210 5105105105105100 2223003122003222 378282246310005 371449635398431
	6011111111111117 6011000990139424 4532015112830366 4970100000000014 4970100000000154
`)

var exampleIBANs = wordSet(`
	FR7630006000011234567890189 FR1420041010050500013M02606 DE89370400440532013000 GB29NWBK60161331926819 GB82WEST12345698765432
	BE68539007547034 ES9121000418450200051332 IT60X0542811101000000123456 NL91ABNA0417164300 CH9300762011623852957
`)

func compact(v string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\u00a0' || r == '\u202f' {
			return -1
		}
		return r
	}, v)
}

func examplePayment(kind Kind, v string) bool {
	return kind == Card && exampleCards[compact(v)] || kind == IBAN && exampleIBANs[compact(v)]
}

var exampleLabels = map[string]bool{"contoso": true, "fabrikam": true, "example": true, "exemple": true, "domain": true, "domaine": true, "yourdomain": true, "votredomaine": true, "test": true}

var reservedSuffixes = map[string]bool{"example": true, "test": true, "invalid": true, "localhost": true}

// exampleDomain couvre les noms réservés par la RFC 2606 et leurs équivalents courants, comme exemple.fr.
func exampleDomain(domain string) bool {
	labels := strings.Split(domain, ".")
	last := len(labels) - 1
	if last > 1 && labels[last-1] == "onmicrosoft" {
		last--
	}
	return reservedSuffixes[labels[last]] || last > 0 && exampleLabels[labels[last-1]]
}
