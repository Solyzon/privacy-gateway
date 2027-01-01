package mask

import (
	"strings"
	"testing"
)

// at écrit une adresse e-mail sans que ce fichier en porte une.
func at(local string) string { return local + "@" + "wanadoo.fr" }

func TestOtherLanguages(t *testing.T) {
	key := "Zk4p" + "Q9xW!2mB"
	for name, c := range map[string]struct {
		text    string
		secrets []string
	}{
		"es password": {"La contraseña es " + key + "\n", []string{key}},
		"pt password": {"Senha: " + key + "\n", []string{key}},
		"de password": {"Das Passwort lautet " + key + "\n", []string{key}},
		"it password": {"parola d'ordine: " + key + "\n", []string{key}},
		"es table":    {"Nombre;Apellidos;Correo electrónico;Teléfono\nMarta;Quiroga;" + at("mq71") + ";612 44 87 03\n", []string{"Marta", "Quiroga", "612 44 87 03"}},
		"pt table":    {"| Nome | Sobrenome | E-mail |\n|---|---|---|\n| Beatriz | Queiroz | " + at("bq71") + " |\n", []string{"Beatriz", "Queiroz"}},
		"de table":    {"Vorname;Nachname;E-Mail;Anschrift\nAnneliese;Brandt;" + at("ab71") + ";Lindenweg 14\n", []string{"Anneliese", "Brandt", "Lindenweg 14"}},
		"it table":    {"Nome;Cognome;Cellulare;Indirizzo\nGiulia;Bernasconi;347 551 8203;Via Torino 41\n", []string{"Giulia", "Bernasconi", "347 551 8203", "Via Torino 41"}},
		"es address":  {"vive en Calle de Alcalá, 217, 28028 Madrid\n", []string{"Calle de Alcalá, 217, 28028 Madrid"}},
		"pt address":  {"Rua Augusta, n.º 217, 1100-053 Lisboa\n", []string{"Rua Augusta, n.º 217, 1100-053 Lisboa"}},
		"de address":  {"wohnhaft Lindenstraße 14a, 10969 Berlin\n", []string{"Lindenstraße 14a, 10969 Berlin"}},
		"it address":  {"residente in Via Torino 41, 20123 Milano\n", []string{"Via Torino 41, 20123 Milano"}},
		"es birth":    {"nacida en Sevilla el 12 de marzo de " + "1985\n", []string{"12 de marzo de " + "1985"}},
		"pt birth":    {"Data de nascimento: 12/03/" + "1985\n", []string{"12/03/" + "1985"}},
		"de birth":    {"geboren am 12. März " + "1985 in Köln\n", []string{"12. März " + "1985"}},
		"it birth":    {"nata a Bari il 12 marzo " + "1985\n", []string{"12 marzo " + "1985"}},
		"en birth":    {"born on March 12, " + "1985 in Leeds\n", []string{"March 12, " + "1985"}},
		"es identity": {"DNI: " + "48291637" + "D\n", []string{"48291637" + "D"}},
		"br identity": {"o CPF " + "482.916.370" + "-40 consta\n", []string{"482.916.370" + "-40"}},
		"de identity": {"Steuer-ID: " + "65 929 970" + " 489\n", []string{"65 929 970" + " 489"}},
		"it identity": {"codice fiscale " + "BRNGLI85C52" + "A662Q\n", []string{"BRNGLI85C52" + "A662Q"}},
		"es contract": {"Trabajador: Dña. Marta Quiroga\n", []string{"Marta Quiroga"}},
		"pt contract": {"Inquilino: Beatriz Queiroz\n", []string{"Beatriz Queiroz"}},
		"de contract": {"**Arbeitnehmerin:** Frau Katharina Brandt\n", []string{"Katharina Brandt"}},
		"it contract": {"Il sottoscritto Marco Bernasconi dichiara\n", []string{"Marco Bernasconi"}},
		"en contract": {"Employee: Ms Sarah Whitfield\n", []string{"Sarah Whitfield"}},
		"en signer":   {"I, the undersigned, Sarah Whitfield, declare\n", []string{"Sarah Whitfield"}},
	} {
		t.Run(name, func(t *testing.T) { assertMasked(t, name, c.text, c.secrets, nil) })
	}
}

func TestOtherLanguagesLookalikesStayReadable(t *testing.T) {
	for _, text := range []string{
		"Via Docker 24, 30000 Requests\nvia API 2, 10 000 Tokens\n",
		"Passwort: erforderlich\nSenha: obrigatória\nla contraseña es incorrecta\n",
		"contraseña: string\npasswort=process.env.DB_PASSWORD\n",
		"DNI: 48291637A\nCPF 482.916.370-14\nNIF: 123456789\n",
		"geboren 1985 in Berlin, nacido en 1985\n",
		"Mitarbeiter: Vollzeit\nEmployee: Full Time\nTenant: Solyzon Labs\npatient: true\n",
		"nombre;versión;tamaño\nalpine;3.20;5 MB\n",
		"{\"nome\": \"Dashboard\", \"cognome\": \"string\"}\n",
		"der Platz 12, 10000 Stück, Hauptplatz 3 Tickets\n",
		"Employee: Your Name\nTitolare: Nome Cognome\n",
		"Vorname;Nachname\nAnneliese;Brandt\n",
		"Plaza 3, 20000 Entradas vendidas\n",
		"Hauptstr. 123\n12345 Musterstadt\n",
		"{\"password\": \"Contraseña\", \"Password\": \"Palavra-passe\", \"secret\": \"Obligatoria\"}\n",
		"{\"WideSpaceToken\": \"Esteso\"}\n",
		"user" + "@contoso.com, user" + "@contoso.onmicrosoft.com\n",
	} {
		if got, _ := maskOne(testMasker(), text); got != text {
			t.Errorf("masked: %s", strings.ReplaceAll(got, "\n", " / "))
		}
	}
}
