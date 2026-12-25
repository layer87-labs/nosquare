// Package auth signs people in: by a link in a mail, by the code in the same mail, or by a link that the operator
// prints on the host. See docs/server.md, section 4.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/jobs"
	"github.com/layer87-labs/nosquare/internal/server/mail"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

const (
	linkValid       = 15 * time.Minute
	consoleValid    = 10 * time.Minute
	SessionIdle     = 30 * 24 * time.Hour
	SessionAbsolute = 90 * 24 * time.Hour
	InvitationValid = 7 * 24 * time.Hour
	approvalValid   = 24 * time.Hour
)

var (
	// ErrTooMany means that a limit for mails or requests is reached.
	ErrTooMany = errors.New("too many requests")
	// ErrInvalid covers a used, expired, wrong or foreign link or code. The caller learns no more than that.
	ErrInvalid = errors.New("the link or code is not valid")
	// ErrFull means that no more accounts can be made today, from this network or at all.
	ErrFull = errors.New("too many new accounts")
)

// Service signs people in.
type Service struct {
	Store  *store.Store
	Config config.Config
	Kick   func() // tells the outbox that there is mail
	Rates  Rates
}

// Rates limit what a stranger can cause.
type Rates struct {
	MailsPerAddress, MailsPerAddressDay int // from one network, in 15 minutes and in a day
	MailsPerAddressTotal                int // from everywhere, in a day
	MailsPerAddressOwn                  int // after that, from networks somebody has signed in from before, in a day
	MailsKnown                          int // to one address from all browsers that have signed in before, in a day
	MailsPerNetwork, MailsPerNetworkDay int // to all addresses, in an hour and in a day; accounts get theirs all the same
	MailsPerAreaDay                     int // the same for a whole provider or a part of it, see area
	AsksPerNetwork                      int // without a known browser in an hour, whoever gets a mail then: keeps the queue short
	RequestsPerNetwork                  int // for access, in a day
	MailsToStranger                     int // to one address that an administrator lets in, in a day
}

// RatesOf returns the limits of docs/server.md, section 3.
func RatesOf(l config.Limits) Rates {
	return Rates{MailsPerAddress: 3, MailsPerAddressDay: 10, MailsPerAddressTotal: 15, MailsPerAddressOwn: 10, MailsKnown: 12,
		MailsPerNetwork: max(l.MailsPerNetwork/4, 1), MailsPerNetworkDay: l.MailsPerNetwork, MailsPerAreaDay: 5 * l.MailsPerNetwork,
		AsksPerNetwork: max(10*l.MailsPerNetwork/4, 10), RequestsPerNetwork: 10, MailsToStranger: 3}
}

// Secret returns 32 random bytes as text for a link or a cookie.
func Secret() string {
	var b [32]byte
	rand.Read(b[:]) // never fails
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// without letters and digits that look alike; 32 characters, so every random byte maps without bias
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newCode() string {
	var b [8]byte
	rand.Read(b[:])
	for i := range b {
		b[i] = codeAlphabet[b[i]%32]
	}
	return string(b[:])
}

// codeHash binds a code to the address and the browser. The browser secret is not in the database, so a copy of the
// database does not help to find the code.
func codeHash(email, browser, code string) []byte {
	code = strings.Map(func(c rune) rune {
		if c == ' ' || c == '-' {
			return -1
		}
		return c
	}, strings.ToUpper(code))
	return store.Hash(email + "\n" + browser + "\n" + code)
}

func addressBucket(kind, email string) string {
	return kind + ":" + hex.EncodeToString(store.Hash(email))
}

// counted is the network for limits of what costs mails or places. One person can have a whole /48 of IPv6.
func counted(network string) string { return widened(network, 24, 48) }

// area is the network around a network: that of a provider or a part of it. It has limits of its own, because somebody
// with many addresses usually has them side by side.
func area(network string) string { return widened(network, 16, 32) }

func widened(network string, v4, v6 int) string {
	prefix, err := netip.ParsePrefix(network)
	if err != nil {
		return network
	}
	bits := v4
	if prefix.Addr().Is6() {
		bits = v6
	}
	wide, err := prefix.Addr().Prefix(bits)
	if err != nil {
		return network
	}
	return wide.String()
}

func browserHash(email, secret string) []byte { return store.Hash("known\n" + email + "\n" + secret) }

// RequestLink starts a sign-in and returns the secret for a cookie of the browser that asked. known is the secret of a
// browser that has signed in before, or empty. Nothing here looks at whether the address has an account: the same
// statements run for every address, and the outbox decides later whether a mail is sent. So neither the answer nor its
// timing tells who has an account.
func (s *Service) RequestLink(ctx context.Context, origin store.Origin, email, language, next, secret string) (browser string, crowded bool, err error) {
	link, code := Secret(), newCode()
	browser = Secret()
	network, wide := counted(origin.Network), area(origin.Network)
	err = s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		// Counted for address and network together: a stranger who asks for links to somebody's address uses up the
		// stranger's own share, not the one of the person who wants to sign in. A browser that has signed in to this
		// address before has shares of its own, which nobody else can touch.
		remembered, err := tx.KnowsBrowser(ctx, browserHash(email, secret))
		if err != nil {
			return err
		}
		here := addressBucket("sign-in", email) + "@" + origin.Network
		first := []store.Rate{{Bucket: "sign-in-asked:" + network, Limit: s.Rates.AsksPerNetwork, Window: time.Hour},
			{Bucket: "sign-in-asked-area:" + wide, Limit: 5 * s.Rates.AsksPerNetwork, Window: time.Hour}}
		if remembered {
			// for the address too: every sign-in can make one more browser known, so a share for each would have no end
			here = addressBucket("sign-in-known", secret)
			first = []store.Rate{{Bucket: addressBucket("sign-in-known-to", email), Limit: s.Rates.MailsKnown, Window: 24 * time.Hour}}
		}
		ok, err := tx.Allow(ctx, append(first,
			store.Rate{Bucket: here, Limit: s.Rates.MailsPerAddress, Window: 15 * time.Minute},
			store.Rate{Bucket: here, Limit: s.Rates.MailsPerAddressDay, Window: 24 * time.Hour})...)
		if err != nil {
			return err
		}
		if !ok {
			return ErrTooMany
		}
		// What strangers or neighbours have used up is not refused here, because it is not the fault of the one who asks and
		// the answer would tell whether there is an account. The outbox finds out who gets the mail all the same.
		onlyFrom := ""
		if !remembered {
			if ok, err = tx.Allow(ctx,
				store.Rate{Bucket: "sign-in-network:" + network, Limit: s.Rates.MailsPerNetwork, Window: time.Hour},
				store.Rate{Bucket: "sign-in-network:" + network, Limit: s.Rates.MailsPerNetworkDay, Window: 24 * time.Hour},
				store.Rate{Bucket: "sign-in-area:" + wide, Limit: s.Rates.MailsPerAreaDay, Window: 24 * time.Hour}); err != nil {
				return err
			} else if !ok {
				onlyFrom, crowded = store.OnlyAccounts, true
			}
			if ok, err = tx.Allow(ctx, store.Rate{Bucket: addressBucket("sign-in", email), Limit: s.Rates.MailsPerAddressTotal, Window: 24 * time.Hour}); err != nil {
				return err
			} else if !ok {
				onlyFrom = origin.Network
			}
		}
		if used, err := tx.Counted(ctx, jobs.MailsOfTheDay, 24*time.Hour); err != nil {
			return err
		} else if used >= jobs.Stranger.Share(s.Config.Limits.MailsPerDay) {
			crowded = true
		}
		if err := tx.CreateLoginToken(ctx, store.LoginToken{
			Email: email, TokenHash: store.Hash(link), CodeHash: codeHash(email, browser, code), BrowserHash: store.Hash(browser),
			NextPath: LocalPath(next), Valid: linkValid,
		}); err != nil {
			return err
		}
		letter := mail.Write(&s.Config, language, mail.SignIn, "link", s.linkURL(link), "code", code[:4]+"-"+code[4:])
		return tx.Queue(ctx, store.Mail{
			Kind: store.MailSignIn, Recipient: email, TraceID: origin.TraceID, Known: remembered,
			Urgent: remembered || slices.Contains(s.Config.AdminEmails, email), OnlyFrom: onlyFrom, Network: network,
			Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
		}, linkValid)
	})
	if err != nil {
		return "", false, err
	}
	s.Kick()
	return browser, crowded, nil
}

// linkURL is the link of a mail. What it holds is of no use without the cookie of the browser that asked for it, so it may
// stand in the address, where proxies log it, and works without scripts. Links that anybody can use have it behind a "#".
func (s *Service) linkURL(secret string) string {
	return s.Config.BaseURL.String() + "/sign-in/link?token=" + url.QueryEscape(secret)
}

// Inspect says whether a link can be used by this browser. It changes nothing.
func (s *Service) Inspect(ctx context.Context, link, browser string) (state store.LinkState, err error) {
	err = s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		state, err = tx.InspectLink(ctx, store.Hash(link), store.Hash(browser))
		return err
	})
	return state, err
}

// SignedIn is a new session.
type SignedIn struct {
	Secret string // for the session cookie
	Next   string // where the person wanted to go, may be empty
	Person store.Person
	New    bool // the account was made just now, and nobody has invited the person
}

// ByLink signs in with a link. browser is the cookie of the browser that asked for it.
func (s *Service) ByLink(ctx context.Context, origin store.Origin, link, browser, hint, language string) (result SignedIn, err error) {
	err = s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		redeemed, err := tx.RedeemLink(ctx, store.Hash(link), store.Hash(browser))
		if errors.Is(err, store.ErrNotFound) {
			return ErrInvalid
		} else if err != nil {
			return err
		}
		result, err = s.signIn(ctx, tx, origin, redeemed, hint, language)
		return err
	})
	return result, err
}

// ByCode signs in with the code from the mail, typed into the browser that asked for it.
func (s *Service) ByCode(ctx context.Context, origin store.Origin, code, browser, hint, language string) (result SignedIn, err error) {
	valid := false
	err = s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		redeemed, ok, err := tx.TryCode(ctx, store.Hash(browser), func(email string) []byte { return codeHash(email, browser, code) })
		if err != nil || !ok {
			return err // nil commits the failed attempt
		}
		valid = true
		result, err = s.signIn(ctx, tx, origin, redeemed, hint, language)
		return err
	})
	if err == nil && !valid {
		err = ErrInvalid
	}
	return result, err
}

func (s *Service) signIn(ctx context.Context, tx *store.Tx, origin store.Origin, r store.Redeemed, hint, language string) (SignedIn, error) {
	known, invited, err := tx.MaySignIn(ctx, r.Email)
	if err != nil {
		return SignedIn{}, err
	}
	if ok := s.mayJoin(known, invited, r.Email); !ok {
		return SignedIn{}, ErrInvalid
	}
	// whoever is here has shown that the address is theirs, so the answer may say what is in the way
	stranger := !known && !invited && !slices.Contains(s.Config.AdminEmails, r.Email) && !r.Console
	if stranger {
		if ok, err := tx.Allow(ctx,
			store.Rate{Bucket: NewAccounts, Limit: s.Config.Limits.NewAccounts, Window: 24 * time.Hour},
			store.Rate{Bucket: NewAccounts + ":" + counted(origin.Network), Limit: s.Config.Limits.NewAccountsOwn, Window: 24 * time.Hour},
			store.Rate{Bucket: NewAccounts + "-area:" + area(origin.Network), Limit: max(s.Config.Limits.NewAccounts/2, s.Config.Limits.NewAccountsOwn), Window: 24 * time.Hour}); err != nil {
			return SignedIn{}, err
		} else if !ok {
			return SignedIn{}, ErrFull
		}
	}
	reopened, err := tx.ReopenAccount(ctx, r.Email)
	if err != nil {
		return SignedIn{}, err
	}
	person, err := tx.EnsureAccount(ctx, r.Email, "", "", language, s.newLimit(r.Email))
	if err != nil {
		return SignedIn{}, err
	}
	if reopened {
		origin.Account = person.ID
		if err := tx.Audit(ctx, origin, "", "account.reopen", "", nil); err != nil {
			return SignedIn{}, err
		}
	}
	if slices.Contains(s.Config.AdminEmails, r.Email) && !person.IsAdmin {
		if err := tx.SyncAdmins(ctx, s.Config.AdminEmails); err != nil {
			return SignedIn{}, err
		}
	}
	way := "mail"
	if r.Console {
		way = "console" // made on the host, not by the person
	}
	secret := Secret()
	if err := tx.CreateSession(ctx, person.ID, store.Hash(secret), hint, SessionAbsolute); err != nil {
		return SignedIn{}, err
	}
	origin.Account = person.ID
	return SignedIn{secret, r.NextPath, person, stranger}, tx.Audit(ctx, origin, "", "session.create", hint, map[string]string{"way": way})
}

// newLimit is for accounts that nobody has approved: whoever was invited may work with that building, but not go on from
// there with buildings and invitations of their own.
func (s *Service) newLimit(email string) *int {
	if s.Config.Registration == config.Open || slices.Contains(s.Config.AdminEmails, email) {
		return nil
	}
	return &s.Config.Limits.BuildingsInvited
}

// mayJoin tells whether somebody may sign in. No new account gets an address with characters that nobody sees, not even
// after an invitation.
func (s *Service) mayJoin(known, may bool, email string) bool {
	if !known && config.Unseen(email) {
		return false
	}
	return may || !known && (s.Config.Registration == config.Open || slices.Contains(s.Config.AdminEmails, email))
}

// NewAccounts is the counter of accounts that strangers have made.
const NewAccounts = "new-accounts"

// Remember makes a browser known for the address of a session, see RequestLink. It returns the secret for its cookie:
// the one it has, or a new one.
func (s *Service) Remember(ctx context.Context, account, email, known string) (string, error) {
	if len(known) != len(Secret()) {
		known = Secret()
	}
	return known, s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		return tx.RememberBrowser(ctx, account, browserHash(email, known))
	})
}

// Standing decides for the outbox about a mail, see jobs.Standing.
func (s *Service) Standing(ctx context.Context, tx *store.Tx, m store.Mail) (jobs.Standing, error) {
	if m.Kind == store.MailInvitation {
		if no, err := tx.WantsNoInvitations(ctx, m.Recipient); err != nil || no {
			return jobs.Refused, err
		}
	}
	account, may, err := tx.MaySignIn(ctx, m.Recipient)
	if err != nil {
		return jobs.Refused, err
	}
	switch m.Kind {
	case store.MailSignIn:
	case store.MailApproval, store.MailRemoved, store.MailOffice, store.MessageService, store.MessageNews: // an administrator is behind it; of messages only the test comes here
		return jobs.Known, nil
	case store.MailInvitation: // whoever invites chooses the address
		return jobs.Stranger, nil
	default: // to accounts, and anybody with two of them can cause many
		return jobs.Notice, nil
	}
	if !s.mayJoin(account, may, m.Recipient) {
		return jobs.Refused, nil
	}
	switch m.OnlyFrom {
	case "":
	case store.OnlyAccounts:
		if !account && !may && !slices.Contains(s.Config.AdminEmails, m.Recipient) { // may: invited
			return jobs.Refused, nil
		}
	default:
		if from, err := tx.SignedInFrom(ctx, m.Recipient, m.OnlyFrom); err != nil || !from {
			return jobs.Refused, err
		}
		if m.Attempts <= 1 {
			if ok, err := tx.Allow(ctx, store.Rate{Bucket: addressBucket("sign-in-own", m.Recipient), Limit: s.Rates.MailsPerAddressOwn, Window: 24 * time.Hour}); err != nil || !ok {
				return jobs.Refused, err
			}
		}
	}
	if slices.Contains(s.Config.AdminEmails, m.Recipient) {
		return jobs.First, nil
	} else if !account {
		return jobs.Stranger, nil
	}
	// accounts that anybody can make have a share of their own, so that they cannot use up that of the others
	if settled, err := tx.Settled(ctx, m.Recipient); err != nil {
		return jobs.Refused, err
	} else if !settled && s.Config.Registration == config.Open {
		return jobs.New, nil
	}
	if m.Known {
		return jobs.Known, nil
	}
	return jobs.Second, nil
}

// ConsoleLink creates a link for the operator of the host. It works in any browser, once, for 10 minutes, and creates
// the account if there is none. That it was created is in the audit log.
func (s *Service) ConsoleLink(ctx context.Context, email string) (string, error) {
	link := Secret()
	err := s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		if err := readable(ctx, tx, email); err != nil {
			return err
		}
		person, err := tx.EnsureAccount(ctx, email, "", "", i18n.Languages[0], nil)
		if err != nil {
			return err
		}
		if person.Status == "disabled" {
			return errors.New("this account is disabled")
		}
		if err := tx.CreateLoginToken(ctx, store.LoginToken{Email: email, Console: true, TokenHash: store.Hash(link), Valid: consoleValid}); err != nil {
			return err
		}
		return tx.Audit(ctx, store.Origin{Account: person.ID}, "", "login_link.create", "console", nil)
	})
	return s.Config.BaseURL.String() + "/sign-in/link#" + link, err
}

// AskForAccess stores the request form of somebody without an account. The answer is the same for every address.
func (s *Service) AskForAccess(ctx context.Context, origin store.Origin, r store.AccessRequest) error {
	return s.Store.As(ctx, store.Anonymous, func(tx *store.Tx) error {
		ok, err := tx.Allow(ctx,
			store.Rate{Bucket: addressBucket("access", r.Email), Limit: 3, Window: 24 * time.Hour},
			store.Rate{Bucket: "access-network:" + origin.Network, Limit: s.Rates.RequestsPerNetwork, Window: 24 * time.Hour})
		if err != nil {
			return err
		}
		if !ok {
			return ErrTooMany
		}
		return tx.AskForAccess(ctx, r)
	})
}

// TellAdministrators sends them a mail when somebody has asked for access since the last one, at most once a day. It
// names nobody: who asks stands behind the sign-in. It is not part of the request, whose time must tell nothing.
func (s *Service) TellAdministrators(ctx context.Context) error {
	if s.Config.Registration != config.Request {
		return nil
	}
	const bucket = "access-notice"
	told := false
	err := s.Store.As(ctx, store.System, func(tx *store.Tx) error {
		if count, err := tx.NewRequests(ctx, bucket); err != nil || count == 0 {
			return err
		}
		// a little less than the day after which old counters are deleted, so that the last one is still there to compare with
		if ok, err := tx.Allow(ctx, store.Rate{Bucket: bucket, Limit: 1, Window: 23*time.Hour + 30*time.Minute}); err != nil || !ok {
			return err
		}
		for _, email := range s.Config.AdminEmails {
			locale, err := tx.LocaleOf(ctx, email)
			if err != nil {
				return err
			}
			language := i18n.Known(locale)
			letter := mail.Write(&s.Config, language, mail.Requests, "link", s.Config.BaseURL.String()+"/admin")
			if err := tx.Queue(ctx, store.Mail{
				Kind: store.MailApproval, Recipient: email, // the outbox treats both alike
				Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
			}, approvalValid); err != nil {
				return err
			}
		}
		told = true
		return nil
	})
	if told && err == nil {
		s.Kick()
	}
	return err
}

// Decide approves or rejects a request on behalf of an administrator. Approval creates the account and sends a mail;
// a rejection is silent.
func (s *Service) Decide(ctx context.Context, admin store.Actor, origin store.Origin, id string, approve bool) error {
	err := s.Store.As(ctx, admin, func(tx *store.Tx) error {
		r, err := tx.Decide(ctx, id, approve)
		if err != nil {
			return err
		}
		action := "access.reject"
		if approve {
			action = "access.approve"
			if _, err := s.letIn(ctx, tx, origin, r); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, origin, "", action, id, nil)
	})
	if err == nil {
		s.Kick()
	}
	return err
}

// ErrLocked means that an administrator has locked the account.
var ErrLocked = errors.New("the account is locked")

// ErrAddress means that no new account is made for an address, see config.Unseen.
var ErrAddress = errors.New("not an e-mail address")

// readable refuses an address with characters that nobody sees, unless it has an account already.
func readable(ctx context.Context, tx *store.Tx, email string) error {
	if !config.Unseen(email) {
		return nil
	}
	known, _, err := tx.MaySignIn(ctx, email)
	if err == nil && !known {
		err = ErrAddress
	}
	return err
}

// letIn gives an address an account that may have buildings of its own, and tells the person.
func (s *Service) letIn(ctx context.Context, tx *store.Tx, origin store.Origin, r store.AccessRequest) (store.Person, error) {
	if err := readable(ctx, tx, r.Email); err != nil {
		return store.Person{}, err
	}
	person, err := tx.EnsureAccount(ctx, r.Email, r.Name, r.Company, r.Locale, nil)
	if err != nil {
		return person, err
	}
	if person.BuildingLimit != nil && *person.BuildingLimit <= s.Config.Limits.BuildingsInvited { // so far only invited
		if err := tx.SetLimit(ctx, person.ID, nil); err != nil {
			return person, err
		}
	}
	letter := mail.Write(&s.Config, r.Locale, mail.Approval, "link", s.Config.BaseURL.String()+"/sign-in")
	return person, tx.Queue(ctx, store.Mail{
		Kind: store.MailApproval, Recipient: r.Email, TraceID: origin.TraceID,
		Subject: letter.Subject, Body: letter.Body, HTML: letter.HTML, Language: letter.Language,
	}, approvalValid)
}

// LetIn does the same for an address that an administrator types in, whether it has asked for access or not. It returns
// the account.
func (s *Service) LetIn(ctx context.Context, admin store.Actor, origin store.Origin, email, language string) (string, error) {
	var person store.Person
	err := s.Store.As(ctx, admin, func(tx *store.Tx) (err error) {
		if ok, err := tx.Allow(ctx, store.Rate{Bucket: addressBucket("let-in", email), Limit: s.Rates.MailsToStranger, Window: 24 * time.Hour}); err != nil {
			return err
		} else if !ok {
			return ErrTooMany
		}
		if person, err = s.letIn(ctx, tx, origin, store.AccessRequest{Email: email, Locale: language}); err != nil {
			return err
		}
		if person.Status == "disabled" {
			return ErrLocked
		}
		if err := tx.Granted(ctx, email); err != nil {
			return err
		}
		return tx.Audit(ctx, origin, "", "administer.let_in", person.ID, nil)
	})
	if err == nil {
		s.Kick()
	}
	return person.ID, err
}

// Session returns who a session cookie belongs to.
func (s *Service) Session(ctx context.Context, secret string) (session store.Session, person store.Person, err error) {
	err = s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		session, person, err = tx.FindSession(ctx, store.Hash(secret), SessionIdle)
		return err
	})
	return session, person, err
}

// End revokes the session of a secret, if there is one.
func (s *Service) End(ctx context.Context, secret string) error {
	return s.Store.As(ctx, store.Auth, func(tx *store.Tx) error {
		session, person, err := tx.FindSession(ctx, store.Hash(secret), SessionIdle)
		if err == nil {
			err = tx.RevokeSession(ctx, person.ID, session.ID)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	})
}

// LocalPath returns a path on this instance, or "" for anything that could lead elsewhere.
func LocalPath(path string) string {
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" || len(path) > 3000 || !strings.HasPrefix(path, "/") ||
		strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n\t\x00") || !utf8.ValidString(path) {
		return ""
	}
	return path
}
