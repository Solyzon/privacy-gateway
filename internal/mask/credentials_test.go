package mask

import (
	"encoding/base64"
	"strings"
	"testing"
)

const mixed = "Tq3vX9mLp2Rw7Kz4Nb8E" + "h5Jd6Fs1Ga0YcVuM3nPk"

func TestCredentialFormatsAreMasked(t *testing.T) {
	basic := base64.StdEncoding.EncodeToString([]byte("deploy:" + "correcthorse"))
	cases := map[string]struct{ text, secret string }{
		"google":            {"clé " + "AIza" + mixed[:35] + " du projet", mixed[:35]},
		"npm":               {"//registry.npmjs.org/:_authToken=" + "npm_" + mixed[:36], mixed[:36]},
		"sendgrid":          {"SG." + mixed[:22] + "." + mixed, mixed[:22]},
		"hugging face":      {"hf_" + mixed[:34], mixed[:34]},
		"gitlab runner":     {"glrt-" + mixed[:20], mixed[:20]},
		"gitlab deploy":     {"gldt-" + mixed[:20], mixed[:20]},
		"aws temporary":     {"ASIA" + "QWERTYUIOP123456", "QWERTYUIOP123456"},
		"slack webhook":     {"https://hooks.slack.com/services/T012AB3CD/B045EF6GH/" + mixed[:24], mixed[:24]},
		"bearer":            {`curl -H "Authorization: Bearer ` + mixed + `" https://api.client-exemple.fr`, mixed},
		"bearer in json":    {`{"Authorization": "Bearer ` + mixed + `"}`, mixed},
		"basic":             {"Authorization: Basic " + basic, basic},
		"curl -u":           {"curl -s -u " + "deploy:" + "correcthorse https://api.client-exemple.fr", "correcthorse"},
		"curl --user":       {"curl --user 'deploy:correct#horse' https://api.client-exemple.fr", "correct#horse"},
		"flag equals":       {"mysql --user=app --password=correcthorse app", "correcthorse"},
		"flag space":        {"sz login --api-key " + mixed + " --json", mixed},
		"inline env":        {"PGPASSWORD=correcthorse psql -h db.internal -U app", "correcthorse"},
		"inline env quoted": {`docker run -e DB_PASSWORD="correcthorse" image`, "correcthorse"},
		"ini":               {"[client]\ndb_password=correcthorse\nport=3306\n", "correcthorse"},
		"dsn":               {"host=db user=app password=h0rse-battery dbname=app", "h0rse-battery"},
		"literal":           {"kubectl create secret generic app --from-literal=password=h0rse-battery", "h0rse-battery"},
		"query":             {"https://app.client-exemple.fr/share?id=4&token=" + mixed[:24] + "&lang=fr", mixed[:24]},
	}
	for name, c := range cases {
		out, table := maskOne(testMasker(), c.text)
		if strings.Contains(out, c.secret) {
			t.Errorf("%s: left in clear: %s", name, out)
		}
		if table.Unmask(out) != c.text {
			t.Errorf("%s: round trip changed the text: %s", name, table.Unmask(out))
		}
	}
}

func TestCredentialLookalikesStayReadable(t *testing.T) {
	for _, text := range []string{
		"Authorization: Bearer ${API_TOKEN}",
		"Authorization: Bearer <votre-jeton>",
		"Authorization: Bearer YOUR_ACCESS_TOKEN",
		"the bearer authentication scheme and basic responsibilities",
		"Bearer accessTokenFromContext",
		`curl -u "$USER:$PASS" https://api.example.com`,
		"docker login --password-stdin registry.example.com",
		"use --token to authenticate, or --password argument",
		"sz login --token=<token> --secret=$SECRET --password=PASSWORD",
		"docker build --secret id=npmrc,src=$HOME/.npmrc .",
		"claude --max-tokens 4096 --model haiku",
		"connect(host=host, password=settings.db2.password, token=token)",
		"client = Client(api_key=os.environ, token=get_token2())",
		"password=None, secret=token2, " + "api_key" + "=self.api_key_v2",
		"https://example.com/list?token=&page=2",
		"TOKEN=$(vault read secret/token) make deploy",
		"API_KEY=process.env.API_KEY2, next",
		"glow-effect-component-button-primary",
		"SG.fr and hf_hub_download(repo_id)",
	} {
		if out, _ := maskOne(testMasker(), text); out != text {
			t.Errorf("masked: %s\n    from: %s", out, text)
		}
	}
}

func TestPlaceholdersAreNeverMaskedAgain(t *testing.T) {
	m := testMasker()
	token := m.token(Secret, "correcthorse")
	for _, text := range []string{
		"DB_PASSWORD=" + token,
		"Authorization: Bearer " + token,
		`{"password": "` + token + `"}`,
		"mysql --password=" + token + " app",
	} {
		if out, _ := maskOne(m, text); out != text {
			t.Errorf("placeholder masked twice: %s", out)
		}
	}
}

func TestValueWrappingAPlaceholderIsFullyRestored(t *testing.T) {
	table := testMasker().NewTable()
	token := table.add(Secret, "correcthorse", "")
	out := table.Mask("DB_PASSWORD=" + token + "-battery")
	if strings.Contains(out, "battery") {
		t.Fatalf("left in clear: %s", out)
	}
	if got := table.Unmask(out); got != "DB_PASSWORD=correcthorse-battery" {
		t.Fatalf("placeholder left inside the value: %s", got)
	}
}
