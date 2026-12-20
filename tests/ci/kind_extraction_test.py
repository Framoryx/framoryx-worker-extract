import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/ci/check-kind-extraction.sh"
FAKE_TOOL = r'''import json
import os
from pathlib import Path
import sys

args = sys.argv[1:]
tool = Path(sys.argv[0]).name
root = Path(os.environ["KIND_TEST_ROOT"])
mode = os.environ["KIND_TEST_MODE"]
marker = root / "owned-node"
with (root / "calls.jsonl").open("a") as log:
    log.write(json.dumps([tool, *args]) + "\n")
if tool == "kind":
    if args[:2] == ["get", "clusters"]:
        if mode == "collision":
            workspace = next(root.glob("framoryx-kind.*"))
            suffix = "".join(c for c in workspace.name.lower() if c.isalnum())
            print("framoryx-check-" + suffix)
        else:
            print("existing-user-lab")
    elif args[:2] == ["create", "cluster"]:
        marker.write_text("active")
        sys.exit(17)
    elif args[:2] == ["delete", "cluster"]:
        if mode == "delete-fails":
            sys.exit(23)
        marker.unlink(missing_ok=True)
    else:
        sys.exit(70)
elif tool == "docker":
    if args and args[0] == "ps":
        if marker.exists():
            print("owned-node-id")
    elif args[:3] == ["rm", "--force", "--volumes"]:
        if args[3:] != ["owned-node-id"]:
            sys.exit(71)
        marker.unlink(missing_ok=True)
    elif args != ["info"]:
        sys.exit(72)
elif tool == "kubectl":
    sys.exit(1)
'''


class KindCleanupTests(unittest.TestCase):
    def run_scenario(self, mode):
        with tempfile.TemporaryDirectory(prefix="framoryx-kind-unit-") as directory:
            root = Path(directory)
            binaries = root / "bin"
            binaries.mkdir()
            for tool in ("kind", "docker", "kubectl"):
                executable = binaries / tool
                executable.write_text("#!" + sys.executable + "\n" + FAKE_TOOL)
                executable.chmod(0o700)
            environment = dict(os.environ, RUNNER_TEMP=str(root), KIND_REPORT_DIR=str(root / "report"),
                               KIND_TEST_ROOT=str(root), KIND_TEST_MODE=mode,
                               PATH=str(binaries) + os.pathsep + os.environ["PATH"])
            result = subprocess.run(["bash", str(SCRIPT)], cwd=ROOT, env=environment,
                                    capture_output=True, text=True, timeout=30)
            self.assertNotEqual(result.returncode, 0)
            calls = [json.loads(line) for line in (root / "calls.jsonl").read_text().splitlines()]
            self.assertFalse(list(root.glob("framoryx-kind.*")))
            self.assertFalse((root / "owned-node").exists())
            return calls, result

    def test_failed_creation_removes_partial_cluster(self):
        calls, _ = self.run_scenario("create-fails")
        deletion = next(call for call in calls if call[:3] == ["kind", "delete", "cluster"])
        self.assertIn("--kubeconfig", deletion)
        self.assertTrue(deletion[deletion.index("--name") + 1].startswith("framoryx-check-"))
        self.assertNotIn("existing-user-lab", deletion)

    def test_failed_cluster_deletion_forces_only_owned_nodes(self):
        calls, _ = self.run_scenario("delete-fails")
        self.assertIn(["docker", "rm", "--force", "--volumes", "owned-node-id"], calls)
        for call in calls:
            if call[:2] == ["docker", "ps"]:
                self.assertTrue(any(value.startswith("label=io.x-k8s.kind.cluster=framoryx-check-") for value in call))

    def test_existing_cluster_is_never_deleted(self):
        calls, result = self.run_scenario("collision")
        self.assertIn("já existente", result.stderr)
        self.assertFalse(any(call[:3] == ["kind", "delete", "cluster"] for call in calls))
        self.assertFalse(any(call[:2] == ["docker", "rm"] for call in calls))


if __name__ == "__main__":
    unittest.main()
