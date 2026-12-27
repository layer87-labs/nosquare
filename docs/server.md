# Nosquare server: design

How the optional server is built and why. To run one, read [operations.md](operations.md). Local use needs no server.

Marking: **[verified]** = source read on 2026-12-23 (list at the end), **[measured]** = number from this project, **[assumed]** = estimate.

Every section states one decision, the reason in a sentence and the alternative in half a sentence.

## 0. Scope

Three ways to use Nosquare, one binary:

| Mode | Command | Storage | Accounts |
|---|---|---|---|
| Local | `nosquare serve <dir>` | the building directory | none, listens on 127.0.0.1 only |
| Self-hosted | `nosquare serve --database-url ...` | PostgreSQL | built in |
| Public instance | same as self-hosted | PostgreSQL | built in, registration by request first, then open |

What the server does: sign people in, store buildings with their versions, run `derive` and `check` from the core, deliver the viewer and `geometry.json`, share by link, accept an AI client over MCP.

What it does not do: render anything (the browser does), edit geometry, run AI models, send mail other than for sign-in, invitations, the account itself and messages of the administration, track visitors.

## 1. Packages and process model

**Decision: one Go module, one static binary, one container image, one process type. PostgreSQL is the only other moving part.** Reason: an instance must cost almost nothing to run and a home user must be able to start it with two containers. Alternative: separate API, worker and MCP services, which buys nothing below thousands of active users.

```
cmd/nosquare/            CLI entry: derive, check, status, ..., serve, db, admin
geometry/, solve/, ...  the core; no network, no database
internal/server/
  httpapi/              routing, middleware, JSON API, problem responses
  web/                  HTML pages (html/template), embedded viewer bundle, message catalogues de/en
  auth/                 magic link, sessions, OIDC sign-in, access requests
  oauth/                who an AI client is: its published document and redirect addresses
  store/                all SQL (pgx/v5), migrations, row-level security setup
  jobs/                 derive worker pool, mail outbox sender, messages to the users, retention sweeper
  mail/                 SMTP sending, plain-text templates
  obs/                  slog setup, telemetry, health
api/openapi.yaml        the HTTP contract (source of truth)
deploy/helm/nosquare/    Helm chart
deploy/compose/         docker compose for home users
```

Rules:
- The core never imports `internal/server`. The server calls the same functions the CLI calls.
- Only `store` contains SQL. Every store function takes an `Actor` (account, OAuth grant, share link or system) as its first argument; there is no function without one.
- Dependencies stay few and pure Go: `pgx/v5` and the official MCP Go SDK. No web framework: `net/http` with its route patterns is enough.

**Web pages:** server-rendered HTML with small plain scripts, viewer bundle embedded unchanged as the web component it already is. Reason: five simple pages (sign-in, buildings, members, links, sessions) do not justify a second front-end application. All display text comes from message catalogues (`de`, `en`) from the first page on.

**Container image:** `cgr.dev/chainguard/static`, user 65532, read-only root file system, no writable volume, all capabilities dropped, seccomp `RuntimeDefault`, no service account token mounted. Uploads are read as a bounded stream in memory, so no temp directory is needed. Built for `amd64` and `arm64`, signed, with an SBOM.

**Configuration:** environment variables `NOSQUARE_*`, optionally a file. Secrets are only credentials for other systems (database URL, SMTP password, OIDC client secret). The server has no signing key of its own: every token is random and stored as a hash, so there is no key to rotate or leak.

**Replicas:** the process keeps no state between requests (sessions and tokens are in PostgreSQL, MCP runs in stateless mode, see 5). One replica is the default; two work without sticky sessions. Background jobs (mail outbox, retention) take a PostgreSQL advisory lock, so only one replica runs them. In-memory rate limits are per replica; the limits that matter for abuse are counted in PostgreSQL (see 3).

**Migrations:** numbered, forward-only SQL files embedded in the binary; `nosquare db migrate` applies them under an advisory lock and records a checksum per file. In Kubernetes this runs as a Helm pre-upgrade Job with the owner role; `serve` runs as a restricted role and refuses to start when the schema version does not match. Docker compose sets `NOSQUARE_AUTO_MIGRATE=true`. Reason for an own 150-line runner instead of a migration library: fewer dependencies and exactly one behaviour. Every migration must be compatible with the previous binary (add first, remove one release later), so a rolling update never breaks.

## 2. PostgreSQL schema

PostgreSQL 16 or newer. Ids are UUIDv7 generated in Go. All timestamps `timestamptz`. E-mail is `citext`.

### Tables

| Table | Key columns | Notes |
|---|---|---|
| `accounts` | id, email (unique), name, company, locale, status, building_limit, is_admin, created_at, deleted_at | one row per person |
| `identities` | account_id, issuer, subject (unique together) | OIDC sign-ins linked to an account |
| `access_requests` | id, email, name, company, message, status, decided_by, decided_at | request form of the closed phase |
| `login_tokens` | id, email, token_hash, code_hash, browser_hash, purpose, expires_at, used_at, attempts | magic links, see 4 |
| `sessions` | id, account_id, token_hash, created_at, last_used_at, expires_at, revoked_at, client_hint | browser sessions |
| `buildings` | id, name, head_version_id, settings (jsonb), stored_bytes, created_by, created_at, deleted_at | no address column; anything about the building itself lives in its files |
| `building_members` | building_id, account_id, role (`owner`, `editor`, `viewer`), added_by | access is per building |
| `invitations` | id, building_id, email, role, token_hash, invited_by, expires_at, accepted_at, revoked_at | 7 days, one use |
| `blobs` | building_id, hash (sha256), raw_size, data (bytea, gzip) | primary key (building_id, hash); immutable |
| `versions` | id, building_id, seq, parent_id, manifest (jsonb: path -> hash, size), input_hash, core_version, summary (jsonb), message, created_by, via, pinned, created_at | immutable; unique (building_id, seq) |
| `geometries` | building_id, input_hash, core_version, blob_hash, created_at | derived result, see below |
| `share_links` | id, building_id, version_id (null = follows head), token_hash, label, options (jsonb), expires_at, revoked_at, views | see 7 |
| `oauth_clients`, `grants`, `grant_buildings`, `grant_tokens`, `confirmations` | see 5 | codes and tokens stored as hashes |
| `idempotency_keys` | account_id, key, request_hash, status, response, created_at | 24 hours |
| `sheets` | building_id, id, account_id, record (bytea, gzip), created_at | what the numbers on a printed sheet stand for; the last 20 of a person per building, 512 kB at most; they count towards `stored_bytes`. The PDF itself is not stored |
| `no_invitations` | hash, since | addresses that want no invitations |
| `mail_outbox` | id, kind, recipient, body, attempts, send_after, sent_at, result, reason | body emptied after sending, final failure or refusal; never logged |
| `news_consents` | id, account_id, wording, agreed_at, withdrawn_at, withdrawn_by | who agreed to news, to which words; one open row per account at most; an ended one is deleted at the end of the third calendar year after |
| `messages` | id, kind, subject and text in both languages, state, created_by, started_at, finished_at, numbers | what the administration writes to the users |
| `message_recipients` | id, message_id, account_id, state, token_hash | one row per message and account; read and written by functions of the database only |
| `message_codes` | message_id, account_id, code_hash, content, people, expires_at, attempts | the code to start a message, at most one for each |
| `rate_events` | bucket, at | only for limits of mails, requests and new accounts; 24 hours, 7 days for mails to addresses without an account |
| `known_browsers` | hash, account_id, last_used_at | hash of the address and a secret in the browser; 400 days, 20 per account |
| `audit_log` | id, at, actor_kind, actor_id, building_id, action, target, trace_id, ip_prefix, details (jsonb) | append-only: the server role has INSERT and SELECT only |

**Members per building, no organisations.** Reason: the wish is "invite someone to my house", and one join table expresses it; an organisation layer would need its own roles, billing owner and transfer rules that nobody has asked for. Alternative: organisations own buildings; it can be added later as an optional `org_id` on `buildings` without touching versions.

**Instance admins** (`is_admin`, set from `NOSQUARE_ADMIN_EMAILS`) decide access requests, let people in by address, set an account's building limit, sign accounts out, lock and delete them. They cannot do the last two to administrators. A mail tells them when there are new requests, once a day at most and without naming anybody. They have no access to buildings they are not a member of; there is no bypass role in the application.

### Versions as immutable snapshots

A building is the set of files of a building directory (data-model.md section 3). The server does not model observations or rooms in SQL. Reason: the core stays the only authority on the format, and a schema change of the building data never becomes a database migration. Alternative: observations as rows, which would duplicate the core's validation in SQL.

- Each file is stored once per building as a blob, addressed by the SHA-256 of its uncompressed bytes and stored gzip-compressed. A version is a manifest that maps paths to hashes. A change of one observation file adds one small blob and one manifest row.
- **Deduplication is per building, not across accounts.** Reason: sharing blobs across tenants leaks whether someone else already has the same file and makes deletion a reference-counting problem; two different houses share almost nothing anyway.
- gzip, not zstd. Reason: the stored bytes are sent to the browser unchanged with `Content-Encoding: gzip`, with no CPU and no extra dependency; zstd would save an estimated 10 to 15 % [assumed].
- `input_hash` is the hash over the sorted manifest of all input files. `geometry.json` is not part of the manifest: it is a derived result, stored in `geometries` under (`input_hash`, `core_version`). It is kept for the head version, pinned versions and versions a share link points to. For any other version it is dropped after 30 days and recomputed on request, which is exact because `derive` is deterministic for a given core version.
- Restoring an old version creates a new version with the old manifest. History is never rewritten.
- A building's versions are kept until its storage quota is reached; then the write is refused with an error that names the fix (delete old unpinned versions). There is no silent thinning.

### Plans, photos and scans

**Decision: the server takes none, and there is no upload for them.** People give a plan to their own AI client, which sends rooms, openings and dimensions. Reason: plans and photos carry names, addresses, plot numbers and scribbled notes, and what is not here cannot leak. They are also the only thing that could turn 60 kB per building into hundreds of megabytes.

Two kinds of files arrive: an archive of a building, of which only the files in `building/files.go` are kept, and a filled measuring sheet as PDF. The PDF is read in memory and thrown away; what stays are the values the person confirms and the hash of the file. `evidence/...` references in observations are a path and a hash; the file stays with its owner.

What a client writes is free text all the same. The instructions of the server and the guide tell it to leave out everything about people; the preview lets the person see what would be stored. That is no guarantee.

### Protection against cross-tenant access

**Decision: both query scoping and row-level security (RLS).** Reason: one forgotten `WHERE` must not be enough to show a stranger's floor plan; RLS makes the database refuse it. Alternative: scoping only, which is what most small services do and what most cross-tenant leaks come from.

- Every request runs in one transaction that begins with `SET LOCAL app.actor_kind`, `app.account_id` or `app.share_link_id`. This also works behind a transaction-mode connection pooler.
- Tables with a `building_id` have RLS enabled, but not forced (deviation from the first version of this plan). Reason: `pg_dump` run by the owner of the tables refuses forced tables, so backups would need a superuser. Forcing only matters for the owner, and the server refuses to start as the owner, as a superuser or as a role with `BYPASSRLS`. Policies allow a row when the actor is a member of that building (checked through a `SECURITY DEFINER` function to avoid policy recursion) or when the share link belongs to it. Write policies additionally require role `owner` or `editor`.
- The server connects as a role that owns nothing, has no `BYPASSRLS` and cannot change policies. Migrations use a separate owner role.
- Sign-in tables (`login_tokens`, `sessions`, `grant_tokens`) have no tenant and are reachable only through the `auth` and `oauth` packages.

### Growth

| Item | Size | Basis |
|---|---|---|
| Input files of a house, compressed | about 25 kB | [measured] 60 kB total minus 35 kB geometry |
| Geometry of a house | 35 kB | [measured] |
| One further version | about 7 kB | [assumed] one changed observation file plus manifest |
| House with 50 versions, 1.5 geometries kept | about 0.45 MB | computed |
| 120-room office, same assumptions | about 1.5 MB | [measured] base, [assumed] versions |
| Audit log row | about 0.3 kB | [assumed] |

Small instance (50 people, 100 buildings): below 100 MB. 10,000 houses with 50 versions each: about 4.5 GB plus indexes. A 2 GB volume is enough for the small instance and 10 GB for a long time. A test checks the numbers with the example buildings.

### Backup and restore

- The database is the whole state. Self-hosted: a nightly `pg_dump` (documented command in the compose directory). Kubernetes: whatever the PostgreSQL operator offers, preferably continuous archiving with point-in-time recovery, backups encrypted, 30 days kept.
- `nosquare db verify` re-hashes every blob and checks every manifest. It runs after each restore drill and weekly.
- Restore drill: restore into an empty database, run `db verify`, start the server against it, open one building. Do it before you invite people, then every quarter.
- Every member can download a building with all versions as one archive (also the portability export, see 8). That is the user's own backup and the way to move to another instance.

## 3. HTTP API

**Decision: a small JSON API under `/api/v1`, described first in `api/openapi.yaml` (OpenAPI 3.1), handlers written by hand.** A contract test fails when a route or response does not match the file. Reason: the description is what other people build against, so it must not be an afterthought; generated server code is not worth a tool chain for about 30 operations. The web pages, the CLI and the MCP tools use the same store functions.

| Group | Operations |
|---|---|
| Session | request link, confirm link, sign out, list and revoke sessions |
| Access | submit access request; admin: list, approve, reject |
| Buildings | list, create (upload archive), get, rename, delete, restore within 30 days, export |
| Versions | list, get, create (upload archive or append observations), pin, restore, delete unpinned |
| Results | geometry, status, findings, next measurements for a version |
| Members | list, invite, change role, remove, leave |
| Share links | list, create, revoke |
| Account | get, update, export, delete; list and revoke connected AI clients |

- **Errors** follow RFC 9457 (`application/problem+json`) with three extra fields: `code` (stable, e.g. `E_VERSION_CONFLICT`; the core's own error codes pass through unchanged), `trace_id`, and `next` (one line, what to do). Messages are translatable; clients switch on `code`.
- **Lost updates:** every write to a building sends `If-Match` with the head version id it was based on. A different head gives `412` with the current head; a missing header gives `428`. `geometry.json` is served with a strong `ETag` (its hash) and, on a versioned URL, `Cache-Control: private, immutable`.
- **Idempotency:** creating requests accept `Idempotency-Key`. The same key with the same body returns the stored response for 24 hours; the same key with a different body gives `422`. Observations carry their own ids, so adding an observation that already exists with the same content is a no-op and with different content is a conflict.
- **AI clients** have a limit by network that is ten times wider, because hosted clients send the requests of all their users from a few addresses, and the same limit per account as people, counted separately from the person's browser.
- **Rate limits:** token buckets in memory per account and per network prefix (/24 for IPv4, /56 for IPv6), answered with `429` and `Retry-After`. Counted in PostgreSQL because they cost money or reputation: sign-in mails (3 per address and requesting network in 15 minutes and 10 per day, so that a stranger cannot use up somebody else's share; 15 per address per day from everywhere; for new addresses 10 per hour and 40 per day per network, 200 per day per /16 or /32; an instance-wide daily cap that counts only mails that are really sent), new accounts and access requests. A browser in which somebody has signed in to an address before has shares of its own, see 4.
- **Quotas** (defaults of the public instance, all configurable, per account adjustable by an admin):

| Quota | Default |
|---|---|
| Buildings owned per account | 10 |
| Stored bytes per building (all versions, compressed) | 20 MB |
| Stored bytes of all buildings of an owner | the two above multiplied; deleted buildings count until they are erased |
| One upload | 2 MB compressed, 10 MB unpacked, 500 files |
| New versions per building per day | 200 |
| Versions per building | 500; beyond that the oldest one that is not pinned goes |
| Files per version | 500 |
| Values in the files of a building | 1 000 000, YAML counts twice; counted before anything is parsed, because 50 kB of archive can hold millions. The office example with 118 rooms has 450 000 |
| Buildings owned by somebody who was only invited | 0 until an administrator approves them (`NOSQUARE_LIMIT_BUILDINGS_INVITED`); not in mode `open` |
| Answers kept for repeated requests per account | 200 answers and 1 MB for 24 hours; the oldest go first |
| Invitations to one address per day | 3 per inviting account, 10 altogether |
| Members per building | 20 |
| Active share links per building | 10 |
| Request body outside uploads | 256 kB |

- **Cross-site protection:** state-changing requests pass through `http.CrossOriginProtection` (Go 1.25) and must be JSON or multipart with the session cookie `SameSite=Lax`. Bearer tokens are accepted only on `/mcp` and for the CLI, never together with a cookie.
- Security headers on every page: a strict `Content-Security-Policy` without inline script, `frame-ancestors 'none'` (except embed, see 7), `Referrer-Policy: same-origin` (with `no-referrer` browsers send `Origin: null` with forms, which the cross-site protection needs), `X-Content-Type-Options: nosniff`.

## 4. Sign-in

**Decision: the server is its own identity system. E-mail magic link is the base, OIDC is an optional extra, passkeys come later.** Reason: it must run without any external identity provider.

### Registration modes

`NOSQUARE_REGISTRATION` is `closed` (only invited or approved addresses), `request` (closed plus a public request form: e-mail, name, company optional, a line of text) or `open`. In `open` mode the first confirmed link for an unknown address creates the account and leads to the first building; there is no second form. The mode is a setting and no switch in the administration.

### What an open instance needs

Everybody can cause mails, accounts and stored files, so each of these has an order in which people have to stop, and those who have been there longest stop last. What decides about it must not tell who has an account.

- **Known browsers.** A sign-in leaves a random secret in the browser (`__Host-known`, 400 days) and the hash of address and secret in the database. A request from such a browser is counted for this browser and, together with all others like it, for its address (12 a day), not for the network, so neither strangers nor neighbours can use its share up. The count for the address is needed because every sign-in can make one more browser known. The secret gives no access and only the holder learns anything from it. At most 20 per account; signing out everywhere by an administrator removes them.
- **What others have used up** is not refused, because that would lock out somebody who is not to blame, and it is not answered differently, because that would tell who has an account. The outbox decides in the background: when a network or the area around it has had its mails, only accounts and invited people still get one; when an address has had its 15 mails of a day, only somebody whose sign-in from the same network is in the log, 10 a day. The page for the code says when a network or the instance is crowded; that depends on nobody's address. Beyond ten times the hourly number a network gets 429, and the area around it beyond fifty times, so that the queue stays short. Mails for known browsers and administrators go out before all others, those for some people only last; this order follows from the request alone.
- **Mails of the day** are one counter with marks at 50, 70, 80, 90 and 100 percent, see `jobs.Standing`: new addresses, invitations and notices stop first, then sign-ins to accounts younger than 30 days (on an open server, because anybody can make those; a second counter keeps them to a fifth of the day and one network to a twentieth, so that they do not use up the share of new addresses), older accounts, their known browsers, and administrators last. So everything above a mark is a reserve that nobody below can touch. Mails to an address without an account, and invitations, are also counted for that address, 5 a day and 10 in 7 days. The first mark can tell somebody who uses up half of a day's mails whether one more address has an account; accepted, because it costs a day and is seen in the administration.
- **New accounts** are counted when the address has been confirmed, so the answer may be honest.
- **Storage** is counted as files plus the kept results of the core. For 30 days an account has less of it, a fifth at the start and more every day, and it stops at four fifths of the instance. An administrator can erase an account at once, which frees it.
- **Computations** of accounts younger than 30 days never get the last worker and at most half of the queue. Each account computes one thing at a time.
- **The log** ends at 3000 steps a day per account, but never for steps that take rights away; otherwise a thief who fills it would be safe behind it.
- **Places for transfers**, see 6.

### What whoever invites can see

Members who may invite see for 30 days what has become of an invitation: waiting, handed to the mail server, refused, not sent, opened, accepted, declined, withdrawn, expired. The page of the invitation says so to the invited person. Decisions:

- **No pixel and no picture per recipient.** The states come from the answer of the relay and from our own page.
- **Opened** needs a movement, a touch or a key on the page, or the sign-in from there, because mail providers open links to check them. Opening accepts nothing.
- **Sending again is a new invitation** with a new link that ends the old one, so it falls under the same limits. There is no button after a no.
- **The link is not shown to whoever invited.** Only its hash is stored, and that only the mail holds it is what makes accepting by signing in safe.
- **States must not tell who has an account,** so an address gets the same number of invitations with and without one, and "not sent" does not say whether a limit or the wish of the address is behind it.
- **No more invitations:** one button on the page of the link, without signing in, or in the account. A hash of the address is kept. The invitation still waits in the account, only the mail is not sent.

### Magic link

1. The person enters an e-mail address. The answer is always the same page ("if this address may sign in, a mail is on its way") after the same time; the mail is queued in `mail_outbox` and sent by a background job. Unknown addresses get no mail in `closed` and `request` mode, so the server cannot be used to send mail to strangers. No new account, invitation or request takes an address with characters that are not shown; it gets the answer of any malformed address. Only the sign-in page takes such an address, because an account may be older than this rule. It then says that no new account is made, whether there is one or not.
2. The server creates 32 random bytes as link token and a separate 8-character code, stores only their SHA-256 hashes, valid 15 minutes, one use. At the same time it sets a short-lived `__Host-` cookie with a random value in the requesting browser and stores its hash with the token.
3. The mail has the link and the code, as plain text and as HTML.
4. Opening the link (`GET`) changes nothing; it shows a page with one button. Only the `POST` from that page consumes the token, in one atomic `UPDATE ... WHERE used_at IS NULL`. Reason: mail scanners and link previews fetch links; they do not press buttons and they do not have the cookie.
5. The token is accepted only in the browser that holds the matching cookie. Opened anywhere else, the page says so and offers two ways: type the code into the browser where sign-in was started, or start again here. There is deliberately no "approve the other device" button, because that is exactly what a phishing attacker would ask a victim to click.
6. The code allows 5 attempts, then the token is dead. Older links stay valid until their 15 minutes are over; each one works only in the browser that asked for it. Signing in with one of them ends all others of the same address.

Self-hosting without mail: `nosquare admin login-link <email>` prints a link on the console of the host. It is not bound to a browser, works once and for 10 minutes, and leaves an entry in the audit log. A household instance needs no SMTP at all.

### Sessions

Opaque 32-byte token in a `__Host-session` cookie (`Secure`, `HttpOnly`, `SameSite=Lax`), stored hashed. 30 days idle, 90 days absolute, new token at every sign-in. The account page lists sessions and connected AI clients with last use and lets the person revoke each one. Disabling an account revokes everything at once.

### OIDC

Any provider with OpenID Connect discovery, configured per instance by its issuer URL (several allowed): authorization code flow with PKCE, `state` and `nonce`. An identity is the pair (issuer, subject). It is linked to an existing account by e-mail only when the provider is marked `trust_email` in the configuration and the claim `email_verified` is true. OIDC only signs a person in; tokens for MCP are still issued by Nosquare itself (see 5). Registration mode applies to OIDC sign-ins too, unless the provider is marked `allow_signup`.

### Passkeys

Later, as a second way to sign in after a first magic link, with WebAuthn. Nothing in the schema blocks it; it adds one table.

### Mail

SMTP submission with TLS to a relay the operator chooses. Plain text and HTML that say the same, no tracking, one picture (the logo, which travels with the mail), nothing loaded from anywhere, the instance name in the subject. The operator is responsible for SPF, DKIM and DMARC of the sender domain; the deployment notes say how to test them. Failed sends are retried with back-off for one hour and then dropped; the sign-in page tells the person to try again.

**Messages of the administration** use the same outbox. Starting one writes a row for each recipient; a background job moves them into the outbox one by one, at most five ahead beside those that the relay does not take for their address yet (at most 500, they stand behind all others), with a counter of their own for the day. So the outbox stays short, a stop works at once, and nobody is in the list twice.

- **Order:** the mails of messages are claimed after all others, and one at a time, so the other places of the outbox stay free for sign-ins.
- **At most once:** other mails are sent again when the outcome is unknown, because a second sign-in mail does no harm. The mail of a message is marked while the relay has it; when the mark is still there after a restart, or the connection ended after the text and before the answer, it counts as failed.
- **Asked again before it leaves:** whether the message was stopped, and whether the account is still active and still wants news.
- **The link that ends news** is random, only its hash is stored, and it can do nothing else. `GET` shows a button. The `POST` reads no cookie and no body, because mail programs send it themselves (RFC 8058), and the answer does not tell whether the link was right.
- **Who a message goes to** is decided in the database (`message_audience`), not in the page. The administrator confirms a number, and nothing starts when the number is another one by then.
- **A second proof:** starting needs a code from a mail to the administrator. It is made like that of a sign-in and bound to the message, a hash of its kind and texts, the number of people, the account and the session. It signs nobody in. Only its hash is stored, in `message_codes`; five attempts, 15 minutes, five codes an hour.
- The text of a message is paragraphs and `https://` links that show where they lead. The preview is the mail itself in a sandboxed frame whose policy allows neither scripts nor requests.

## 5. MCP

Checked on 2026-12-23: the current MCP specification revision is **2026-07-28** [verified]; the official Go SDK `github.com/modelcontextprotocol/go-sdk` is at **v1.9.1** (2026-12-07) and supports that revision since v1.7.0 [verified].

### Transport

**Decision: streamable HTTP at `/mcp` with `StreamableHTTPOptions.Stateless = true` and JSON answers, `SupportedProtocolVersions` pinned in code (2025-06-18, 2025-11-25 and 2026-07-28, each one tested).** Reason: the SDK accepts 2026-07-28 requests only in stateless mode [verified], and stateless means no session affinity between replicas. There is nothing to remember: every call names its building.

- **Several buildings:** every tool except `list_buildings` requires `building_id`, and every answer repeats the name of the building and its head version, so a mix-up is visible at once.
- **One building:** at `/mcp/b/<building-id>` the id is implied, missing from the schemas of the tools, and no other building can be reached. The address is a resource of its own: a token for it does not work at `/mcp`, and the other way round.
- The SDK runs a tool in a goroutine of its own, where a panic would end the whole server; a middleware catches it.

### Authorization

The specification makes the MCP server an OAuth 2.1 resource server and leaves the authorization server open [verified]. The Go SDK ships the resource side (`auth.RequireBearerToken`, `auth.ProtectedResourceMetadataHandler`) and client helpers, but no authorization server [verified].

**Decision: Nosquare issues the tokens itself with a small built-in authorization server in the same binary and on the same origin.** Reason: the server must work without an external identity provider, the accounts live here, and the specification forbids passing a foreign token through. Alternative: require an external OIDC provider for MCP, which would break the home case. Even when OIDC sign-in is configured, the provider only proves who the person is; the MCP token is always from Nosquare.

What is built (authorization code grant with PKCE and refresh, nothing else):

| Endpoint | Purpose |
|---|---|
| `/.well-known/oauth-protected-resource/mcp` and `/.well-known/oauth-protected-resource` | RFC 9728 metadata; `resource` equals the MCP URL exactly as users enter it |
| `/.well-known/oauth-authorization-server` | RFC 8414 metadata |
| `/oauth/authorize` | sign-in if needed, then the consent page |
| `/oauth/token` | code exchange and refresh, form-encoded |
| `/oauth/revoke` | RFC 7009 |
| `/oauth/register` | dynamic client registration, **off by default** |

- **Client registration: Client ID Metadata Documents.** The metadata advertises `client_id_metadata_document_supported: true` and `token_endpoint_auth_methods_supported: ["none"]`. Reason: the specification recommends these documents and has deprecated dynamic registration since 2026-07-28; Claude uses them when both values are advertised and otherwise falls back to dynamic registration, which would create a new client row on every connection [verified]. Dynamic registration stays behind a switch for older clients, rate limited, unused registrations removed after 30 days. The consent page says that nobody has confirmed the name of such a client.
- **Redirect URIs** must match the client's document exactly. Loopback redirects (`127.0.0.1` and `localhost`) match with any port, which Claude Code needs; the hosted Claude apps use `https://claude.ai/api/mcp/auth_callback` [verified].
- **Fetching a client document** is the one place where the server calls a URL chosen by a stranger. It is fetched only over HTTPS, only from public addresses (checked for the very address the connection goes to, after the name was resolved), only on port 443, only for somebody who is signed in, without following redirects, with a 5 second time-out and a 64 kB limit, cached according to its HTTP headers for at most 24 hours. The `client_id` inside must equal the URL.
- **Also advertised and enforced:** `code_challenge_methods_supported: ["S256"]` (PKCE mandatory), the `iss` parameter on every authorization response (RFC 9207), the `resource` parameter (RFC 8707) on authorization and token requests, which must equal an MCP URL of this instance. A parameter given twice is refused.
- **Consent page:** shows the client's name, the host of its redirect URI (with a warning for loopback-only clients), the requested scopes, and a list of the person's buildings to tick. **A grant covers only the ticked buildings.** Reason: this bounds what a confused or manipulated AI client can reach. Creating buildings is a permission of its own, off by default and only together with changing: the new building belongs to the person, counts against their limit and is ticked for this connection.
- **Back to the client** goes a small page with an immediate refresh and a visible button, not a redirect: browsers apply `form-action` of the CSP to redirects after a form as well, and where the client leads next is unknown.
- **Scopes:** `buildings:read` and `buildings:write`. A request without a token gets `401` with `WWW-Authenticate: Bearer resource_metadata="...", scope="buildings:read buildings:write"`; the person can untick writing on the consent page. A connection that may not write does not see the write tools at all (deviation from the first plan, which had a step-up with `403`). Reason: a model does not try what it does not see, and hosted clients handle a step-up unevenly.
- **The database decides, not the tool:** a grant is an actor of its own (`app.grant_id`). In its transactions a person's role counts at most as editor, only in ticked buildings and only as long as the person has it; accounts, members' invitations, sessions and the log are out of reach. The role `viewer` never writes, whatever the grant says. Leaving a building unticks it.
- **No address of a member in an answer:** an account without a name is written into measurements and entries with its e-mail address, and the pages show it. Every MCP answer leaves these addresses out last of all: the person of the connection is "the person of this connection", other members are "another member", and an address in a field that says who did something is "somebody else" when it belongs to no member of today. The files stay as they are. When a client rewrites a text in which somebody has typed the address of a member, the text comes back with these words in place of the address. The address of a former member that somebody typed into free text stays. The members are read as the person for this, only to know what to leave out.
- **Tokens:** opaque random values, stored as hashes, bound to the grant and to the resource. Access tokens live 1 hour, refresh tokens 60 days and rotate on every use; using an old refresh token again revokes the whole grant. Reason for opaque tokens instead of signed ones: revocation works at once and there is no signing key; the price is one indexed lookup per call. The token endpoint answers within the 10 seconds Claude allows [verified]; an invalid refresh token gives `invalid_grant`.

### Tools

A thin wrapper: every tool calls the same store and core functions as the HTTP API, with the same quotas, `If-Match` logic and audit entries. Results are structured (`structuredContent` with an output schema), mirror the CLI's `--json` output and include the core's "next sensible step".

| Tool | Scope | Does |
|---|---|---|
| `list_buildings` | read | buildings of this connection: id, name, a label without an address ("2 storeys, 11 rooms, 151 m²"), role, head version |
| `building_status` | read | what is determined, quality of the rooms, open findings in short, storage use |
| `check` | read | findings of the head version with the core's question keys, in pages |
| `next_measurements` | read | the ranked list of measurements that bring the most |
| `read_model` | read | one part: overview (with the plot and where its points are), a storey, an object with its geometry and observations, on the plot also with area, slope and heights, the shutters of all windows, the versions that are kept, the schemas, types, known properties, object templates and the guide of the skill |
| `view_link` | read | a link to the viewer of this instance that requires sign-in |
| `quantities` | read | counts windows, doors, fittings and surfaces, by storey, room and kind, with what is not recorded |
| `boards` | read | what is inside the distribution boards; which breaker a socket, a light, a cable or a room is on; what goes off with a device |
| `what_lies_here` | read | lines, trenches and devices recorded around a place in the garden, with distance and depth, and what is not certain about them |
| `found_lines` | read | cables and pipes that people came across: where, what they look like, which ends are not known, and the rooms on both sides of the wall whose drawing shows them |
| `todo_list` | read | the to-do list: open entries, or by state, kind, room and person, in pages with whole texts; findings that were dropped although the check still reports them are named apart |
| `sheet_link`, `drawing_link` | read | makes a measuring sheet or a drawing (also the walls of one room with the lines found in them, or the recorded rafters below solar panels) and returns its address, which requires sign-in |
| `show_building` | read | a picture of the whole house, a storey or a room, from a side, a corner or above, with or without the plan (one PNG of at most 1 MB, drawn by `internal/show` in the process for untrusted input; nothing is kept), and in words what is planned, what is only estimated or assumed, and what is recorded but not in the picture. 10 a minute for one account, 5 at once |
| `try_arrangement` | read | a room with its furniture moved, added or left out, without storing it: two pictures (3D and plan, PNG, drawn by `internal/picture` in the process for untrusted input, at most 1 MB each), places, what overlaps or stands outside, blocks a door, a window or a socket, how wide the ways are, and what cannot be said because a size is unknown |
| `read_plan` | read | what is planned: lines with lengths, devices, surfaces, garages, trees and the like outside with their area or length (`on_the_plot`), solar panels with the shade on them and whether single ones were moved, the recorded rafters below them with the source of every distance (`rafters`; with very many rafters only their sums, `rafters_left_out` says so), the counter battens and battens of the layers of the roof and what is missing there (`battens`), all panels together and by side of a roof with power, share, shade and yield (`panels_overview`), what somebody read off or was told about the motor of a shutter and its cable (`given`, not a size that was worked out), the sides of the roof and of the house, material, what a planned line comes close to, and the note that it is a planning aid. `fall_unknown` beside `pitch_deg` says that nobody knows the fall of a flat roof, so 0 is only how the model shows it |
| `heat_loss` | read | rough heat loss of the heated rooms by part, what is missing for it, and what insulation or new windows would change; measures can be tried without storing them. `lacking` names rooms and storeys that are in none of the figures |
| `check_plan` | read | what `enter_plan` would make of a floor plan in an empty building, with the findings, such as a chain that does not add up to its total; nothing is stored, and it waits in the same queue as every other computation |
| `radio_coverage` | read | how far WLAN or Thread probably reaches on a storey and in the whole house, what walls take, measured signals beside the estimate; computes tried places without storing them |
| `add_observations` | write | appends observations, returns the read-back, the change in findings and, under `values`, what else counts for the same thing; `replaces: current` takes the place of all of it |
| `import_sheet` | write | takes the values of a measuring sheet as the client read them; doubtful ones are held, not entered |
| `edit_model` | write | up to 200 operations as one version: add, set and remove rooms, walls, openings, elements, installations and points; place free objects from templates, one by one or as the arrangement that was tried, enter or change the layers of a roof as its page does (`roof_layers`, the only operation of its call), or those of a floor or ceiling (`floor_layers`, also alone), save templates of one's own, record properties with their source; also points and elements of the plot, its name and boundary (`set` with `kind: plot`), a guessed boundary (`rough_plot`), a bank from its pitch (`bank`), and a planned driveway, path or terrace from its middle line, width and radius (`course`): the outline is worked out and stored as ordinary points and `coordinate` observations with the source `assumption`, and `courses` in the answer has the smallest radii of the edges, the widths, and what lies within 5 m of both ends; `boundary` says whether the boundary is recorded, guessed, not known or missing, and `points_that_stay` names corners and points of the fall before that something else stands on; `outer_corner_mm` says how far the corner of a sharp turn without a radius sticks out. With the `id` of a planned surface it gets another outline, and corners that nothing needs any more go |
| `enter_plan` | write | rooms, walls and openings from the dimensions of a floor plan, in the format of `nosquare draft`; its open questions get onto the to-do list, up to 50 at once |
| `write_found_line` | write | writes down a line that was found; a new one is stored at once, a change with `confirm` |
| `change_plan` | write | plan lines, devices (also the motor of a shutter at a window) and solar panels, move single panels, enter or change what casts shade next door and where the house stands, enter radio data, losses of walls and measured signals, drop them or record them as built; always shown first and stored with `confirm` |
| `write_heat` | write | what the person says about heat: heated rooms, temperatures, what is behind a wall, U-values, planned insulation; always shown first and stored with `confirm` |
| `write_board` | write | records what is inside a distribution board; always shown first and stored with `confirm` |
| `write_entry` | write | up to 50 new entries on the to-do list, also made of findings of `check`, as one version; or a change of one entry, where what is not given stays |
| `restore_version` | write | makes an earlier version the present one, as a new version; always shown first and stored with `confirm` |
| `create_building` | create | an empty building with its storeys; offered only with the permission for it |

- **Every write** needs `base_version`, is validated and derived in the process for untrusted input before anything is stored, creates exactly one version and returns its number, the difference and the findings it opened or closed. When somebody was faster, the answer is `E_VERSION_CONFLICT` with the versions since and what they changed.
- **`edit_model` takes objects, never files or paths.** Ids cannot change, storeys and the building cannot be added or removed, and what the schema refuses is refused. Removing an object also removes the observations that refer to it; the answer says how many. The version before keeps everything.
- **`change_plan` takes up to 30 steps** that are one preview and one version. They are carried out in order, each on the building as the one before has left it, so the result is that of single changes. A step can name what it makes (`as`), and later ones use the name with a `$` in front where an id goes. One that fails is named and takes all of them with it. Steps with panels compute the building again; when that would get too long for one run, the answer says how many fit. One thing alone at the top, without `steps`, still works.
- An answer has at most 200 kB and comes in pages, so that a large building does not fill the context of the model.
- **What could not be computed is said in every answer about a building.** The field `incomplete` names what is missing in the numbers beside it; `check` gives the reasons. It is absent when nothing is missing. The estimate of the heat loss names a room or storey that it had to leave out in `gaps`, and the note of the shade names what the building lacks. A drawing that could not be made is a sheet that says so.
- Files do not travel through tool arguments. Reason: an AI client reads the photo or PDF itself and sends values; binary data as base64 in a tool call is slow, size-limited and passes through the model.
- **`write_entry` stores new entries at once, a change only after a confirmation** that shows the entry before and after: what somebody wrote down is not changed behind their back. Every entry says when, by whom and which way (browser, AI client, command line) it was last written.
- **Entering a plan again keeps the entries of its questions**, with their answers. A question that the drawing no longer asks is cleared, and the preview names it.
- **What is stored without asking has a limit of its own**: 50 versions a day and building, for new entries and measurements together, out of the 200 that a building may get. All versions from AI clients together, confirmed or not, may take up three quarters of them (150), so a person in the browser always has some left. When a building has too many versions, these go first, and they never push out any other.
- Not in the first version: confirming a finding as a real deviation, MCP over stdio, and `login`, `push` and `pull` of the CLI.

### Building texts and prompt injection

Room names, notes and observation remarks are written by other people (co-editors, imported plans) and are returned to an AI model that can call write tools. Measures:

- Free text appears only in named fields of the structured result, never mixed into instructions; each text is stripped of control characters and cut after 2,000 bytes, except for the to-do list, whose texts may come back with a change. The server's MCP instructions say that these fields are data.
- No tool fetches a URL, sends mail, invites a member or creates a public share link. `view_link` returns only a sign-in-protected address on this instance's own origin. So there is no tool an injected text could use to move data out.
- Write tools take ids, never names, and act on one building per call. The grant is limited to the ticked buildings.
- An AI client in a loop cannot push out the history or use up the day: when a building is full, it makes room only among versions that came from an AI client.
- Every MCP write is one version, marked `via: mcp` with the client's name, visible in the history and undoable in the browser.

### Destructive actions

**Rooms without an AI client:** `/buildings/{id}/rooms/new` adds a room with four walls, or an L, from the lengths that somebody types in. They are stored as `source: statement` with a standard deviation of 20 mm in `observations/rooms.jsonl`, so every measurement outweighs them. The outline of the storey grows around the new room, an outer wall that it covers becomes the wall between two rooms, and openings stay where they are. No room, no position and no measured value that was there changes; where a door or a window would end up in a corner, nothing is stored.

**The ground outside without an AI client:** `/buildings/{id}/ground` lists the known heights with their source and takes the height of the ground at a point or a corner of the house, below the floor of the ground storey (`60`, `60 cm` or `0.6 m`; a fraction below 10 without a unit is refused). The place and the source have to be chosen. The card "Plot" takes the name and the boundary: points or corners of the house, one after the other; one that crosses itself is refused. For a plot nobody has measured it guesses a boundary from the area, the width and the distance from one wall of the house to the street: a rectangle parallel to the house, in the middle unless the distance to the left edge is given. It is shown first, with the way each number was computed, and refused with the reason when the house does not fit. Its corners are `offset` observations from that wall with the source `assumption` and an uncertainty of a tenth of the longer side, at least 1 m, so distances measured later decide. A boundary that is there goes only when the person ticks that; corners that somebody has measured are never moved, the guess gets new ones. Under "More" the page enters a wall or bank between two levels (of a bank two of height, level distance and pitch are enough, the third is computed and shown first), with its foot as two new points, and plans a surface with a fall in percent. A planned one can be dropped, or said to be built since a day that is not to come; a wall or bank entered by mistake can be taken back; for a garden wall without a foot the page asks whether the ground is as high on both sides; [which surface a depth counts from](data-model.md) follows from that. A wall or bank whose foot would lie in the house, not below its top, or across another one is refused. The page never moves the house. What water does, how steep something may be, whether a wall or bank holds and what building law says is not checked, and the page says so to every reader. Other points in the garden come from the measuring sheet; surfaces come from files or an AI client.

Steps outside and inspection shafts are entered under "More" as well, on points that are there. Steps need two points at the lower edge and two at the upper one; the number may stay empty, and the height of one step follows from the heights of the points. Steps whose lower edge does not lie below the upper one are refused; when heights are changed later so that this is no longer so, the page says it at the steps. A shaft needs a point and what runs through it, which may be unknown; how far its cover lies above or below the ground may stay empty. A number and a height need a source. Both values can be changed later, and what was entered by mistake can be taken back, except a shaft at which lines end. A second flight on the same four points or a second shaft on the same point is refused. A planned one may stand beside one that is there; when it is said to be built, the other counts as removed. For steps the page asks for the day and says before that every depth measured below them until then becomes unknown, until the ground is measured again. Lines at the old shaft stay at it, and the page says how many there are.

**A roof without an AI client:** `/buildings/{id}/roof` makes or changes a gable or hipped roof with its ridge in the middle, a shed roof or a flat roof, over a house with four sides. The first step asks for the shape and for how the heights are measured: inside, from the floor to the slope at the inner side of the wall, or outside, to the top of the covering at its outer side. The second one asks for the eaves, the height there, and either the height of the ridge or the pitch; overhangs and thickness may stay empty. A flat roof needs only its height, at the low side; its fall in percent (at most 10) and the side it falls to may stay unknown. The model is level then, and the page says that the fall is not known. When it becomes known later, the corners keep their places; it is refused while solar panels, windows or gutters would lie the other way round. Each value needs a source and is kept with it, and the corners are computed, see [the data model](data-model.md#roofs-entered-in-the-browser). Where the attic is set in, the roof can lie over the outline of the storey below. Outer walls without a `top`, of every storey from that one up, then reach the roof where nothing stands on them, and a level ceiling that the slope would cut follows it. A height that was measured is compared with the slope at its own corner, so a measured knee wall or slope agrees with the roof. The roof is refused, with the name of the room and both heights, when it would lie lower there by more than 5 cm or three times the uncertainty. Heights from a plan count in the same way unless those of the roof are measured, and typed ones never. Only where the measured corners are level although the slope is not, the ceiling counts as level in the other corners too. When a ceiling that follows the roof was measured lower than the slope by more than that, although the room is high enough to reach it, the page names the room and the difference: nobody but the person can tell which height is wrong. It also names a room whose ceiling was measured at one height of 1.80 m or more just where the slope is, and that goes on up to a height nobody has measured: such a ceiling could be level. When walls or values have changed since, the page says so and the roof moves when it is saved again. The form changes only what it wrote itself: a roof with other planes, or with a corner that somebody measured or moved, is shown and left alone, on the page and in the tool behind it. A value of the form that somebody else has recorded counts more than the one typed in and is shown in its place; when two of them differ, or it was measured in the other way, the roof is only shown. Another shape or other eaves keep the element with all that is recorded on it, and are refused while solar panels, windows or gutters are on the roof or something else is recorded at a corner or on one side. Before another shape is stored, the page names what somebody else has recorded and it would drop. A hipped roof has its ridge along the longer sides and its eaves at one height all around. All of its sides have to be as steep, since the covering and the underside would else not meet along the hips; short sides that differ by more than 0.5° are refused. The pitch of its short sides may stay unknown: the model takes that of the long sides, the page says so, and the corners count as estimated. On a square house the four sides meet in one place. Half-hipped roofs, dormers and several wings come with files or an AI client.

**A roof in one step for AI clients:** `read_model part=roof` answers what the page knows: what is missing before there can be a roof, the storeys and sides of the house, and the roof that is there. The operation `roof` of `edit_model` takes the values of the form and goes the same way through the same checks, shown first and stored with a confirmation. Its answer has the roof as it would be, and its remarks say what the model assumes where nothing was given, which values no longer count and which rooms the roof cuts into. A roof made this way can be changed on the page and the other way round.

**Roof windows without an AI client:** the same page lists the roof windows, also those of a roof from files, and `/buildings/{id}/roof/window` adds, changes and removes one. The first step asks from where it was measured: in the room, at a wall below the slope, or from outside or a plan, at a side of the roof. The second one asks for width, height along the slope, and two distances: in the room from the left corner of the wall to the near side of the window and from the floor straight up to its lower edge, on the roof from the left end of the lower edge to the middle of the window and up the slope. They are stored as they were measured, with their source; see [Roof windows and solar panels](data-model.md#roof-windows-and-solar-panels). A window that would not lie in the roof with these measures, or would lie on another one, is refused. What was measured in another way, for example from the right corner or with a depth down the slope, can only be removed there. A side of the roof whose lower edge has a kink or a gap is not offered, because it has no left end that everybody would measure from; further points in one line with it do no harm. The page names panels that are there and lie where a window is. Dormers are not possible, and windows that are only planned come with files or an AI client.

**The plot through an AI client:** `read_model part=overview` gives for every point of the plot its place, how sure that is and from what it follows, and the height of the ground where it was measured; `id=plot` leaves the house out. Long lists come in parts with `next_offset`. `part=object` with the id of a surface, bank, garden wall or flight of steps or of the plot itself adds `plot`: the points with the edge they belong to, area, slope, height or step in the ground. Of a bank and of a wall with a foot, height, slope and step are those halfway along, and `ends` has both ends, which can differ. `place_not_determined` marks a point that the measurements do not settle. With `two_places_possible` two places fit, and an estimate settles nothing: only one more distance tells which. A point that hangs on such a one is marked too. `area_m2` is without the house and without what lies on top; what is only planned there does not count. `outline_m2` is the whole outline. A planned surface with a `grade` also has `new_surface`: the height of each corner above the ground, the fall along each side, and how much earth goes and comes; the preview of a change shows the same under `new_surfaces`, also when only a corner or the ground below it changes. The m³ of earth hold for `computed_over_m2`, the m³ of the layers for `area_m2`. `left_out_m2` is the part where nobody knows the ground, with the reason: beyond the boundary it is only known where its height is recorded at every corner, and without a recorded boundary only between the recorded heights. `area_m2` is the whole outline without the house and without what stands there or is planned to: other surfaces take nothing off it, and `also_planned_here` names other plans on the same ground. `ground_source` says at each corner and for the whole whether the heights were measured, read off a plan or assumed. `in_the_way` lists what is recorded inside the outline of a planned surface or building. Lines, shafts, trenches and found lines come first and are never left out, also those whose place is not known or not sure, and those drawn beside it for which a second place fits the measurements; of the rest 40 are listed and `in_the_way_not_listed` counts the others by kind. A line that only crosses has its depth at the place where it lies highest, or the reason why nobody can tell it. `within_the_layers` is `yes`, `no` or `cannot be said`: an assumed depth can give a yes, never a no, and two values that differ by less than twice their uncertainty give neither. A line that ends at a device inside the outline comes up there and never gets a `no`. `before_digging` is always there: the list only knows what is recorded, the operators of the networks have the plans. What nobody knows is missing, and `unknown` gives the reason.

`place_sigma_mm` there, and `sigma_xy` of a point, is the uncertainty of x and of y, each by itself, computed from everything that was measured. A point of which there are only rough estimates keeps the uncertainty that was given; several estimates make it smaller. As soon as something was measured to a point, the number never goes much beyond 1000: from about 600 on it can mean 1000 or much more.

**What counts beside a new value:** several values for the same thing count together, weighted by their uncertainty. So `values` in the answer names, for every new row that is not alone, the others (`counts_beside`), those it takes the place of (`no_longer_counts`) and the `result`, if that is one number. A row with `replaces: current` takes the place of all that count today, also of a distance measured from the other end. For a height every corner of a level floor is the same thing; the corners of a floor with a slope are something else each. An estimate that takes the place of a measured value needs a confirmation. `not_used` says why the model takes no notice of a value, such as the width of an opening, which follows from its jambs. Measured is what comes from a tape, a laser, a level or a scan, and here also what was read from a photo. When a call has very many values, `values_not_shown` counts those that did not fit into the answer.

A new room is assumed to be level with its storey, and that holds its floor against a height that is entered at one corner. Other heights of the same floor hold it as well. If less than the entered height comes out, `held_by` names the assumption or the values that hold the floor, and `result` is what is left. Storing needs a confirmation when more than 20 mm and more than a tenth of what the height would move are lost, however rough the height is. It also needs one when a height with `replaces: current` takes out one that was measured at another corner of the floor. A corner that belongs to two rooms moves neither floor by itself; the answer asks for one that only one of them has. A height with `replaces: current` takes the place of that assumption as well: the floor stays level in itself and moves as a whole. Between two rooms it is the floor at the end (`to`) that moves.

**What a change moves:** `difference.changed` in the answers of `edit_model` and `add_observations` also names points, rooms, walls and what lies on the plot that nobody has edited but that lie elsewhere with the new measurements: `moved` has `from_mm`, `to_mm` and `by_mm`, or the area, thickness, height or size (`size_mm`, `sill_mm`, `floor_mm`) before and after. What moves furthest comes first. Points that move by less than 1 mm are only counted, in `points_moved_less_than_1_mm`. The difference also names entries of the to-do list, answers to findings and values for radio. What it cannot list object by object, such as links to home automation or a changed setting, is in `also_changes`, so a preview never says that nothing changes while something does. An observation that no longer counts carries `superseded_by`, or `outdated_by` when a later drawing says something else, with the id of the next one. That one can have been replaced as well; the one without such a mark counts.

**The layers of a roof:** `/buildings/{id}/roof/layers` shows and changes the layers of any roof with planes, from outside to inside, also of one that came with the files. Every layer has a kind, a material, a thickness in mm and where that comes from; rafters and battens also what lies between them, their width and their spacing. An empty field stays unknown, and an unchanged value keeps its row. A changed value supersedes the old one, an emptied one is withdrawn by a note, and the rows about a removed layer go with it, as with any removed object. Nothing is stored by the first button: it answers what would change. The person says what they enter. Either the roof has been like this all along, then its heights stay as they were given. Or it is rebuilt inside, then the covering stays, or outside, then the slope in the room stays. If the heights were given on the other side, they are superseded by computed ones, never of a better class than the thickness, and a thickness recorded for the whole before the work is withdrawn. That needs a known thickness before and after; without it the form refuses and says so. A ceiling whose own height is recorded, measured or from a plan, does not follow: the page computes how high the room will be, names those rooms, and says that somebody has to measure after the work. Layers that leave a room no height are refused. Under "More" one side of the roof can get layers of its own (`?side=`), for example a dormer: it starts with those of the roof and with all that is known of them, and it can be made like the roof again. Work on one side is refused when it would move a corner that another side shares. Layers that something else in the building shares are shown but not changed. AI clients read the layers with `read_model part=roof_layers` and change them with the operation `roof_layers` of `edit_model`: the same checks and the same way of writing, shown first. They have to say whether the roof has been like this all along or is rebuilt, and the answer names every layer and value that they have left out. A planned roof is not kept: what is stored counts as built. A section shows the layers at one scale, the outside on top, and before and after beside each other when something would change. A layer without a known thickness has a question mark and is not to scale, an estimate is named as one, and a membrane is a line. What lies between rafters or battens is shaded, air is left empty, and what nobody knows is dashed. In the 3D view the card of a roof lists the layers and leads to this page, for the present state only. Heat, damp and load are not looked at.

**A planned roof:** "Keep as a plan" stores the layers that were just shown as the one plan of the roof, beside what is built. The page shows both pictures, the thickness, how far the inside and the outside move and the heights of the rooms before and after, computed again from the roof as it is now, and says so when its layers have changed since. What the plan left as it was takes the values of today; what was entered in the meantime and is different in the plan is named, with both values, before anything is stored as built. "Save as built" from the plan enters the layers and takes the plan away, "Discard the plan" only takes it away. A plan needs known layers of today and says whether work is done inside or outside. AI clients do the same with `plan: keep`, `done` and `drop` of `roof_layers`. There is no 3D view of a plan.

**Names of materials:** what AI clients read about the layers of a roof, floor or ceiling has the name in the language of the person (`material`, `between`) and the one in the model (`recorded_material`, `recorded_between`). Both are accepted when they come back, also by `write_heat`. A recorded name always counts by itself; a name that fits several recorded materials is refused with a list of them.

**The layers of floors and ceilings:** `/buildings/{id}/floors` lists the rooms, and with `?room=…&part=floor` or `part=ceiling` it shows and changes the layers of one of them, beginning at the surface in the room. The fields are those of the layers of a roof; beams have something between them. It only describes what is there: no height changes. Layers that are planned or removed are not shown and stay. The same layers can be entered for other rooms of the storey at once; what is recorded there is replaced, and a measured value counts there as told. A ceiling that follows the roof has the layers of the roof. AI clients read them with `read_model part=floor_layers` and change them with the operation `floor_layers` of `edit_model`, shown first. What insulation on, in or under a floor or ceiling would change is tried on the page of the heat loss and with `heat_loss`. Damp, sound and load are not looked at.

**Decision: nothing an AI client does is irreversible.** Deleting a building or version and removing or inviting a member exist only in the browser. `edit_model` may remove objects, as part of a version that can be undone. `restore_version` goes back to an earlier version, which until 0.14 only the browser could: it stores the state of that version as a new one and deletes nothing. It needs the same rights as the button in the browser and is always shown first, like every other change, with the difference to the present version. `read_model part=versions` lists the versions that are kept, with the program that made each, but not the person.

`edit_model`, `enter_plan` and `restore_version` always, `write_entry` for a change of an entry, and `add_observations` and `import_sheet` for a value far from what was expected, need a second step: the first call stores nothing and returns a preview with a confirmation token. The second call passes it with the same arguments. The token works once, for 10 minutes, for this connection, building, base version and exactly these arguments. `dry_run` asks for the preview in any case. Tools carry the annotations `readOnlyHint`, `destructiveHint` and `idempotentHint` so that clients ask the person. They say what a tool does and give no right: `sheet_link` keeps a record of the sheet in place of the oldest one, so it is not marked as read-only, and a connection that may only read has it all the same. Descriptions of tools and arguments say what the tool does and hold no orders to a model; advice is in the answers and in the guide (`read_model part=guide`). This is an obstacle for a model, not proof that a person agreed; the real safety is the version before.

## 6. `derive` on untrusted input

**Decision: the server always computes `derive` and `check` itself and never accepts an uploaded `geometry.json`.** Reason: the viewer of every member and every link visitor trusts that file; it must come from the core, not from a client.

**Decision: every computation runs in a process of its own.** The server itself never unpacks, parses or computes what a stranger sent; it starts its own binary with a hidden command, sends the archive over a pipe and reads one answer of limited size. The first version used goroutines, and a review showed small archives that kept a slot busy for minutes after the time-out or used up the memory of the whole container. A goroutine can neither be stopped nor limited from outside, a process can be both.

- **What the process gets:** the input, the limits and nothing else: no environment besides `GOMAXPROCS`, no open file of the server, no database. It lowers its priority, asks the kernel to end it first when memory runs out, and may write no files. It runs as the same user in the same container, so this contains mistakes and exhaustion; it is no sandbox against somebody who runs code of their own in it.
- **Killed at the time-out** (`NOSQUARE_DERIVE_TIMEOUT_SECONDS`, 20; waiting does not count): the slot is free at once. `RLIMIT_CPU` is a second net. The answer is `E_DERIVE_TIMEOUT`.
- **Memory** (`NOSQUARE_DERIVE_MEMORY_BYTES`, 288 MB): `RLIMIT_DATA`, because the Go runtime reserves far more addresses than it uses and cannot live with `RLIMIT_AS`. About 60 MB of it are reserved and never filled. The largest example, the office, takes 185 to 195 MB of the 302 that the limit is in bytes, and 135 MB in RAM. A picture for an AI client adds next to nothing to that: it is drawn in strips of 48 rows, and one with more than 60,000 faces is refused. So is one that would take too long, because many large faces lie behind each other: the pixels are counted, about four times as many as the office needs are possible, and the drawing ends in any case after 3/20 of `NOSQUARE_DERIVE_TIMEOUT_SECONDS`, 3 seconds with the default. Only work counts there, not the time in which a busy machine does something else. On a slow machine where pictures of large buildings are refused, raise that setting. A change computes the building twice: a new entry on the to-do list or a room made by hand takes 170 MB in RAM, entering a plan up to 196 MB. All of them had enough memory with the default. Up to 0.11 it was 224 MB; entering a plan into a building of this size failed every time with that, and other changes now and then. A test enters a plan with 256 MB. A program linked with C needs more, because each thread reserves a stack of 8 MB: build the server with `CGO_ENABLED=0`, as the image and the releases are. The answer is `E_DERIVE_MEMORY`. No run can fill more than about 240 MB, the limit without what is only reserved, so size a container for `workers x 240 MB + 130 MB`: 640 MB for two workers.
- **Refused early**, so that the usual attack costs milliseconds: sizes of section 3; archive entries only under the known directories, no absolute paths, no `..`, no links; aliases in YAML; 1 000 000 values, 500 rooms, 1 000 corners of a ring or entries of a list, 1 000 keys of an object, no number above 10^15 where the schema wants a number. A pass ends after 100 problems. New rows and other changes are weighed together with the building, so that no version is stored that cannot be opened. When a page of a building is still too much, for example after the limits were lowered, it leads to the earlier versions.
- **Queue:** 2 runs at a time, one per account. 16 more accounts can wait, each with up to eight calls that take turns (about 50 calls in all), for at most 30 seconds. Beyond that the answer is `503` with `Retry-After`. Unpacking is part of the run, so no more than two uploads are unpacked at a time, and files that come from the database are loaded only when it is their turn.
- **Questions of an AI that wait for the same version share a process.** Loading the building and deriving its geometry takes most of the time, answering a tenth of a second. So the process opens the version once and answers one question after the other; when none is left, it ends, and nothing is kept. This holds for calls of the same connection of the same account that only read (not for `try_arrangement`, which computes the building again, for changes or for pages). The process has the time and the memory of one run, answers nine questions at most and takes none in the last quarter of its time. Pictures of a building (`show_building`) share a process only with each other, three at most, and only one such process runs at a time for the whole instance: with two workers or more, pictures never take all of them. New accounts share all workers but one, though, so with two workers their quick questions do wait behind a picture of a new account, and so does everybody with a single worker: for three pictures at most before it is their turn. So the longest another account can wait for the worker stays the same. It may wait for up to nine answers in a row instead of one, though, which is about a second more for a building like the office. Each call asks the database again whether it may read the version, after its answer has been computed and before anybody gets it. When the process ends early, the question it was working on runs once more by itself, unless it was the first one, and the others go on in a new process. Whoever goes away ends the process only when nobody else waits with them. Eight questions about the office at once took 8 seconds on a busy machine where one alone took 6 to 7. Before, it was 34 to 36 seconds, and three of them were refused as busy.
- **Uploads and downloads** take memory for as long as the other side likes to take; a review filled the container with 206 uploads that never ended. So 16 of them run at a time (`NOSQUARE_LIMIT_TRANSFERS`; without it `GOMEMLIMIT / (4 x upload size)`, between 4 and 64) and 3 per account, beyond that `503` at once. Right, quota, head version and `Content-Length` (required) are checked before the first byte of the body is read. Both directions have to reach 16 kB per second and may not stop for 10 seconds. Archive, geometry and report go out in pieces of 64 kB as they are stored, each piece read in a transaction of its own; an answer that breaks off closes the connection, so half a file never looks complete. Forms are limited to 32 kB. With open registration, one network and all accounts younger than 30 days together get half of the places at most, and once half are taken everybody gets one at a time; AI clients count by account only, because many people share the network of their provider. Many accounts older than that, in several networks, can still take all places; that costs others a wait, not the server. The examples for visitors have places of their own, by network.
- **Cost per call:** results are cached under (`input_hash`, `core_version`), so repeating a request costs one lookup. Measured on one developer machine: the houses 0.3 seconds, the office with 118 rooms 1.8 seconds, 1 000 rooms 8 seconds.
- Limits of the kernel exist on Linux only. On other systems the server runs without them, which is fine for trying it out.

## 7. Sharing

Two different things:

- **Invitation:** to an e-mail address, role `viewer` or `editor`, mail with a link valid 7 days, one use; the invited person signs in with that address, and doing so from the page behind the link accepts the invitation. Owners invite and remove; editors may invite viewers. There is one open invitation per address and building, and it ends when the member leaves or is removed. A member becomes an owner by accepting an offer of an owner, because the building then counts for their limit. The last owner cannot leave. Invited people who were never approved work on the buildings they were invited to; for buildings of their own they send a request with a button.
- **Read-only link:** for people without an account.

**Read-only links:** 32 random bytes in the path `/s/<token>`, stored as a hash, so the address is shown once at creation; a lost link is replaced by a new one. Expiry is required: 7, 30 (default) or 365 days. Revocation is immediate. A link follows the head version or is fixed to one version. Each link has a label so the owner knows who got which one. Alternative: store the token readable to show it again, rejected because a leaked backup would then contain working links.

**What a link visitor gets** is produced on the server by a filter in the core (`Redact`), not hidden by the viewer:

| Shown | Off by default, switch per link | Never |
|---|---|---|
| geometry, storeys, room names and areas, elements, system layers, uncertainty | notes and remarks, observations with their sources, findings, photos and plans, the building's real name (the link label is shown instead), position on the map and address fields | members and their e-mail addresses, names of the people who measured, history, other buildings |

Room names stay visible because a model without them is of little use; the creation dialog says so and offers "number the rooms instead".

Pages under `/s/` send `X-Robots-Tag: noindex`, `Referrer-Policy: no-referrer`, `Cache-Control: private, no-store` and load nothing from other hosts. The token is replaced by `{token}` in every log line. Requests are rate limited per link and per network; the view counter stores no address.

**Embed:** `/s/<token>/embed` is the bare viewer. It can be framed only when the link was created with a list of allowed origins, which become `Content-Security-Policy: frame-ancestors`. Everything else sends `frame-ancestors 'none'`.

## 8. Privacy

A plan tied to an account describes a person's home, so every building is confidential by default: links expire and names are off. The only cookies are for the session, the sign-in on its way, the language, and one that remembers for 400 days that somebody has signed in in this browser (see 4); there is no analytics and nothing is loaded from other hosts. Whoever runs an instance for others is responsible for its imprint, privacy notice, terms and contracts; the server links to the pages the operator names.

**Taking data along:** `/account/export` is one archive with the account, the sessions, the AI connections, the person's own entries of the log and every building they can see with all versions.

**Deletion:** A deleted building or account is out of reach at once and erased after 30 days; backups expire later, after `NOSQUARE_BACKUP_DAYS`, which the operator has to set to what is true. Buildings with other owners stay; buildings with only this owner go. A page before the click names the people who lose access, the day and the backups. Closing an account needs its address typed in, ends sessions, AI connections and open invitations, and sends a mail. Signing in again within the 30 days brings the account back, then its buildings one by one. An administrator cannot stop the erasure. The log keeps the id of the account for 12 months, without name and address; measurements in other people's buildings keep the name written there.

**Retention:**

| Data | Kept |
|---|---|
| Used or expired sign-in tokens | 24 hours after expiry |
| Answered, withdrawn or expired invitations, with their states | 30 days |
| What has become of a mail (never its text) | 24 hours, approvals 30 days |
| That an address wants no invitations | as a hash, until it is taken back |
| Access requests | 30 days after the decision, unanswered ones 90 days |
| Request logs (shortened addresses) | 14 days |
| Deleted buildings, closed accounts | 30 days |
| Audit log | 12 months |
| Accounts nobody uses | until the person or an administrator deletes them; "Administration" shows the last sign-in |

## 9. Threat model

| Threat | Measure | Test that proves it |
|---|---|---|
| A member reads or changes another person's building by guessing ids | `Actor` on every store call, RLS and a server role that is bound by it, UUIDs, uniform `404` | Integration test on real PostgreSQL: every API operation and MCP tool called by a non-member returns `404`; a store query with the scope removed still returns zero rows |
| Mail scanner or preview uses up the magic link | `GET` has no effect, `POST` needs the browser cookie | Test: fetch the link 10 times without the cookie, then sign in successfully |
| Stolen or forwarded magic link | browser binding, 15 minutes, one use, hashes only | Test: link in a second browser gives no session; second use fails; the database holds no usable token |
| Phishing through "approve my other device" | no cross-device approval, code typed in the starting browser, 5 attempts | Test: the sixth code attempt kills the token |
| Finding out which addresses have accounts | same answer and timing, mail sent in the background, no mail to unknown addresses | Test: responses for known and unknown address are identical; timing difference below a set threshold over 200 runs |
| Server abused to flood someone with mail | limits per address, network and instance, counted in PostgreSQL; without an account 5 a day and 10 a week | Tests: the fourth request within 15 minutes queues no mail; 30 networks ask for the same address three days in a row |
| Somebody is kept from signing in | known browsers and known networks have shares nobody else can use up | Test: 60 requests from 20 networks, then the owner in the known browser, in a new browser at home, and a stranger |
| Accounts that cost nothing use up mails, storage or places | those who joined last stop first | Tests: 40 made-up addresses, storage at four fifths, 18 held uploads of six accounts |
| An administrator, or somebody with their mailbox, looks into buildings or locks the others out | numbers only, checked in the database; administrators only by configuration | Tests: every page and function as somebody else, against another administrator, and searched for names of buildings |
| Cross-site request with the victim's session | `CrossOriginProtection`, `SameSite=Lax`, JSON only | Test: cross-origin `POST` with a valid cookie is rejected |
| Requests held open to use up the memory | places per account and in total, minimum rate, checks before the body, pieces instead of whole files | Test: held and trickled uploads and slow readers of every large answer get `503` or are cut off, and their places are free again |
| Script injected through names, notes or geometry | geometry only from the server's own `derive`, viewer writes text with `textContent`, CSP without inline script | Browser test: a building whose names contain markup shows it as text and raises no CSP report |
| OAuth redirect to an attacker, or a foreign token | exact redirect match, PKCE S256, `resource` and audience check, `iss` on responses | Tests: wrong redirect, missing verifier, token for another resource, code used twice: each rejected |
| Refresh token stolen | rotation, reuse revokes the grant | Test: old refresh token fails and the new one stops working too |
| Client metadata URL points into the internal network | HTTPS only, public addresses only, pinned connection, no redirects, size and time limits | Test: loopback, private, link-local and redirecting URLs are refused before any connection |
| Text in a building steers the AI client | no tool that exports, grant limited to chosen buildings, text as data fields, no public link over MCP | Tests: the list of tools is fixed; every tool answers `E_NOT_FOUND` for a building outside the grant; raw SQL with the rights of a grant sees nothing else; markup and control characters in names come back as plain data. Open: an eval scenario with a real model and an instruction inside a room name |
| An AI client creates buildings nobody wants | permission of its own, off by default, checked in the database; the limit of the account counts | Tests: without the permission neither tool nor SQL creates one; refused at the limit |
| A filled sheet (PDF) is built to break the reader, or belongs to another building | read only in the process for untrusted input; the id of the building is checked; nothing is stored before the person has seen the values, and they are judged again when they are | Tests: loops, deep nesting, cut-off files; a sheet of another building; an altered form; a preview of an older state |
| An AI client changes something the person has not seen | preview with a token bound to exactly this change, one version per write, versions of people are never pushed out | Tests: token for another change, connection, too old, used twice; flood of versions |
| A mistake in a tool ends the server | middleware around the calls of the SDK | Test: a panic in a tool becomes an answer with a trace id, the log holds no content |
| Upload built to exhaust the server | limits before parsing, YAML without aliases, a process per run with limits of the kernel, bounded queue | Fuzz test in CI; fixed cases (archive bomb, deep YAML, millions of values, huge numbers, thousands of rooms); with the early limits off the process is killed and the next account is served at once |
| Share link guessed or leaked | 256-bit token, hash at rest, expiry, `no-referrer`, token never logged, redaction on the server | Test: the redacted geometry contains none of the off-by-default fields; a log scan after a link visit finds no token |
| Lost update between two editors or an editor and an AI client | `If-Match` on every write | Test: two writes on the same head: one `201`, one `412` |
| Somebody at an open browser deletes everything | 30 days to come back, address typed in, mail to the person | Test: close, everything ends, sign in again, bring the building back; after 30 days no row is left |
| Secrets or personal data in logs | field allow-list, redaction at the source | Test: a full run with marker values for every secret type; the captured log contains no marker |
| Database or backup copy leaks | all tokens hashed, no readable links, backups encrypted, no server signing key | Test: with a database dump alone no session, link or OAuth token can be used |
| Compromised dependency or image | few dependencies, `govulncheck` and licence check in CI, pinned base image digest, signed image with SBOM | CI fails on a known vulnerability; signature verified in the deploy step |
| Admin of the instance looks into buildings | no bypass role; admin actions are limited to accounts and requests and are audited | Test: an admin who is not a member gets `404` on a building |

## 10. Observability

- **Logs:** `log/slog`, JSON on standard output, one line per request and per background job. Fields: `time`, `level`, `msg`, `trace_id`, `route` (the pattern, not the path), `method`, `status`, `duration_ms`, `actor_kind`, `account_id`, `building_id`, `code`. Nothing is written to files.
- **Trace id:** every request begins a trace of its own. A `traceparent` from outside is not read: the server is open to strangers, who must not choose ids or what is recorded. The id is in every log line, in the response header and in every error body, and the error page shows it, so "it failed, id 4f2a..." is enough to find the cause.
- **Metrics and traces:** the server sends them with OTLP to a collector, set up with the standard `OTEL_*` variables; without one nothing is sent. There is no endpoint to scrape: one way is enough, and it needs no way in. Spans are written by hand around requests, transactions and computations, because ready-made instrumentation adds paths, addresses and SQL. Attributes come from a fixed set; the tests of the pages look through everything that would be sent. The names are in [operations.md](operations.md#figures).
- **Counts of use** are read by every replica, at most once a minute, with one function of the database that only the server itself and administrators can call. All replicas report the same and `max` is right; choosing one that reports would need an election for no gain.
- **Health:** on a second port (default 9090) that is not routed to the outside, `/healthz` (the process is alive, no database call) and `/readyz` (database reachable and schema version matches).
- **Audit log:** in the database, not in the log stream: sign-ins, member and role changes, links created and revoked, versions created and restored, exports, deletions, admin decisions, client grants. Members with role `owner` can read the entries of their building.
- **Never logged:** magic links, codes, cookies, `Authorization` headers, any token, share link paths, e-mail addresses (the account id is logged; for mail delivery only the recipient's domain), names, building content, request and response bodies, query strings, full IP addresses (shortened to /24 or /56).

## 11. Deployment

- **Image:** as in section 1. One image for server, migration job and admin commands.
- **Helm chart** `deploy/helm/nosquare`, generic for any Kubernetes: Deployment, Service, optional Ingress or HTTPRoute, migration Job as pre-install and pre-upgrade hook, NetworkPolicy (in: ingress; out: database, SMTP, DNS, collector, HTTPS for client documents and OIDC), PodDisruptionBudget when replicas > 1. The database is given as an existing secret with a connection URL. **The chart creates no database.** Reason: any PostgreSQL works, and the operator's own way of running it (for example CloudNativePG with backups) should not be hidden inside this chart; the documentation carries an example cluster manifest.
- **docker compose** for home users: `nosquare` and `postgres:18` with a named volume, a commented reverse-proxy example for TLS, an optional local mail catcher profile for trying it out. Settings in one `.env` file; `NOSQUARE_BASE_URL` is the only required one.
- **TLS** ends at the ingress or reverse proxy. The server trusts `X-Forwarded-For` only from configured networks.
- **Resources, settings, secrets, probes, backup, upgrade:** [operations.md](operations.md) has everything an operator needs, with measured numbers.
- **Updates:** rolling; the migration job runs first; one release back is always safe (section 1).

## Sources

Read on 2026-12-23:

- MCP specification, revision 2026-07-28, authorization: https://modelcontextprotocol.io/specification/latest/basic/authorization
- MCP specification 2026-07-28, client registration (Client ID Metadata Documents recommended, dynamic registration deprecated): https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/client-registration
- MCP specification 2026-07-28, security considerations (referenced by the above, not read in full): https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/security-considerations
- Official MCP Go SDK, releases (v1.9.1 of 2026-12-07; 2026-07-28 support and stateless requirement since v1.7.0): https://github.com/modelcontextprotocol/go-sdk/releases
- MCP Go SDK, package `auth` (resource-server and client helpers, no authorization server): https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/auth
- Claude, authentication for connectors (registration choice, callback URLs, loopback redirects, time-outs, refresh behaviour): https://claude.com/docs/connectors/building/authentication
- OAuth Client ID Metadata Document draft: https://datatracker.ietf.org/doc/html/draft-ietf-oauth-client-id-metadata-document-00
- RFC 9728 (protected resource metadata), RFC 8414 (authorization server metadata), RFC 8707 (resource indicators), RFC 9207 (issuer in the authorization response), RFC 9457 (problem details): https://www.rfc-editor.org/

Not re-checked for this document [assumed]: the Go 1.25 `http.CrossOriginProtection` behaviour, browser support details, all sizes marked [assumed].

## Where the code differs from this plan

Decided while building. The sections above are corrected where a sentence would be wrong; this list has the reasons.

| Plan | Code | Reason |
|---|---|---|
| Row-level security forced | enabled, not forced | `pg_dump` as the owner of the tables refuses forced tables. The server refuses to start as owner, superuser or with `BYPASSRLS`, so it is always bound |
| Generated queries and mail libraries | written by hand on `pgx` and `net/smtp` | about 60 queries do not pay for two dependencies |
| Case-insensitive column type for addresses | lower case in code, checked by the table | no extension needed |
| Results in object storage or beside the blobs | in `geometries`, compressed; head and the five latest others per building | they can be computed again at any time, so they are a cache without a quota |
| Sign-in through the JSON API | pages only | no client needs it |
| A new request invalidates older links | older ones stay valid for their 15 minutes; a sign-in ends all | otherwise a stranger could make somebody's link useless by asking for another one |
| One limit per address for sign-in mails | per address and network, and 15 a day for the address | a stranger must not lock somebody out. Whoever uses several networks can use up the 15; then the owner still gets mails in a browser or network they have signed in with before, and the console link always works |
| Outbox sends mails one after the other | eight slots, each held for two seconds, with jitter | otherwise the time the own mail takes tells whether the address before it has an account. Accepted: a relay that needs more than two seconds can still show it once all slots are taken |
| Proxy headers | believed only from `NOSQUARE_TRUSTED_PROXIES`; otherwise a warning `W_UNTRUSTED_PROXY` in the log and for administrators | believing them unasked would let everybody choose their address |
| `derive` in a worker pool inside the process | a process per run | see section 6 |
