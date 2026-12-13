"""Offline regression checks for synocli. Uses only synthetic data and a loopback DSM."""

import hashlib
import json
import os
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlparse

BINARY = Path(os.environ.get("SYNOCLI_BIN", "./bin/synocli")).resolve()


class DSM(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def send(self, data, kind="application/json", attachment=False):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        if attachment:
            self.send_header("Content-Disposition", 'attachment; filename="data.json"')
        self.end_headers()
        self.wfile.write(data if isinstance(data, bytes) else json.dumps(data).encode())

    def ok(self, data):
        self.send({"success": True, "data": data})

    def do_POST(self):
        # Consume the multipart request before sending a success without data.
        if self.headers.get("Transfer-Encoding") == "chunked":
            while True:
                n = int(self.rfile.readline().strip(), 16)
                self.rfile.read(n + 2)
                if n == 0:
                    break
        else:
            self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.send({"success": True})

    def do_GET(self):
        params = parse_qs(urlparse(self.path).query)
        method = params.get("method", [""])[0]
        self.server.calls.append(method)
        mode = self.server.mode
        if method == "query":
            return self.ok(
                {
                    "SYNO.DownloadStation2.Task": {
                        "path": "entry.cgi",
                        "minVersion": 1,
                        "maxVersion": 2,
                    }
                }
            )
        if method == "login":
            if mode == "broken":
                return self.send(b"invalid")
            if mode == "expired":
                return self.send({"success": False, "error": {"code": 400}})
            return self.ok({"sid": "synthetic-session-marker"})
        if method == "logout":
            return self.ok({})
        if mode == "expired":
            return self.send({"success": False, "error": {"code": 119}})
        if mode == "eof":
            self.close_connection = True
            return
        if mode == "verified" and method == "get":
            return self.ok(
                {
                    "tasks": [
                        {
                            "id": "dbid_1",
                            "status": 5,
                            "additional": {"detail": {"destination": "Data/test"}},
                        }
                    ]
                }
            )
        if mode == "transient":
            status = [11, 12, 13, 5][min(3, self.server.calls.count("get") - 1)]
            return self.ok({"tasks": [{"id": "dbid_1", "status": status}]})
        if (
            mode == "clear"
            and method == "clean"
            and self.server.calls.count(method) == 3
        ):
            return self.send({"success": False, "error": {"code": 119}})
        if mode == "clock":
            return self.ok({"tasks": [{"id": "dbid_1", "status": "paused"}]})
        if mode == "stream":
            if self.server.calls.count("list") == 1:
                return self.ok({"tasks": []})
            return self.send({"success": False, "error": {"code": 105}})
        if mode == "md5-failed" and method == "status":
            return self.ok(
                {"finished": True, "status": "failed", "error": {"code": 408}}
            )
        if method == "getinfo":
            return self.ok({"files": [{"path": "/dir", "isdir": "true"}]})
        if method == "delete" and mode == "batch":
            return self.ok({"failed_task": [{"id": '["a","b"]', "error": 405}]})
        if method == "list" and mode == "batch":
            return self.ok({"tasks": [{"id": x, "status": "finished"} for x in "abc"]})
        if method == "download":
            if mode == "missing":
                return self.send({"success": False, "error": {"code": 408}})
            if mode == "attachment":
                return self.send(b'{"item":10}', attachment=True)
            return self.send(b"small-test-body", "application/octet-stream", True)
        if method == "start":
            return self.ok({"taskid": "mock1"})
        if method == "status":
            return self.ok({"finished": True, "md5": "x-test-digest"})
        self.ok({})


class Contracts(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), DSM)
        self.server.mode = ""
        self.server.calls = []
        self.addCleanup(self.server.server_close)
        threading.Thread(
            target=lambda: self.server.serve_forever(0.01), daemon=True
        ).start()
        self.addCleanup(self.server.shutdown)
        self.base = f"http://127.0.0.1:{self.server.server_port}"
        self.config = self.home / "config"
        self.config.write_text(
            "endpoint=" + self.base + "\nuser=demo\npassword=dummy\n"
        )
        self.config.chmod(0o600)
        self.dest = self.home / "output"

    def cli(self, *args, machine=True):
        env = dict(os.environ, HOME=str(self.home), NO_PROXY="*", no_proxy="*")
        flags = ["--json"] if machine else []
        return subprocess.run(
            [BINARY, "--config", self.config, "--no-update-check", *flags, *args],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=5,
        )

    def test_upload_no_data(self):
        self.dest.write_bytes(b"synthetic")
        p = self.cli("fs", "upload", str(self.dest), "/dir")
        self.assertNotIn("panic:", p.stderr)
        self.assertIn("ok", json.loads(p.stdout))

    def test_failed_task_status(self):
        self.server.mode = "md5-failed"
        p = self.cli("fs", "md5", "/data", "--max-wait", "1s")
        self.assertNotEqual(p.returncode, 0)

    def test_archive_credentials(self):
        p = self.cli(
            "--credentials-file",
            self.config,
            "fs",
            "extract",
            "/data.zip",
            "--to",
            "/dir",
            "--password",
            "archive-only",
            "--async",
        )
        self.assertEqual(p.returncode, 0)

    def test_expired_ping(self):
        self.server.mode = "expired"
        with self.config.open("a") as out:
            out.write("reuse_session=true\n")
        session = self.home / ".synocli-state" / "config" / "session"
        session.parent.mkdir(parents=True, mode=0o700)
        session.write_text(
            json.dumps({"endpoint": self.base, "user": "demo", "sid": "old"})
        )
        session.chmod(0o600)
        self.assertNotEqual(self.cli("auth", "ping").returncode, 0)

    def test_transport_redaction(self):
        self.server.mode = "eof"
        p = self.cli("info", "storage")
        self.assertNotEqual(p.returncode, 0)
        self.assertNotIn("synthetic-session-marker", p.stdout + p.stderr)

    def test_invalid_endpoint(self):
        p = self.cli(
            "--endpoint", "https://demo:dummy-marker@invalid.invalid", "auth", "ping"
        )
        self.assertNotIn("dummy-marker", p.stdout + p.stderr)

    def test_download_json(self):
        self.server.mode = "attachment"
        p = self.cli("fs", "download", "/data.json", "--output", str(self.dest))
        self.assertEqual(p.returncode, 0)
        self.assertEqual(self.dest.read_bytes(), b'{"item":10}')

    def test_private_output(self):
        self.dest.write_bytes(b"old")
        self.dest.chmod(0o600)
        p = self.cli("fs", "download", "/private", "--output", str(self.dest))
        self.assertEqual(p.returncode, 0)
        self.assertEqual(self.dest.stat().st_mode & 0o077, 0)

    def test_debug_file_body(self):
        p = self.cli(
            "--debug", "fs", "download", "/private", "--output", str(self.dest)
        )
        self.assertEqual(p.returncode, 0)
        self.assertNotIn("small-test-body", p.stderr)

    def test_watch_json_lines(self):
        self.server.mode = "stream"
        p = self.cli("ds", "list", "--watch", "--interval", "1ms")
        self.assertNotEqual(p.returncode, 0)
        self.assertEqual(len(p.stdout.splitlines()), 2)
        for line in p.stdout.splitlines():
            self.assertIn("ok", json.loads(line))

    def test_delete_string_directory(self):
        self.cli("fs", "delete", "/dir")
        self.assertNotIn("delete", self.server.calls)

    def test_human_md5(self):
        p = self.cli("fs", "md5", "/data", machine=False)
        self.assertEqual(p.returncode, 0)
        self.assertIn("x-test-digest", p.stdout)

    def test_cleanup_partial_failure(self):
        self.server.mode = "batch"
        p = self.cli("ds", "cleanup", "--yes")
        error = json.loads(p.stdout)["error"]
        self.assertEqual(error["code"], "partial_failure")
        self.assertEqual(error["details"]["failed_count"], 2)

    def test_wait_deadline(self):
        self.server.mode = "clock"
        p = self.cli(
            "ds", "wait", "dbid_1", "--max-wait", "50ms", "--interval", "500ms"
        )
        self.assertEqual(p.returncode, 5)
        self.assertEqual(self.server.calls.count("get"), 1)

    def test_bad_subcommand(self):
        p = self.cli("fs", "unknown-subcommand")
        self.assertNotEqual(p.returncode, 0)
        self.assertFalse(json.loads(p.stdout)["ok"])

    def test_empty_config(self):
        p = self.cli("cli-config", "init", "--force")
        self.assertNotEqual(p.returncode, 0)

    def test_signed_url_in_debug(self):
        p = self.cli(
            "--debug",
            "ds",
            "add",
            "https://files.invalid/demo?token=signed-marker",
            "--to",
            "test",
        )
        self.assertNotIn("signed-marker", p.stderr)

    def test_verify_download(self):
        self.server.mode = "verified"
        flags = ["ds", "wait", "dbid_1", "--verify-path", "/Data/test/file", "--sha256"]
        digest = hashlib.sha256(b"small-test-body").hexdigest()
        result = self.cli(*flags, digest)
        self.assertEqual(json.loads(result.stdout)["data"]["sha256"], digest)
        result = self.cli(*flags, "0" * 64)
        self.assertEqual(result.returncode, 4)
        error = json.loads(result.stdout)["error"]
        self.assertEqual(error["code"], "checksum_mismatch")
        self.assertEqual(error["details"]["actual_sha256"], digest)
        self.assertEqual(error["details"]["task_id"], "dbid_1")
        flags[4] = "/Data/test-other/file"
        self.assertEqual(self.cli(*flags, digest).returncode, 1)
        self.assertEqual(self.server.calls.count("download"), 2)

    def test_numeric_wait(self):
        self.server.mode = "transient"
        result = self.cli(
            "ds", "wait", "dbid_1", "--interval", "10ms", "--max-wait", "2s"
        )
        self.assertEqual(result.returncode, 0)
        self.assertEqual(self.server.calls.count("get"), 4)

    def test_login_errors(self):
        for mode, code, rc in [
            ("broken", "connection_error", 1),
            ("expired", "auth_failed", 2),
        ]:
            self.server.mode = mode
            p = self.cli("auth", "ping")
            self.assertEqual(p.returncode, rc)
            self.assertEqual(json.loads(p.stdout)["error"]["code"], code)

    def test_archive_flag(self):
        p = self.cli(
            "--credentials-file",
            self.config,
            "fs",
            "extract",
            "/data.zip",
            "--to",
            "/dir",
            "--archive-password",
            "archive-only",
            "--async",
            "--debug",
        )
        self.assertEqual(p.returncode, 0)
        self.assertNotIn("archive-only", p.stderr)

    def test_mixed_clear(self):
        self.server.mode = "clear"
        with self.config.open("a") as out:
            out.write("reuse_session=true\n")
        p = self.cli("fs", "search", "clear", "a", "b", "c", "d")
        error = json.loads(p.stdout)["error"]
        self.assertEqual(error["code"], "partial_failure")
        self.assertEqual(error["details"]["cleared_task_ids"], ["a", "b"])
        self.assertEqual(error["details"]["remaining_task_ids"], ["d"])
        self.assertEqual(self.server.calls.count("clean"), 3)

    def test_error_download_preserves_target(self):
        self.server.mode = "missing"
        self.dest.write_bytes(b"old")
        p = self.cli("fs", "download", "/absent", "--output", str(self.dest))
        self.assertEqual(json.loads(p.stdout)["error"]["details"]["synology_code"], 408)
        self.assertEqual(self.dest.read_bytes(), b"old")

    def test_endpoint_override_never_inherits(self):
        alternate = self.base.replace("127.0.0.1", "localhost")
        p = self.cli("--endpoint", alternate, "auth", "ping")
        self.assertEqual(p.returncode, 1)
        self.assertFalse(self.server.calls)

    def test_early_validation(self):
        for args in [
            ("fs", "compress", "/a", "--format", "bad", "--to", "/b"),
            ("fs", "list", "/", "--file-type", "bad"),
            ("ds", "list", "--timeout", "0s"),
            ("ds", "bad"),
            ("--bad", "--json"),
            ("unknown", "--json"),
        ]:
            p = self.cli(*args, machine="--json" not in args)
            self.assertEqual(p.returncode, 1)
            self.assertEqual(json.loads(p.stdout)["error"]["code"], "validation_error")
        self.assertFalse(self.server.calls)


if __name__ == "__main__":
    unittest.main(verbosity=2)
