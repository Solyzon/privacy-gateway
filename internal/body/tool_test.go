package body

import (
	"strings"
	"testing"
)

func TestToolInputsHaveNoProtectedField(t *testing.T) {
	email, secret := "jeanne.martin"+"@orange.fr", "zanzibar-quokka-plume"
	for name, input := range map[string]string{
		"id":        `{"id":"` + email + `"}`,
		"type":      `{"type":"reasoning","role":"` + email + `"}`,
		"key":       `{"rows":{"` + email + `":1}}`,
		"password":  `{"password":"` + secret + `"}`,
		"camelCase": `{"config":{"dbPassword":"` + secret + `"}}`,
		"form":      `{"fields":[{"name":"Mot de passe","type":"textbox","value":"` + secret + `"}]}`,
	} {
		b := []byte(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"x","input":` + input + `}]}]}`)
		out, table, err := MaskRequest(b, masker())
		if err != nil {
			t.Fatal(name, err)
		}
		if strings.Contains(string(out), email) || strings.Contains(string(out), secret) {
			t.Errorf("%s: left in clear: %s", name, out)
		}
		if !strings.Contains(string(out), `"id":"toolu_1"`) {
			t.Errorf("%s: the protocol was changed: %s", name, out)
		}
		back, err := UnmaskResponse(out, table)
		if err != nil || string(back) != string(b) {
			t.Errorf("%s: not restored: %s %v", name, back, err)
		}
	}
}

func TestOrdinaryToolFieldsStayReadable(t *testing.T) {
	for _, input := range []string{
		`{"max_tokens":"4096 tokens","token":"${TOKEN}","secret":"kv/data/app/smtp","password":"changeme"}`,
		`{"fields":[{"name":"Ville","value":"Vannes-sur-mer"}],"type":"object","id":"task-12"}`,
	} {
		b := `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"x","input":` + input + `}]}]}`
		if out, _, _ := MaskRequest([]byte(b), masker()); string(out) != b {
			t.Errorf("masked: %s", out)
		}
	}
}
