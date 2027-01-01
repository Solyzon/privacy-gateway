package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

const (
	sceneWidth, sceneHeight = 1200, 800
	// forgotten est le nombre d'oublis connus sur toutes les scènes : il ne peut que baisser. Le dernier est un mot que macOS ne lit pas dans la plus petite capture.
	forgotten = 1
)

// scene est une capture inventée : ses lignes, chacune « x y taille police texte », et les valeurs à masquer. Tout le reste doit rester lisible.
type scene struct {
	name   string
	lines  []string
	hidden []string
}

func table(top int, columns []int, rows ...string) []string {
	var out []string
	for i, row := range rows {
		for j, cell := range strings.Split(row, "|") {
			if cell != "" {
				out = append(out, fmt.Sprintf("%d %d 17 F1 %s", columns[j], top+i*38, cell))
			}
		}
	}
	return out
}

var scenes = []scene{
	{"billets vendus", append([]string{"60 60 30 F2 Nuit Étoilée, billets vendus", "60 720 19 F2 Total 4 billets", "700 720 19 F2 96,00 €"},
		table(130, []int{60, 320, 640, 840, 960}, "Nom|E-mail|Téléphone|Tarif|Montant",
			"Mireille Vasseur|m.vasseur@exemple-mail.fr|06 41 72 12 47|Étudiant|18,00 €",
			"Thibault Quérand|t.querand@exemple-mail.fr|06 41 72 55 03|Plein|30,00 €",
			"Yuki Nakamura|yuki.n@exemple-mail.fr|06 41 72 71 26|Étudiant|18,00 €",
			"Ananya Deshmukh|a.deshmukh@exemple-mail.fr|06 41 72 64 90|Plein|30,00 €")...),
		[]string{"Mireille Vasseur", "Thibault Quérand", "Yuki Nakamura", "Ananya Deshmukh", "m.vasseur@exemple-mail.fr", "t.querand@exemple-mail.fr", "yuki.n@exemple-mail.fr", "a.deshmukh@exemple-mail.fr", "06 41 72 12 47", "06 41 72 55 03", "06 41 72 71 26", "06 41 72 64 90"}},
	{"statistiques", append([]string{"60 60 30 F2 Tableau de bord", "60 130 18 F1 Billets vendus", "60 170 40 F2 312", "340 130 18 F1 Recettes", "340 170 40 F2 4 680,00 €", "700 130 18 F1 Panier moyen", "700 170 40 F2 15,00 €"},
		table(290, []int{60, 400, 640, 860}, "Concert|Date|Salle|Remplissage",
			"Nuit Étoilée|Jeudi 14 mai 2027|Salle Gaveau|92 %", "Jazz Rose|Samedi 6 juin 2027|Petit Bain|74 %",
			"Carmen Opéra|Lundi 21 juin 2027|Grand Palais|61 %", "Daft Punk Tribute|Mardi 13 juillet 2027|Olympia Hall|88 %")...), nil},
	{"polices et couleurs", []string{"60 60 30 F2 Taste Design", "60 130 26 F1 Mona Sans", "60 180 26 F3 Victor Mono", "60 230 26 F1 Space Grotesk", "60 280 26 F4 Crimson Pro", "60 330 26 F1 Alice Regular", "500 130 20 F1 Rose Poudré", "500 170 20 F1 Jade Clair", "500 210 20 F1 Olive Foncé", "500 250 20 F1 #41B3E6",
		"60 440 20 F1 Claude Opus", "60 480 20 F1 Claude Code", "60 520 20 F1 Ariane Accueil", "500 440 20 F2 Dark Mode", "500 480 20 F2 Rayon 12 px"}, nil},
	{"villes et pays", []string{"100 100 24 F1 Florence", "100 132 24 F1 ITALIE", "400 100 24 F1 Victoria", "400 132 24 F1 AUSTRALIE", "700 100 24 F1 Charlotte", "700 132 24 F1 ETATS-UNIS", "100 300 24 F1 Lourdes", "100 332 24 F1 FRANCE", "400 300 24 F1 Adelaide", "400 332 24 F1 AUSTRALIE", "60 500 20 F1 Siam Center, 3 nuits, 412,00 €"}, nil},
	{"arbre généalogique", []string{"100 100 22 F2 Honorine", "100 128 22 F2 VASSEUR", "110 154 15 F1 1912 - 1984", "400 100 22 F2 Anselme", "400 128 22 F2 QUERAND", "410 154 15 F1 1908 - 1971", "700 100 22 F2 Mireille", "700 128 22 F2 VASSEUR", "710 154 15 F1 1941", "250 320 22 F2 Thibault", "250 348 22 F2 QUERAND", "260 374 15 F1 1968", "60 600 18 F1 Ensemble", "200 600 18 F1 Famille", "340 600 18 F1 Chiffres"},
		[]string{"Honorine", "Anselme", "Mireille", "Thibault", "VASSEUR", "QUERAND"}},
	{"base de données", append([]string{"60 50 18 F3 SELECT * FROM attendees ORDER BY id LIMIT 3;"},
		table(120, []int{60, 140, 330, 540, 900}, "id|first_name|last_name|email|created_at",
			"1041|Mireille|Vasseur|m.vasseur@exemple-mail.fr|2027-05-14", "1042|Thibault|Quérand|t.querand@exemple-mail.fr|2027-05-15", "1043|Zainab|Bakayoko|z.bakayoko@exemple-mail.fr|2027-05-16")...),
		[]string{"Mireille", "Thibault", "Zainab", "Vasseur", "Quérand", "Bakayoko", "m.vasseur@exemple-mail.fr", "t.querand@exemple-mail.fr", "z.bakayoko@exemple-mail.fr"}},
	{"messagerie", []string{"120 60 24 F2 Mireille Vasseur", "120 90 16 F1 En ligne", "120 200 20 F1 Coucou, tu viens à la répétition ?", "120 240 20 F1 Oui, à 19 h 30 en salle Mozart", "600 320 20 F1 Appelle-moi au 06 41 72 12 47", "120 400 20 F1 On joue Hey Jude puis Rose Noire"},
		[]string{"Mireille Vasseur", "06 41 72 12 47"}},
	{"code", []string{"60 60 18 F3 export const maxPerPage = 42", "60 96 18 F3 const commit = '9b8c3ff01d5e'", "60 132 18 F3 server.listen(8787, '127.0.0.1')", "60 168 18 F3 // Martin Fowler pattern", "60 204 18 F3 class TicketSale extends Model {}", "60 276 18 F3 API_KEY=sk-ant-api03-" + strings.Repeat("fakeKey7", 5), "60 348 18 F3 version 0.17.0, 2048 tests, 0 failed"},
		[]string{"sk-ant-api03-" + strings.Repeat("fakeKey7", 5)}},
	{"facture", append([]string{"60 60 30 F2 Facture 2027-014", "60 120 18 F1 Émise le 14 mai 2027", "700 120 18 F2 Mireille Vasseur", "700 148 18 F1 27 rue des Tanneurs, 59000 Lille"},
		table(260, []int{60, 600, 760, 940}, "Désignation|Quantité|Prix|Total", "Location de sono|2|150,00 €|300,00 €", "Régie lumière|1|220,00 €|220,00 €", "Total TTC|||624,00 €")...),
		[]string{"Mireille Vasseur", "27 rue des Tanneurs, 59000 Lille"}},
}

// draw écrit une scène en PDF, puis en image de la largeur demandée : la plus petite donne une capture floue.
func (s scene) draw(t *testing.T, width int) string {
	var page strings.Builder
	for _, line := range s.lines {
		p := strings.SplitN(line, " ", 5)
		var text strings.Builder
		for _, r := range strings.ReplaceAll(p[4], "€", "\u0080") {
			fmt.Fprintf(&text, "%02x", r)
		}
		var x, y int
		fmt.Sscan(p[0]+" "+p[1], &x, &y)
		fmt.Fprintf(&page, "BT /%s %s Tf %d %d Td <%s> Tj ET\n", p[3], p[2], x, sceneHeight-y, text.String())
	}
	fonts := ""
	objects := []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>", "", fmt.Sprintf("<</Length %d>>stream\n%sendstream", page.Len(), page.String())}
	for i, font := range []string{"Helvetica", "Helvetica-Bold", "Courier", "Times-Roman"} {
		fonts += fmt.Sprintf("/F%d %d 0 R", i+1, len(objects)+1)
		objects = append(objects, "<</Type/Font/Subtype/Type1/Encoding/WinAnsiEncoding/BaseFont/"+font+">>")
	}
	objects[2] = fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 %d %d]/Contents 4 0 R/Resources<</Font<<%s>>>>>>", sceneWidth, sceneHeight, fonts)
	out := bytes.NewBufferString("%PDF-1.4\n")
	var at []int
	for i, o := range objects {
		at = append(at, out.Len())
		fmt.Fprintf(out, "%d 0 obj%s\nendobj\n", i+1, o)
	}
	start := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, a := range at {
		fmt.Fprintf(out, "%010d 00000 n \n", a)
	}
	fmt.Fprintf(out, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF", len(objects)+1, start)

	dir := t.TempDir()
	in, png := filepath.Join(dir, "scene.pdf"), filepath.Join(dir, "scene.png")
	if err := os.WriteFile(in, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("sips", "-Z", fmt.Sprint(width), "-s", "format", "png", in, "--out", png).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	raw, err := os.ReadFile(png)
	if err != nil {
		t.Fatal(err)
	}
	if keep := os.Getenv("PGW_SCENES"); keep != "" {
		os.WriteFile(filepath.Join(keep, fmt.Sprintf("%s-%d.png", s.name, width)), raw, 0o600)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestInventedScenesHideWhatTheyShouldAndNothingElse(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lecture des images sur macOS seulement")
	}
	reader := vision.Shared()
	if err := reader.Warm(); err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	missed, expected := 0, 0
	for _, s := range scenes {
		for _, width := range []int{2400, 1200, 850} {
			table := mask.New(make([]byte, 32)).NewTable()
			table.Link(time.Now())
			f := &files{reader: reader, seen: &seen{}, current: map[verdictKey]verdict{}}
			f.check(context.Background(), "scene", table)(body.File{Kind: "image", Data: s.draw(t, width)})
			var got []string
			for _, image := range f.seen.list {
				for _, spot := range image.Spots {
					if spot.Kind == mask.Secret {
						spot.Value = s.secret()
					}
					if spot.Kind != "" {
						got = append(got, spot.Value)
					}
				}
			}
			close := func(a, b string) bool {
				same, near := mask.Reread(a, b)
				return a == b || (same || near) && len(b) < len(a)+4
			}
			for _, v := range got {
				ok := false
				for _, want := range s.hidden {
					ok = ok || close(want, v)
				}
				if !ok {
					t.Errorf("%s, %d px : « %s » masqué à tort", s.name, width, v)
				}
			}
			for _, want := range s.hidden {
				ok := false
				for _, v := range got {
					ok = ok || close(want, v)
				}
				if expected++; !ok {
					missed++
					t.Logf("%s, %d px : « %s » oublié", s.name, width, want)
				}
			}
		}
	}
	t.Logf("%d valeurs oubliées sur %d", missed, expected)
	if missed > forgotten {
		t.Errorf("%d oublis, %d connus", missed, forgotten)
	}
}

func (s scene) secret() string {
	for _, v := range s.hidden {
		if strings.HasPrefix(v, "sk-") {
			return v
		}
	}
	return ""
}
