# nosquare

Helm chart for [nosquare](https://github.com/layer87-labs/nosquare), buildings surveyed as text data, for several people.

One Deployment, one migration Job, a PostgreSQL database that you already have. No volume, no cache, no queue, no access to the Kubernetes API.

- Kubernetes 1.27 or later, Helm 3.8 or later
- PostgreSQL 17 or 18 with two roles, see [the database](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#database)

## Smallest installation

Create the two roles and the database:

```sql
create role nosquare login password 'OWNER-PASSWORD';
create role nosquare_server login password 'SERVER-PASSWORD';
create database nosquare owner nosquare;
```

Put their URLs into a Secret. The chart never creates one and takes no password in its values.

```sh
kubectl create namespace nosquare
kubectl -n nosquare create secret generic nosquare-database \
  --from-literal=server-url='postgres://nosquare_server:PASSWORD@HOST:5432/nosquare?sslmode=verify-full' \
  --from-literal=owner-url='postgres://nosquare:PASSWORD@HOST:5432/nosquare?sslmode=verify-full'
```

Install:

```sh
helm install nosquare oci://ghcr.io/layer87-labs/charts/nosquare --version VERSION --namespace nosquare \
  --set baseURL=https://nosquare.example.org
```

Nothing routes to the server from outside yet. To sign in without mail and without an ingress, set `baseURL=http://localhost:8080`, then:

```sh
kubectl -n nosquare port-forward service/nosquare 8080:80
kubectl -n nosquare exec deploy/nosquare -- /nosquare admin login-link you@example.org
```

## A complete installation

```yaml
baseURL: https://nosquare.example.org
settings:
  NOSQUARE_ADMIN_EMAILS: you@example.org
  NOSQUARE_TRUSTED_PROXIES: 10.0.0.0/8   # where the ingress controller connects from
  NOSQUARE_PRIVACY_URL: https://example.org/privacy
  NOSQUARE_IMPRINT_URL: https://example.org/imprint
  NOSQUARE_CONTACT: nosquare@example.org
smtp: {host: smtp.example.org, port: 587, tls: starttls, from: "nosquare <nosquare@example.org>", secret: nosquare-smtp}
ingress:
  enabled: true
  className: nginx
  tlsSecret: nosquare-tls
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: 5m
    nginx.ingress.kubernetes.io/proxy-read-timeout: "120"
    nginx.ingress.kubernetes.io/proxy-send-timeout: "120"
networkPolicy:
  ingressFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ingress-nginx}}}]
  database: {to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: database}}}], port: 5432}
```

`nosquare-smtp` is a Secret with the keys `username` and `password`. All settings of the server are listed in [Running the server](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#settings).

### The proxy in front

The server sees the address of the proxy unless you tell it whom to believe. `NOSQUARE_TRUSTED_PROXIES` names the networks your ingress controller or gateway connects from, usually the pod network; `X-Forwarded-For` is read from those only. Without it all visitors share one rate limit, and one of them can block sign-in for everybody, so the chart refuses to render an Ingress or route without it.

The proxy has to end TLS, set `X-Forwarded-For`, pass requests on with `Content-Length` (not chunked), accept bodies of 5 MB and wait 120 seconds. ingress-nginx accepts 1 MB unless told otherwise, hence the annotations above.

### Gateway API instead of an Ingress

```yaml
httpRoute:
  enabled: true
  parentRefs: [{name: gateway, namespace: gateway-system, sectionName: https}]
```

The Gateway holds the certificate. Both kinds of routing are off unless you switch one on.

### Metrics and traces

The server pushes both by OpenTelemetry (OTLP) to your collector. Without an endpoint nothing is sent.

```yaml
telemetry:
  endpoint: http://collector.monitoring:4318
  headersSecret: {name: nosquare-telemetry, key: headers}   # only if the collector wants a token
networkPolicy:
  telemetry: {to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: monitoring}}}]}
  # port: the one of the endpoint; set it if the collector's pods listen on another one than its Service
```

### A database with its own certificate authority

```yaml
extraVolumes: [{name: ca, configMap: {name: database-ca}}]
extraVolumeMounts: [{name: ca, mountPath: /etc/ca, readOnly: true}]
# and in both URLs of the Secret: ?sslmode=verify-full&sslrootcert=/etc/ca/ca.crt
```

## What is locked down

- Runs under the Pod Security standard `restricted`: user 65532, read-only root file system, all capabilities dropped, seccomp `RuntimeDefault`, a memory limit.
- Its own ServiceAccount without rights; no token is mounted. The migration Job runs before that account exists and uses the default one of the namespace, also without a token.
- A NetworkPolicy lets in the pages only from `networkPolicy.ingressFrom` and lets out DNS, the database, the mail relay, the collector and HTTPS to public addresses (for AI clients; `networkPolicy.https: false` otherwise). With `ingressFrom` empty, which is only accepted without Ingress and route, every pod of the cluster reaches the pages. A network plugin that enforces policies is needed.
- The health checks are on port 9090, which no Service exposes. Only the kubelet asks them.
- The server role of the database cannot switch off the access rules; only the migration Job gets the owner.

## Several replicas

One replica serves hundreds of people and is updated without interruption. More work: sessions are in the database, and every mail is sent once. Rate limits and the places for uploads and computations count per replica. With more than one replica the chart adds a PodDisruptionBudget; `topologySpreadConstraints` spreads them.

## Upgrade

Read the [changelog](https://github.com/layer87-labs/nosquare/blob/main/CHANGELOG.md), back up the database, then:

```sh
helm upgrade nosquare oci://ghcr.io/layer87-labs/charts/nosquare --version VERSION --namespace nosquare --values values.yaml
```

The migration Job runs first. If it fails, the old version keeps serving; `kubectl -n nosquare logs job/nosquare-migrate` says why. Pass your values file again instead of `--reuse-values`, which keeps the defaults of the old chart.

**Argo CD** runs the Job as a PreSync hook. Database and Secrets have to exist before that: an earlier application, or an earlier sync wave of PreSync hooks.

**Changed Secrets** are read at the start of a pod only, so restart after changing one: `kubectl -n nosquare rollout restart deployment/nosquare`. If you run a controller that does this for you, its annotation goes into `annotations`. Changed values restart the pods by themselves.

**Namespaces that deny all traffic:** set `networkPolicy.migration: true` so that the Job reaches DNS and the database. Like the Job it is a hook, and `helm uninstall` leaves both behind.

## Rollback

```sh
helm rollback nosquare --namespace nosquare
```

`helm uninstall` and rollbacks leave the ServiceAccount behind on purpose: after a rollback to a chart without it, the Deployment still names it. With Argo CD, going back to such a chart with pruning needs `serviceAccount.annotations: {argocd.argoproj.io/sync-options: Prune=false}` beforehand.

Migrations only add to the schema and are not undone: the version before runs on the newer schema. The [upgrade notes](https://github.com/layer87-labs/nosquare/blob/main/docs/operations.md#upgrade-and-rollback) say when a release is different.

## Verify the signature

Chart and image are signed with [cosign](https://docs.sigstore.dev/) by the release workflow. Helm prints the digest of the chart when it pulls it:

```sh
helm pull oci://ghcr.io/layer87-labs/charts/nosquare --version VERSION
cosign verify ghcr.io/layer87-labs/charts/nosquare@sha256:... \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/layer87-labs/nosquare/\.github/workflows/release\.yml@refs/(heads/main|tags/v[0-9.]+)$'
```

A released chart names its image by digest; `helm template` shows it, and the same command verifies it. Set `image.tag` or `image.repository` and that pin no longer applies.

## Values

A value the chart does not know stops the installation, so that a typo does not go unnoticed.

<!-- values: written by chart_test.go -->
| Value | Default | Meaning |
|---|---|---|
| `baseURL` | `""` | required: the address people type, https:// and without a path |
| `settings` | `{}` | NOSQUARE_* variables by name |
| `database.serverSecret` | `{name: nosquare-database, key: server-url}` | its Secret and key |
| `database.ownerSecret` | `{name: nosquare-database, key: owner-url}` | its Secret and key |
| `smtp.host` | `""` | mail relay; empty: no mail, people sign in with links of `nosquare admin login-link` |
| `smtp.port` | `587` | port of the relay |
| `smtp.tls` | `starttls` | starttls, tls or none |
| `smtp.from` | `""` | sender, such as: nosquare <nosquare@example.org> |
| `smtp.secret` | `""` | existing Secret with the keys username and password; empty for a relay without a login |
| `telemetry.endpoint` | `""` | OTLP endpoint of the collector, such as http://collector.monitoring:4318 |
| `telemetry.protocol` | `http/protobuf` | http/protobuf (port 4318) or grpc (port 4317) |
| `telemetry.headersSecret` | `{name: "", key: headers}` | existing Secret with OTEL_EXPORTER_OTLP_HEADERS, such as a token |
| `telemetry.serviceName` | `""` | default: nosquare |
| `telemetry.resourceAttributes` | `{}` | further attributes of the resource, such as deployment.environment.name |
| `telemetry.sampler` | `""` | OTEL_TRACES_SAMPLER, such as parentbased_traceidratio |
| `telemetry.samplerArg` | `""` | OTEL_TRACES_SAMPLER_ARG, such as "0.1" |
| `ingress.enabled` | `false` | create an Ingress for the host of baseURL |
| `ingress.className` | `""` | ingress class; empty: the default of the cluster |
| `ingress.annotations` | `{}` | annotations of the Ingress, for body size, time-outs or certificates |
| `ingress.tlsSecret` | `""` | Secret with the certificate; empty: TLS ends somewhere else |
| `httpRoute.enabled` | `false` | create an HTTPRoute for the host of baseURL |
| `httpRoute.annotations` | `{}` | annotations of the route |
| `httpRoute.parentRefs` | `[]` | the Gateway, such as [{name: gateway, namespace: gateway-system}] |
| `image.repository` | `ghcr.io/layer87-labs/nosquare` | image, or your mirror of it |
| `image.tag` | `""` | default: the version of the chart, pinned by digest in released charts |
| `image.digest` | `""` | sha256:..., wins over the tag |
| `image.pullPolicy` | `IfNotPresent` | when to pull |
| `imagePullSecrets` | `[]` | Secrets for a private registry, such as [{name: registry}] |
| `replicas` | `1` | server pods |
| `podDisruptionBudget.enabled` | `true` | keep the others serving while a node is drained |
| `podDisruptionBudget.maxUnavailable` | `1` | pods that may be away at a time |
| `topologySpreadConstraints` | `[]` | spread the replicas; without a labelSelector the one of the server is added |
| `migration.enabled` | `true` | bring the database up to date before every install and upgrade |
| `migration.annotations` | `{helm.sh/hook: 'pre-install,pre-upgrade', helm.sh/hook-weight: "0", helm.sh/hook-delete-policy: before-hook-creation}` | hook annotations of the job; Argo CD runs them as PreSync |
| `migration.resources` | `{requests: {cpu: 20m, memory: 32Mi}, limits: {memory: 128Mi}}` | requests and limits of the migration job |
| `resources` | `{requests: {cpu: 50m, memory: 192Mi}, limits: {memory: 640Mi}}` | requests and limits of the server; no CPU limit on purpose |
| `goMemoryLimit` | `130MiB` | memory the server itself aims for (GOMEMLIMIT) |
| `shutdownDelaySeconds` | `5` | keep serving while the pod leaves the Service; Kubernetes 1.30 or later, 0: stop at once |
| `service.type` | `ClusterIP` | type of the Service for pages and API |
| `service.port` | `80` | its port |
| `service.annotations` | `{}` | its annotations |
| `serviceAccount.create` | `true` | an account of its own, without rights and without a token |
| `serviceAccount.name` | `""` | default: the name of the release; with create: false an existing one |
| `serviceAccount.annotations` | `{}` | annotations of the account |
| `networkPolicy.enabled` | `true` | deny everything but what is listed here |
| `networkPolicy.ingressFrom` | `[]` | who may reach the pages: your ingress controller; required with ingress or httpRoute, empty: everybody |
| `networkPolicy.database` | `{to: [], port: 5432}` | where the database is, as NetworkPolicy peers; empty: any address on that port |
| `networkPolicy.smtp` | `{to: []}` | where the mail relay is; empty: any address on smtp.port |
| `networkPolicy.dns` | `{to: []}` | where DNS is; empty: any address on port 53 |
| `networkPolicy.telemetry` | `{to: [], port: 0}` | where the collector is, used with telemetry.endpoint; empty: any address; port 0: of the endpoint |
| `networkPolicy.https` | `true` | HTTPS to public addresses, for the metadata documents of AI clients |
| `networkPolicy.extraEgress` | `[]` | further egress rules, as in a NetworkPolicy |
| `networkPolicy.migration` | `false` | a policy for the migration job too, for namespaces that deny everything |
| `annotations` | `{}` | annotations of the Deployment |
| `podAnnotations` | `{}` | annotations of the server pods |
| `podLabels` | `{}` | labels of the server and migration pods |
| `nodeSelector` | `{}` | nodes the pods may run on |
| `tolerations` | `[]` | taints the pods tolerate |
| `affinity` | `{}` | affinity of the pods |
| `priorityClassName` | `""` | priority class of the pods |
| `extraEnv` | `[]` | further variables of the server and the migration, as in a container |
| `extraVolumes` | `[]` | further volumes, such as the certificate authority of the database |
| `extraVolumeMounts` | `[]` | where the server and the migration mount them |
<!-- end of values -->
