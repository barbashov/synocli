from __future__ import annotations

from .cli import SynoCLI, envelope_data

# Synology codes returned when a stop arrives after the task already terminated.
RACE_OK_CODES = {401, 599}


def start_async(cli: SynoCLI, *args: str) -> str:
    """Run `synocli ... --async`, assert envelope ok, return task_id."""
    data = envelope_data(cli.run(*args, "--async"))
    tid = data.get("task_id") or data.get("taskid")
    assert tid, f"expected task_id in async response, got {data!r}"
    return tid


def assert_stop_or_finished(cli: SynoCLI, parent_cmd: str, task_id: str) -> None:
    method = "results" if parent_cmd == "search" else "status"
    before = envelope_data(cli.run("fs", parent_cmd, method, task_id))
    stop = cli.run("fs", parent_cmd, "stop", task_id, check=False)
    if stop.exit_code:
        assert stop.synology_code() in RACE_OK_CODES, (
            f"stop failed, DSM={stop.synology_code()}"
        )
        if before.get("finished") is not True:
            status = envelope_data(cli.run("fs", parent_cmd, method, task_id))
            assert status.get("finished") is True
