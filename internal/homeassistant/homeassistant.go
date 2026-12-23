// Package homeassistant reads the present states of a home from the Home Assistant of the person who runs `nosquare
// view`. It only reads, it keeps nothing, and neither the address nor the token appears in an error, a log or an
// answer. The server must not import it: states of a home do not belong there, see TestTheServerCannotReachAHome.
package homeassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
)

// Names of the environment variables with the settings.
const (
	AddressVariable = "NOSQUARE_HOME_ASSISTANT_URL"
	TokenVariable   = "NOSQUARE_HOME_ASSISTANT_TOKEN" //nolint:gosec // a name, not a token
)

const (
	largestFile   = 64 << 10
	largestAnswer = 64 << 20 // all states of a home; a large one has 3 MB
	fresh         = 2 * time.Second
)

// secret is a function, because no way to print or log a value by mistake calls it.
type secret func() string

// Settings say where Home Assistant is and how to be let in.
type Settings struct {
	address *url.URL
	token   secret
}

// DefaultFile is where the settings are looked for when they are not in the environment.
func DefaultFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fault.Wrap(fault.IO, "", err)
	}
	return filepath.Join(dir, "nosquare", "home-assistant.yaml"), nil
}

// Load takes the settings from the environment, or from a file that only its owner can read. root is the directory of
// the building: a token in there would be passed on with it.
func Load(getenv func(string) string, file, root string) (Settings, error) {
	address, token := getenv(AddressVariable), getenv(TokenVariable)
	if address != "" || token != "" {
		if address == "" || token == "" {
			return Settings{}, fault.New(fault.Usage, "", "%s and %s belong together", AddressVariable, TokenVariable)
		}
		return newSettings(address, token, AddressVariable)
	}
	data, err := readPrivate(file, root)
	if err != nil {
		return Settings{}, err
	}
	var content struct {
		URL   string `yaml:"url"`
		Token string `yaml:"token"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if decoder.Decode(&content) != nil { // the message of the library can quote the token
		return Settings{}, fault.New(fault.Parse, file, "expected the two lines url: and token:")
	}
	return newSettings(content.URL, content.Token, file)
}

func readPrivate(file, root string) ([]byte, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fault.New(fault.Usage, file, "not found; write url: and token: into it, or set %s and %s", AddressVariable, TokenVariable)
	}
	if err != nil {
		return nil, fault.Wrap(fault.IO, file, err)
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, fault.Wrap(fault.IO, file, err)
	case !info.Mode().IsRegular() || info.Size() > largestFile:
		return nil, fault.New(fault.Usage, file, "is not a small file")
	case runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0:
		return nil, fault.New(fault.Usage, file, "others can read the token: chmod 600")
	case inside(file, root):
		return nil, fault.New(fault.Usage, file, "keep the token outside of the building, it would be passed on with it")
	}
	data, err := io.ReadAll(io.LimitReader(f, largestFile))
	if err != nil {
		return nil, fault.Wrap(fault.IO, file, err)
	}
	return data, nil
}

// inside follows links, so that none hides the place.
func inside(file, dir string) bool {
	real := func(path string) string {
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		return path
	}
	way, err := filepath.Rel(real(dir), real(file))
	return err == nil && way != ".." && !strings.HasPrefix(way, ".."+string(filepath.Separator))
}

func newSettings(address, token, place string) (Settings, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Settings{}, fault.New(fault.Usage, place, "the address must look like http://192.168.1.1:8123")
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return Settings{}, fault.New(fault.Usage, place, "the token is missing or not a token")
	}
	return Settings{&url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}, func() string { return token }}, nil
}

// Problem says why there are no states. It is safe to show.
type Problem string

// The problems of a connection.
const (
	Unreachable Problem = "unreachable"
	Refused     Problem = "refused" // the token is wrong or was withdrawn
	Unexpected  Problem = "unexpected"
	NotLocal    Problem = "not_local" // http to a public address would show the token to everyone on the way
)

func (p Problem) Error() string { return string(p) }

// Client asks one Home Assistant.
type Client struct {
	settings Settings
	http     *http.Client

	mu    sync.Mutex
	at    time.Time
	last  map[string]entity
	unit  string // of temperatures without one of their own, e.g. of a thermostat
	cause error
}

// New makes a client. Nothing is asked yet.
func New(s Settings) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if s.address.Scheme == "http" {
		dialer.Control = onlyNear
	}
	return &Client{settings: s, http: &http.Client{
		Timeout: 15 * time.Second,
		// no proxy: the token goes to Home Assistant and nowhere else
		Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// onlyNear allows addresses of this computer and of private networks. It sees the address after the name was looked up.
func onlyNear(_, address string, _ syscall.RawConn) error {
	place, err := netip.ParseAddrPort(address)
	if err != nil {
		return NotLocal
	}
	if ip := place.Addr().Unmap(); ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || carrier.Contains(ip) {
		return nil
	}
	return NotLocal
}

// carrier is what overlay networks such as WireGuard based ones give to their members.
var carrier = netip.MustParsePrefix("100.64.0.0/10")

// entity is what one entity says at present.
type entity struct {
	ID         string `json:"entity_id"`
	State      string `json:"state"`
	Attributes struct {
		Unit    any `json:"unit_of_measurement"`
		Current any `json:"current_temperature"`
		Target  any `json:"temperature"`
	} `json:"attributes"`
}

// WithoutSettings is an environment for other programs, without address and token.
func WithoutSettings(environment []string) []string {
	return slices.DeleteFunc(environment, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, AddressVariable) || strings.EqualFold(name, TokenVariable)
	})
}

// States returns what the bound objects do now, in the order of the bindings. Several calls within two seconds share one
// question, however many windows are open; so the context should not be that of one of them.
func (c *Client) States(ctx context.Context, bindings []building.Binding) ([]State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) >= fresh {
		wanted := map[string]bool{}
		for _, b := range bindings {
			wanted[b.Entity] = true
		}
		c.last, c.cause = c.ask(ctx, wanted)
		c.at = time.Now()
	}
	if c.cause != nil {
		return nil, c.cause
	}
	return states(bindings, c.last, c.unit), nil
}

func (c *Client) ask(ctx context.Context, wanted map[string]bool) (found map[string]entity, err error) {
	if c.unit == "" {
		var config struct {
			Units struct {
				Temperature string `json:"temperature"`
			} `json:"unit_system"`
		}
		if err := c.get(ctx, "config", func(d *json.Decoder) error { return d.Decode(&config) }); err != nil {
			return nil, err
		}
		if c.unit = config.Units.Temperature; c.unit != "°C" && c.unit != "°F" {
			c.unit = ""
			return nil, Unexpected
		}
	}
	err = c.get(ctx, "states", func(d *json.Decoder) error { found, err = pick(d, wanted); return err })
	return found, err
}

func (c *Client) get(ctx context.Context, what string, read func(*json.Decoder) error) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.settings.address.JoinPath("api", what).String(), nil)
	if err != nil {
		return Unexpected
	}
	r.Header.Set("Authorization", "Bearer "+c.settings.token())
	answer, err := c.http.Do(r)
	if errors.Is(err, NotLocal) {
		return NotLocal
	}
	if err != nil { // the message holds the address
		return Unreachable
	}
	defer answer.Body.Close()
	switch answer.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return Refused
	default:
		return Unexpected
	}
	if read(json.NewDecoder(io.LimitReader(answer.Body, largestAnswer))) != nil {
		return Unexpected
	}
	return nil
}

// pick keeps the entities that belong to objects of the building; the rest of the home is none of our business.
func pick(d *json.Decoder, wanted map[string]bool) (map[string]entity, error) {
	if start, err := d.Token(); err != nil || start != json.Delim('[') {
		return nil, errors.New("not a list")
	}
	found := map[string]entity{}
	for d.More() {
		var e entity
		if err := d.Decode(&e); err != nil {
			return nil, err
		}
		if wanted[e.ID] {
			found[e.ID] = e
		}
	}
	_, err := d.Token()
	return found, err
}
