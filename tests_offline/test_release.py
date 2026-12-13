import hashlib
import os
import platform
import subprocess
import tarfile
import tempfile
import unittest
from pathlib import Path


class Release(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def test_bad_build_preserves_output(self):
        sentinel = self.root / "sentinel"
        sentinel.write_text("untouched")
        for options in [
            ["build-release", "VERSION="],
            ["build-platform", "VERSION=v1.0.0", "GOOS=bad", "GOARCH=amd64"],
            ["build-release", "VERSION=v1.0.0", "PLATFORMS=bad/amd64 linux/amd64"],
        ]:
            p = subprocess.run(
                ["make", *options, f"DIST_DIR={self.root}"],
                check=False,
                capture_output=True,
            )
            self.assertNotEqual(p.returncode, 0)
            self.assertEqual(list(self.root.iterdir()), [sentinel])
            self.assertEqual(sentinel.read_text(), "untouched")

    def test_install(self):
        target = self.root / "dest" / "synocli"
        target.parent.mkdir()
        target.write_bytes(b"old")
        curl = self.root / "curl"
        curl.write_text('#!/bin/sh\ncp "$TEST_ROOT/${2##*/}" "$4"\n')
        curl.chmod(0o755)
        env = dict(
            os.environ,
            SYNOCLI_VERSION="v1.0.0",
            SYNOCLI_INSTALL_DIR=str(target.parent),
            TEST_ROOT=str(self.root),
            PATH=str(self.root) + ":" + os.environ["PATH"],
        )
        arch = "amd64" if platform.machine() == "x86_64" else "arm64"
        base = f"synocli_v1.0.0_{platform.system().lower()}_{arch}"
        archive = self.root / (base + ".tar.gz")
        for case in ["missing", "bad checksum", "ok"]:
            with tarfile.open(archive, "w:gz") as tar:
                tar.add(
                    "bin/synocli",
                    arcname=("wrong" if case == "missing" else base) + "/synocli",
                )
            digest = (
                hashlib.sha256(archive.read_bytes()).hexdigest()
                if case != "bad checksum"
                else "bad"
            )
            (self.root / "SHA256SUMS").write_text(f"{digest}  {archive.name}\n")
            result = subprocess.run(
                ["bash", "install.sh"], env=env, check=False, capture_output=True
            )
            if case == "ok":
                self.assertEqual(result.returncode, 0, result.stderr)
                subprocess.run(
                    [target, "--no-update-check", "version"],
                    check=True,
                    capture_output=True,
                )
            else:
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(target.read_bytes(), b"old")

    def test_release_metadata(self):
        path = self.root / "CHANGELOG.md"
        source = Path("CHANGELOG.md").read_text()
        for invalid in [
            source.replace("breaking_changes: []", "breaking_changes: [", 1),
            source.replace("commands_added: []", "commands_added: false", 1),
            source.replace("commands_added: []", "flags_added: []", 1),
            source.replace("2026-12-14", "2026-02-31", 1),
        ]:
            path.write_text(invalid)
            result = subprocess.run(
                ["ruby", "scripts/check-release.rb", path, ""],
                check=False,
                capture_output=True,
            )
            self.assertNotEqual(result.returncode, 0)
        path.write_text(source)
        result = subprocess.run(
            ["ruby", "scripts/check-release.rb", path, "v0.1.0"],
            check=False,
            capture_output=True,
        )
        self.assertNotEqual(result.returncode, 0)
