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
// seen, and tag characters stay in a flag. Bytes that are no UTF-8 become U+FFFD: a terminal can read them as controls.
func Text(text, keep string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if !strings.ContainsFunc(text, Hidden) {
		return text
	}
	in, out := []rune(text), strings.Builder{}
	for i := 0; i < len(in); i++ {
		r := in[i]
		switch {
		case !Hidden(r) || strings.ContainsRune(keep, r):
			out.WriteRune(r)
			if n := flag(in[i:]); n > 0 {
				out.WriteString(string(in[i+1 : i+n]))
				i += n - 1
			}
		case (r == joiner || r == nonJoiner) && i > 0 && i+1 < len(in) && joins(in[i-1]) && joins(in[i+1]):
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Hidden says whether nobody sees a character by itself: control characters, joiners, marks for the direction of writing
// and tag characters.
func Hidden(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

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
