# synocli

`synocli` is a CLI for Synology DSM WebAPI.
It currently focuses on Download Station (`ds`) and File Station (`fs`) workflows. Use `info` for system, disk and storage health.

## Quick Start

Install latest release binary (Linux/macOS, including WSL2 Linux shells):

```bash
curl -fsSL https://raw.githubusercontent.com/barbashov/synocli/main/install.sh | bash
synocli --version
```

Build natively:

```bash
make build
./bin/synocli --help
./bin/synocli --version
```

Or run via Docker using the pre-built image:

```bash
docker run --rm ghcr.io/barbashov/synocli:latest --help
```

Pass credentials and options as you would with the native binary:

```bash
docker run --rm \
  -v "$HOME/.synocli:/root/.synocli:ro" \
  ghcr.io/barbashov/synocli:latest ds list
```

To build the image locally instead:

```bash
docker build -t synocli .
docker run --rm synocli --help
```

Set reusable shell vars:

```bash
export ENDPOINT="https://192.168.0.1:5001"
export CREDS="./creds.env"
```

Create credentials file (do not commit it):

```env
user=admin
password=secret
```

First connectivity check:

```bash
chmod 600 "$CREDS"
./bin/synocli --endpoint "$ENDPOINT" --credentials-file "$CREDS" auth ping
```

## Authentication

Endpoint resolution order:

1. `--endpoint`
2. `~/.synocli/config` (`endpoint=...`)

Credentials:

- `--credentials-file <path>` (exclusive mode), or
- `--user` + (`--password` or `--password-stdin`)

Initialize local config quickly:

```bash
./bin/synocli cli-config init --endpoint "$ENDPOINT" --credentials-file "$CREDS" --reuse-session
./bin/synocli cli-config show
```

Keep config and credentials at `0600`. Use `--insecure-tls` only for a trusted endpoint when certificate verification is unavailable. An endpoint override for another NAS requires explicit credentials. A user override never inherits the saved password. Session and update caches are stored under `.synocli-state/<config-name>/` beside the config.
Use `--credentials-file` for DSM and `--archive-password-stdin` for encrypted archives. On `fs compress` and `fs extract`, `--password` is the deprecated archive alias.

## Common Workflows

Download Station:

```bash
./bin/synocli ds list
./bin/synocli ds add "https://example.com/file.iso"
./bin/synocli ds wait "$TASK_ID" --max-wait 5m
```

File Station:

```bash
./bin/synocli fs shares
./bin/synocli fs ls /Data
./bin/synocli fs copy /Data/a.txt --to /Data/archive --async
./bin/synocli fs copy status "$TASK_ID"
./bin/synocli info storage --watch
```

Choose a share from `fs shares`. File Station uses absolute paths. Download Station takes a share-relative destination such as `--to Data/inbox`. Check the returned `task_ids` before taking further action. A finished task does not verify the downloaded bytes. To compare a trusted digest, use `synocli ds wait "$TASK_ID" --verify-path /Data/inbox/file.iso --sha256 "$EXPECTED_SHA256"`. This streams one file under the task destination through File Station. A mismatch returns `checksum_mismatch` and exit 4. No files are modified by verification.

Use the returned `task_id` with `fs copy`, `fs move` or `fs delete` followed by `status` or `stop`. Some DSM versions consume completed status on the first read. `--timeout` bounds transfer inactivity. `--max-wait` bounds task polling.

## Command Discovery

Use CLI help for full command reference:

```bash
./bin/synocli --help
./bin/synocli ds --help
./bin/synocli fs --help
./bin/synocli fs list --help
```

## Versioning and Releases

- Versioning follows SemVer using annotated git tags: `vX.Y.Z`.
- See `CHANGELOG.md` for release history and agent-facing change summaries.
- Release checks use Ruby with YAML and Date. Tagging requires a clean branch synced with its upstream.

```bash
# After updating CHANGELOG.md, testing and committing on main
make release-check VERSION=v0.6.0
git push origin main
make release VERSION=v0.6.0
git push origin v0.6.0
```

- Build release archives locally (linux/macos/windows for amd64/arm64) with checksums:

```bash
make build-release VERSION=v0.6.0
```

- Pushing a `vX.Y.Z` tag creates a GitHub Release and uploads all platform archives plus `SHA256SUMS`.

## Self-Update

Check and install the latest stable release from GitHub:

```bash
synocli cli-update
```

Normal command runs perform a periodic background update check (every ~24h) and suggest `synocli cli-update` when a newer version exists.
To skip that check for one invocation, use:

```bash
synocli --no-update-check <command> ...
```

## Output Modes

Human mode (default):

- Tables and key-value summaries.
- TTY watch commands (`ds list --watch`, `fs tasks --watch`) refresh in place.

JSON mode (`--json`):

- Non-watch commands return one envelope with `ok`, `command`, `data`, `error`, `meta`.
- Watch commands stream JSONL snapshots (one envelope per tick, including a final error when applicable).

Exit codes are 1 for general or validation errors, 2 for rejected credentials, 3 for missing DS tasks, 4 for failed tasks and 5 for timeouts. Check `error.details` for task IDs and partial progress before retrying. Inspect each `data.files[].code` on mixed `fs get` results.

## Testing

```bash
make test
make lint
make build
python3 -m pip install -r tests_e2e/requirements.txt
python3 -m unittest discover tests_offline
python3 -m pytest --collect-only tests_e2e
```

[Live pytest instructions](tests_e2e/README.md) cover read-only checks, isolated writes and optional external and global-setting tests. CI runs only offline tests.
