package mask

import (
	"regexp"
	"strings"
)

const phoneSpace = `[ \x{A0}\x{202F}]`

func frenchPhone() string {
	forms := []string{}
	for _, s := range []string{phoneSpace + `?`, `\.`, `-`, `/`} {
		forms = append(forms, `(?:(?:\+|00)33`+s+`?(?:\(0\)`+s+`?)?|0)[1-9](?:`+s+`\d{2}){4}`)
	}
	return strings.Join(forms, "|")
}

var phoneRules = []rule{
	{kind: Phone, digits: 10, re: regexp.MustCompile(frenchPhone()), bounded: true, valid: notDigitRun},
	{kind: Phone, digits: 7, hints: []string{"+"}, re: regexp.MustCompile(`\+[1-9]\d{0,2}(?:(?:[ .\-\x{A0}\x{202F}]?\d{2,4}){3,5}|[ .\-\x{A0}\x{202F}]?\(\d{1,4}\)(?:[ .\-\x{A0}\x{202F}]?\d{2,4}){2,4})`), bounded: true, valid: phoneLength},
	{kind: Phone, digits: 8, hints: []string{"phone", "tel", "tél", "fax", "portable"}, re: regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:(?:[a-z]+[_\-])?(?:tele|télé)?phone(?:[_\- ]?number)?|t[eé]l|fax|portable)["']?[ \t]*[:=][ \t]*["']?(\+?[(\d](?:[ ()\-/\x{A0}]?[()\d]){6,18})`), value: 1, bounded: true, valid: phoneLength},
}
