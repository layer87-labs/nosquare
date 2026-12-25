# Self-hosting

For somebody who has never run Nosquare. This page helps you choose a way and names what to watch. Every setting and limit is explained in [Running the server](operations.md).

## Do you need a server at all?

| You want | Take | You need |
|---|---|---|
| to record your own house, on one computer | only the program, see the [README](../README.md#try-it) | nothing else |
| to look at it on your phone, share it with your family, or connect an AI over MCP | [Docker Compose](#docker-compose) | a machine that is always on |
| the same in a cluster you already run | [Helm](#helm) | Kubernetes and a PostgreSQL database |

Do not set up Kubernetes for this. One container serves a small group well: it asks for 192 MB of memory and may use up to 640 MB while it computes.

Changing your mind is cheap. A building is a folder of text files: upload it as a zip, download it again, take it to another server.

## What a server needs

- **PostgreSQL**, 17 or 18. All data is in there, and nowhere else. Compose brings it along; for Helm you provide it.
- **A mail relay (SMTP).** There are no passwords: people sign in with a link they get by mail. Without a relay you can print such links on the command line. That is enough for you alone, not for others.
- **A name with TLS**, such as `https://nosquare.example.org`. Only `localhost` works without. AI programs that run at their provider can only reach a server that is on the internet.
- **A reverse proxy** in front that ends TLS: Caddy, nginx, Traefik or what you already have.

## Docker Compose

Try it on your own computer first. This starts the server, a database and a mailbox that catches all mails:

```sh
git clone https://github.com/layer87-labs/nosquare
cd nosquare/deploy/compose
cp example.env .env
echo 'NOSQUARE_IMAGE=ghcr.io/layer87-labs/nosquare:0.10.1' >> .env   # or a newer version
```

Put three different passwords into `.env`, each from `openssl rand -hex 24`. Then:

```sh
docker compose --profile try up -d
```

Without `NOSQUARE_IMAGE` Compose builds the image from the source, which takes a few minutes.

Open <http://localhost:8080> and sign in as `you@example.org`. The mail with the link is at <http://localhost:8025>.

Then make it real, in `.env`:

1. `NOSQUARE_BASE_URL`: the address people type.
2. `NOSQUARE_ADMIN_EMAILS`: your address. It may sign in from the start.
3. `NOSQUARE_SMTP_*` and `NOSQUARE_MAIL_FROM`: your relay.
4. `NOSQUARE_IMAGE`: add the digest to the version (`...:0.10.1@sha256:...`), so that nobody can put something else behind it. [How to check the image](operations.md#image)
5. `NOSQUARE_TRUSTED_PROXIES`: where your proxy comes from. For a proxy on the same machine this is the gateway of the compose network, for example `172.18.0.1/32`. This shows it:

   ```sh
   docker network inspect nosquare_default --format '{{range .IPAM.Config}}{{.Gateway}}{{end}}'
   ```

Start it again without the mailbox: `docker compose --profile try down`, then `docker compose up -d`. The data stays.

The shortest proxy is a Caddyfile. Caddy fetches the certificate itself:

```
nosquare.example.org {
	reverse_proxy 127.0.0.1:8080
}
```

With another proxy, allow bodies of 5 MB and time-outs of 120 seconds, and let it pass on `Content-Length` and `X-Forwarded-For`.

## Helm

The chart is `oci://ghcr.io/layer87-labs/charts/nosquare`. You bring the database with its two roles, a Secret with the two URLs, and an ingress controller or gateway. The chart brings the server, the migration before every update and a network policy. Installation, values and examples are in [the chart's own README](../deploy/helm/nosquare), the objects and the reasons in [Running the server](operations.md#helm-chart).

## What to watch

**Who may come in.** `NOSQUARE_REGISTRATION` is `request` by default: people ask, you approve. `closed` is for a family, where you invite everybody. `open` lets in everybody with an e-mail address, and then the checklist below is for you.

**Real client addresses.** Behind a proxy the server sees only the proxy, unless you set `NOSQUARE_TRUSTED_PROXIES`. All visitors then share one limit, and a single one can block sign-in for everybody. The log says `W_UNTRUSTED_PROXY`. Name only your proxy there: whoever is trusted can claim any address.

**Port 9090 stays inside.** It serves health checks and metrics without a sign-in. Only port 8080 belongs behind the proxy. The Compose file does not publish 9090.

**Secrets.** There are the passwords of the database and the login of the relay, nothing else. `.env` holds them in plain text: keep it readable for you alone (`chmod 600 .env`) and out of version control.

**Mails that arrive.** Sign-in depends on them. The sender's domain needs SPF, DKIM and DMARC, and your relay does the signing. Switch off click tracking at the relay, because it would get to see the sign-in links. Send yourself one to a large provider and look into the spam folder. [More about mail](operations.md#mail)

**Backup, and a restore you have tried.** Back up the database:

```sh
docker compose exec -T database pg_dump -U postgres --format=custom nosquare > nosquare.dump
```

Keep the file encrypted and on another machine: it holds floor plans and addresses of people. A backup nobody has ever restored is a hope. This is the way back, on the machine you try it on:

```sh
docker compose stop nosquare
docker compose exec -T database psql -U postgres -c 'drop database nosquare with (force)' -c 'create database nosquare owner nosquare'
docker compose exec -T database pg_restore -U postgres --no-privileges --exit-on-error -d nosquare < nosquare.dump
docker compose exec -T database psql -U postgres -d nosquare -c 'delete from sessions' -c 'delete from login_tokens'
docker compose run --rm migrate             # gives the server its rights again
docker compose run --rm migrate db verify   # reads every file and compares it with its hash
docker compose up -d
```

`drop database` deletes everything that is there. So try this on a second machine with a server of its own, never on the one people use.

**Updates.** Read the [release notes](../CHANGELOG.md), make a backup, change the version in `NOSQUARE_IMAGE`, `docker compose up -d`. The database is migrated first. If something is wrong, set the old version again: one release back always works. Further back means restoring a backup. [Notes for each version](operations.md#upgrade-and-rollback) say when your copy of the Compose file has to change too.

**Limits.** All buildings together may take 2 GB, an account may own 10 buildings, and the instance sends 500 mails a day. All of this can be changed under [settings](operations.md#settings).

**Other people's data.** As soon as others use your instance, you are responsible for what they store: e-mail addresses, and how their homes look inside. In the European Union that usually means a privacy notice of your own, an answer when somebody asks about their data, a contract with your hoster, and a plan for the day something leaks. Our privacy notice describes our instance and does not fit yours. This is a hint and no legal advice. You can also read all buildings in the database, because they are not end-to-end encrypted. Tell people.

## Before you open it to everybody

- [ ] The address has TLS, and port 9090 cannot be reached from outside.
- [ ] `W_UNTRUSTED_PROXY` and `W_LEGAL_LINKS` do not appear in the log after you have opened a page through the proxy.
- [ ] A sign-in mail arrives at two large providers, and not in the spam folder.
- [ ] A backup runs every day, is encrypted, and lies somewhere else.
- [ ] You have restored one, and `db verify` found no problems.
- [ ] `NOSQUARE_BACKUP_DAYS` says how long you really keep backups.
- [ ] Privacy notice, legal notice and a contact are set, and somebody reads what arrives there.
- [ ] `NOSQUARE_LIMIT_TOTAL_BYTES` fits the disk with a third to spare, and `NOSQUARE_LIMIT_MAILS_PER_DAY` fits the relay.
- [ ] You know how to lock an account, and how to set `NOSQUARE_REGISTRATION` back to `request`.
- [ ] You get to know when the server is down, and when a new version is out.

What the server does by itself against people who want to spoil it for others is described under [Open to everybody](operations.md#open-to-everybody).
