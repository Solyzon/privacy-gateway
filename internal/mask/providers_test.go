package mask

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestValuesFoundInRealSessions(t *testing.T) {
	random := func(n int) string { return strings.Repeat("a1B2c3D4e5F6g7H8", 8)[:n] }
	hex := strings.Repeat("0123456789abcdef", 8)
	pem := "-----BEGIN PRIVATE KEY-----\n" + random(64) + "\n" + random(64)
	cases := []struct {
		name, text, value string
		kind              Kind
	}{
		{"object literal", "{ password: '" + "Xk9-vRt2" + "' }", "Xk9-vRt2", Secret},
		{"php array", "'password' => '" + "Vrai1!Secret-2026" + "',", "Vrai1!Secret-2026", Secret},
		{"keyword argument", `login(password="` + "zulu-Tango7-kilo" + `")`, "zulu-Tango7-kilo", Secret},
		{"french sentence", "le mot de passe du serveur est " + "Kd8sLw2!" + ".", "Kd8sLw2!", Secret},
		{"french label", "**Mot de passe** : `" + "soleil-Vert92" + "`", "soleil-Vert92", Secret},
		{"set to", "password to " + "Kd8sLwq!2", "Kd8sLwq!2", Secret},
		{"pin", "code PIN : 4827", "4827", Secret},
		{"ini with spaces", "aws_secret_access_key = " + random(40), random(40), Secret},
		{"session cookie", "Cookie: theme=dark; app_session=" + random(40) + "; lang=fr", random(40), Secret},
		{"php session", "PHPSESSID=" + "9k12345a678b901c234d567e89", "9k12345a678b901c234d567e89", Secret},
		{"private token header", `-H "PRIVATE-TOKEN: ` + random(24) + `"`, random(24), Secret},
		{"custom header", "X-Upload-Secret: " + random(40), random(40), Secret},
		{"oauth code", "https://app.fr/callback?code=" + random(32) + "&state=x", random(32), Secret},
		{"vault token", "VAULT hvs." + random(40), "hvs." + random(40), Secret},
		{"google client", "GOCSPX-" + random(28), "GOCSPX-" + random(28), Secret},
		{"telegram bot", "1234567890:AA" + random(33), "1234567890:AA" + random(33), Secret},
		{"bcrypt", "$2y$12$" + random(53), "$2y$12$" + random(53), Secret},
		{"argon2", "$argon2id$v=19$m=65536,t=3,p=4$" + random(22) + "$" + random(43), "$argon2id$v=19$m=65536,t=3,p=4$" + random(22) + "$" + random(43), Secret},
		{"cut private key", pem, pem, Secret},
		{"wireguard", "PrivateKey = " + random(43) + "=", random(43) + "=", Secret},
		{"proxmox", "PVEAPIToken=root@pam!ci=" + "0a1b2c3d-0a1b-4c3d-8e5f-0a1b2c3d4e5f", "0a1b2c3d-0a1b-4c3d-8e5f-0a1b2c3d4e5f", Secret},
		{"digital ocean", "dop_v1_" + hex[:64], "dop_v1_" + hex[:64], Secret},
		{"encoded address", "?to=jeanne.martin%40orange.fr", "jeanne.martin%40orange.fr", Email},
		{"iban with dashes", "FR45-2073-9110-0505-0001-3M02-606", "FR45-2073-9110-0505-0001-3M02-606", IBAN},
		{"amex", "3782 821738 26403", "3782 821738 26403", Card},
		{"born in a town", "née à Lyon, le 12/03/1990", "12/03/1990", Birth},
		{"tax number", "numéro fiscal : 30 12 345 678 901", "30 12 345 678 901", ID},
		{"plate", "immatriculé AB-123-CD", "AB-123-CD", ID},
		{"passport strip", "P<FRAMARTIN<<JEANNE<<<<<<<<<<<<<<<<<<<<<<<<<", "P<FRAMARTIN<<JEANNE<<<<<<<<<<<<<<<<<<<<<<<<<", ID},
		{"lower case address", "12 rue de la paix, 75002 paris", "12 rue de la paix, 75002 paris", Address},
	}
	for _, c := range cases {
		out, table := maskOne(testMasker(), c.text)
		if strings.Contains(out, c.value) {
			t.Errorf("%s: left in clear: %s", c.name, out)
			continue
		}
		if e := table.Entries(); len(e) == 0 || e[0].Kind != c.kind {
			t.Errorf("%s: %v, %s expected", c.name, e, c.kind)
		}
		if back := table.Unmask(out); back != c.text {
			t.Errorf("%s: not restored: %s", c.name, back)
		}
	}
}

func TestEncodedSecretIsMasked(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("DB_PASSWORD=" + "kL9vTr2wQz\n"))
	out, _ := maskOne(testMasker(), "data:\n  .env: "+encoded+"\n")
	if strings.Contains(out, encoded) {
		t.Fatal("left in clear:", out)
	}
	plain := base64.StdEncoding.EncodeToString([]byte("rien de sensible dans ce texte"))
	if out, _ := maskOne(testMasker(), plain); out != plain {
		t.Fatal("a harmless encoded text was masked:", out)
	}
}

func TestFalsePositivesFoundInRealSessions(t *testing.T) {
	for _, text := range []string{
		"chantier terminé le 12/12/2026, signé le 3 mars 2026, donnée le 2026-12-01",
		"né le 12 mars 1845 à Vannes",
		"https://gitlab-ci-token:${CI_JOB_TOKEN}@git.example.org/a.git",
		"postgres://ledger_app:ledger_app@localhost/ledger",
		"gitlab_token: ${GITLAB_TOKEN:-}",
		"db_password: ci-${CI_JOB_ID}",
		"smtp_secret: kv/data/notifications/smtp",
		"golang.org/toolchain@v0.0.1-go1.27.5.darwin-arm64",
		"opacity 0.0612345678 et 12.0612345678",
		"run 2026-412345678903",
		"{ token: 'color-blue-500' }",
		"password: Argon2id, mot de passe : bcrypt12",
		"session=0a1b2c3d-0a1b-4c3d-8e5f-0a1b2c3d4e5f",
		"form(form_token=page_token, x=1)",
		`"jsonwebtoken": "^9.0.3"`,
		"`bao_token`: `infra-tools/roles/vault/defaults-main.yml`",
		"guide `session-and-password`, `03-forms-admin-sessions`",
		"postgres://controle:SZ_SECRET_e22f46f71303@localhost/a",
		"const token = await getToken();",
		"secret: '…' puis password: '********'",
		"sha256:" + strings.Repeat("0123456789abcdef", 4),
		"[SYSTEM NOTIFICATION - NOT USER INPUT]",
		"password: process.env.LOCAL_DB_PASSWORD!,",
		`{"user": "LOCAL_DB_USER", "password": "LOCAL_DB_PASSWORD"}`,
		"['SSO_CLIENT_SECRET', 'K3S_CA_BUNDLE']",
		"{ token: '--color-blue-500' }",
		`SIGNING_KEY = "transit/keys/accounts-signing-key-p256"`,
		"token: \"deploy" + "@" + "pbs!ci\"",
		`fmt.Sprintf("postgres://reef:%s` + "@" + `127.0.0.1:5432/reef")`,
		"http://gateway:*" + "@" + "127.0.0.1:8790",
		"docker://${ref%%:*}" + "@" + "$digest",
		"postgres://postgres:x" + "@" + "localhost:5432",
		"curl -s https://example.com | tail -3; date -u +%H:%M:%SZ; df -h",
		"login gitlab-ci-token password $CI_JOB_TOKEN`),",
		"machine git.example.org login gitlab-ci-token password $CI_JOB_TOKEN`),",
		"CODE_HOST_SESSION_ID=local_" + "1b2c3d4e-0a1b-4c3d-8e5f-9a8b7c6d5e4f",
		"01/01 12:05 12345678 -Users-x",
		"s=(L-.0638541728*b)",
		"(02:20 partage, 02:25 place B1, 02:36 règle)",
		"1918-" + "@" + "app.get",
		"%s.%s%d" + "@" + "mail-test.fr",
		"2407 2777 2499 2513 2535 3244 3435 3174 3631 3842 3105 3862 2477 3653",
	} {
		if out, _ := maskOne(testMasker(), text); out != text {
			t.Errorf("masked: %s -> %s", text, out)
		}
	}
}

func TestARandomKeyIsMaskedWhateverItsNameUnlessItIsPublic(t *testing.T) {
	raw := sha256.Sum256([]byte("fake key for tests"))
	key := base64.StdEncoding.EncodeToString(raw[:])
	for _, text := range []string{
		"  FIELD_LOCAL_KEY: " + key,
		`"ledger_key": "` + key + `"`,
		"const vaultKey = '" + base64.RawURLEncoding.EncodeToString(raw[:]) + "'",
	} {
		if out, table := maskOne(testMasker(), text); len(table.Entries()) != 1 || table.Unmask(out) != text {
			t.Errorf("left in clear: %s", out)
		}
	}
	for _, text := range []string{
		"PublicKey = " + key,
		"TURNSTILE_SITE_KEY: " + key,
		"cache_key: " + key,
		"host_key: " + key,
		"object_key: exports/2026/Rapport-Financier-Annuel-Version-Definitive-12",
		"sort_key: Spectacle2026SalleDesFetesDeLaMairieCentrale",
		"monkey " + key,
	} {
		if out, _ := maskOne(testMasker(), text); out != text {
			t.Errorf("masked: %s -> %s", text, out)
		}
	}
}

func TestTheDefaultOfAVariableKeepsTheMarkOfItsAddress(t *testing.T) {
	address := "marie.durand" + "@" + "societe-test.fr"
	table := testMasker().NewTable()
	if out := table.Mask("${OWNER:-" + address + "} " + address); len(table.Entries()) != 1 {
		t.Errorf("two marks for one address: %s", out)
	}
}

func TestAPlaceholderFollowedByASignIsLeftAlone(t *testing.T) {
	tok := "SZ_" + "SECRET_" + "ab12cd34ef56"
	for _, text := range []string{`"secret":"` + tok + `>"`, "password=" + tok + ">", `"token":"<` + tok + `>"`} {
		if got := New(make([]byte, 32)).NewTable().Mask(text); got != text {
			t.Errorf("%q masked again: %q", text, got)
		}
	}
	mixed := `"password":"` + tok + `kQ9vTr2w"`
	if got := New(make([]byte, 32)).NewTable().Mask(mixed); strings.Contains(got, "kQ9vTr2w") {
		t.Errorf("secret next to a placeholder left readable: %q", got)
	}
}
