package mask

import "testing"

var testDigits = []string{"7", "00", "42", "17", "93"}

func phoneWith(prefix, separator string) string {
	out := prefix + testDigits[0]
	for _, pair := range testDigits[1:] {
		out += separator + pair
	}
	return out
}

func TestPhoneFormats(t *testing.T) {
	m := New(make([]byte, 32))
	for _, phone := range []string{
		phoneWith("0", ""), phoneWith("0", " "), phoneWith("0", "."), phoneWith("0", "-"), phoneWith("0", "/"),
		phoneWith("0", "\u00a0"), phoneWith("0", "\u202f"),
		phoneWith("+33", ""), phoneWith("+33 ", " "), phoneWith("+33.", "."), phoneWith("+33-", "-"),
		phoneWith("+33 (0)", " "), phoneWith("+33(0)", ""), phoneWith("0033 ", " "), phoneWith("0033", ""),
		"+1 (415) " + "555-2671", "+44 (0)20 " + "7946 0958", "+49 151 " + "23456789",
	} {
		found := m.find("à rappeler : " + phone + ", merci")
		if len(found) != 1 || found[0].Kind != Phone || found[0].Value != phone {
			t.Errorf("%q : %+v", phone, found)
		}
	}
}

func TestPhoneUnderItsKey(t *testing.T) {
	m := New(make([]byte, 32))
	national := "415-" + "555-2671"
	for _, text := range []string{"phone: " + national, `"phone_number": "` + national + `"`, "Tél : " + national, "home_phone=" + national} {
		found := m.find(text)
		if len(found) != 1 || found[0].Kind != Phone || found[0].Value != national {
			t.Errorf("%q : %+v", text, found)
		}
	}
}

func TestPhoneLookalikesStayReadable(t *testing.T) {
	m := New(make([]byte, 32))
	for _, text := range []string{
		"02-12-2026 10:15", "02.12.2026 10:15", "02/12/2026 10:15", "le 05/01/2027 14 h",
		"2026-12-22T01:10:30Z", "20261222021000", "build 0.34.2-1", "192.168.10.24", "hotel: 12345678",
		"phone: string", "tel: 12", "@@ -120,12 +130,14 @@", "0123456789", "mobile: 0.12345678",
	} {
		if found := m.find(text); len(found) != 0 {
			t.Errorf("%q : %+v", text, found)
		}
	}
}
