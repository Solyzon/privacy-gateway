package gateway

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Solyzon/privacy-gateway/internal/body"
	"github.com/Solyzon/privacy-gateway/internal/mask"
	"github.com/Solyzon/privacy-gateway/internal/vision"
)

func TestTheLastImagesAreKeptWithinBoundsAndShownOnlyAtTheSecretAddress(t *testing.T) {
	g, err := New(Config{Home: t.TempDir(), Version: "1", Protect: true})
	if err != nil {
		t.Fatal(err)
	}
	small := base64.StdEncoding.EncodeToString([]byte("original"))
	large := base64.StdEncoding.EncodeToString(make([]byte, seenBytes-5*len("original")))
	for range seenCount + 3 {
		g.files.seen.add(body.File{Kind: "image", Data: small}, verdict{checked: body.Checked{Data: small, Read: true}, hidden: map[mask.Kind]int{mask.Phone: 1}})
		g.files.seen.add(body.File{Kind: "image", Data: small}, verdict{checked: body.Checked{Read: true}})
	}
	if n := len(g.files.seen.list); n != seenCount {
		t.Fatalf("%d images kept, want the last %d masked", n, seenCount)
	}
	g.files.seen.add(body.File{Kind: "image", Data: small}, verdict{checked: body.Checked{Data: large, Read: true}, hidden: map[mask.Kind]int{mask.Email: 2}})
	ask := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		g.ServeHTTP(w, r)
		return w
	}
	var got []SeenImage
	if err := json.Unmarshal(ask("/"+g.secret+seenPath).Body.Bytes(), &got); err != nil || len(got) != 3 {
		t.Fatalf("%v, %d images", err, len(got))
	}
	if string(got[0].Before) != "original" || got[0].Hidden[mask.Email] != 2 || got[1].Hidden[mask.Phone] != 1 || string(got[1].Before) != "original" {
		t.Error("only masked pictures are kept, each with its original")
	}
	g.legacyUntil = g.legacyUntil.AddDate(-10, 0, 0)
	if w := ask(seenPath); w.Code != http.StatusForbidden {
		t.Errorf("open without the secret: %d", w.Code)
	}
}

func TestPassagesOfAnImageAreLocated(t *testing.T) {
	text := vision.Text{Value: "Zoé Quint 42\nclé", Page: 2, Width: 200, Height: 100, Cells: []mask.Cell{
		{Passage: mask.Passage{Start: 0, End: 13}, X: 20, Y: 10, W: 130, H: 20},
		{Passage: mask.Passage{Start: 14, End: 18}, X: 20, Y: 50, W: 40, H: 20},
	}}
	got := hiddenSpots(text, vision.Box{Start: 4, End: 9}, mask.Record{Kind: mask.Name, Value: "Quint"})
	want := Spot{Page: 2, X: 0.35, Y: 0.1, W: 0.25, H: 0.2, Kind: mask.Name, Value: "Quint"}
	if len(got) != 1 || math.Abs(got[0].X-want.X)+math.Abs(got[0].W-want.W) > 1e-9 {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got[0].X, got[0].W = want.X, want.W; got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
	if got := hiddenSpots(text, vision.Box{Start: 13, End: 16}, mask.Record{Kind: mask.Secret, Value: "clé"}); len(got) != 1 || got[0].Value != "" {
		t.Errorf("a secret is offered for correction: %+v", got)
	}
}
