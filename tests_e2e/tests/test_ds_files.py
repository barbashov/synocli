from __future__ import annotations

import pytest
from lib.cli import SynoCLI, envelope_data
from lib.waits import wait_for

pytestmark = pytest.mark.ds


def _list_files(cli: SynoCLI, task_id: str) -> list[dict]:
    return envelope_data(cli.run("ds", "files", "list", task_id)).get("files", [])


def _try_list_files(cli: SynoCLI, task_id: str) -> list[dict] | None:
    res = cli.run("ds", "files", "list", task_id, check=False)
    if res.synology_code() == 1913:
        return None
    assert res.exit_code == 0
    data = (res.envelope or {}).get("data") or {}
    return data.get("files") or None


@pytest.mark.sandbox
def test_ds_files_select_and_priority(
    cli: SynoCLI,
    torrent_fixture,
    ds_task_tracker,
) -> None:
    """List a multi-file BT task's files, skip one, set priority, validate errors."""
    tid = ds_task_tracker.add(torrent_fixture)

    # Torrent metadata may take a moment to parse into the per-file list; until
    # then `ds files list` fails with synology code 1913.
    files = wait_for(
        lambda: _try_list_files(cli, tid),
        timeout=90.0,
        interval=3.0,
        description="BT file list to populate",
    )

    assert len(files) >= 2, f"expected a multi-file torrent, got {files!r}"
    for f in files:
        for key in ("index", "name", "size", "wanted", "priority"):
            assert key in f, f"file entry missing {key!r}: {f!r}"
    assert all(f["wanted"] for f in files), (
        f"new task should have all files wanted: {files!r}"
    )

    # Skip the smallest file (cheap to flip; never the main payload).
    target = min(files, key=lambda f: f["size"])
    idx = target["index"]
    ds_task_tracker.verify(tid)
    set_data = envelope_data(cli.run("ds", "files", "set", tid, "--skip", str(idx)))
    assert idx in set_data.get("skipped", []), f"skip not reflected: {set_data!r}"

    after = {f["index"]: f for f in _list_files(cli, tid)}
    assert after[idx]["wanted"] is False, (
        f"index {idx} should be unwanted: {after[idx]!r}"
    )
    for other_idx, f in after.items():
        if other_idx != idx:
            assert f["wanted"] is True, f"index {other_idx} should be unchanged: {f!r}"

    # Re-include everything.
    ds_task_tracker.verify(tid)
    envelope_data(cli.run("ds", "files", "set", tid, "--all"))
    assert all(f["wanted"] for f in _list_files(cli, tid)), (
        "all files should be wanted after --all"
    )

    # Priority round-trip.
    ds_task_tracker.verify(tid)
    envelope_data(cli.run("ds", "files", "priority", tid, "high", "--index", str(idx)))
    after_prio = {f["index"]: f for f in _list_files(cli, tid)}
    assert after_prio[idx]["priority"] == "high", (
        f"priority not set to high: {after_prio[idx]!r}"
    )

    # Out-of-range index is validated client-side -> exit 1, validation_error.
    cli.run_expect_failure(
        "ds",
        "files",
        "set",
        tid,
        "--skip",
        "99999",
        exit_code=1,
        code="validation_error",
    )

    # Conflicting selection flags are rejected before any network call.
    cli.run_expect_failure("ds", "files", "set", tid, "--all", "--none", exit_code=1)

    # Cleanup (tracker also sweeps on teardown as a safety net).
    ds_task_tracker.delete(tid)


def test_ds_files_list_nonexistent_exit_3(cli: SynoCLI) -> None:
    """`ds files list` against an unknown task id exits 3 (task-not-found)."""
    result = cli.run_expect_failure(
        "ds", "files", "list", "dbid_99999999_nonexistent", code="synology_error"
    )
    assert result.exit_code == 3, f"unexpected exit code: {result.exit_code}"
    assert result.synology_code() in {404, 501}, (
        f"expected task-not-found synology code, got {result.synology_code()!r}"
    )
