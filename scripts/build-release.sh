#!/usr/bin/env bash
# Builds the files of a release into the folder given: one archive per kind of computer, each with the
# licences of everything in the program, and their checksums. The release workflow runs it.
#
#   scripts/build-release.sh folder
set -euo pipefail
[ $# = 1 ] || { echo "usage: $0 folder" >&2; exit 2; }
mkdir -p "$1"
OUT=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os=${target%/*} arch=${target#*/}
  name=casefreeze_${os}_${arch}
  dir=$WORK/$name
  mkdir -p "$dir/licences"
  exe=casefreeze
  [ "$os" = windows ] && exe=casefreeze.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -o "$dir/$exe" ./cmd/casefreeze
  cp LICENSE README.md "$dir/"
  cp "$(GOOS=$os GOARCH=$arch go env GOROOT)/LICENSE" "$dir/licences/go.txt"
  # Every module that ends up in this program, and every licence or notice file it carries.
  GOOS=$os GOARCH=$arch go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/casefreeze |
    sort -u | while read -r module from; do
      found=
      for file in "$from"/LICENSE* "$from"/LICENCE* "$from"/COPYING* "$from"/NOTICE*; do
        [ -f "$file" ] || continue
        cp "$file" "$dir/licences/$(echo "$module" | tr / _)_$(basename "$file")"
        found=yes
      done
      [ -n "$found" ] || { echo "no licence found for $module" >&2; exit 1; }
    done
  chmod -R u+w "$dir"
  if [ "$os" = windows ]; then
    (cd "$WORK" && zip -qr "$OUT/$name.zip" "$name")
  else
    tar -C "$WORK" -czf "$OUT/$name.tar.gz" "$name"
  fi
done
(cd "$OUT" && sha256sum casefreeze_* >SHA256SUMS && cat SHA256SUMS)
