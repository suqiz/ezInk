#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/buildinfo/version.go)
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?$ ]]; then
  echo "Invalid version in internal/buildinfo/version.go" >&2
  exit 1
fi
name="ezink-${version}-linux-amd64"
candidate="candidates/$version"
archive="dist/$name.tar.gz"
if [[ -e "$candidate" || -e "$archive" || -e "$archive.sha256" || -e "dist/$name" ]]; then
  echo "Release output already exists. Choose a new version in buildinfo." >&2
  exit 1
fi
mkdir -p dist candidates
stage=$(mktemp -d "${TMPDIR:-/tmp}/ezink-release-XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
package="$stage/$name"
mkdir -p "$package/docs" "$package/scripts"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "${GO:-go}" build -buildvcs=false -trimpath -o "$package/ezink-linux-amd64" ./cmd/ezink
(cd "$package" && sha256sum ezink-linux-amd64 > SHA256SUMS)
cp README.md CHANGELOG.md "$package/"
cp docs/*.md "$package/docs/"
cp -R docs/licenses docs/benchmarks "$package/docs/"
sed 's|](V1_6_|](docs/V1_6_|g' docs/V1_6_UPGRADE.md > "$package/UPGRADE.md"
cp docs/V1_6_ROLLBACK.md "$package/ROLLBACK.md"
sed 's|](V1_6_|](docs/V1_6_|g' docs/V1_6_RELEASE_NOTES.md > "$package/RELEASE_NOTES.md"
cp scripts/verify-release.py "$package/scripts/"
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$stage" -cf - "$name" | gzip -n > "$stage/$name.tar.gz"
mkdir "$candidate"
cp "$package"/{ezink-linux-amd64,SHA256SUMS,RELEASE_NOTES.md,UPGRADE.md,ROLLBACK.md} "$candidate/"
cp -R "$package/docs" "$candidate/"
(set -o noclobber; cat "$stage/$name.tar.gz" > "$archive")
(cd dist && set -o noclobber && sha256sum "$name.tar.gz" > "$name.tar.gz.sha256")
echo "Created $candidate and $archive"
