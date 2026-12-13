#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHANGELOG_FILE="$ROOT_DIR/CHANGELOG.md"

usage() {
  cat <<'EOF'
Usage: scripts/check-release.sh [--tag vX.Y.Z]

Always validates:
  - '## [Unreleased]' is present and has a well-formed Agent Notes block
  - release sections are unique and listed newest-first
  - the latest release section has a well-formed Agent Notes block

With --tag vX.Y.Z requires that tag to match the latest release.
Historical release sections are NOT re-validated, so adding required Agent
Notes keys in the future does not retroactively break old releases.
EOF
}

release_tag=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --tag)
      [[ $# -ge 2 ]] || { echo "missing value for --tag" >&2; exit 1; }
      release_tag="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "unknown argument: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

[[ -f "$CHANGELOG_FILE" ]] || { echo "missing $CHANGELOG_FILE" >&2; exit 1; }

if [[ -n "$release_tag" && ! "$release_tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "tag must match vX.Y.Z: $release_tag" >&2
  exit 1
fi

exec ruby "$ROOT_DIR/scripts/check-release.rb" "$CHANGELOG_FILE" "$release_tag"
