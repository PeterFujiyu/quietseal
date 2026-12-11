#!/bin/sh
set -eu
umask 077
mkdir -p dist
for target in linux/amd64 darwin/arm64 darwin/amd64; do
  os=${target%/*}
  arch=${target#*/}
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w' -o "dist/quietseal-$os-$arch" .
done

{
  echo "Go standard library"
  cat "$(go env GOROOT)/LICENSE"
  go list -mod=readonly -buildvcs=false -deps -f '{{if .Module}}{{if .Module.Version}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}' . | sort -u | while read -r module version directory; do
    test -n "$module" || continue
    printf '\n%s %s\n' "$module" "$version"
    cat "$directory/LICENSE"
  done
} > dist/THIRD_PARTY_LICENSES.txt

cp release/agent.invite install-quietseal.sh dist/
(cd dist && shasum -a 256 quietseal-linux-amd64 quietseal-darwin-arm64 quietseal-darwin-amd64 install-quietseal.sh agent.invite THIRD_PARTY_LICENSES.txt > SHA256SUMS)
