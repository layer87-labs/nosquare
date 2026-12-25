package config

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/product"
)

func load(values map[string]string) (Config, error) {
	return Load(func(name string) string { return values[name] })
}

func TestLoad(t *testing.T) {
	c, err := load(map[string]string{
		"NOSQUARE_BASE_URL": "https://survey.example.org/", "NOSQUARE_DATABASE_URL": "postgres://app@db/nosquare",
		"NOSQUARE_ADMIN_EMAILS": "Ada@Example.org, grace@example.org", "NOSQUARE_LIMIT_BUILDINGS": "4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.BaseURL.String(); got != "https://survey.example.org" {
		t.Errorf("base URL %q", got)
	}
	if got := strings.Join(c.AdminEmails, " "); got != "ada@example.org grace@example.org" {
		t.Errorf("admins %q", got)
	}
	if c.Registration != Request || c.Limits.Buildings != 4 || c.Limits.Files != 500 {
		t.Errorf("registration %q, limits %+v", c.Registration, c.Limits)
	}
}

func TestLoadNamesEveryProblem(t *testing.T) {
	_, err := load(map[string]string{
		"NOSQUARE_BASE_URL": "http://survey.example.org", "NOSQUARE_REGISTRATION": "maybe", "NOSQUARE_AUTO_MIGRATE": "true",
		"NOSQUARE_SMTP_HOST": "mail.example.org", "NOSQUARE_SMTP_TLS": "none", "NOSQUARE_SMTP_USERNAME": "u",
		"NOSQUARE_LIMIT_FILES": "0", "NOSQUARE_TRUSTED_PROXIES": "10.0.0.1",
	})
	if err == nil {
		t.Fatal("accepted")
	}
	for _, name := range []string{
		"NOSQUARE_BASE_URL", "NOSQUARE_DATABASE_URL", "NOSQUARE_DATABASE_OWNER_URL", "NOSQUARE_REGISTRATION", "NOSQUARE_MAIL_FROM",
		"NOSQUARE_SMTP_TLS", "NOSQUARE_LIMIT_FILES", "NOSQUARE_TRUSTED_PROXIES",
	} {
		if !strings.Contains(err.Error(), name+":") {
			t.Errorf("%s is not reported in:\n%v", name, err)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		" Ada@Example.ORG ": "ada@example.org", "Ada <ada@example.org>": "", "ada@example.org\r\nBcc: x@y.z": "", "ada": "",
		"a@b": "", "\"a b\"@example.org": "",
		"a\u200bda@example.org": "", "\u202eada@example.org": "", "ada\u3164@example.org": "", "ada@exam\u00adple.org": "", "a\u00a0da@example.org": "", "a\u2800da@example.org": "", "ada\ufffc@example.org": "",
		"\u00a0ada@example.org\t": "ada@example.org",
		"❤\ufe0f@example.org":     "", "jürgen@example.org": "jürgen@example.org", "مریم@example.org": "مریم@example.org",
	} {
		if got, _ := NormalizeEmail(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// An account may be older than the rule about characters that nobody sees.
func TestSignInEmail(t *testing.T) {
	const old = "a\u200bda@example.org"
	if got, err := SignInEmail(" A\u200bda@example.org "); got != old || err != nil || !Unseen(old) || Unseen("ada@example.org") {
		t.Errorf("%q %v", got, err)
	}
	if _, err := SignInEmail("Ada <a\u200bda@example.org>"); err == nil {
		t.Error("accepted")
	}
}

func TestAdministratorsNeedReadableAddresses(t *testing.T) {
	_, err := Load(func(name string) string {
		return map[string]string{"NOSQUARE_ADMIN_EMAILS": "ada@example.org,a\u3164da@example.org"}[name]
	})
	if err == nil || !strings.Contains(err.Error(), `"a\u3164da@example.org" is not an e-mail address`) {
		t.Errorf("%v", err)
	}
}

// Whoever runs an instance finds every variable in the documentation, and no variable there that does not exist.
func TestEverySettingIsDocumented(t *testing.T) {
	source, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../../docs/operations.md")
	if err != nil {
		t.Fatal(err)
	}
	in := func(pattern string, text []byte) (names []string) {
		for _, m := range regexp.MustCompile(pattern).FindAllSubmatch(text, -1) {
			names = append(names, string(m[1]))
		}
		slices.Sort(names)
		return slices.Compact(names)
	}
	code := in(`(?:r\.(?:text|link|flag|getenv|seconds)\((?:product\.EnvPrefix \+ )?|number\(r, |const name = )"([A-Z_]+)"`, source)
	if docs := in(product.EnvPrefix+"([A-Z_]+)", page); !slices.Equal(code, docs) {
		t.Errorf("only one of both has:\n%v\n%v", code, docs)
	}
}
