#!/bin/sh
set -eu
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Build the original client/agent from the immutable v0.1.0 commit.
git archive 28f142235288ce5f19e6c746f7ae75ca5a8565d6 > "$tmp/src.tar"
tar -xf "$tmp/src.tar" -C "$tmp"
(cd "$tmp" && go build -mod=readonly -buildvcs=false -o old .)
python3 multi_smoke.py ./dist/quietseal-linux-amd64 "$tmp/old"
python3 manager_smoke.py ./dist/quietseal-linux-amd64

