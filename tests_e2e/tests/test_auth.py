from __future__ import annotations

from lib.cli import SynoCLI, envelope_data


def test_auth_ping(cli: SynoCLI) -> None:
    result = cli.run("auth", "ping")
    data = envelope_data(result)
    assert data.get("status") == "ok"


def test_auth_whoami(cli: SynoCLI) -> None:
    result = cli.run("auth", "whoami")
    data = envelope_data(result)
    assert data.get("authenticated") is True
    assert isinstance(data.get("user"), str) and data["user"]


def test_auth_api_info_filestation(cli: SynoCLI) -> None:
    result = cli.run("auth", "api-info", "--prefix", "SYNO.FileStation")
    data = envelope_data(result)
    apis = data.get("apis") or {}
    assert isinstance(apis, dict) and len(apis) > 0
    # Every key must start with the requested prefix.
    for name in apis:
        assert name.startswith("SYNO.FileStation"), name


def test_human_ping(cli):
    result = cli.run("auth", "ping", json_output=False)
    assert "ok" in result.stdout.lower() and not result.stdout.lstrip().startswith("{")
