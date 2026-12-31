# Running the server

Everything needed to run an instance on Kubernetes or with Docker Compose. New to this? Start with [self-hosting](self-hosting.md). The reasons behind it are in [server.md](server.md).

An instance is one container and one PostgreSQL database. Nothing else is stored anywhere: no volume, no cache, no queue.

## Image

Every release publishes `ghcr.io/layer87-labs/nosquare` for amd64 and arm64, with a list of its parts, its provenance and a signature. Pin the digest, and check it before you use it:

```sh
cosign verify ghcr.io/layer87-labs/nosquare@sha256:... \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/layer87-labs/nosquare/\.github/workflows/release\.yml@refs/(heads/main|tags/v[0-9.]+)$'
```

Releases up to 0.6.1 were signed for their tag, newer ones for `main`, where the release workflow runs since then.

For your own changes, build it: `docker build -t nosquare .` in the root of the repository. The licences of everything inside are in `/licenses` of the image.

| | |
|---|---|
| Size | 48 MB unpacked |
| Commands | `serve` (default), `db migrate`, `db verify`, `admin login-link <e-mail>` |
| User | 65532, no root, read-only file system, no capabilities, no writable directory |
| Port 8080 | pages and API; the only one to route to the outside |
| Port 9090 | `/healthz`, `/readyz`; never route it to the outside |
| Processor | the image is tested on amd64; for arm64 only the program is |

The server starts its own program again for every computation and limits that process. It needs Linux and the usual system calls; the `RuntimeDefault` seccomp profile is enough.

## Database

PostgreSQL 18 is tested on every change, 17 works as well. No extensions. No superuser at any time, and neither role needs `CREATEROLE` or `CREATEDB`: whoever runs the database creates both roles and the database beforehand. Two roles, because the server must not be able to switch off its own access rules:

| Role | Use | Needs |
|---|---|---|
| owner, e.g. `nosquare` | `db migrate`, `db verify`, dumps | owns the database |
| server, e.g. `nosquare_server` | `serve`, `admin` | `LOGIN` only. No superuser, no `BYPASSRLS`, not a member of the owner. The server refuses to start otherwise |

```sql
create role nosquare login password '...';
create role nosquare_server login password '...';
create database nosquare owner nosquare;
```

`db migrate` creates the tables and gives the server role its rights. The names are free: it takes them from the two URLs. An operator such as CloudNativePG can create all of this; the second role is a managed role with `login: true` and nothing else.

The server opens up to 10 connections per replica. Through a pooler it needs session mode or a transaction mode that keeps settings within a transaction; a direct connection is what has been tested. Use `sslmode=verify-full` when the database is reached over a network you do not control.

### Space

A building with 847 measurements takes about 60 kB per state that changes everything, and only changed files are stored again. The limit is 20 MB per building and ten times that per account. 2 GB last a small instance for a long time.

## Secrets

The chart creates none. It expects:

| Secret (name can be changed) | Key | Content |
|---|---|---|
| `nosquare-database` | `server-url` | `postgres://nosquare_server:PASSWORD@HOST:5432/nosquare?sslmode=verify-full` |
| `nosquare-database` | `owner-url` | `postgres://nosquare:PASSWORD@HOST:5432/nosquare?sslmode=verify-full`; only the migration gets it |
| the one in `smtp.secret`, optional | `username`, `password` | login at the mail relay |

Special characters in a password have to be percent-encoded in a URL. There is no signing key and no other secret: sessions and links are random and stored as hashes, so a changed password of the database is all there is to rotate. Pods read secrets at the start; restart them after a change.

## Helm chart

```sh
helm install nosquare oci://ghcr.io/layer87-labs/charts/nosquare --version <version> --namespace nosquare --values values.yaml
```

Values, examples, rollback and the security settings are in [the README of the chart](../deploy/helm/nosquare/README.md). The chart is signed like the image; `cosign verify` with the same options takes `ghcr.io/layer87-labs/charts/nosquare@sha256:...`. From a checkout, use `deploy/helm/nosquare` instead of the address.

```yaml
baseURL: https://nosquare.example.org
image: {digest: "sha256:..."}
settings:
  NOSQUARE_ADMIN_EMAILS: you@example.org
  NOSQUARE_TRUSTED_PROXIES: 10.0.0.0/8       # where the ingress controller comes from
  NOSQUARE_PRIVACY_URL: https://example.org/privacy
  NOSQUARE_IMPRINT_URL: https://example.org/imprint
  NOSQUARE_CONTACT: nosquare@example.org
smtp: {host: smtp.example.org, port: 587, tls: starttls, from: "nosquare <nosquare@example.org>", secret: nosquare-smtp}
ingress:
  enabled: true
  className: nginx
  tlsSecret: nosquare-tls
  annotations: {nginx.ingress.kubernetes.io/proxy-body-size: 5m}   # ingress-nginx accepts 1 MB otherwise
networkPolicy:
  ingressFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ingress-nginx}}}]
  database: {to: [{podSelector: {matchLabels: {app: database}}}], port: 5432}
```

| Object | When |
|---|---|
| Deployment, Service, ServiceAccount | always |
| Job `<name>-migrate` | before every install and upgrade, as a hook. Argo CD runs it as PreSync. Database and secrets have to exist before that, so with Argo CD they belong into an earlier application or an earlier sync wave of PreSync hooks |
| NetworkPolicy | unless switched off |
| Ingress or HTTPRoute | when enabled |
| PodDisruptionBudget | with more than one replica |

The policy lets out DNS, the database, the mail relay and HTTPS to public addresses. HTTPS is only needed to fetch the metadata documents of AI clients; switch `networkPolicy.https` off when nobody connects one. In a namespace that denies everything, set `networkPolicy.migration: true` so that the migration job reaches DNS and the database.

**Proxy in front:** it has to end TLS, pass on `Host` or not (both work), set `X-Forwarded-For` and accept bodies of 5 MB (a filled measuring sheet may have 4 MB). The server needs `Content-Length`; a proxy that turns uploads into chunked requests gets `411`. Set `NOSQUARE_TRUSTED_PROXIES`, otherwise all visitors share one rate limit; the log then says `W_UNTRUSTED_PROXY`. Time-outs of the proxy should be at least 120 seconds.

**Subdomain of a larger domain:** works without precautions elsewhere. Cookies have the `__Host-` prefix and no domain, every request that changes something needs the exact origin of `baseURL`, and `Strict-Transport-Security` is sent without `includeSubDomains`.

**More than one replica** works; rate limits and the places for uploads and computations then count per replica. One replica is enough for a small instance and is updated without interruption.

## Settings

Only `NOSQUARE_BASE_URL` and `NOSQUARE_DATABASE_URL` are required. A wrong value stops the start with a message that names the variable.

| Variable | Default | Meaning |
|---|---|---|
| `NOSQUARE_BASE_URL` | | address people type, `https://` and without a path |
| `NOSQUARE_INSECURE_HTTP` | `false` | allows `http://` for other hosts than localhost, for a trusted home network |
| `NOSQUARE_DATABASE_URL` | | URL of the server role |
| `NOSQUARE_DATABASE_OWNER_URL` | | URL of the owner, for `db migrate` and `db verify` |
| `NOSQUARE_AUTO_MIGRATE` | `false` | migrate at the start; for one container at home, needs the owner URL |
| `NOSQUARE_LISTEN`, `NOSQUARE_OPS_LISTEN` | `:8080`, `:9090` in the image | |
| `NOSQUARE_INSTANCE_NAME` | `nosquare` | name in pages and mails |
| `NOSQUARE_REGISTRATION` | `request` | `closed`: invited people only; `request`: people ask, an administrator approves; `open`: everybody with an e-mail address, see [Open to everybody](#open-to-everybody) |
| `NOSQUARE_ADMIN_EMAILS` | | comma separated; they may sign in from the start and approve others. With an address that holds a character that is not shown, the server does not start |
| `NOSQUARE_CONTACT` | | shown in the footer and on error pages |
| `NOSQUARE_PRIVACY_URL`, `NOSQUARE_IMPRINT_URL`, `NOSQUARE_TERMS_URL` | | links in the footer and beside the forms, the terms of use beside the sign-in only with open registration; the log warns with `W_LEGAL_LINKS` while the first two are missing |
| `NOSQUARE_BACKUP_DAYS` | `30` | how long you keep backups; people are told so before they delete something. Set it to what is true |
| `NOSQUARE_EXAMPLES` | `true` | three invented buildings under `/examples`, visible without an account; search engines may list these pages, with the name of the instance and the links in the footer, and `false` removes them |
| `NOSQUARE_MCP` | `true` | AI clients can be connected at `/mcp`; `false` removes the endpoints |
| `NOSQUARE_MCP_REGISTRATION` | `false` | clients that publish no document about themselves may register; for older programs, rate limited. The name such a client shows is not proven |
| `NOSQUARE_TRUSTED_PROXIES` | | networks whose `X-Forwarded-For` is believed |
| `NOSQUARE_SMTP_HOST`, `NOSQUARE_SMTP_PORT`, `NOSQUARE_SMTP_TLS` | , `587`, `starttls` | `_TLS`: `starttls`, `tls` or `none` (only without a login) |
| `NOSQUARE_SMTP_USERNAME`, `NOSQUARE_SMTP_PASSWORD` | | |
| `NOSQUARE_MAIL_FROM` | | required with a relay: `Name <address>`, or only the address; the name of the instance is used then |
| `NOSQUARE_MAIL_REPLY_TO` | | where answers to mails go, `Name <address>` or only the address; without it they go to `NOSQUARE_MAIL_FROM` |
| `NOSQUARE_MAIL_ADDRESS` | | who runs the instance, with the postal address, on one line below every mail; many countries want it in news |
| `NOSQUARE_NEWS` | `false` | people are asked once whether they want news by mail, and administrators can write some; see [Messages to the users](#messages-to-the-users) |
| `GOMEMLIMIT` | none | memory the server itself aims for; the chart sets 130 MiB |

Limits of one instance. All of them are whole numbers above 0; `NOSQUARE_LIMIT_BUILDINGS_INVITED` may be 0.

| Variable | Default | Of what |
|---|---|---|
| `NOSQUARE_LIMIT_BUILDINGS` | 10 | buildings an account may own; administrators can change it per account |
| `NOSQUARE_LIMIT_BUILDINGS_INVITED` | 0 | the same for people who were only invited |
| `NOSQUARE_LIMIT_STORED_BYTES` | 20 MB | one building with all versions |
| `NOSQUARE_LIMIT_UPLOAD_BYTES`, `NOSQUARE_LIMIT_UNPACKED_BYTES`, `NOSQUARE_LIMIT_FILES` | 2 MB, 10 MB, 500 | one upload; a filled measuring sheet may have twice the first value |
| `NOSQUARE_LIMIT_VERSIONS`, `NOSQUARE_LIMIT_VERSIONS_PER_DAY` | 500, 200 | one building; versions that AI clients stored without asking go first, then the oldest; pinned ones stay. AI clients get three quarters of the versions of a day, the rest is for people |
| `NOSQUARE_LIMIT_AUTOMATIC_VERSIONS_PER_DAY` | 50 | one building, versions that AI clients store without asking; so people always have some of the day left |
| `NOSQUARE_LIMIT_MEMBERS` | 20 | one building, open invitations included |
| `NOSQUARE_LIMIT_INVITATIONS_PER_DAY` | 20 | one account |
| `NOSQUARE_LIMIT_MAILS_PER_DAY` | 500 | the whole instance, in reserves: see "Open to everybody" |
| `NOSQUARE_LIMIT_MESSAGES_PER_DAY` | 300 | mails of messages to the users, beside `NOSQUARE_LIMIT_MAILS_PER_DAY`; the rest of a message waits for the next day. Keep the sum below what your relay allows |
| `NOSQUARE_LIMIT_MAILS_PER_NETWORK` | 40 | sign-in mails for new addresses that one network (/24 or /48) can ask for in a day; a quarter of it in an hour, five times as many from the /16 or /32 around it |
| `NOSQUARE_LIMIT_TOTAL_BYTES` | 2 GB | all buildings of the instance, computed results included; the administration warns from four fifths on |
| `NOSQUARE_LIMIT_NEW_ACCOUNTS_PER_DAY`, `NOSQUARE_LIMIT_NEW_ACCOUNTS_PER_NETWORK` | 100, 10 | with `open` only: accounts that strangers make in 24 hours, in all and from one network (at most half of all from the /16 or /32 around it) |
| `NOSQUARE_LIMIT_NEW_ACCOUNT_BYTES` | 50 MB | with `open` only: all buildings of an account in its first 30 days; a fifth of it at the start and more every day |
| `NOSQUARE_LIMIT_REQUESTS_PER_MINUTE` | 300 | one network (/24 or /56) |
| `NOSQUARE_LIMIT_TRANSFERS`, `NOSQUARE_LIMIT_TRANSFERS_PER_ACCOUNT` | 16, 3 | uploads and downloads at a time. Without a value: `GOMEMLIMIT / (4 x upload size)` |
| `NOSQUARE_LIMIT_BYTES_PER_SECOND`, `NOSQUARE_LIMIT_STALL_SECONDS` | 16384, 10 | the least a transfer has to reach |
| `NOSQUARE_LIMIT_ANSWERS`, `NOSQUARE_LIMIT_ANSWER_BYTES` | 200, 1 MB | answers kept for repeated requests, one account |
| `NOSQUARE_LIMIT_OBJECTS`, `NOSQUARE_LIMIT_OBSERVATIONS`, `NOSQUARE_LIMIT_VALUES`, `NOSQUARE_LIMIT_ROOMS`, `NOSQUARE_LIMIT_CORNERS`, `NOSQUARE_LIMIT_KEYS`, `NOSQUARE_LIMIT_NUMBER`, `NOSQUARE_LIMIT_PROBLEMS` | 60000, 200000, 1000000, 500, 1000, 1000, 10^15, 100 | the content of one building |
| `NOSQUARE_DERIVE_WORKERS`, `NOSQUARE_DERIVE_QUEUE` | 2, 16 | computations at a time, and accounts that wait for one |
| `NOSQUARE_DERIVE_TIMEOUT_SECONDS`, `NOSQUARE_DERIVE_WAIT_SECONDS` | 20, 30 | one computation, and the wait before it |
| `NOSQUARE_DERIVE_MEMORY_BYTES`, `NOSQUARE_DERIVE_RESULT_BYTES` | 288 MB, 32 MB | one computation; about 60 MB of the memory are reserved and never used. In the test, that was enough for changes of a building as large as the office example (118 rooms). When you raise it, give the container as much more for each worker. On a slow server a plan entered into such a building can reach the time limit: it took 28.8 s on a busy machine, so raise `NOSQUARE_DERIVE_TIMEOUT_SECONDS` as well when `E_DERIVE_TIMEOUT` comes |

## Probes and resources

| | |
|---|---|
| Liveness | `GET :9090/healthz`, does not ask the database |
| Readiness | `GET :9090/readyz`, needs the database and the schema of this version |
| Stop | `SIGTERM`; running requests get 20 seconds, so allow the pod 30 |

Measured on 2026-12-23 with a limit of 512 MB without swap and one CPU, when a computation could take 224 MB:

| Situation | Memory of the container |
|---|---|
| Idle | 27 MB |
| Two computations of the largest example | 239 MB |
| Attack with the worst buildings we know | 273 MB |
| 240 uploads held open by one account | 43 MB |

So request 50m CPU and 192 MB, limit memory to 640 MB and set no CPU limit. The limit is more than was measured: a computation may fill up to about 240 MB since the default of `NOSQUARE_DERIVE_MEMORY_BYTES` is 288 MB, and entering a plan into the office example took 196 MB. For more workers add 240 MB each. A small house takes under a second, an office with 118 rooms 2 seconds alone and up to 10 with several at once on one CPU. PostgreSQL ran with 512 MB and used 35 MB. **Heat loss** of such an office takes 6 to 7 seconds of CPU, also when something is saved there. On a slow or busy server saving in very large buildings can reach the time limit; the page says so, nothing is stored, and a higher `NOSQUARE_DERIVE_TIMEOUT_SECONDS` helps.

**Known and accepted:** six accounts working together can keep all 16 places for uploads and downloads busy. Others then get `503` and have to try again (10 seconds in the test); the server itself stays up. Disable such accounts under "Administration".

## Mail

Sign-in depends on mail, so test it first. Without a relay the server runs, and `admin login-link` prints links.

- Mails are few: one per sign-in, invitation, accepted invitation, request, approval and closed or deleted account. Each has a plain text and an HTML part that say the same; the HTML loads nothing (no images, fonts or tracking) and links the imprint and privacy pages you configured. During an update or after a rollback, a mail sent by a replica of the version before keeps its HTML, with the link, in the database until the row is deleted a day later.
- **SPF, DKIM, DMARC:** the relay has to be allowed to send for the domain of `NOSQUARE_MAIL_FROM`, and has to sign with DKIM for it. The server signs nothing itself. A missing record usually shows as sign-in links in the spam folder.
- Certificates of the relay are checked. Switch link rewriting and click tracking off for these mails; the links are secrets. A scanner that opens links does no harm, because a link only works after a click on the button behind it.
- `nosquare_mails_total{result}` counts failures, see [Figures](#figures). The log names the domain of the recipient, never the address.

### Messages to the users

Under "Administration", "Messages" an administrator can write to the people with an account. There are two kinds, and they never mix:

| | Goes to | Can be switched off |
|---|---|---|
| **Service message** | every active account | no, and the mail says why it comes. So it is only for running the service: an outage, security, changed terms. No advertising |
| **News** | people who agreed, with `NOSQUARE_NEWS=true` only | in the account, and with a link in every mail |

- **Agreeing:** people are asked once on their page of buildings, and find the box in their account. It is never ticked beforehand, and nothing depends on it. The server keeps the words they agreed to, when, and when and how it ended; all of it is in the export of their data. It goes with the account, or at the end of the third calendar year after the year in which it ended.
- **Ending:** the link opens a page with a button, so a scanner that opens links ends nothing. News also carry `List-Unsubscribe` and `List-Unsubscribe-Post` (RFC 8058), with which mail programs offer their own button. For that the DKIM signature of your relay has to cover both headers. The link needs no sign-in and works for 12 months. If somebody writes to you instead, end it on their page under "Administration"; nobody can agree there for somebody else.
- **Sending:** write subject and text in both languages, look at the preview, send a test to yourself, then type the number of people. A code comes to your address; it works for 15 minutes, five attempts, in this browser, and only for this message as you saw it. So a stolen session is not enough to write to everybody. If the text, the kind or the number of people has changed meanwhile, nothing is sent. When a message starts, every address in `NOSQUARE_ADMIN_EMAILS` gets a mail with a link to stop it. Everybody gets the language of their account. Locked and closed accounts are left out.
- **Pace:** one mail about every three seconds, and never in front of other mails. "Stop" ends it for good, except for a mail that is just being handed over.
- **Addresses that have to wait:** when the relay does not take a mail for one address yet, the others go on. It is tried again every half hour and has failed after 36 hours. When the relay itself does not work, the message waits for up to three days.
- **Switching news off:** stop a running message first. `NOSQUARE_NEWS=false` keeps new ones from starting, but one that has started goes on.
- **Never twice:** after a restart it goes on where it was. If the server stops at the very moment it hands a mail over, nobody knows whether it arrived; that mail counts as failed and is not sent again.
- **Numbers:** sent, failed and left out. There is no tracking of opening or clicking. "Sent" means that your relay took the mail.
- "No more invitations" does not stop service messages. The log of the administration notes who sent or stopped what. Messages are kept for three years, who got them for 12 months.

## First start

1. Create the database, the two roles and the secrets.
2. Install the chart. The job migrates, the server becomes ready.
3. Open `baseURL`, sign in with an address from `NOSQUARE_ADMIN_EMAILS`. Without mail: `kubectl exec deploy/<name> -- /nosquare admin login-link you@example.org`.
4. Upload buildings as a zip of their directory. The server computes the geometry from the measurements itself; files under `derived/` and hidden files in the archive are ignored, every other file that does not belong to a building (photos, notes) is named in the answer and not kept.
5. Hand them over: "Settings", "Hand the building over to", e-mail address. The person accepts after signing in and becomes the owner, you stay and can go on making changes. An offer from an administrator also approves the account of the recipient. To work together without handing over, invite people instead.

## Open to everybody

With `NOSQUARE_REGISTRATION=open`, signing in is signing up: whoever confirms an e-mail address has an account and can create buildings. Before you switch:

1. Set `NOSQUARE_TRUSTED_PROXIES`. Most limits below count by network; without it everybody shares one.
2. Set `NOSQUARE_PRIVACY_URL`, `NOSQUARE_IMPRINT_URL`, `NOSQUARE_CONTACT` and, if you have some, `NOSQUARE_TERMS_URL`. You now store data of people you do not know, and somebody has to be there when they write.
3. Compare `NOSQUARE_LIMIT_TOTAL_BYTES` with the size of the database volume and `NOSQUARE_LIMIT_MAILS_PER_DAY` with what your mail relay allows. Leave a third of the volume free: the log, indexes and write-ahead logs come on top.
4. Decide the open requests for access. They are not shown any more, and nobody is told that they can now simply sign up. People who had only been invited get buildings of their own at the next start; a number an administrator has set stays.

**Closing it again:** set `NOSQUARE_REGISTRATION` to `request` or `closed` and restart (Helm: `settings`, Compose: `.env`). It counts from the next request on, also for sign-in links that are already in a mailbox. Accounts that exist stay. There is no switch in the administration, so that somebody who gets hold of an administrator's mailbox cannot open the instance.

One network is a /24 for IPv4 and a /48 for IPv6 here, the network around it a /16 or /32. What keeps one stranger from spoiling it for the others:

| | Limit |
|---|---|
| Sign-in mails to new addresses | 10 an hour and 40 a day from one network, 200 a day from the network around it, see `NOSQUARE_LIMIT_MAILS_PER_NETWORK`. Whoever has an account or an invitation gets theirs all the same. The page says that many are signing in |
| Requests for sign-in mails | ten times the hourly number from one network and five times that from the network around it, after that 429; browsers that have signed in before do not count |
| Sign-in mails to one address | 3 in 15 minutes and 10 a day from one network, 15 a day from everywhere. After that 10 more, but only for networks somebody has signed in from before. Browsers that have signed in before: 12 a day together |
| Mails to an address without an account | 5 a day, 10 in 7 days |
| Invitations to one address, with or without an account | 3 a day, 7 in 7 days, from everybody together, of these 2 a day and 3 in 7 days from one inviter; none when the address has asked for that |
| New accounts | see `NOSQUARE_LIMIT_NEW_ACCOUNTS_PER_DAY` |
| Invitations | 20 a day per account, 30 per network |
| Storage | an account has 10 MB on its first day and 50 MB after 30 days; when four fifths of the instance are full, accounts that young cannot store anything more |
| Uploads and downloads | one network, and all accounts younger than 30 days together, get half of the places at most, such accounts in one network a quarter; once half are taken, everybody gets one at a time |
| Computations | one at a time per account; all accounts younger than 30 days together never get the last worker, and half of the queue |
| Changes | 3000 a day per account, so that nobody fills the log. Signing out, removing members, taking back invitations, ending AI connections and closing the account are always possible |

The mails of a day have reserves. Each kind stops when this much of `NOSQUARE_LIMIT_MAILS_PER_DAY` is used up, so what is left belongs to those further down:

| Mail | Stops at |
|---|---|
| to new addresses, invitations, notices | 50 % |
| sign-in to accounts younger than 30 days | 70 %, and 20 % for this kind alone, 5 % for one network |
| sign-in to older accounts | 80 % |
| the same in a browser that has signed in before | 90 % |
| sign-in of administrators | 100 % |

For a day on which many people come, for example after a post somewhere, raise the limits before and lower them again afterwards. For 300 sign-ups a day, many of them from company networks and mobile providers behind few addresses:

```
NOSQUARE_LIMIT_MAILS_PER_DAY=1500
NOSQUARE_LIMIT_MAILS_PER_NETWORK=200
NOSQUARE_LIMIT_NEW_ACCOUNTS_PER_DAY=400
NOSQUARE_LIMIT_NEW_ACCOUNTS_PER_NETWORK=100
NOSQUARE_LIMIT_REQUESTS_PER_MINUTE=1200
```

That is about 600 to 800 mails on such a day (calculated: two for each new account, and some invitations), 1500 at the very most, and about 80 in the busiest hour. Your relay has to allow it. A higher limit for one network also gives an attacker there more.

The proxy in front logs addresses of pages. The secret of a sign-in link is among them; it is of no use without the cookie of the browser that asked for it, works once and for 15 minutes. Secrets that would tell something by themselves, those of invitations and of `admin login-link`, stand behind a `#`, which browsers do not send. Links in invitations from before 0.5.0 still have theirs in the address: whoever reads the log could see the name of the building and the two addresses, not accept the invitation.

What remains, and what to do then:

- Somebody with many networks can use up the mails for new addresses or the new accounts of a day. Nobody new can join until the next day; people with an account are not affected. The administration shows it.
- Somebody with new accounts in four networks or more can use up what accounts younger than 30 days get in a day (20 %), so that their owners cannot sign in on another device until the next day. New addresses still have at least 30 %. Whoever is signed in stays signed in. Lock the accounts.
- Somebody can fill the storage with many accounts: with the defaults, one network can take up to 100 MB on the first day. New accounts stop at four fifths of `NOSQUARE_LIMIT_TOTAL_BYTES`, older ones at the end; the administration warns before. Erase the accounts for good, or raise the limit if the disk allows it.
- Somebody who has kept accounts for more than 30 days counts as an old one. Lock them; their buildings then stay but do not grow.
- Whoever is locked out can come back with another address. The limits above apply to that one too.
- A new device in a new network gets no mail while somebody attacks exactly this address from two or more networks. The browser used before works; otherwise `admin login-link`.
- Invited people may see an inviter they do not know. The name of the person, their address and the name of the building are the only things in the mail that a stranger can choose.
- Nothing protects against so many requests that the network or the proxy gives up. That is up to what stands in front of the server.

## Administration

"Administration" begins with how much the instance is used: counts of accounts, buildings, invitations and connected AI clients, the same as under [Figures](#figures). Below, it shows accounts with numbers: when they joined, the last sign-in, how many buildings they own and how much these take up. It never shows names or contents of buildings.

- **Lock:** ends all sessions and AI connections with the next request, and no sign-in mail goes out any more. Buildings stay for the others who work on them.
- **Delete:** like deleting one's own account. It can come back for 30 days, buildings with another owner stay, and the page says before what is lost. It does not keep anybody out: the person can sign in again and has the account back. To keep somebody out, lock the account; if you delete a locked one, the address is free again after 30 days.
- **Erase for good now:** for abuse. The account and the buildings only it owned are gone at once, and the storage is free. Nobody can take it back; what is in your backups stays there until they are deleted. To keep somebody out, lock the account and keep it.
- **Sign out everywhere**, **number of buildings**, **let somebody in** by address.
- Administrators cannot be locked or deleted there, neither by themselves nor by each other. Take the address out of `NOSQUARE_ADMIN_EMAILS` first.
- **Mails:** what has become of the mails of the last day, and of approvals for 30 days: waiting, handed to the mail server, refused by it with the reason, or not sent. Of other people's mails only the kind and the part of the address behind the "@" are shown.
- "Log" lists what administrators have done, for 12 months.

**Handed over is not read.** The states come from the answers of your mail relay. Most relays take every mail and find out later that an address does not exist; the bounce then arrives in the mailbox of `NOSQUARE_MAIL_FROM`, and Nosquare does not know of it. Look there now and then, or use an address that somebody reads. There is no tracking pixel; "invitation opened" is noted when somebody moves a mouse, touches the screen or presses a key on the page of the invitation, or signs in from there. Programs of mail providers that open links do none of this as a rule.

**No more invitations:** whoever has the mail can stop invitations to their address, and take that back in their account. For somebody who has no account and wants them again, the owner of the database runs `delete from no_invitations where hash = address_hash('the address in small letters')`.

## Backup and restore

Back up the database, nothing else. Restored sessions and sign-in links would work again, so remove them. Backups hold personal data and floor plans: encrypt them, and delete them after a time you can name in the privacy notice.

```sh
pg_dump --format=custom "$OWNER_URL" > nosquare.dump
```

Restore into an empty database, with the server stopped (`kubectl scale deploy/<name> --replicas=0`):

```sh
# as superuser: drop database nosquare with (force); create database nosquare owner nosquare;
pg_restore --no-privileges --exit-on-error --dbname "$OWNER_URL" nosquare.dump
psql "$OWNER_URL" -c 'delete from sessions' -c 'delete from login_tokens'
nosquare db migrate   # gives the server role its rights again
nosquare db verify    # reads every file and compares it with its hash
```

Physical backups with write-ahead logs (CloudNativePG, pgBackRest) work as well; after a restore run the last three steps. The drill of 2026-12-23 with 8 buildings: dump 0.4 seconds, contents identical after the restore, `db verify` without a finding. **Repeat it with your own backup before people rely on the instance.**

## Upgrade and rollback

1. Read the release notes and make sure there is a recent backup.
2. Change the digest. The job migrates first, then pods are replaced one by one. When the job fails, nothing is replaced and the old version keeps running.
3. Check `/readyz` and the log.

**Rollback:** set the old digest again. One release back always works, because migrations of a release keep what the one before needs. There are no migrations backwards; further back means restoring a backup. Results of the computation belong to a version of the core and are computed again on demand.

**What an update does to stored buildings:** nothing. The files of a building stay as they were stored; no update changes them or checks them again. Only the geometry is computed anew, the first time somebody opens a building with the new version, from the same files. New rules therefore only give findings, on the to-do list and in `check`; they never keep a stored building from opening. When a part cannot be computed, such as a field of solar panels or what closes a gap below a roof, only this part is missing or simpler than it is: the 3D view names it and `check` says what to look at. A building as a whole is refused only when its input gives no geometry at all, such as a point thousands of kilometres away. So is one with a defect of the program among its rooms, walls and windows: without them there is no house to show. Then the answer (`E_GEOMETRY`, or `E_INTERNAL` for a defect) names the object, the reason and the trace id, the pages say what to do, and the versions and files of the building can still be opened, downloaded and restored.

A version that is not named here needs nothing, neither for the upgrade nor for the way back. Patch releases can come at any time: when a part of the image has a known problem and there is a version without it, a release follows by itself. The image is scanned every day.

**From 0.15 to 0.16:** there is no migration and no setting to change. After a rollback to 0.15.0, a building opens and can be changed as before, unless a colour of the covering or a trim was entered for a roof (`covering_color`, `trim`, `trims`): then the 3D view, the drawings and the pages computed from the model do not open, and it cannot be changed; the server answers `E_SCHEMA`. Go back to the newer version, take these entries back on the page "Roof" before the rollback, or restore a version of the building from before. Nothing is lost.

**From 0.14 to 0.15:** there is no migration and no setting to change. A stored building is not checked again against new rules when it is opened. Only its shape is computed anew, from the files as they are. New rules show up as findings, on the to-do list and in `check`, and never keep it from opening. After a rollback to 0.14.2, a building opens and can be changed as before, with these exceptions:

- **Steps with a landing, a partition, a shower screen or a terrace roof made from the new templates:** the building still has its page, its list of versions and its download. The 3D view, the drawings and the pages computed from the model, such as the quantities and the windows, do not open, and it cannot be changed; the server answers `E_REF` and names the template. Go back to the newer version, or restore a version from before on the page of the building. Nothing is lost.
- **An object that was said to be built in, or not to be** (`fixed`): the same, with `E_SCHEMA`.
- **A roof whose cut of the eaves was entered** (`eaves_cut`, `eaves`), or a rafter or beam with `ends: level` or with a pair: the same, also with `E_SCHEMA`.
- **A template of the building with `whole: true`:** `E_SCHEMA` as well. Without that word templates are read as before.
- **Glass in a door, bowls and taps:** they stay, and are not drawn. A door shows a closed leaf again.
- **A detector** stays and is drawn as a plain box; what it detects is not shown.

**From 0.13 to 0.14:** there is no migration and no setting to change. AI clients that are connected read the new descriptions of the tools the next time they connect. After a rollback to 0.13.0 all buildings open and can be changed. A link with `front=solid` or `room=none` opens there as if these were not in it.

**From 0.12 to 0.13:** there is no migration and no setting to change. Results are computed again the first time somebody opens a building.

After a rollback to 0.12.0, most buildings open and can be changed as before, also those with newly entered layers of floors and ceilings, and those whose plot got a name, a boundary, a guessed boundary or a bank entered with its pitch. These are the exceptions:

- **Something recorded between the beams of a floor or ceiling, or insulation planned below a ceiling or on top of a floor:** the building still has its page, its list of versions and its download. The 3D view, the drawings, the list of quantities and the page of the heat loss do not open, and it cannot be changed; the server answers `E_SCHEMA`. Go back to the newer version, or restore a version from before on the page of the building. After that it opens and can be changed again, and nothing is lost. 0.12.0 also refuses the upload of such a building.
- **Insulation planned between the beams of a floor or ceiling from the other side** (on top of the top ceiling, or below the cellar ceiling): the building opens and can be changed, except for what is entered under **Heat loss**. The way out is the same.
- **An entry on the to-do list made from a contradiction between measurements** can count as cleared, although the measurements still contradict each other. 0.13 often names another value to repeat first, and 0.12.0 does not recognise the entry then. With 0.13 it is open again.
- **Steps outside that were said to be built with 0.13:** 0.12.0 does not know since when they are there. It counts the ground from before as that of today and shows the old depth of every line below them, where 0.13 says that the depth is unknown. **Do not dig by it.** Measure the ground and the depths there again, or go back to the newer version. It also does not say which lines still end at an inspection shaft that was replaced.
- **A hipped roof** is there with all its values, but the page Roof only shows it and cannot change it.
- **Roof windows** stay and are drawn. The page Roof does not list them; an AI client can change them.
- **A planned roof** is not shown on any page. It stays, also when the layers of the roof are changed there, and is there again with 0.13. Nothing counts it as built.
- **The size of a line written without brackets** (`core.size: 100`, in files or with `nosquare prop set`) is ignored again without a word, so planned lines keep less distance from it. Lines entered in the browser are not concerned.

**From 0.11 to 0.12:** there is no migration. One computation may now take 288 MB instead of 224 MB, so that entering a plan into a building as large as the office example (118 rooms) no longer fails for lack of memory. The server therefore needs a limit of 640 MB instead of 512 MB. What you have to do depends on how you run it:

- **Compose file:** changing the version of the image in `.env` is not enough, because your own `compose.yaml` still has the old limit. Take the new file, or set `mem_limit` and `memswap_limit` of the service `nosquare` to `640m`, or set `NOSQUARE_DERIVE_MEMORY_BYTES=234881024` in `.env` to keep things as they were.
- **Chart without `resources` in your values:** nothing to do. The new chart sets the limit; the node needs room for it, and the request stays at 192 MB.
- **A limit of your own** (`resources` in the values of the chart, a quota, another way to run the container): raise it to 640 MB, or by 64 MB for each worker when you run more than two, or set `NOSQUARE_DERIVE_MEMORY_BYTES` to 234881024.
- **`NOSQUARE_DERIVE_MEMORY_BYTES` set to 301989888**, as this page advised for large buildings: that is the default now. Remove the setting or leave it, and check that the container has 640 MB.
- **Another value there:** it stays in force. With less than 288 MB, entering a plan into a very large building can fail.

If the limit stays at 512 MB and the setting does not, two very large buildings at the same time can fill the container. Then the system ends processes in it: only the computation, which is answered with `E_DERIVE_MEMORY`, or, as Kubernetes 1.28 and later do with cgroup v2, all of them together, so that the server restarts and everybody has to try again.

After a rollback to 0.11.0, the higher limit of the container does no harm, and all buildings open. Nothing entered with 0.12.0 is lost:

- **A flat roof made on the page Roof** is there, but that page cannot change it. When nobody knows its fall, 0.11.0 does not say so and shows a slope of 0°.
- **What was entered about the motor of a shutter and its cable** stays, also when the shutter is changed there. The page of the windows, the plan and the material list do not show it.
- 0.11.0 names fewer lines that a planned line may meet, and no line of unknown length on the planning page and in the material list. Do not drill by its list.

**From 0.10 to 0.11:** there is no migration. After a rollback to 0.10.0 or 0.10.1, a building in which something was entered under **Heat loss** (`model/heat.yaml`) opens, but cannot be changed there: saving ends with an error. Go back to the newer version, or restore a version of the building from before the first entry about heat. Nothing is lost that way. A building downloaded and uploaded to an older version loses its entries about heat, and the page names the file that was not kept.

**From 0.9.0 to 0.10.0:** there is no migration, and one setting to check: look at `NOSQUARE_ADMIN_EMAILS` before the upgrade. When an address there holds a character that is not shown, for example from copying, the new server does not start. It ends with `E_USAGE`, names the setting and shows the character, such as `"a\u200bdmin@example.org" is not an e-mail address`. `nosquare db migrate` does not look at this setting and succeeds, so the migration job does not warn you. `nosquare admin login-link` refuses every address until the setting is corrected. If you are not sure, type the addresses in anew by hand.

Administrators are exactly the addresses listed there. After the correction, the account with the old address is no administrator any more, from the start of the server on. It keeps its buildings and can still sign in. The corrected address is another account: it is an administrator, and has no buildings at first. To move a building, sign in with the old address and use "Settings", "Hand the building over to", then accept with the new one. If no mail reaches the old address, `nosquare admin login-link` makes a link for it; copy the address from the setting as it was.

Results and drawings are computed again the first time somebody opens a building. A wall whose thickness was measured at one end, while a plan or a statement gives a clearly different one for the other end, is then no longer called measured. Its ± gets larger and `check` has a new warning; the shape of the wall stays.

After a rollback to 0.9.0, buildings open as before, also with a planned inspection shaft that 0.10.0 has marked as built, and with layers of its own on one side of the roof. 0.9.0 computes and draws those layers, but cannot change them. It calls the wall described above measured again, with the small ±. It also uses a stated wall thickness again that a newer revision of the plan has replaced under other names of the corners, and in the rooms of the next storey it says nothing about a line found high up when the height of a storey is missing. An entry on the to-do list made from the new warning counts as cleared there, because 0.9.0 does not know the warning; with 0.10.0 it is open again. An address in `NOSQUARE_ADMIN_EMAILS` that 0.10.0 refuses is accepted by 0.9.0 again.

**From 0.8.0 to 0.9.0:** there is no migration, and for most servers no setting has to change. A building as large as the office example (118 rooms) needs more memory for changes than the default gives, as before: set `NOSQUARE_DERIVE_MEMORY_BYTES` as described under [Settings](#settings). Results and drawings are computed again the first time somebody opens a building. The ± of a wall can get larger there: a thickness that was only told or read off a plan, between corners that nobody measured, is no longer more certain than that one value. The table of `nosquare export csv` has a new column after the height, "Weakest source of width and height", so the columns of the properties move one to the right; whoever reads the table by position has to adapt that. Two values in it are different: the height of a roof window is its length on the slope, no longer 100 mm, and the width of joists is that of one joist, no longer their length. In `geometry.json` the `provenance` of niches and roof windows now also counts who measured their place on the wall. The format of `geometry.json` is 1.8 for buildings with roof layers, a roof given by its underside, shutters, or a plot that needs one of the new things for slopes, see [geometry-format.md](geometry-format.md). All others are still written as 1.7. After a rollback to 0.8.0, some buildings are refused ("The files do not fit together"): those with a desk, a fridge, a chest of drawers or a box from the new templates (on the command line `E_REF`, "there is no object template desk"), those whose roof has layers, a thickness for one side alone, or is given from inside (`corners: "inside"`, as the form for roofs writes it for heights measured inside), those with a build-up that has rafters, battens, sarking or a covering, even when no roof uses it, those with a wall or bank whose lower edge is recorded (`foot`) or with a wanted fall (`grade`), and those in which single planned solar panels were moved; laying these in straight rows again before the rollback avoids it. Nothing is lost, and all of them open again with 0.9.0. A building with measured radio signals is refused by 0.8.0 in the same way and opens again with 0.9.0. With radio data of devices, border routers or repeaters but without measured signals it opens: 0.8.0 draws the new types as plain devices and knows nothing of `model/radio.yaml`, so what walls take from the signal is not shown, and it is missing in a building that is downloaded and uploaded there. A building with a bank without a lower edge, steps outside or an inspection shaft, also those entered in the browser, opens with hints about types it does not know, and shows them as plain things. A height measured at a corner of the house is read by 0.8.0, but does not shape its ground there. 0.8.0 also carries the depth of a line on between two points where 0.9.0 says that it is unknown: do not dig by its numbers near walls, banks and uneven ground, and not by the solid line that its plans draw there. The answers of 0.9.0 to "a garden wall on level ground" and "entered by mistake" mean nothing to 0.8.0; a wall without a foot, steps or a shaft taken back are shown there as removed. All others open as before. Buildings with shutters open in 0.8.0 too: it shows the new properties by their keys, says "type is not registered" of a shutter motor, draws no shutter and does not know that one is only planned. It counts a cable whose way nobody has drawn like any other.

**From 0.7.0 to 0.8.0:** no setting has to change and there is no migration. Results and drawings are computed again the first time somebody opens a building. Buildings with roof windows look different, because the roof is now open there. After a rollback to 0.7.0, a building with solar panels, with something entered next door, or with a roof window placed on the roof (`from: "slope"`), is refused ("The files do not fit together"); nothing is lost, and it opens again with 0.8.0. All others open as before.

**From 0.6.1 to 0.7.0:** `/metrics` is gone. Whoever scraped it sets `OTEL_EXPORTER_OTLP_ENDPOINT` instead, see [Telemetry](#telemetry), and changes dashboards and alerts to the new names under [Figures](#figures). Two migrations only add functions, tables and columns and take a moment; 0.6.1 runs on the new schema too, and after a rollback its old endpoint is back. After a rollback, a building with objects from templates on its plot, such as parked cars, is refused ("The files do not fit together"); nothing is lost, and it opens again with 0.7.0. All others open, planned lines included.

Stop a running message before you go back: 0.6.1 sends the mails that are already in the outbox, a few and those that wait for their address, without the check whether they are still wanted, and leaves the rest where it is.

**From 0.6.0 to 0.6.1:** nothing to do; the same holds for the way back.

**From 0.5.1 to 0.6.0:** no setting has to change and there is no migration. Results and drawings are computed again the first time somebody opens a building, which takes seconds. After a rollback to 0.5.1, a building with gutters or one of the new kinds of things is refused ("The files do not fit together"); nothing is lost, and it opens again with 0.6.0. All other buildings open as before.

**From 0.5.0 to 0.5.1:** no setting has to change. One migration adds columns, a table and functions; nothing is rewritten. What became of mails before the upgrade is only partly known; an invitation whose mail an old replica sends during the update stays at "waiting". After a rollback to 0.5.0, invitations go out again to addresses that want none.

**From 0.4.1 to 0.5.0:** no setting has to change. Two migrations add columns, a table and functions; nothing is rewritten. New limits hold for every instance: all buildings together may take up 2 GB (`NOSQUARE_LIMIT_TOTAL_BYTES`), so set it before the upgrade if yours holds more, and mails to addresses without an account stop at half of the mails of a day. After a rollback to 0.4.1 the old administration page works again; an administrator still cannot be locked, which it answers with "not found". Go back to `NOSQUARE_REGISTRATION=request` before a rollback: 0.4.1 has none of the limits for an open instance.

**From 0.4.0 to 0.4.1:** nothing to do; the same holds for the way back.

**From 0.3.0 to 0.4.0:** no setting has to change and there is no migration. Results and drawings are computed again the first time somebody opens a building, which takes seconds. Where people ask for access (`NOSQUARE_REGISTRATION=request`), the addresses in `NOSQUARE_ADMIN_EMAILS` now get a mail about new requests, once a day at most; it counts towards the mails of the instance per day. A rollback to 0.3.0 loses nothing: rooms and distribution boards entered in the browser are ordinary versions, and 0.3.0 shows them. AI clients see the changed descriptions of the tools after they have connected again.

**From 0.2.0 to 0.3.0:** no setting has to change and there is no migration. Results are computed again the first time somebody opens a building, which takes seconds. After a rollback to 0.2.0, distribution boards, found lines and the plot are not shown but stay in the versions. A building with devices or lines standing outside is refused by 0.2.0 ("The files do not fit together"); nothing is lost, and it opens again with 0.3.0. A building downloaded from 0.3.0 and uploaded to 0.2.0 loses its boards, found lines and plot; the page names the files that were not kept. AI clients see the new tools after they have connected again.

**From 0.1.0 to 0.2.0:** no setting has to change; `NOSQUARE_LIMIT_AUTOMATIC_VERSIONS_PER_DAY` is new. Three migrations add columns and a table; nothing is rewritten. Results are computed again the first time somebody opens a building, which takes seconds. After a rollback to 0.1.0, to-do lists and counted fittings are not shown but stay in the versions; a building downloaded from 0.2.0 and uploaded to 0.1.0 loses them. An AI client has to connect again before it may create buildings.

A migration that has been released never changes. `db migrate` refuses a database whose migrations differ from its own, for example one created by a build before the first release: export the buildings and start with a new database.

## Watching it

JSON lines on standard output. Every error page shows a trace id; search for it in `trace_id`. Neither addresses nor names nor contents are logged.

| Worth an alert | Sign |
|---|---|
| Not ready | `/readyz` for more than 2 minutes |
| Errors | `http_server_request_duration_seconds_count{http_response_status_code=~"5..",http_response_status_code!="503"}` rises |
| Full | `http_response_status_code="503"` or `nosquare_derive_runs_total{result="busy"}` keeps rising |
| Storage | `nosquare_storage_used_bytes` above four fifths of `nosquare_storage_limit_bytes` |
| Mail does not go out | `nosquare_mails_total` with a result other than `sent` |
| Restarts | a container that restarts has met something this page does not know; please report it |
| No figures | `nosquare_storage_limit_bytes` is absent, or `W_TELEMETRY` in the log |

### Telemetry

The server sends metrics and traces to an [OpenTelemetry](https://opentelemetry.io) collector (the Collector itself, Grafana Alloy, or anything else that takes OTLP). Nothing has to be scraped. It is set up with the standard variables:

| Variable | Default | Meaning |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | address of the collector, such as `http://collector:4318`. Empty: nothing is measured, sent or tried |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | or `grpc`, usually with port 4317 |
| `OTEL_EXPORTER_OTLP_HEADERS` | | such as `authorization=Bearer%20...`; belongs into a secret |
| `OTEL_SERVICE_NAME` | `nosquare` | choose another one for each instance |
| `OTEL_RESOURCE_ATTRIBUTES` | | such as `deployment.environment.name=production` |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | all | `traceidratio` and `0.1` keep one request of ten |

A wrong protocol, sampler, header or address stops the start with a message that names the variable; so does a password in the address, which belongs into the headers. The variables for one signal work too: with only `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` there are metrics and no traces; it takes the whole address, with `/v1/metrics` or what the receiver has instead. In the Helm chart these are the values below `telemetry`, and `networkPolicy.telemetry` opens the way to the collector.

**A collector that is down or slow** does not slow anything down. Spans that do not fit into the queue are dropped, the log says `W_TELEMETRY` at most once a minute, and stopping takes up to 5 seconds longer.

**Logs** stay JSON lines on standard output. Their `trace_id` is the id of the trace, also when nothing is sent. The one of a mail is that of the request that asked for it.

**What is never sent:** addresses, names, networks, ids of accounts and buildings, tokens, paths, queries, SQL, and the text of errors. Pages appear as routes, such as `/buildings/{building}`. A trace begins here: a `traceparent` from outside is not read, and none is sent to others.

### Figures

Names as Prometheus and Mimir have them after the usual translation; in OTLP they have dots, for example `nosquare.accounts.used`.

| Metric | Labels | Aggregation |
|---|---|---|
| `nosquare_accounts` | `status`: `active`, `disabled`, `closed` | `max` |
| `nosquare_accounts_used` | `days`: `1`, `7`, `30` | `max` |
| `nosquare_accounts_with_ai` | | `max` |
| `nosquare_buildings`, `nosquare_buildings_shared` | | `max` |
| `nosquare_buildings_changed` | `days`: `7`, `30` | `max` |
| `nosquare_invitations_open` | | `max` |
| `nosquare_storage_used_bytes`, `nosquare_storage_limit_bytes` | | `max` |
| `http_server_request_duration_seconds` | `http_route`, `http_request_method`, `http_response_status_code`, `error_type`, `url_scheme` | `sum` |
| `nosquare_mails_total` | `kind`, `result`: `sent`, `refused`, `dropped` | `sum` |
| `nosquare_sign_ins_total` | `way`, `result` | `sum` |
| `nosquare_tool_calls_total` | `tool`, `result` | `sum` |
| `nosquare_derive_runs_total`, `nosquare_derive_duration_seconds` | `result` on the first; questions of an AI that were answered by one process count one by one | `sum` |
| `nosquare_derive_running`, `nosquare_derive_waiting`, `nosquare_derive_workers`, `nosquare_transfers` | | `sum` |
| `db_client_connection_count` | `db_client_connection_state`: `used`, `idle` | `sum` |
| `go_*` | | by `instance` |

**More than one replica:** each has an `instance` of its own (`service.instance.id`, random at every start). The counts from the database are the same in all of them, so take `max`: `max by (days) (nosquare_accounts_used)`. A `sum` would count everybody once for each replica. What a replica does itself is added up: `sum(rate(...))`. After a restart Prometheus still knows the old replica for five minutes, so sums of workers or connections are too high for that long; a `max` is not.

**Accounts used** are active accounts that somebody has used within so many days, in a browser or through an AI client. It is a lower bound: a day after signing out, only the moment of signing in is still known. The counts are read at most once a minute. Nothing is stored for them that was not there before.

**Dashboard for Grafana:** import [`deploy/grafana/nosquare.json`](../deploy/grafana/nosquare.json) and choose the data source.

## Emergencies

- **Lock one person out:** "Administration", choose the account, "Lock account". It works with the next request.
- **Too many strangers:** set `NOSQUARE_REGISTRATION=closed` and restart, see [Open to everybody](#open-to-everybody).
- **Lock everybody out:** `delete from sessions` as the owner role.
- **Nobody can sign in:** look at the mails first, then use `admin login-link`.
