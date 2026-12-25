// Package config reads the settings of the server from NOSQUARE_* environment variables. All problems are reported in
// one pass.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/layer87-labs/nosquare/internal/server/product"
	"github.com/layer87-labs/nosquare/internal/visible"
)

// Registration says who may get an account.
type Registration string

const (
	Closed  Registration = "closed"  // invited or approved addresses only
	Request Registration = "request" // closed, with a public form to ask for access
	Open    Registration = "open"    // every confirmed address
)

// Config is complete and valid after Load.
type Config struct {
	BaseURL      *url.URL // without a path
	InstanceName string
	Listen       string // pages and API
	OpsListen    string // health and metrics; not meant to be reachable from outside

	DatabaseURL string // restricted role
	OwnerURL    string // role that owns the tables; for migrations and db verify only
	AutoMigrate bool

	Registration   Registration
	AdminEmails    []string // normalised
	TrustedProxies []netip.Prefix
	Contact        string // shown on error pages and in the footer, optional
	BackupDays     int    // how long backups are kept, for what people are told about deletion
	PrivacyURL     string // links in the footer and beside the forms
	ImprintURL     string
	TermsURL       string // of use; also beside the sign-in where everybody can sign up
	News           bool   // whether people are asked if they want news by mail, and administrators can write some
	MailAddress    string // postal address below every mail, on one line, optional
	Examples       bool   // whether visitors may look at the examples of the program

	MCP             bool // whether AI clients can be connected
	MCPRegistration bool // whether clients may register themselves; those that publish a document about themselves need not

	SMTP   SMTP
	Limits Limits
}

// SMTP is the mail relay. An empty host switches mail off.
type SMTP struct {
	Host, Username, Password string
	Port                     int
	TLS                      string // starttls, tls or none
	From                     mail.Address
	ReplyTo                  *mail.Address // nil: answers go to From
}

// Limits of one instance. The number of buildings can be changed per account by an administrator.
type Limits struct {
	Buildings         int   // owned per account
	BuildingsInvited  int   // owned by an account that exists only because of an invitation, until an administrator approves it
	StoredBytes       int64 // per building, all versions, compressed
	UploadBytes       int64 // one upload as sent
	UnpackedBytes     int64 // one upload after unpacking
	Files             int   // one upload
	Versions          int   // per building; those of AI clients go first, then the oldest; pinned ones stay
	VersionsPerDay    int   // per building
	AutomaticPerDay   int   // per building, versions that AI clients store without asking
	Members           int   // per building, open invitations included
	InvitationsPerDay int   // per account
	MailsPerDay       int   // whole instance; half of them for addresses without an account, see jobs.Outbox
	MessagesPerDay    int   // mails of messages to the users, beside MailsPerDay
	MailsPerNetwork   int   // sign-in mails somebody can ask for in a day; a quarter of it in an hour, five times as many around it
	NewAccounts       int   // of the whole instance in a day, while everybody may join
	NewAccountsOwn    int   // the same, of one network
	NewAccountBytes   int64 // all buildings of one account in its first 30 days, a fifth at the start and more every day, while everybody may join
	AllBytes          int64 // all buildings of the instance
	DeriveWorkers     int
	DeriveQueue       int
	DeriveTimeout     time.Duration // of one computation
	DeriveWait        time.Duration // in the queue
	DeriveMemory      int64         // bytes of one computation; the kernel enforces it
	DeriveResult      int64         // bytes of geometry, not compressed
	Transfers         int           // uploads and downloads of buildings at a time
	TransfersOwn      int           // the same, of one account
	BytesPerSecond    int64         // the least a transfer has to reach
	Stall             time.Duration // without a single byte
	RequestsPerMinute int           // per account or network
	Answers           int           // per account, kept for repeated requests with the same Idempotency-Key
	AnswerBytes       int64         // per account, all of them together
	Objects           int           // per building
	Values            int           // in the files of one building, counted before they are read; YAML counts twice
	Observations      int           // per building
	Rooms             int           // per building
	Corners           int           // per ring, or entries of any list of plain values
	Keys              int           // per object
	Number            int64         // largest value
	Problems          int           // reported for one upload
}

// DefaultLimits are the limits of a public instance.
var DefaultLimits = Limits{
	Buildings: 10, StoredBytes: 20 << 20, UploadBytes: 2 << 20, UnpackedBytes: 10 << 20, Files: 500,
	Versions: 500, VersionsPerDay: 200, AutomaticPerDay: 50, Members: 20, InvitationsPerDay: 20, MailsPerDay: 500, MessagesPerDay: 300, MailsPerNetwork: 40,
	NewAccounts: 100, NewAccountsOwn: 10, NewAccountBytes: 50 << 20, AllBytes: 2 << 30,
	DeriveWorkers: 2, DeriveQueue: 16, DeriveTimeout: 20 * time.Second, DeriveWait: 30 * time.Second, DeriveMemory: 224 << 20, DeriveResult: 32 << 20,
	Transfers: 16, TransfersOwn: 3, BytesPerSecond: 16 << 10, Stall: 10 * time.Second,
	RequestsPerMinute: 300, Answers: 200, AnswerBytes: 1 << 20,
	Objects: 60_000, Values: 1_000_000, Observations: 200_000,
	Rooms: 500, Corners: 1000, Keys: 1000, Number: 1_000_000_000_000_000, Problems: 100,
}

type reader struct {
	getenv   func(string) string
	problems []error
}

func (r *reader) fail(name, format string, args ...any) {
	r.problems = append(r.problems, fmt.Errorf("%s%s: %s", product.EnvPrefix, name, fmt.Sprintf(format, args...)))
}

func (r *reader) text(name, fallback string) string {
	if v := strings.TrimSpace(r.getenv(product.EnvPrefix + name)); v != "" {
		return v
	}
	return fallback
}

func (r *reader) flag(name string) bool {
	v, err := strconv.ParseBool(r.text(name, "false"))
	if err != nil {
		r.fail(name, "must be true or false")
	}
	return v
}

func number[T int | int64](r *reader, name string, target *T) {
	text := r.text(name, "")
	if text == "" {
		return
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil || v < 1 || int64(T(v)) != v {
		r.fail(name, "must be a whole number above 0")
		return
	}
	*target = T(v)
}

// Load reads the settings that `nosquare serve` needs.
func Load(getenv func(string) string) (Config, error) {
	r := &reader{getenv: getenv}
	c := Config{
		InstanceName: r.text("INSTANCE_NAME", "Nosquare"),
		Listen:       r.text("LISTEN", ":8080"),
		OpsListen:    r.text("OPS_LISTEN", "127.0.0.1:9090"),
		DatabaseURL:  r.text("DATABASE_URL", ""),
		OwnerURL:     r.text("DATABASE_OWNER_URL", ""),
		AutoMigrate:  r.flag("AUTO_MIGRATE"),
		Registration: Registration(r.text("REGISTRATION", string(Request))),
		Contact:      r.text("CONTACT", ""),
		PrivacyURL:   r.link("PRIVACY_URL"),
		ImprintURL:   r.link("IMPRINT_URL"),
		TermsURL:     r.link("TERMS_URL"),
		Examples:     r.text("EXAMPLES", "true") != "false",
		News:         r.flag("NEWS"),
		MailAddress:  strings.Join(strings.Fields(r.text("MAIL_ADDRESS", "")), " "),
		BackupDays:   30,
		MCP:          r.text("MCP", "true") != "false",
		Limits:       DefaultLimits,
	}
	if c.DatabaseURL == "" {
		r.fail("DATABASE_URL", "is required")
	}
	if c.AutoMigrate && c.OwnerURL == "" {
		r.fail("DATABASE_OWNER_URL", "is required with NOSQUARE_AUTO_MIGRATE=true")
	}
	if !slices.Contains([]Registration{Closed, Request, Open}, c.Registration) {
		r.fail("REGISTRATION", "must be closed, request or open")
	}
	number(r, "BACKUP_DAYS", &c.BackupDays)
	c.MCPRegistration = r.flag("MCP_REGISTRATION")
	r.baseURL(&c)
	for _, text := range list(r.text("ADMIN_EMAILS", "")) {
		address, err := NormalizeEmail(text)
		if err != nil {
			r.fail("ADMIN_EMAILS", "%+q is not an e-mail address", text)
		}
		c.AdminEmails = append(c.AdminEmails, address)
	}
	for _, text := range list(r.text("TRUSTED_PROXIES", "")) {
		prefix, err := netip.ParsePrefix(text)
		if err != nil {
			r.fail("TRUSTED_PROXIES", "%q is not a network like 10.0.0.0/8", text)
		}
		c.TrustedProxies = append(c.TrustedProxies, prefix)
	}
	r.smtp(&c)
	r.limits(&c.Limits)
	return c, errors.Join(r.problems...)
}

func (r *reader) link(name string) string {
	text := r.text(name, "")
	if u, err := url.Parse(text); text != "" && (err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "") {
		r.fail(name, "must be a link that starts with https://")
	}
	return text
}

func (r *reader) baseURL(c *Config) {
	const name = "BASE_URL"
	base, err := url.Parse(r.text(name, ""))
	switch {
	case err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http"):
		r.fail(name, "is required, e.g. https://nosquare.example.org")
	case strings.Trim(base.Path, "/") != "" || base.RawQuery != "" || base.User != nil:
		r.fail(name, "must have no path, query or user")
	case base.Scheme == "http" && !loopback(base.Hostname()) && !r.flag("INSECURE_HTTP"):
		r.fail(name, "must be https; inside a trusted home network set NOSQUARE_INSECURE_HTTP=true")
	default:
		c.BaseURL = &url.URL{Scheme: base.Scheme, Host: base.Host}
	}
}

func (r *reader) smtp(c *Config) {
	c.SMTP = SMTP{
		Host: r.text("SMTP_HOST", ""), Port: 587, TLS: r.text("SMTP_TLS", "starttls"),
		Username: r.text("SMTP_USERNAME", ""), Password: r.getenv(product.EnvPrefix + "SMTP_PASSWORD"),
	}
	number(r, "SMTP_PORT", &c.SMTP.Port)
	if c.SMTP.Host == "" {
		return
	}
	from, err := mail.ParseAddress(r.text("MAIL_FROM", ""))
	if err != nil {
		r.fail("MAIL_FROM", "is required with NOSQUARE_SMTP_HOST, e.g. nosquare <nosquare@example.org>")
	} else {
		if from.Name == "" {
			from.Name = c.InstanceName
		}
		c.SMTP.From = *from
	}
	if text := r.text("MAIL_REPLY_TO", ""); text != "" {
		if c.SMTP.ReplyTo, err = mail.ParseAddress(text); err != nil {
			r.fail("MAIL_REPLY_TO", "%q is not an e-mail address", text)
		}
	}
	switch c.SMTP.TLS {
	case "starttls", "tls":
	case "none":
		if c.SMTP.Username != "" {
			r.fail("SMTP_TLS", "must not be none when a user name is set")
		}
	default:
		r.fail("SMTP_TLS", "must be starttls, tls or none")
	}
}

func (r *reader) limits(l *Limits) {
	number(r, "LIMIT_BUILDINGS", &l.Buildings)
	if r.text("LIMIT_BUILDINGS_INVITED", "0") != "0" { // the only limit that may be 0
		number(r, "LIMIT_BUILDINGS_INVITED", &l.BuildingsInvited)
	}
	number(r, "LIMIT_ANSWERS", &l.Answers)
	number(r, "LIMIT_ANSWER_BYTES", &l.AnswerBytes)
	number(r, "LIMIT_STORED_BYTES", &l.StoredBytes)
	number(r, "LIMIT_UPLOAD_BYTES", &l.UploadBytes)
	number(r, "LIMIT_UNPACKED_BYTES", &l.UnpackedBytes)
	number(r, "LIMIT_FILES", &l.Files)
	number(r, "LIMIT_VERSIONS", &l.Versions)
	number(r, "LIMIT_VERSIONS_PER_DAY", &l.VersionsPerDay)
	number(r, "LIMIT_AUTOMATIC_VERSIONS_PER_DAY", &l.AutomaticPerDay)
	number(r, "LIMIT_MEMBERS", &l.Members)
	number(r, "LIMIT_INVITATIONS_PER_DAY", &l.InvitationsPerDay)
	number(r, "LIMIT_MAILS_PER_DAY", &l.MailsPerDay)
	number(r, "LIMIT_MESSAGES_PER_DAY", &l.MessagesPerDay)
	number(r, "LIMIT_MAILS_PER_NETWORK", &l.MailsPerNetwork)
	number(r, "LIMIT_NEW_ACCOUNTS_PER_DAY", &l.NewAccounts)
	number(r, "LIMIT_NEW_ACCOUNTS_PER_NETWORK", &l.NewAccountsOwn)
	number(r, "LIMIT_NEW_ACCOUNT_BYTES", &l.NewAccountBytes)
	number(r, "LIMIT_TOTAL_BYTES", &l.AllBytes)
	number(r, "LIMIT_REQUESTS_PER_MINUTE", &l.RequestsPerMinute)
	// An upload takes up to four times its size for a moment: read, copied out of the form, on its way to the process
	// that computes. All of them together have to fit into what the operator grants the server.
	if memory := debug.SetMemoryLimit(-1); memory < 1<<40 {
		l.Transfers = int(min(max(memory/(4*l.UploadBytes), 4), 64))
	}
	number(r, "LIMIT_TRANSFERS", &l.Transfers)
	number(r, "LIMIT_TRANSFERS_PER_ACCOUNT", &l.TransfersOwn)
	number(r, "LIMIT_BYTES_PER_SECOND", &l.BytesPerSecond)
	r.seconds("LIMIT_STALL_SECONDS", &l.Stall)
	number(r, "LIMIT_OBJECTS", &l.Objects)
	number(r, "LIMIT_VALUES", &l.Values)
	number(r, "LIMIT_OBSERVATIONS", &l.Observations)
	number(r, "LIMIT_ROOMS", &l.Rooms)
	number(r, "LIMIT_CORNERS", &l.Corners)
	number(r, "LIMIT_KEYS", &l.Keys)
	number(r, "LIMIT_NUMBER", &l.Number)
	number(r, "LIMIT_PROBLEMS", &l.Problems)
	number(r, "DERIVE_WORKERS", &l.DeriveWorkers)
	number(r, "DERIVE_QUEUE", &l.DeriveQueue)
	number(r, "DERIVE_MEMORY_BYTES", &l.DeriveMemory)
	number(r, "DERIVE_RESULT_BYTES", &l.DeriveResult)
	r.seconds("DERIVE_TIMEOUT_SECONDS", &l.DeriveTimeout)
	r.seconds("DERIVE_WAIT_SECONDS", &l.DeriveWait)
}

func (r *reader) seconds(name string, target *time.Duration) {
	n := int(*target / time.Second)
	number(r, name, &n)
	*target = time.Duration(n) * time.Second
}

func list(text string) []string {
	return strings.FieldsFunc(text, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' })
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// Secure tells whether browsers reach the instance over TLS or on their own machine, where cookies with a __Host-
// prefix work.
func (c Config) Secure() bool { return c.BaseURL.Scheme == "https" || loopback(c.BaseURL.Hostname()) }

// NormalizeEmail returns the form in which addresses are stored and compared. It is for every address that is new here:
// one with characters that nobody sees cannot be typed as it is shown, and is refused.
func NormalizeEmail(text string) (string, error) {
	email, err := SignInEmail(text)
	if err != nil || Unseen(email) {
		return "", errors.New("not an e-mail address")
	}
	return email, nil
}

// Unseen tells whether an address holds characters that nobody sees, or a space.
func Unseen(email string) bool {
	return strings.ContainsFunc(email, func(r rune) bool { return visible.Hidden(r) || unicode.IsSpace(r) })
}

// SignInEmail is NormalizeEmail without looking for characters that nobody sees, because an account may be older than
// that rule.
func SignInEmail(text string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	address, err := mail.ParseAddress(text)
	if err != nil || address.Address != text || len(text) > 254 || strings.ContainsAny(text, "\"\r\n\x00 ") {
		return "", errors.New("not an e-mail address")
	}
	if _, domain, _ := strings.Cut(text, "@"); !strings.Contains(domain, ".") && domain != "localhost" {
		return "", errors.New("not an e-mail address")
	}
	return text, nil
}
