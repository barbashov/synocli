# Live DSM tests

Run only with permission for the chosen NAS, account and options. Default checks read metadata, test input validation and log in with valid credentials. No test intentionally tries an invalid password on DSM. CI uses `tests_offline` with loopback servers.

```bash
make test-e2e ENDPOINT="$ENDPOINT" CREDS="$CREDS"
make test-e2e ENDPOINT="$ENDPOINT" CREDS="$CREDS" SANDBOX=1 BASE=/Data
```

Use a real File Station path returned by `fs shares`. Use `INSECURE_TLS=1` only when necessary. Only `1` enables a Make toggle. Run selected cases with `PYTEST_ARGS="-k test_tree"`. Use `E2E_IMAGE` to select a Docker tag and `E2E_CACHE` to select a persistent journal directory.

For native runs use Python 3.10+ on Linux or macOS with the dependencies in `pyproject.toml`.

```bash
make build
python3 -m pip install pytest pytest-timeout pytest-subtests
python3 -m pytest tests_e2e --collect-only
python3 -m pytest tests_e2e --bin ./bin/synocli --endpoint "$ENDPOINT" --credentials-file "$CREDS"
```

| Make | pytest | Scope |
| --- | --- | --- |
| `INSECURE_TLS=1` | `--insecure-tls` | Disable certificate verification |
| `SANDBOX=1 BASE=/Data` | `--sandbox --base /Data` | Write inside a new random child of an existing directory and create isolated DS tasks |
| `DS_DESTINATION=Data` | `--ds-destination Data` | Optional check that the DS base matches the FS base. Each DS task uses a unique child with `--to` |
| `EXTERNAL=1` | `--external` | Requires sandbox. Have DS fetch a pinned GitHub README, then check length and SHA-256 through FS |
| `GLOBAL_SETTINGS=1` | `--global-settings` | Temporarily change bandwidth and concurrent task limits on an empty queue, read back and restore |
| `PYTEST_ARGS="--allow-skip-on-unreachable"` | `--allow-skip-on-unreachable` | Skip only connection failures or timeouts at startup |

## Safety and recovery

Use a dedicated test account and a private base directory. The harness isolates HOME, disables update checks and never replays failed commands for debug output. Synthetic private torrent metadata and random magnet hashes avoid public fixture downloads. DS may still contact peers or trackers.

Mutating fixtures lock per endpoint in `tests_e2e/.cache`. Share this journal directory between local runs. Other machines and endpoint aliases cannot be locked automatically. Avoid concurrent settings edits. A settings journal is created before changes. A different current value blocks restoration and fails teardown. Check the original and target values against current settings before resolving any retained journal.

The harness registers returned IDs immediately. Cleanup verifies identity, destination and creation time, then confirms disappearance. An ambiguous create, stale ID or failed delete leaves the journal and sandbox for inspection. After interruption verify NAS, user, timestamp, directory and ownership marker manually. Never reuse IDs from a previous run or clear global queues. Remove only verified test artifacts. Keep journal files private.

## Coverage

- `test_auth` and `test_info` cover identity, discovery, human output, utilization, disk health and SMART.
- `test_ds_lifecycle` covers list, get, JSONL watch, torrent pause/wait/resume, magnet and optional external download integrity. A mismatch fails even when DS reports finished. Check NAS DNS, proxy and redirects independently if the saved file is an HTML login page.
- `test_ds_files`, `test_ds_bandwidth` and `test_ds_max_tasks` cover BT selection, priority, validation and optional settings round trips.
- `test_fs_lifecycle`, `test_fs_async` and `test_fs_archive` cover bytes, MD5, path changes, recursive upload, task polling, stop races and archive contents.
- `test_fs_tasks` only clears an ID created by that test when DSM exposes it in background history. Otherwise it skips the clear operation.
