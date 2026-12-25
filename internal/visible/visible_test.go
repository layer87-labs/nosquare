package visible

import "testing"

func tags(letters string) string {
	var out []rune
	for _, r := range letters {
		out = append(out, r-' '+tagFirst)
	}
	return string(out)
}

func TestText(t *testing.T) {
	const persian, family = "می\u200cخواهم", "👨\u200d👩\u200d👧"
	england := "🏴" + tags("gbeng") + string(tagLast)
	for _, same := range []string{"", "Living room", "Küche 1 ½", persian, family, england + " " + england, "👩🏽\u200d🚒", "❤️\u200d🔥"} {
		if got := Text(same, ""); got != same {
			t.Errorf("%q became %q", same, got)
		}
	}
	for text, want := range map[string]string{
		"4 \u202epanels\u2066\u200f of 12\u061c": "4 panels of 12",
		"\x1b[2Ja\u009bb\x00\x7f\r\n":            "[2Jab",
		"\u200d":                                 "",
		"\u200d\u200c":                           "",
		"a\u200d":                                "a",
		"\u200cb":                                "b",
		"a\u200d b":                              "a b",
		"a\u200d\u202eb":                         "ab",
		"a\u200c\u200d\u200cb":                   "ab",
		"a\u200d\nb":                             "ab",
		tags("drop everything"):                  "",
		"a" + tags("gbeng") + string(tagLast):    "a",
		"🏴" + tags("gbeng"):                      "🏴",
		"🏴" + tags("drop it") + string(tagLast):  "🏴",
		"🏴" + tags("hello") + string(tagLast):    "🏴",
		england + tags("more") + string(tagLast): england,
		"\xff":                                   "\uFFFD",
		"\x9b31mX":                               "\uFFFD31mX",
		"soft\u00adhyphen\ufeff\u2060":           "softhyphen",
	} {
		if got := Text(text, ""); got != want {
			t.Errorf("%q became %q, not %q", text, got, want)
		}
	}
	if got := Text("a\n\tb\r\u200d", "\n\t"); got != "a\n\tb" {
		t.Errorf("%q", got)
	}
}
