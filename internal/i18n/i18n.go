// Package i18n translates what people read. The English text is the key, so that code stays readable and a missing
// translation shows the English text; a test holds that none is missing. Ids, commands and JSON keys are never
// translated.
package i18n

import (
	"embed"
	"fmt"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

//go:embed de.yaml
var files embed.FS

var german = sync.OnceValue(func() map[string]string {
	data, err := files.ReadFile("de.yaml")
	if err != nil {
		panic(err)
	}
	var texts map[string]string
	if err := yaml.Unmarshal(data, &texts); err != nil {
		panic(err)
	}
	return texts
})

// Language reduces a locale such as de-DE to a supported language.
func Language(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "de") {
		return "de"
	}
	return "en"
}

// Text is a message that has not been given a language yet.
type Text struct {
	Format string
	Args   []any
}

// Names are what something is called, by language, as an argument of a message.
type Names map[string]string

// Number is a number written with a point, as an argument of a message; a unit may follow it.
type Number string

// M makes a message.
func M(format string, args ...any) Text { return Text{format, args} }

// In returns the message in a language; arguments that are messages or lists of them are translated as well.
func (t Text) In(lang string) string {
	format := t.Format
	if Language(lang) == "de" {
		if translated, ok := german()[format]; ok {
			format = translated
		}
	}
	if len(t.Args) == 0 {
		return format
	}
	args := make([]any, len(t.Args))
	for i, a := range t.Args {
		switch v := a.(type) {
		case Text:
			args[i] = v.In(lang)
		case []Text:
			parts := make([]string, len(v))
			for j, p := range v {
				parts[j] = p.In(lang)
			}
			args[i] = strings.Join(parts, ", ")
		case Names:
			args[i] = v[Language(lang)]
		case Number:
			args[i] = string(v)
			if Language(lang) == "de" {
				args[i] = strings.Replace(string(v), ".", ",", 1)
			}
		default:
			args[i] = a
		}
	}
	return fmt.Sprintf(format, args...)
}

// T translates at once.
func T(lang, format string, args ...any) string { return M(format, args...).In(lang) }

// Has reports whether there is a German text.
func Has(format string) bool {
	_, ok := german()[format]
	return ok
}
