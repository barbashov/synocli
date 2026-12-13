import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tests_e2e"))
from conftest import DSTaskTracker, sandbox_base, settings
from lib.cli import CLIError, SynoCLI, watch_snapshot


class Safety(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        self.log = self.home / "journal.json"
        self.cli = SynoCLI(
            self.home / "cli",
            "https://fake",
            self.home / "credentials",
            False,
            self.home,
        )

    def test_no_retry(self):
        with patch(
            "subprocess.run", return_value=subprocess.CompletedProcess([], 1, "", "")
        ) as run:
            with self.assertRaises(CLIError):
                self.cli.run("fs", "delete", "/test")
            run.assert_called_once()
            self.assertEqual(run.call_args.kwargs["env"]["HOME"], str(self.home))

    def test_watch_deadline(self):
        for script, error in [
            ("exit 0", AssertionError),
            ("trap '' TERM\nexec sleep 8", TimeoutError),
            ("head -c 1000000 /dev/zero >&2", AssertionError),
        ]:
            self.cli.bin_path.write_text("#!/bin/sh\n" + script + "\n")
            self.cli.bin_path.chmod(0o700)
            with self.assertRaises(error):
                watch_snapshot(self.cli, "ds", "list", timeout=0.3)

    def test_base(self):
        config = Mock()
        for base, dest in [
            (None, None),
            ("/", None),
            ("/Data/../other", None),
            ("/Data", "other"),
        ]:
            config.getoption.side_effect = [base, dest]
            with self.assertRaises(pytest.UsageError):
                sandbox_base(config)
        for dest in [None, "Data"]:
            config.getoption.side_effect = ["/Data", dest]
            self.assertEqual(sandbox_base(config), "/Data")

    @patch("conftest.envelope_data", side_effect=lambda r: r)
    def test_tracker_isolation(self, _):
        self.log.write_text('{"ids": {"old": 1}}')
        cli = Mock(endpoint="https://other")
        cli.run.return_value = {"user": "test"}
        tracker = DSTaskTracker(cli, "/Test/run", self.log)
        self.assertEqual(tracker.tasks, {})
        tracker.tasks["old"] = 1
        cli.run.return_value = {
            "task_id": "old",
            "destination": "Test/run",
            "created_time": tracker.started,
            "username": "test",
        }
        with self.assertRaises(pytest.fail.Exception):
            tracker.delete("old")
        self.assertTrue(self.log.exists())
        self.assertFalse(
            any(c.args[:2] == ("ds", "delete") for c in cli.run.call_args_list)
        )

    @patch("conftest.envelope_data", side_effect=lambda r: r)
    def test_settings_conflict(self, _):
        cli = Mock()
        orig = {"max_tasks": 3, "max_tasks_limit": 5}
        changed = {"max_tasks": 1}
        cli.run.side_effect = [
            {"tasks": []},
            orig,
            orig,
            changed,
            changed,
            {"max_tasks": 4},
        ]
        fixture = settings.__wrapped__(
            cli, Mock(), self.home / "journal", Mock(param="max-tasks")
        )
        next(fixture)
        with self.assertRaises(pytest.fail.Exception):
            next(fixture)
        self.assertTrue((self.home / "journal.settings.json").exists())
        self.assertEqual(sum("set" in c.args for c in cli.run.call_args_list), 1)
