import argparse
import importlib.util
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("coordinated", Path(__file__).parents[2] / "scripts/ci/check-coordinated-flow.py")
FLOW = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(FLOW)


class CoordinatedCleanupTests(unittest.TestCase):
    def harness(self):
        return FLOW.Harness(argparse.Namespace(report_dir=None))

    def test_own_containers_removed_and_pki_deleted(self):
        harness = self.harness()
        harness.containers = ["own"]
        (harness.root / "private.key").write_text("temporário")
        calls = []

        def run(args, **kwargs):
            calls.append(args)
            if args[:3] == ["docker", "inspect", "--format"]:
                return subprocess.CompletedProcess(args, 0, harness.run_id.encode(), b"")
            code = 1 if args[:3] == ["docker", "container", "inspect"] else 0
            return subprocess.CompletedProcess(args, code, b"", b"")

        with patch.object(FLOW, "command", side_effect=run):
            harness.cleanup()
        self.assertIn(["docker", "rm", "--force", "--volumes", "own"], calls)
        self.assertFalse(harness.root.exists())

    def test_foreign_label_preserved_and_failure_reported(self):
        harness = self.harness()
        harness.containers = ["collision"]
        calls = []

        def run(args, **kwargs):
            calls.append(args)
            return subprocess.CompletedProcess(args, 0, b"other-owner", b"")

        with patch.object(FLOW, "command", side_effect=run), self.assertRaises(FLOW.ValidationError):
            harness.cleanup()
        self.assertFalse(any(args[:2] == ["docker", "rm"] for args in calls))
        self.assertFalse(harness.root.exists())

    def test_report_failure_does_not_skip_container_cleanup(self):
        harness = self.harness()
        harness.args.report_dir = str(harness.root / "not-a-directory")
        Path(harness.args.report_dir).write_text("arquivo")
        harness.containers = ["own"]
        calls = []

        def run(args, **kwargs):
            calls.append(args)
            if args[:3] == ["docker", "inspect", "--format"]:
                return subprocess.CompletedProcess(args, 0, harness.run_id.encode(), b"")
            return subprocess.CompletedProcess(args, 1 if args[:3] == ["docker", "container", "inspect"] else 0, b"", b"")

        with patch.object(FLOW, "command", side_effect=run), self.assertRaises(FLOW.ValidationError):
            harness.cleanup()
        self.assertIn(["docker", "rm", "--force", "--volumes", "own"], calls)
        self.assertFalse(harness.root.exists())

    def test_timeout_does_not_disclose_command_arguments(self):
        with patch.object(FLOW.subprocess, "run", side_effect=subprocess.TimeoutExpired(["openssl", "secret"], 1)):
            with self.assertRaises(FLOW.ValidationError) as raised:
                FLOW.command(["openssl", "secret"])
        self.assertNotIn("secret", str(raised.exception))

    def test_unavailable_daemon_does_not_claim_cleanup(self):
        harness = self.harness()
        harness.containers = ["own"]
        with patch.object(FLOW, "command", side_effect=FLOW.ValidationError("Docker parado")), self.assertRaises(FLOW.ValidationError):
            harness.cleanup()
        self.assertFalse(harness.root.exists())


if __name__ == "__main__":
    unittest.main()
