#!/bin/sh
# All keys, messages and receipts generated below are disposable synthetic fixtures.
set -eu
umask 077
bin=${1:-./dist/quietseal-linux-amd64}
d=$(mktemp -d)
trap 'rm -rf "$d"' EXIT
agent() { QUIETSEAL_HOME="$d/cloud" "$bin" agent "$@"; }
user() { QUIETSEAL_HOME="$d/user" "$bin" user "$@"; }
agent init >"$d/public" 2>"$d/fp"
pin=$(awk '/^SHA-256 / {print $2}' "$d/fp")
if user seal --stdin </dev/null >"$d/rejected" 2>/dev/null; then exit 1; fi
user pair-start --invite "$d/public" --fingerprint "$pin" --out "$d/challenge"
agent respond --in "$d/challenge" --out "$d/proof"
user pair-finish --in "$d/proof"
if agent respond --in "$d/challenge" >"$d/rejected" 2>/dev/null; then exit 1; fi
printf 'synthetic smoke fixture\n' >"$d/expected"
user seal --file "$d/expected" --out "$d/cipher"
agent open --in "$d/cipher" --out "$d/opened" >"$d/no-stdout" 2>"$d/no-stderr"
test ! -s "$d/no-stdout" && test ! -s "$d/no-stderr"
cmp "$d/expected" "$d/opened"
user seal --stdin <"$d/expected" | agent open --out "$d/from-stdin"
cmp "$d/expected" "$d/from-stdin"
test ! -e "$d/user/agent/identity"
echo "CLI smoke passed (separate synthetic identities and state)."
