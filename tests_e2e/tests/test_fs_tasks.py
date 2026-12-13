from __future__ import annotations

import pytest
from lib.cli import SynoCLI, envelope_data

pytestmark = pytest.mark.fs


def test_fs_tasks_list_envelope(cli: SynoCLI) -> None:
    data = envelope_data(cli.run("fs", "tasks"))
    # DSM's background-task list returns a `tasks` array (possibly empty).
    assert "tasks" in data and isinstance(data["tasks"], list)


@pytest.mark.sandbox
def test_fs_tasks_clear(cli, fs_sandbox, local_fs_fixture):
    from lib.fs_helpers import start_async
    from lib.waits import wait_for

    cli.run("fs", "upload", str(local_fs_fixture["a_txt"]), fs_sandbox)
    tid = start_async(
        cli, "fs", "copy", fs_sandbox + "/a.txt", "--to", fs_sandbox + "/copy"
    )
    wait_for(
        lambda: envelope_data(cli.run("fs", "copy", "status", tid)).get("finished")
    )

    def listed():
        return any(
            t["taskid"] == tid for t in envelope_data(cli.run("fs", "tasks"))["tasks"]
        )

    if not listed():
        pytest.skip("DSM does not retain this task in background history")
    assert envelope_data(cli.run("fs", "tasks-clear", tid))["cleared"]
    assert not listed()
