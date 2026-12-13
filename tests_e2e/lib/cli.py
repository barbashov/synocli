from __future__ import annotations

import json
import os
import subprocess
from dataclasses import dataclass
from pathlib import Path

from .waits import remaining


class CLIError(AssertionError):
    def __init__(self, result):
        self.result = result
        error = (result.envelope or {}).get("error") or {}
        super().__init__(
            f"{result.args[0]} exited {result.exit_code}, "
            f"code={error.get('code')} DSM={result.synology_code()}"
        )


@dataclass(repr=False)
class CLIResult:
    args: tuple[str, ...]
    exit_code: int
    stdout: str
    stderr: str
    envelope: dict | None = None

    def envelope_or_raise(self) -> dict:
        if not isinstance(self.envelope, dict):
            raise TypeError("missing JSON envelope")
        return self.envelope

    def synology_code(self) -> int | None:
        return (((self.envelope or {}).get("error") or {}).get("details") or {}).get(
            "synology_code"
        )


def validate(env, args, success=True):
    assert isinstance(env, dict) and env.get("ok") is success
    command = list(args[:2])
    if len(command) > 1:
        command[1] = {"cp": "copy", "mv": "move", "rm": "delete", "ls": "list"}.get(
            command[1], command[1]
        )
    if len(args) > 2 and (
        command[1] in ("files", "bandwidth", "max-tasks", "disks")
        or args[2] in ("status", "stop", "results", "clear")
    ):
        command.append(args[2])
    assert env.get("command") == " ".join(command)
    meta = env["meta"]
    assert (
        meta["timestamp"]
        and isinstance(meta["duration_ms"], int)
        and meta["duration_ms"] >= 0
    )
    if success:
        assert meta["endpoint"] and isinstance(meta["api_version"], dict)
        assert not env.get("error") and isinstance(env["data"], dict)
    else:
        assert env["error"]["code"] and env["error"]["message"]
    return env


@dataclass(repr=False)
class SynoCLI:
    bin_path: Path
    endpoint: str
    credentials_file: Path
    insecure_tls: bool
    home: Path

    @property
    def env(self):
        return dict(os.environ, HOME=str(self.home), USERPROFILE=str(self.home))

    def build_cmd(self, *args):
        return [
            str(self.bin_path),
            "--no-update-check",
            "--endpoint",
            self.endpoint,
            "--credentials-file",
            str(self.credentials_file),
            *(["--insecure-tls"] if self.insecure_tls else []),
            *args,
        ]

    def run(self, *args, json_output=True, check=True, timeout=120, stdin=None):
        cmd = self.build_cmd(*(["--json"] if json_output else []), *args)
        proc = subprocess.run(
            cmd,
            input=stdin,
            env=self.env,
            capture_output=True,
            check=False,
            text=True,
            timeout=remaining(timeout),
        )
        result = CLIResult(args, proc.returncode, proc.stdout, proc.stderr)
        if json_output:
            try:
                result.envelope = json.loads(proc.stdout)
            except ValueError:
                raise CLIError(result) from None
            validate(result.envelope, args, proc.returncode == 0)
            if proc.stderr.strip():
                raise AssertionError("unexpected stderr in JSON mode")
        if check and proc.returncode:
            raise CLIError(result)
        return result

    def run_expect_failure(self, *args, exit_code=None, code=None, **kwargs):
        result = self.run(*args, check=False, **kwargs)
        assert result.exit_code and (exit_code is None or result.exit_code == exit_code)
        if code:
            assert result.envelope["error"]["code"] == code
        return result


def assert_envelope_ok(result):
    if result.exit_code:
        raise CLIError(result)
    return validate(result.envelope_or_raise(), result.args)


def envelope_data(result):
    return assert_envelope_ok(result)["data"]


def watch_snapshot(cli, *args, timeout=20):
    import selectors
    import time

    deadline = time.monotonic() + timeout
    with subprocess.Popen(
        cli.build_cmd("--json", *args, "--watch"),
        env=cli.env,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    ) as proc:
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(proc.stdout, selectors.EVENT_READ)
                data = bytearray()
                while b"\n" not in data:
                    left = deadline - time.monotonic()
                    if left <= 0 or not selector.select(left):
                        raise TimeoutError("watch produced no complete line")
                    block = os.read(proc.stdout.fileno(), 65536)
                    if not block or len(data) > 16 * 1024 * 1024:
                        raise AssertionError("incomplete or oversized JSONL")
                    data.extend(block)
                env = validate(json.loads(data.split(b"\n", 1)[0]), args)
                assert env["data"]["event"] == "snapshot"
                return env["data"]
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
