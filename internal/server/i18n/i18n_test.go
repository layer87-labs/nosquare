package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

var placeholder = regexp.MustCompile(`\{[a-z_]+\}`)

func TestBothLanguagesSayTheSame(t *testing.T) {
	for key, english := range catalogue["en"] {
		german, ok := catalogue["de"][key]
		if !ok {
			t.Errorf("%s has no German text", key)
			continue
		}
		a, b := placeholder.FindAllString(english, -1), placeholder.FindAllString(german, -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s: placeholders %v and %v", key, a, b)
		}
	}
	if len(catalogue["de"]) != len(catalogue["en"]) {
		t.Errorf("%d German and %d English texts", len(catalogue["de"]), len(catalogue["en"]))
	}
}

// Every key in the source has a text, and every text is used.
func TestKeysAreKnownAndUsed(t *testing.T) {
	used := map[string]bool{}
	key := regexp.MustCompile(`"([a-z]+\.[a-z_]+(?:\.[a-z]+)?)"|"(E_[A-Za-z_]+)"`)
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains([]string{".go", ".html"}, filepath.Ext(path)) || regexp.MustCompile(`_test\.go$`).MatchString(path) {
			return err
		}
		data, err := os.ReadFile(path)
		for _, m := range key.FindAllStringSubmatch(string(data), -1) {
			if m[1] != "" {
				used[m[1]] = true
			}
			if m[2] != "" {
				used["error."+m[2]], used["next."+m[2]] = true, true
				if _, ok := Lookup("en", "error."+m[2]); !ok && m[2] != "E_QUOTA_" {
					t.Errorf("%s has no text (%s)", m[2], path)
				}
			}
		}
		if filepath.Ext(path) == ".html" {
			for _, m := range regexp.MustCompile(`\.T "([^"]+)"`).FindAllStringSubmatch(string(data), -1) {
				if _, ok := Lookup("en", m[1]); !ok {
					t.Errorf("%s has no text (%s)", m[1], path)
				}
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	composed := regexp.MustCompile(`^(heat\.(beyond|temperature)_|versions\.count_|trace\.|reason\.|kind\.|admin\.(status|state|mode|done)_|drawing\.|returned\.reason_|boardedit\.|planning\.|radio\.|role\.|invitation\.role_|log\.|(error|next)\.E_(BUILDING|GEOMETRY|NO_BUILDING|LIMIT|USAGE)$|error\.E_QUOTA_|next\.E_QUOTA_|mail\.|message\.state_)`)
	for k := range catalogue["en"] {
		if !used[k] && !composed.MatchString(k) {
			t.Errorf("%s is not used", k)
		}
	}
}

func TestMatch(t *testing.T) {
	for header, want := range map[string]string{"de-DE,de;q=0.9,en;q=0.8": "de", "fr,de;q=0.5": "de", "fr": "en", "": "en"} {
		if got := Match(header); got != want {
			t.Errorf("%q: %s, want %s", header, got, want)
		}
	}
}
