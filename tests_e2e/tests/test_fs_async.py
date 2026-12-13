from __future__ import annotations

import pytest
from lib.cli import SynoCLI, envelope_data
from lib.fs_helpers import assert_stop_or_finished, start_async

pytestmark = [pytest.mark.fs, pytest.mark.sandbox]


def test_search_async(cli: SynoCLI, fs_sandbox: str, local_fs_fixture: dict) -> None:
    cli.run("fs", "upload", str(local_fs_fixture["a_txt"]), fs_sandbox)
    tid = start_async(cli, "fs", "search", fs_sandbox, "--pattern", "a.txt")
    # search uses 'results' instead of 'status' and has its own 'stop' subcommand.
    try:
        results = envelope_data(cli.run("fs", "search", "results", tid))
        assert "files" in results
        assert_stop_or_finished(cli, "search", tid)
    finally:
        cli.run("fs", "search", "clear", tid)


def test_dir_size_async(cli: SynoCLI, fs_sandbox: str, local_fs_fixture: dict) -> None:
    cli.run("fs", "upload", str(local_fs_fixture["a_txt"]), fs_sandbox)
    tid = start_async(cli, "fs", "dir-size", fs_sandbox)
    assert_stop_or_finished(cli, "dir-size", tid)


def test_md5_async(cli: SynoCLI, fs_sandbox: str, local_fs_fixture: dict) -> None:
    cli.run("fs", "upload", str(local_fs_fixture["a_txt"]), fs_sandbox)
    remote = f"{fs_sandbox}/a.txt"
    tid = start_async(cli, "fs", "md5", remote)
    assert_stop_or_finished(cli, "md5", tid)


@pytest.mark.parametrize("verb", ["copy", "move", "delete"])
def test_async_transfer(cli, fs_sandbox, local_fs_fixture, verb):
    from lib.waits import wait_for

    cli.run("fs", "upload", str(local_fs_fixture["a_txt"]), fs_sandbox)
    source = fs_sandbox + "/a.txt"
    args = [] if verb == "delete" else ["--to", fs_sandbox + "/dest"]
    tid = start_async(cli, "fs", verb, source, *args)
    wait_for(lambda: envelope_data(cli.run("fs", verb, "status", tid)).get("finished"))
    if verb != "delete":
        cli.run("fs", "get", fs_sandbox + "/dest/a.txt")
    if verb != "copy":
        assert cli.run_expect_failure("fs", "get", source).synology_code() == 408
