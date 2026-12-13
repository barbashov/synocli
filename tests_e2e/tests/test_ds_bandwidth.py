from __future__ import annotations

import pytest
from lib.cli import SynoCLI, envelope_data

pytestmark = pytest.mark.ds


def test_bandwidth_get(cli: SynoCLI) -> None:
    data = envelope_data(cli.run("ds", "bandwidth", "get"))
    assert "bt_max_download" in data and isinstance(data["bt_max_download"], int)
    assert "bt_max_upload" in data and isinstance(data["bt_max_upload"], int)


@pytest.mark.global_settings
@pytest.mark.parametrize("settings", ["bandwidth"], indirect=True)
def test_bandwidth_set_then_restore(settings):
    result, expected, actual = settings
    assert all(result[key] == expected[key] for key in expected)
    assert actual == expected


def test_bandwidth_set_rejects_no_flag(cli: SynoCLI) -> None:
    # Early validation (before withSession) still emits the JSON envelope.
    result = cli.run_expect_failure(
        "ds", "bandwidth", "set", exit_code=1, code="validation_error"
    )
    env = result.envelope_or_raise()
    message = env["error"]["message"]
    assert "bt-max-download" in message or "bt-max-upload" in message, (
        f"unexpected error for missing-flag case: {env['error']!r}"
    )


def test_bandwidth_set_rejects_negative(cli: SynoCLI) -> None:
    result = cli.run_expect_failure(
        "ds",
        "bandwidth",
        "set",
        "--bt-max-download",
        "-1",
        exit_code=1,
        code="validation_error",
    )
    env = result.envelope_or_raise()
    assert ">= 0" in env["error"]["message"], (
        f"unexpected error for negative-value case: {env['error']!r}"
    )
