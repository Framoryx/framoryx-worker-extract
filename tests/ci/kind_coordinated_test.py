import argparse
import base64
import importlib.util
import json
from pathlib import Path
import shutil
import subprocess
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("kind_coordinated", Path(__file__).parents[2] / "scripts/ci/check-kind-coordinated.py")
FLOW = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(FLOW)


class KindCoordinatedTests(unittest.TestCase):
    def setUp(self):
        self.harness = FLOW.Harness(argparse.Namespace(
            worker_image="worker:source", media_image="media:source", postgres_image="postgres:test",
            rabbitmq_image="rabbit:test", report_dir=None))
        self.addCleanup(shutil.rmtree, self.harness.root, True)

    def result(self, stdout=b"", code=0):
        return subprocess.CompletedProcess([], code, stdout, b"")

    def test_kubectl_isolates_context_and_namespace_without_environment_changes(self):
        with patch.object(self.harness, "run", return_value=self.result()) as run:
            self.harness.kubectl("get", "pods")
        args = run.call_args.args[0]
        self.assertEqual(args[:5], ["kubectl", "--kubeconfig", str(self.harness.root / "kubeconfig"), "--context", "kind-" + self.harness.cluster])
        self.assertIn(FLOW.NAMESPACE, args)
        self.assertNotIn("use-context", args)

    def test_namespace_creation_uses_no_namespace_flag(self):
        with patch.object(self.harness, "run", return_value=self.result()) as run:
            self.harness.kubectl("create", "namespace", FLOW.NAMESPACE, namespaced=False)
        self.assertNotIn("--namespace", run.call_args.args[0])

    def test_secrets_travel_via_stdin_and_exclude_ca_private_key(self):
        pki = self.harness.root / "pki"
        pki.mkdir()
        for name in ["server.p12", "trust.p12", "ca.pem", "client.pem", "client.key", "ca.key"]:
            (pki / name).write_bytes(name.encode())
        with patch.object(self.harness, "kubectl", return_value=self.result()) as kubectl:
            self.harness.secrets()
        documents = []
        for call in kubectl.call_args_list:
            self.assertEqual(call.args, ("create", "-f", "-"))
            self.assertNotIn(self.harness.password, " ".join(call.args))
            document = json.loads(call.kwargs["data"])
            self.assertEqual(document["metadata"]["namespace"], FLOW.NAMESPACE)
            self.assertNotIn("ca.key", document.get("data", {}))
            documents.append(document)
        self.assertEqual(len(documents), 3)
        client = next(item for item in documents if item["metadata"]["name"] == "worker-tls")
        self.assertEqual(base64.b64decode(client["data"]["client.key"]), b"client.key")

    def test_existing_cluster_is_never_claimed_or_deleted(self):
        with patch.object(self.harness, "run", return_value=self.result(self.harness.cluster.encode())) as run:
            with self.assertRaises(FLOW.CORE.ValidationError):
                self.harness.create_cluster()
            self.assertFalse(self.harness.cluster_owned)
            self.assertEqual(self.harness.delete_cluster(), [])
        self.assertEqual(run.call_count, 1)

    def test_failed_create_retains_ownership_for_partial_cluster_cleanup(self):
        with patch.object(self.harness, "run", side_effect=[self.result(), FLOW.CORE.ValidationError("create failed")]):
            with self.assertRaises(FLOW.CORE.ValidationError):
                self.harness.create_cluster()
        self.assertTrue(self.harness.cluster_owned)

    def test_fallback_deletes_only_nodes_selected_by_own_cluster_label(self):
        self.harness.cluster_owned = True
        with patch.object(self.harness, "run", side_effect=[FLOW.CORE.ValidationError("kind failed"), self.result(b"own-node\n"), self.result(), self.result()]) as run:
            failures = self.harness.delete_cluster()
        calls = [call.args[0] for call in run.call_args_list]
        self.assertTrue(failures)
        self.assertEqual(calls[1], ["docker", "ps", "-aq", "--filter", "label=" + FLOW.NODE_LABEL + "=" + self.harness.cluster])
        self.assertEqual(calls[2], ["docker", "rm", "--force", "--volumes", "own-node"])
        self.assertEqual(calls[3], calls[1])

    def test_cleanup_continues_after_diagnostic_and_cluster_failures(self):
        with patch.object(self.harness, "diagnostics", side_effect=OSError("logs unavailable")), \
                patch.object(self.harness, "delete_cluster", side_effect=FLOW.CORE.ValidationError("delete failed")) as delete, \
                patch.object(self.harness, "remove_tags", return_value=[]) as tags, \
                patch.object(FLOW.CORE.Harness, "cleanup") as core:
            with self.assertRaises(FLOW.CORE.ValidationError):
                self.harness.cleanup()
        delete.assert_called_once()
        tags.assert_called_once()
        core.assert_called_once()

    def test_removes_only_created_tags_and_continues_after_failure(self):
        self.harness.created_tags = [self.harness.worker_tag, self.harness.media_tag]
        with patch.object(self.harness, "run", side_effect=[FLOW.CORE.ValidationError("busy"), self.result()]) as run:
            failures = self.harness.remove_tags()
        self.assertEqual(len(failures), 1)
        self.assertEqual([call.args[0] for call in run.call_args_list], [
            ["docker", "image", "rm", self.harness.media_tag], ["docker", "image", "rm", self.harness.worker_tag]])

    def test_workspace_inspection_reads_pod_instead_of_host(self):
        for output, expected in [(b"", True), (b"/work/residue\n", False)]:
            with self.subTest(output=output), patch.object(self.harness, "kubectl", return_value=self.result(output)) as kubectl:
                self.assertEqual(self.harness.workspace_is_empty(), expected)
                self.assertEqual(kubectl.call_args.args[-5:], ("find", "/work", "-mindepth", "1", "-print"))

    def test_binary_export_uses_stdin_without_tty(self):
        with patch.object(self.harness, "kubectl", return_value=self.result(b"PK\x00\xff")) as kubectl:
            result = self.harness.run_worker(["local-storage", "get-archive"], data=b"input")
        self.assertEqual(result.stdout, b"PK\x00\xff")
        self.assertEqual(kubectl.call_args.args[:2], ("exec", "-i"))
        self.assertNotIn("-t", kubectl.call_args.args)
        self.assertEqual(kubectl.call_args.kwargs["data"], b"input")

    def test_worker_is_deferred_and_both_main_and_init_images_are_replaced(self):
        namespaces, applied, deferred = self.harness.resources()
        self.assertFalse(any(item.get("kind") == "Deployment" and item["metadata"]["name"] == FLOW.WORKER_DEPLOYMENT for item in applied))
        spec = deferred["spec"]["template"]["spec"]
        self.assertEqual(spec["containers"][0]["image"], self.harness.worker_tag)
        self.assertEqual(spec["initContainers"][0]["image"], self.harness.worker_tag)
        media = next(item for item in applied if item.get("kind") == "Deployment" and item["metadata"]["name"] == "media")
        self.assertEqual(media["spec"]["template"]["spec"]["containers"][0]["image"], self.harness.media_tag)

    def test_port_forward_binds_loopback_and_private_kubeconfig(self):
        with patch.object(FLOW.CORE, "free_port", return_value=12345), patch.object(self.harness, "start") as start:
            self.assertEqual(self.harness.port_forward("media-forward", "media", 8443), 12345)
        args = start.call_args.args[1]
        self.assertIn(str(self.harness.kubeconfig), args)
        self.assertEqual(args[-5:], ["port-forward", "--address", "127.0.0.1", "service/media", "12345:8443"])


if __name__ == "__main__":
    unittest.main()
