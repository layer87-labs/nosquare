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
	for _, same := range []string{"", "Living room", "Küche 1 ½", persian, family, england + " " + england, "👩🏽\u200d🚒", "❤️\u200d🔥",
		"❤\ufe0f", "☎\ufe0e", "1\ufe0f\u20e3", "ℹ\ufe0f", "〽\ufe0f", "👁\ufe0f\u200d🗨\ufe0f", "葛\U000e0100", "海\ufe00", "≨\ufe00", "ᠠ\u180b"} {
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
		"Kitchen\ufe0f":                          "Kitchen",
		"\ufe0f❤\ufe0f\ufe0f\ufe01":              "❤\ufe0f",
		"a\U000e0100\U000e01ef\ufe00\u180b":      "a",
		"葛\U000e0100\U000e0101":                  "葛\U000e0100",
		"❤ \ufe0f\u200d🔥":                        "❤ 🔥",
		"\u3164\uffa0\u115f\u1160":               "",
		"a\u034f\u17b4\u17b5\u2065\ufff0b":       "ab",
		"a\U000e0000\U000e0fff":                  "a",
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

func TestBlank(t *testing.T) {
	for _, r := range " \n\u00a0\u200b\u3164\ufe0f\u2800\ufffc" {
		if !Blank(r) {
			t.Errorf("%U is no blank", r)
		}
	}
	for _, r := range "a-❤\u2801\ufffd" {
		if Blank(r) {
			t.Errorf("%U is a blank", r)
		}
	}
}

func TestIgnorable(t *testing.T) {
	for _, r := range "\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b\u180e\u180f\u200b\u200d\u202e\u2060\u2065\u206f\u3164\ufe00\ufe0f\ufeff\uffa0\ufff0\ufff8" +
		"\U0001d173\U000e0000\U000e0020\U000e0100\U000e01ef\U000e0fff" {
		if !Ignorable(r) {
			t.Errorf("%U is seen", r)
		}
	}
	for _, r := range "a1 \n\tü葛한ᄀ🔥\u0301\u20e3\ufffd" {
		if Ignorable(r) {
			t.Errorf("%U is not seen", r)
		}
	}
}
