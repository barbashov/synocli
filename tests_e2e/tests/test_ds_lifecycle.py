import hashlib
import secrets

import pytest
from lib.cli import envelope_data, watch_snapshot
from lib.waits import wait_for

pytestmark = pytest.mark.ds


def test_ds_list_envelope(cli):
    assert isinstance(envelope_data(cli.run("ds", "list"))["tasks"], list)


def test_get_nonexistent_returns_exit_3(cli):
    response = cli.run_expect_failure(
        "ds", "get", "dbid_99999999_nonexistent", exit_code=3, code="synology_error"
    )
    assert response.synology_code() in {404, 501}


@pytest.mark.sandbox
def test_magnet(ds_task_tracker):
    tid = ds_task_tracker.add(
        "magnet:?xt=urn:btih:" + secrets.token_hex(20) + "&dn=synocli"
    )
    ds_task_tracker.verify(tid)


@pytest.mark.sandbox
def test_torrent_lifecycle(cli, ds_task_tracker, torrent_fixture):
    tid = ds_task_tracker.add(torrent_fixture)
    snapshot = watch_snapshot(cli, "ds", "list", "--id", tid)
    assert [task["task_id"] for task in snapshot["tasks"]] == [tid]

    def status():
        return ds_task_tracker.verify(tid)["normalized_status"]

    if status() != "paused":
        cli.run("ds", "pause", tid)
    wait_for(lambda: status() == "paused", description="pause")
    cli.run_expect_failure(
        "ds",
        "wait",
        tid,
        "--max-wait",
        "1s",
        "--interval",
        "5s",
        exit_code=5,
        code="timeout",
    )
    assert status() == "paused"
    cli.run("ds", "resume", tid)
    wait_for(
        lambda: status() in {"waiting", "downloading", "finishing"},
        description="resume",
    )


@pytest.mark.external
@pytest.mark.sandbox
def test_https_payload(cli, ds_task_tracker, fs_sandbox, tmp_path):
    url = "https://raw.githubusercontent.com/barbashov/synocli/bd8250a6509ce8ac5280f2bc7ad7015824b5eea9/README.md"
    tid = ds_task_tracker.add(url)
    cli.run("ds", "wait", tid, "--max-wait", "75s", "--interval", "2s")
    assert ds_task_tracker.verify(tid)["normalized_status"] == "finished"
    target = tmp_path / "payload"

    def completed_file():
        files = envelope_data(cli.run("fs", "list", fs_sandbox))["files"]
        if not files:
            return None
        assert len(files) == 1
        entry = files[0]
        assert entry["path"] == fs_sandbox + "/" + entry["name"]
        assert "/" not in entry["name"] and entry["name"] not in (".", "..")
        return entry["path"]

    path = wait_for(completed_file, timeout=30, description="DS output file")
    cli.run("fs", "download", path, "--output", str(target))
    payload = target.read_bytes()
    expected = "85bd555159de5dd5d7fe0cdfa4fa7d1d832724d681b19b1205c2d3e1eabafcfd"
    verified = cli.run(
        "ds",
        "wait",
        tid,
        "--verify-path",
        path,
        "--sha256",
        expected,
        "--max-wait",
        "40s",
        check=False,
    )
    if len(payload) != 3652 or hashlib.sha256(payload).hexdigest() != expected:
        assert verified.exit_code == 4
        error = verified.envelope["error"]
        assert error["code"] == "checksum_mismatch"
        assert error["details"]["actual_sha256"] == hashlib.sha256(payload).hexdigest()
        pytest.fail(
            f"unexpected DS payload, bytes={len(payload)}, HTML={b'<html' in payload.lower()}, "
            f"DSM={b'synology' in payload.lower()}, sha256={hashlib.sha256(payload).hexdigest()}"
        )
    assert envelope_data(verified)["sha256"] == expected
