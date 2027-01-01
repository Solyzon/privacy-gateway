package body

import (
	"encoding/json"
	"strings"
	"testing"
)

func unread(in string) []Attachment {
	_, report := MaskFiles([]byte(in), func(File) Checked { return Checked{} })
	return report.Unread
}

func TestHiddenFilesAreReplacedAndNamed(t *testing.T) {
	in := `{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/webp","data":"AAAA"}},{"type":"text","text":"après"}]},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"BBBB"}}]}],"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/jpeg;base64,CCCC"}]}]}`
	out, report := MaskFiles([]byte(in), func(f File) Checked {
		if f.Data == "BBBB" {
			return Checked{Read: true}
		}
		return Checked{Read: true, Media: "image/png", Data: "DDDD", Tokens: []string{"T1", "T2"}}
	})
	if !json.Valid(out) || report.Read != 3 || report.Hidden != 2 || len(report.Unread) != 0 {
		t.Fatalf("%+v %s", report, out)
	}
	want := strings.NewReplacer(
		`{"type":"image","source":{"type":"base64","media_type":"image/webp","data":"AAAA"}}`, `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"DDDD"}},{"type":"text","text":"`+hiddenNote+`T1, T2"}`,
		`{"type":"input_image","image_url":"data:image/jpeg;base64,CCCC"}`, `{"type":"input_image","image_url":"data:image/png;base64,DDDD"},{"type":"input_text","text":"`+hiddenNote+`T1, T2"}`,
	).Replace(in)
	if string(out) != want {
		t.Fatalf("got  %s\nwant %s", out, want)
	}
}

func TestFilesWithNothingToHideKeepTheirBytes(t *testing.T) {
	in := `{"messages":[{"role":"user","content":[{"type":"image", "source":{"media_type":"image/png","type":"base64","data":"BBBB"}}]}]}`
	if out, _ := MaskFiles([]byte(in), func(File) Checked { return Checked{Read: true} }); string(out) != in {
		t.Fatal("rewritten:", string(out))
	}
}
