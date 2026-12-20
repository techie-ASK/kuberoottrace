#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?Set VERSION to a release version}"
: "${TARGET_OS:?Set TARGET_OS to windows, linux or darwin}"
: "${TARGET_ARCH:?Set TARGET_ARCH to amd64 or arm64}"

if ! [[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]]; then
  printf '%s\n' 'Invalid release version' >&2
  exit 2
fi
case "$TARGET_OS" in windows|linux|darwin) ;; *) exit 2 ;; esac
case "$TARGET_ARCH" in amd64|arm64) ;; *) exit 2 ;; esac

package="kuberoottrace_${VERSION#v}_${TARGET_OS}_${TARGET_ARCH}"
temp_root=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
stage=$(mktemp -d "$temp_root/krt-package.XXXXXXXX")
cleanup() {
  local resolved
  resolved=$(cd -- "$stage" && pwd -P) || return
  if [[ "$(dirname -- "$resolved")" == "$temp_root" && "$(basename -- "$resolved")" == krt-package.* ]]; then
    rm -rf -- "$resolved"
  fi
}
trap cleanup EXIT
mkdir -p "$stage/$package" dist
binary=kuberoottrace
if [[ "$TARGET_OS" == windows ]]; then
  binary+=.exe
  archive="$package.zip"
else
  archive="$package.tar.gz"
fi
if [[ -e "dist/$archive" || -e "dist/$archive.sha256" ]]; then
  printf '%s\n' 'Candidate archive or checksum already exists' >&2
  exit 2
fi

CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" \
  go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" \
  -o "$stage/$package/$binary" ./cmd/kuberoottrace
chmod 0755 "$stage/$package/$binary"
cp LICENSE README.md "$stage/$package/"

copy_notices() {
  local source=$1 destination=$2 name
  source=${source%$'\r'}
  if command -v cygpath >/dev/null; then
    source=$(cygpath -u "$source")
  fi
  mkdir -p "$destination"
  for name in LICENSE LICENSE.md LICENSE.txt COPYING NOTICE NOTICE.md NOTICE.txt PATENTS; do
    if [[ -f "$source/$name" ]]; then
      cp "$source/$name" "$destination/"
    fi
  done
}
copy_notices "$(go env GOROOT)" "$stage/$package/licenses/go"
CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" \
  go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/kuberoottrace |
  sort -u > "$stage/modules"
while IFS=$'\t' read -r module directory; do
  if [[ -n "$module" && -n "$directory" ]]; then
    copy_notices "$directory" "$stage/$package/licenses/$module"
  fi
done < "$stage/modules"

if [[ "$TARGET_OS" == windows ]]; then
  if command -v zip >/dev/null; then
    (cd "$stage" && zip -q -r "$archive" "$package")
  else
    (cd "$stage" && python -m zipfile -c "$archive" "$package")
  fi
else
  # Set the binary mode in the archive, including from filesystems lacking Unix modes.
  tar -C "$stage" --mode=0755 -cf "$stage/$package.tar" "$package/$binary"
  tar -C "$stage" -rf "$stage/$package.tar" "$package/LICENSE" "$package/README.md" "$package/licenses"
  gzip -n -c "$stage/$package.tar" > "$stage/$archive"
fi
(cd "$stage" && sha256sum "$archive" > "$archive.sha256" && sha256sum -c "$archive.sha256")
mv "$stage/$archive" "$stage/$archive.sha256" dist/
