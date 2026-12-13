#!/usr/bin/env bash
set -euo pipefail

[[ "$VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || {
  echo "VERSION must be vX.Y.Z" >&2
  exit 1
}
[[ -n "$DIST_DIR" && ! -L "$DIST_DIR" ]] || exit 1
mkdir -p "$DIST_DIR"
dest="$(cd "$DIST_DIR" && pwd -P)"
[[ "$dest" != / && "$dest" != "$(pwd -P)" && "$dest" != "$HOME" ]] || exit 1
stage="$(mktemp -d "$dest/.build.XXXXXXXX")"
trap 'rm -rf "$stage"' EXIT
mkdir "$stage/out"

build_one() {
  local os="$1" arch="$2" base="synocli_${VERSION}_$1_$2" bin=synocli archive
  [[ "$os" =~ ^[a-z0-9]+$ && "$arch" =~ ^[a-z0-9]+$ ]] || exit 1
  if [[ "$os" == windows ]]; then bin+=.exe; fi
  mkdir "$stage/$base"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -ldflags "$LDFLAGS" -o "$stage/$base/$bin" ./cmd/synocli
  test -s "$stage/$base/$bin"
  if [[ "$os" == windows ]]; then
    archive="$stage/out/$base.zip"
    (cd "$stage" && zip -q "$archive" "$base/$bin")
    unzip -p "$archive" "$base/$bin" | cmp - "$stage/$base/$bin"
  else
    archive="$stage/out/$base.tar.gz"
    tar -C "$stage" -czf "$archive" "$base/$bin"
    tar -xOzf "$archive" "$base/$bin" | cmp - "$stage/$base/$bin"
  fi
  test -s "$archive"
}

if [[ "$1" == platform ]]; then
  build_one "$GOOS" "$GOARCH"
else
  read -ra platforms <<< "$PLATFORMS"
  for platform in "${platforms[@]}"; do
    build_one "${platform%/*}" "${platform#*/}"
  done
  archives=("$stage/out"/synocli_*)
  [[ "${#archives[@]}" -eq "${#platforms[@]}" ]] || exit 1
  make --no-print-directory checksums DIST_DIR="$stage/out"
fi
mv "$stage/out/"* "$dest/"
