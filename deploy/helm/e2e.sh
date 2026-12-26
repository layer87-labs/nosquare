#!/bin/sh
# Installs the last published chart into a kind cluster of its own, upgrades it to the chart and image of this checkout,
# and rolls back. Needs docker, kind, kubectl, helm, curl, jq and openssl. Run from the root of the repository.
set -eu

# Never the cluster of whoever runs this: a cluster and a kubeconfig of its own, both removed at the end.
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
cluster=nosquare-chart-e2e
node=kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
postgres=postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5
curl_image=curlimages/curl:8.16.0@sha256:463eaf6072688fe96ac64fa623fe73e1dbe25d8ad6c34404a669ad3ce1f104b6
chart=deploy/helm/nosquare

finish() {
  status=$?
  if [ "$status" != 0 ]; then
    kubectl get pods,jobs,networkpolicy -A || true
    kubectl -n nosquare describe pods || true
    kubectl -n nosquare get events --sort-by=.lastTimestamp | tail -n 30 || true
    kubectl -n nosquare logs -l app.kubernetes.io/name=nosquare --all-containers --tail 50 --prefix || true
  fi
  kind delete cluster --name "$cluster" || true
  rm -rf "$work"
  exit "$status"
}
trap finish EXIT

# the newest published chart, asked from the registry
repository=layer87-labs/charts/nosquare
token=$(curl -fsS --retry 3 "https://ghcr.io/token?scope=repository:$repository:pull" | jq -r .token)
released=$(curl -fsS --retry 3 -H "Authorization: Bearer $token" "https://ghcr.io/v2/$repository/tags/list?n=1000" |
  jq -r '.tags[] | select(test("^[0-9]+\\.[0-9]+\\.[0-9]+$"))' | sort -V | tail -n 1)
echo "upgrade from the published chart $released"

docker build --quiet --tag nosquare:e2e .
kind create cluster --name "$cluster" --image "$node" --wait 120s
kind load docker-image nosquare:e2e --name "$cluster"

kubectl create namespace nosquare
kubectl label namespace nosquare pod-security.kubernetes.io/enforce=restricted
kubectl create namespace database
kubectl create namespace ingress

owner=$(openssl rand -hex 24) server=$(openssl rand -hex 24)
kubectl -n database create secret generic passwords --from-literal=POSTGRES_PASSWORD="$(openssl rand -hex 24)" \
  --from-literal=OWNER_PASSWORD="$owner" --from-literal=SERVER_PASSWORD="$server"
kubectl -n database create configmap roles --from-file=deploy/compose/roles.sh
kubectl -n database apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata: {name: postgres, labels: {app: postgres}}
spec:
  containers:
    - name: postgres
      image: $postgres
      envFrom: [{secretRef: {name: passwords}}]
      readinessProbe: {exec: {command: [pg_isready, -h, 127.0.0.1]}, periodSeconds: 2}
      resources: {limits: {memory: 512Mi}}
      volumeMounts: [{name: roles, mountPath: /docker-entrypoint-initdb.d}]
  volumes: [{name: roles, configMap: {name: roles}}]
---
apiVersion: v1
kind: Service
metadata: {name: postgres}
spec: {selector: {app: postgres}, ports: [{port: 5432}]}
YAML
kubectl -n database wait --for=condition=Ready pod/postgres --timeout 180s
host=postgres.database:5432
kubectl -n nosquare create secret generic nosquare-database \
  --from-literal=server-url="postgres://nosquare_server:$server@$host/nosquare?sslmode=disable" \
  --from-literal=owner-url="postgres://nosquare:$owner@$host/nosquare?sslmode=disable"

for ns in ingress default; do
  kubectl -n "$ns" run curl --image "$curl_image" --command -- sleep 3600
  kubectl -n "$ns" wait --for=condition=Ready pod/curl --timeout 120s
done

# only values that every published chart knows
cat > "$work/values.yaml" <<'YAML'
baseURL: https://nosquare.example.org
settings:
  NOSQUARE_TRUSTED_PROXIES: 10.0.0.0/8
networkPolicy:
  ingressFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ingress}}}]
  database: {to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: database}}}], port: 5432}
YAML

sign_in() { # namespace of the client
  kubectl -n "$1" exec curl -- curl -s -o /dev/null -m 5 -w '%{http_code}' -H 'Host: nosquare.example.org' \
    http://nosquare.nosquare/sign-in
}
expect_sign_in() {
  for _ in $(seq 30); do
    [ "$(sign_in ingress || true)" = 200 ] && { echo "sign-in page: 200 ($1)"; return; }
    sleep 1
  done
  echo "the sign-in page does not answer 200 ($1)" >&2
  return 1
}

helm install nosquare "oci://ghcr.io/$repository" --version "$released" -n nosquare -f "$work/values.yaml" --wait --timeout 5m
expect_sign_in "published chart"

# the upgrade with unchanged values
set -- -n nosquare -f "$work/values.yaml" --set image.repository=nosquare --set image.tag=e2e --set image.pullPolicy=Never --wait --timeout 5m
helm upgrade nosquare "$chart" "$@"
expect_sign_in "upgraded"
if code=$(sign_in default); then
  echo "a pod outside ingressFrom got $code: the network policy does not hold" >&2
  exit 1
fi
echo "a pod outside ingressFrom gets no answer"

# a namespace that denies everything, two replicas, the policy for the migration job
kubectl -n nosquare apply -f - <<'YAML'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: deny-all}
spec: {podSelector: {}, policyTypes: [Ingress, Egress]}
YAML
helm upgrade nosquare "$chart" "$@" --set replicas=2 --set networkPolicy.migration=true
expect_sign_in "deny-all namespace, two replicas"
kubectl -n nosquare wait --for=condition=Complete job/nosquare-migrate --timeout 10s

helm rollback nosquare 1 -n nosquare --wait --timeout 5m
expect_sign_in "rolled back to the published chart"
