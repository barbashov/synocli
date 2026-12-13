from __future__ import annotations

import hashlib

import pytest
from lib.cli import SynoCLI, envelope_data

pytestmark = [pytest.mark.fs, pytest.mark.sandbox]


def test_lifecycle(cli: SynoCLI, fs_sandbox, local_fs_fixture, tmp_path):
    base = fs_sandbox
    original = local_fs_fixture["a_txt"]
    assert isinstance(envelope_data(cli.run("fs", "shares"))["shares"], list)
    cli.run("fs", "upload", str(original), base)
    renamed = base + "/a-renamed.txt"
    cli.run("fs", "rename", base + "/a.txt", "a-renamed.txt")
    assert (
        envelope_data(cli.run("fs", "get", renamed))["files"][0]["name"]
        == "a-renamed.txt"
    )
    destination = tmp_path / "downloaded"
    data = envelope_data(
        cli.run("fs", "download", renamed, "--output", str(destination))
    )
    assert data["bytes"] == original.stat().st_size
    assert destination.read_bytes() == original.read_bytes()
    cli.run("fs", "cp", renamed, "--to", base + "/copy")
    copy = base + "/copy/a-renamed.txt"
    cli.run("fs", "get", renamed)
    cli.run("fs", "get", copy)
    cli.run("fs", "mv", copy, "--to", base + "/moved")
    assert cli.run_expect_failure("fs", "get", copy).synology_code() == 408
    moved = base + "/moved/a-renamed.txt"
    listing = envelope_data(cli.run("fs", "list", base + "/moved"))
    assert any(f["path"] == moved for f in listing["files"])
    digest = envelope_data(cli.run("fs", "md5", moved))["status"]["md5"]
    assert digest == hashlib.md5(original.read_bytes()).hexdigest()
    cli.run("fs", "delete", moved)
    assert cli.run_expect_failure("fs", "get", moved).synology_code() == 408


def test_empty_unicode_conflict(cli, fs_sandbox, tmp_path):
    source = tmp_path / "ёж + 100%.txt"
    source.write_bytes(b"")
    cli.run("fs", "upload", str(source), fs_sandbox)
    remote = fs_sandbox + "/" + source.name
    source.write_bytes(b"replacement")
    cli.run_expect_failure(
        "fs", "upload", str(source), fs_sandbox, code="synology_error"
    )
    cli.run("fs", "upload", str(source), fs_sandbox, "--skip-existing")
    target = tmp_path / "out"
    cli.run("fs", "download", remote, "--output", str(target))
    assert target.read_bytes() == b""
    cli.run("fs", "upload", str(source), fs_sandbox, "--overwrite")
    cli.run("fs", "download", remote, "--output", str(target))
    assert target.read_bytes() == source.read_bytes()


def test_tree(cli, fs_sandbox, local_fs_fixture, tmp_path):
    tree = local_fs_fixture["nested_file"].parents[1]
    result = envelope_data(cli.run("fs", "upload", str(tree), fs_sandbox))
    assert result["uploaded_files"] == 1
    repeat = envelope_data(
        cli.run("fs", "upload", str(tree), fs_sandbox, "--skip-existing")
    )
    assert repeat["skipped_files"] == 1
    target = tmp_path / "file"
    cli.run(
        "fs", "download", fs_sandbox + "/tree/sub/file.txt", "--output", str(target)
    )
    assert target.read_bytes() == local_fs_fixture["nested_file"].read_bytes()
    cli.run_expect_failure(
        "fs", "delete", fs_sandbox + "/tree", code="validation_error"
    )
    cli.run_expect_failure(
        "fs", "upload", str(tree), fs_sandbox + "/absent/child", "--parents=false"
    )
    assert (
        cli.run_expect_failure("fs", "get", fs_sandbox + "/absent").synology_code()
        == 408
    )
