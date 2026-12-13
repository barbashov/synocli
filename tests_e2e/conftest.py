from __future__ import annotations

import fcntl
import hashlib
import json
import os
import secrets
import subprocess
import sys
import time
import uuid
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from lib.cli import CLIError, SynoCLI, envelope_data
from lib.waits import wait_for


def pytest_addoption(parser):
    group = parser.getgroup("synocli-e2e")
    for option in ("endpoint", "credentials-file", "base", "ds-destination"):
        group.addoption("--" + option)
    group.addoption("--bin", default=str(ROOT.parent / "bin/synocli"))
    for option in (
        "sandbox",
        "global-settings",
        "external",
        "allow-skip-on-unreachable",
        "insecure-tls",
    ):
        group.addoption("--" + option, action="store_true")


def pytest_collection_modifyitems(config, items):
    for item in items:
        for option in ("sandbox", "global_settings", "external"):
            if item.get_closest_marker(option) and not config.getoption(option):
                item.add_marker(
                    pytest.mark.skip(reason="requires --" + option.replace("_", "-"))
                )


def sandbox_base(config):
    base = config.getoption("base")
    dest = config.getoption("ds_destination")
    if (
        not base
        or not base.startswith("/")
        or any(p in ("", ".", "..") for p in base[1:].split("/"))
    ):
        raise pytest.UsageError("--sandbox requires --base /existing/share/path")
    if dest is not None and dest.strip("/") != base[1:]:
        raise pytest.UsageError("--ds-destination must match --base")
    return base


@pytest.fixture(scope="session")
def cli(pytestconfig, tmp_path_factory):
    opt = pytestconfig.getoption
    if not opt("endpoint") or not opt("credentials_file"):
        raise pytest.UsageError("--endpoint and --credentials-file are required")
    if opt("sandbox"):
        sandbox_base(pytestconfig)
    if opt("external") and not opt("sandbox"):
        raise pytest.UsageError("--external requires --sandbox")
    return SynoCLI(
        Path(opt("bin")).resolve(),
        opt("endpoint"),
        Path(opt("credentials_file")).expanduser().resolve(),
        opt("insecure_tls"),
        tmp_path_factory.mktemp("home"),
    )


@pytest.fixture(scope="session", autouse=True)
def _nas_reachable(cli, pytestconfig):
    try:
        cli.run("auth", "ping", timeout=30)
    except (CLIError, subprocess.TimeoutExpired) as exc:
        unreachable = isinstance(exc, subprocess.TimeoutExpired) or (
            (exc.result.envelope or {}).get("error", {}).get("code")
            in ("timeout", "connection_error")
        )
        if unreachable and pytestconfig.getoption("allow_skip_on_unreachable"):
            pytest.skip("DSM unreachable")
        pytest.exit("auth ping failed", returncode=2)


def save(path, data):
    tmp = path.with_suffix(".tmp")
    with tmp.open("w") as out:
        os.fchmod(out.fileno(), 0o600)
        json.dump(data, out)
        out.flush()
        os.fsync(out.fileno())
    tmp.replace(path)


@pytest.fixture(scope="session")
def journal(cli):
    cache = ROOT / ".cache"
    cache.mkdir(mode=0o700, exist_ok=True)
    name = hashlib.sha256(cli.endpoint.rstrip("/").lower().encode()).hexdigest()[:20]
    with (cache / (name + ".lock")).open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield cache / name


def absent(cli, path):
    return cli.run("fs", "get", path, check=False).synology_code() == 408


@pytest.fixture(scope="session")
def sandbox_root(cli, pytestconfig, journal):
    if not pytestconfig.getoption("sandbox"):
        pytest.skip("requires --sandbox")
    base = sandbox_base(pytestconfig)
    cli.run("fs", "list", base, "--limit", "1")
    name = "synocli-e2e-" + uuid.uuid4().hex
    root = base + "/" + name
    if not absent(cli, root):
        pytest.fail("cannot confirm sandbox path is unused")
    log = journal.with_name(journal.name + "-" + name + ".json")
    save(log, {"root": root})
    cli.run("fs", "mkdir", base, name)
    marker = cli.home / "owner.txt"
    marker.write_bytes(secrets.token_bytes(32))
    cli.run("fs", "upload", str(marker), root)
    try:
        yield root
    finally:
        # Never sweep a directory with unconfirmed DS work.
        if list(journal.parent.glob(name + "-*.json")):
            pytest.fail(f"unresolved DS work, preserving {root} and journal")
        copy = cli.home / "check-owner"
        cli.run("fs", "download", root + "/owner.txt", "--output", str(copy))
        if copy.read_bytes() != marker.read_bytes():
            pytest.fail("ownership marker mismatch, preserving sandbox")
        cli.run("fs", "delete", root, "--recursive")
        if not absent(cli, root):
            pytest.fail("sandbox removal unconfirmed, preserving journal")
        log.unlink()


@pytest.fixture
def fs_sandbox(cli, sandbox_root):
    name = uuid.uuid4().hex
    cli.run("fs", "mkdir", sandbox_root, name)
    return sandbox_root + "/" + name


@pytest.fixture(scope="session")
def local_fs_fixture(tmp_path_factory: pytest.TempPathFactory) -> dict:
    root = tmp_path_factory.mktemp("synocli-fs-fixture")
    a = root / "a.txt"
    a.write_text("hello synocli\n", encoding="utf-8")
    nested = root / "tree" / "sub"
    nested.mkdir(parents=True)
    (nested / "file.txt").write_text("nested file\n", encoding="utf-8")
    return {"root": root, "a_txt": a, "nested_file": nested / "file.txt"}


class DSTaskTracker:
    def __init__(self, cli, folder, log):
        self.cli = cli
        self.dest = folder[1:]
        self.log = log
        self.user = envelope_data(cli.run("auth", "whoami"))["user"]
        self.tasks = {}
        self.started = int(time.time())

    def persist(self):
        save(
            self.log,
            {
                "destination": self.dest,
                "user": self.user,
                "ids": self.tasks,
                "started": self.started,
                "endpoint_hash": hashlib.sha256(self.cli.endpoint.encode()).hexdigest(),
            },
        )

    def add(self, source):
        existing = {
            t["task_id"] for t in envelope_data(self.cli.run("ds", "list"))["tasks"]
        }
        self.persist()
        data = envelope_data(self.cli.run("ds", "add", source, "--to", self.dest))
        ids = data["task_ids"]
        if not ids or existing.intersection(ids):
            pytest.fail("no fresh DS IDs, preserving sandbox for inspection")
        self.tasks.update(dict.fromkeys(ids))
        self.persist()
        for tid in ids:
            self.verify(tid)
        assert data["destination"] == self.dest and len(ids) == 1
        return ids[0]

    def verify(self, tid):
        task = envelope_data(self.cli.run("ds", "get", tid))
        if (
            task["task_id"] != tid
            or task["destination"].strip("/") != self.dest
            or task["username"] != self.user
            or not (self.started - 300 <= task["created_time"] <= time.time() + 300)
            or self.tasks[tid] not in (None, task["created_time"])
        ):
            pytest.fail("DS ownership mismatch, refusing mutation")
        self.tasks[tid] = task["created_time"]
        self.persist()
        return task

    def delete(self, tid):
        self.verify(tid)
        self.cli.run("ds", "delete", tid)

        def gone():
            result = self.cli.run("ds", "get", tid, check=False)
            if result.exit_code == 0:
                return False
            if result.exit_code != 3 or result.synology_code() not in {404, 501}:
                raise CLIError(result)
            return True

        wait_for(gone, timeout=30, description="task disappearance")
        del self.tasks[tid]
        self.persist()
        if not self.tasks:
            self.log.unlink()


@pytest.fixture
def ds_task_tracker(cli, fs_sandbox, journal):
    name, child = fs_sandbox.split("/")[-2:]
    tracker = DSTaskTracker(cli, fs_sandbox, journal.parent / f"{name}-{child}.json")
    try:
        yield tracker
    finally:
        errors = []
        for tid in list(tracker.tasks):
            try:
                tracker.delete(tid)
            except (
                AssertionError,
                OSError,
                subprocess.SubprocessError,
                pytest.fail.Exception,
            ) as exc:
                errors.append(type(exc).__name__)
        if errors:
            pytest.fail(
                f"DS cleanup incomplete, retained {tracker.log.name} ({errors})"
            )


@pytest.fixture
def torrent_fixture(tmp_path):
    from lib.torrent import make_torrent

    return make_torrent(tmp_path)


@pytest.fixture
def settings(cli, pytestconfig, journal, request):
    if not pytestconfig.getoption("global_settings"):
        pytest.skip("requires --global-settings")
    log = journal.with_suffix(".settings.json")
    if log.exists():
        pytest.fail("unresolved settings journal, inspect before retrying")
    if envelope_data(cli.run("ds", "list"))["tasks"]:
        pytest.skip("requires an empty DS queue")
    name = request.param

    def get():
        return envelope_data(cli.run("ds", name, "get"))

    def apply(values):
        if name == "max-tasks":
            args = [str(values["max_tasks"])]
        else:
            args = [
                "--bt-max-download",
                str(values["bt_max_download"]),
                "--bt-max-upload",
                str(values["bt_max_upload"]),
            ]
        return envelope_data(cli.run("ds", name, "set", *args))

    original = get()
    if name == "max-tasks":
        if original["max_tasks_limit"] <= 1:
            pytest.skip("no alternate max_tasks")
        target = {"max_tasks": 1 if original["max_tasks"] != 1 else 2}
    else:
        target = {
            "bt_max_download": original["bt_max_download"] + 256,
            "bt_max_upload": original["bt_max_upload"] + 128,
        }
    old = {key: original[key] for key in target}

    def values():
        current = get()
        return {key: current[key] for key in target}

    save(log, {"name": name, "original": old, "target": target})
    try:
        if values() != old:
            pytest.fail("settings changed before apply")
        result = apply(target)
        yield result, target, values()
    finally:
        current = values()
        if current == target:
            apply(old)
        elif current != old:
            pytest.fail("concurrent change, preserved settings and journal")
        if values() != old:
            pytest.fail("settings restoration unconfirmed, preserving journal")
        log.unlink()
