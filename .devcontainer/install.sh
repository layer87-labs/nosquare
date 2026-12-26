#!/bin/sh
# What Nosquare needs for development on Ubuntu or Debian, with x86-64 or ARM. Run it as root. It adds to the machine:
#   git, curl, Go 1.21 or newer (it loads the version in go.mod by itself), unless there is one
#   Node.js 24 in /usr/local, unless there is 24 or newer; an older one of the system stays, but is no longer found first
#   the programs of PostgreSQL 18 from its own package source, apt.postgresql.org, without a database that runs
# What the browser for the tests needs besides is not here: `go run ./internal/cmd/dev setup` starts it once and says so.
# The workflow first-steps runs it on an empty Ubuntu 24.04 every week.
set -eu
export DEBIAN_FRONTEND=noninteractive

stop() { echo "$1" >&2; exit 1; }

[ "$(id -u)" = 0 ] || stop "Run it as root: sudo sh $0"
case "$(uname -m)" in
  x86_64) machine=x64 ;;
  aarch64) machine=arm64 ;;
  *) stop "No Node.js for $(uname -m) here. Install Go, Node.js 24 and PostgreSQL 18 yourself." ;;
esac

# is_new_enough 1.22.2 21: the second number of a version of Go
is_new_enough() {
  major=${1%%.*} minor=${1#*.}
  minor=${minor%%[!0-9]*}
  [ "$major" -gt 1 ] || [ "${minor:-0}" -ge "$2" ]
}

# look at everything before anything changes
node=yes
if command -v node >/dev/null; then
  version=$(node --version)
  version=${version#v}
  if [ "${version%%.*}" -ge 24 ]; then
    node=no
  elif [ -e /usr/local/bin/node ]; then
    stop "Node.js $version is in /usr/local, and Nosquare needs 24. Update it the way it came there, then run this again."
  fi
fi
apt-get update
go=golang-go
[ ! -x /usr/local/go/bin/go ] || PATH=/usr/local/go/bin:$PATH # where go.dev puts it; the path of sudo does not have it
if command -v go >/dev/null; then
  version=$(go env GOVERSION 2>/dev/null) || version=
  is_new_enough "${version#go}" 21 || stop "Go ${version#go} is too old to load the version it needs. Install a newer one from https://go.dev/doc/install, then run this again."
  go=
else
  version=$(apt-cache show --no-all-versions golang-go | sed -n 's/^Version: \(.*:\)\{0,1\}\([0-9.]*\).*/\2/p')
  is_new_enough "${version:-0.0}" 21 || stop "This system has only Go ${version:-of no version}, and Nosquare needs 1.21 or newer. Install it from https://go.dev/doc/install, then run this again."
fi

# shellcheck disable=SC2086 # nothing when Go is there
apt-get install -y --no-install-recommends git curl ca-certificates xz-utils postgresql-common $go
/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y
# Without this, the package would make a database and start it. The tests make their own and remove it.
mkdir -p /etc/postgresql-common/createcluster.d
quiet=/etc/postgresql-common/createcluster.d/nosquare.conf
work=$(mktemp -d)
trap 'rm -rf "$work" "$quiet"' EXIT
echo "create_main_cluster = false" > "$quiet"
apt-get install -y --no-install-recommends postgresql-18

if [ "$node" = yes ]; then
  from=https://nodejs.org/dist/latest-v24.x
  cd "$work"
  curl -fsSLO "$from/SHASUMS256.txt"
  line=$(grep "node-v24.*-linux-$machine.tar.xz\$" SHASUMS256.txt)
  curl -fsSLO "$from/${line##* }"
  echo "$line" | sha256sum -c -
  tar -xJf "${line##* }" -C /usr/local --strip-components=1 --no-same-owner
fi
