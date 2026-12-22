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

var exampleLabels = map[string]bool{"example": true, "exemple": true, "domain": true, "domaine": true, "yourdomain": true, "votredomaine": true, "test": true}

var reservedSuffixes = map[string]bool{"example": true, "test": true, "invalid": true, "localhost": true}

// exampleDomain couvre les noms réservés par la RFC 2606 et leurs équivalents courants, comme exemple.fr.
func exampleDomain(domain string) bool {
	labels := strings.Split(domain, ".")
	last := len(labels) - 1
	return reservedSuffixes[labels[last]] || last > 0 && exampleLabels[labels[last-1]]
}
