// Package visible takes characters out of texts that nobody sees but that change what people see: control characters,
// marks for the direction of writing and the like.
package visible

import (
	"slices"
	"strings"
	"unicode"
)

const (
	nonJoiner = '\u200c' // Persian needs it inside words
	joiner    = '\u200d' // holds an emoji of several together
	blackFlag = '\U0001f3f4'
	tagFirst  = '\U000e0020'
	tagLast   = '\U000e007f'
)

// flags of a part of a country are a black flag, these letters as tag characters, and the last tag. Unicode recommends no
// others. Elsewhere tag characters are a text that nobody sees.
var flags = []string{"gbeng", "gbsct", "gbwls"}

// Text returns a text without such characters, except for those in keep. A joiner stays between two characters that are
// seen, a selector stays after a character that has variants, and tag characters stay in a flag. Bytes that are no UTF-8 become
// U+FFFD: a terminal can read them as controls.
func Text(text, keep string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if !strings.ContainsFunc(text, Hidden) {
		return text
	}
	in, out := []rune(text), strings.Builder{}
	seen := false // whether the character before is seen, or a selector that belongs to one
	for i := 0; i < len(in); i++ {
		r, before := in[i], seen
		seen = joins(r)
		switch {
		case !Hidden(r) || strings.ContainsRune(keep, r):
			out.WriteRune(r)
			if n := flag(in[i:]); n > 0 {
				out.WriteString(string(in[i+1 : i+n]))
				i += n - 1
			}
		case (r == joiner || r == nonJoiner) && before && i+1 < len(in) && joins(in[i+1]):
			out.WriteRune(r)
		case i > 0 && selects(in[i-1], r):
			out.WriteRune(r)
			seen = true
		}
	}
	return out.String()
}

// Hidden says whether nobody sees a character by itself: control characters, joiners, marks for the direction of writing,
// tag characters, selectors of a variant, and letters without a shape such as the Hangul filler.
func Hidden(r rune) bool { return unicode.IsControl(r) || Ignorable(r) }

// Ignorable is Hidden without the control characters, of which a text has some for its lines. These are the format
// characters and all others that Unicode has a program show as nothing (Default_Ignorable_Code_Point).
func Ignorable(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// Blank says whether a character leaves nothing to read: a hidden one, a space, the empty Braille pattern or the
// placeholder for an object.
func Blank(r rune) bool { return Hidden(r) || unicode.IsSpace(r) || r == '\u2800' || r == '\ufffc' }

// selects says whether a selector chooses a variant of the character before it: an emoji in colour or as text, the form
// of a Chinese character, a mathematical sign or a Mongolian letter. After others it does nothing and is left out.
func selects(base, selector rune) bool {
	switch {
	case selector == '\ufe0e' || selector == '\ufe0f':
		return unicode.In(base, unicode.So, unicode.Sm) || strings.ContainsRune("#*0123456789‼⁉〰〽ℹ", base)
	case selector >= '\ufe00' && selector <= '\ufe02':
		return unicode.In(base, unicode.Han, unicode.Sm)
	case selector >= '\U000e0100' && selector <= '\U000e01ef':
		return unicode.Is(unicode.Han, base)
	case selector >= '\u180b' && selector <= '\u180f' && selector != '\u180e':
		return unicode.Is(unicode.Mongolian, base) && unicode.IsLetter(base)
	}
	return false
}

func joins(r rune) bool { return !Hidden(r) && !unicode.IsSpace(r) }

// flag counts the characters of the flag that a text begins with, 0 if there is none.
func flag(text []rune) int {
	if text[0] != blackFlag {
		return 0
	}
	var letters []rune
	for i, r := range text[1:] {
		switch {
		case r == tagLast:
			if slices.Contains(flags, string(letters)) {
				return i + 2
			}
			return 0
		case r < tagFirst || r > tagLast || len(letters) == 5:
			return 0
		}
		letters = append(letters, r-tagFirst+' ')
	}
	return 0
}
