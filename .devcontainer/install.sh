#!/bin/sh
# Everything that Nosquare needs for development on Ubuntu or Debian: Go, Node.js 24, PostgreSQL 18 for the tests of the
# server. Run it as root. The workflow first-steps tries it on an empty Ubuntu 24.04 every week.
set -eu
export DEBIAN_FRONTEND=noninteractive

apt-get update
apt-get install -y --no-install-recommends git curl ca-certificates xz-utils golang-go postgresql-common
/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y
# only the programs: every run of the tests makes a database of its own and removes it
mkdir -p /etc/postgresql-common/createcluster.d
echo "create_main_cluster = false" > /etc/postgresql-common/createcluster.d/nosquare.conf
apt-get install -y --no-install-recommends postgresql-18

case "$(uname -m)" in
  x86_64) machine=x64 ;;
  aarch64) machine=arm64 ;;
  *) echo "No Node.js for $(uname -m) here, install version 24 yourself" >&2; exit 1 ;;
esac
from=https://nodejs.org/dist/latest-v24.x
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
curl -fsSLO "$from/SHASUMS256.txt"
line=$(grep "node-v24.*-linux-$machine.tar.xz\$" SHASUMS256.txt)
curl -fsSLO "$from/${line##* }"
echo "$line" | sha256sum -c -
tar -xJf "${line##* }" -C /usr/local --strip-components=1 --no-same-owner
