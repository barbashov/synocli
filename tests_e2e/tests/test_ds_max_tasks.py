from __future__ import annotations

import pytest
from lib.cli import SynoCLI, envelope_data

pytestmark = pytest.mark.ds


def test_max_tasks_get(cli: SynoCLI) -> None:
    data = envelope_data(cli.run("ds", "max-tasks", "get"))
    assert isinstance(data.get("max_tasks"), int) and data["max_tasks"] > 0
    assert (
        isinstance(data.get("max_tasks_limit"), int)
        and data["max_tasks_limit"] >= data["max_tasks"]
    )


@pytest.mark.global_settings
@pytest.mark.parametrize("settings", ["max-tasks"], indirect=True)
def test_max_tasks_set_then_restore(settings):
    result, expected, actual = settings
    assert all(result[key] == expected[key] for key in expected)
    assert actual == expected


def test_max_tasks_set_above_limit_rejected(cli: SynoCLI) -> None:
    # Above-limit validation happens *inside* withSession (after fetching
    # cfg.MaxTasksLimit), so it goes through outputError and emits an envelope.
    data = envelope_data(cli.run("ds", "max-tasks", "get"))
    limit = data["max_tasks_limit"]
    bad = limit + 1
    result = cli.run_expect_failure(
        "ds", "max-tasks", "set", str(bad), exit_code=1, code="validation_error"
    )
    env = result.envelope_or_raise()
    assert env.get("ok") is False


def test_max_tasks_set_zero_rejected(cli: SynoCLI) -> None:
    # Early validation (before withSession) still emits the JSON envelope.
    result = cli.run_expect_failure(
        "ds", "max-tasks", "set", "0", exit_code=1, code="validation_error"
    )
    env = result.envelope_or_raise()
    assert ">= 1" in env["error"]["message"], f"unexpected error: {env['error']!r}"


def test_max_tasks_set_non_integer_rejected(cli: SynoCLI) -> None:
    result = cli.run_expect_failure(
        "ds", "max-tasks", "set", "abc", exit_code=1, code="validation_error"
    )
    env = result.envelope_or_raise()
    assert "integer" in env["error"]["message"].lower(), (
        f"unexpected error: {env['error']!r}"
    )
