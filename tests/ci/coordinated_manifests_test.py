import json
from pathlib import Path
import re
import unittest
from urllib.parse import urlparse


MANIFEST = Path(__file__).parents[2] / "deploy/k8s/coordinated/resources.json"


def environment(container):
    return {entry["name"]: entry for entry in container.get("env", [])}


def duration(value):
    match = re.fullmatch(r"([1-9][0-9]*)(ms|s|m)", value)
    if match is None:
        raise ValueError(f"Duração de laboratório inválida: {value}")
    return int(match[1]) * {"ms": 1, "s": 1000, "m": 60000}[match[2]]


def quantity(value):
    match = re.fullmatch(r"([0-9]+)(m|Ki|Mi|Gi)?", value)
    if match is None:
        raise ValueError(f"Recurso de laboratório inválido: {value}")
    return int(match[1]) * {None: 1, "m": 0.001, "Ki": 1024, "Mi": 1024 ** 2, "Gi": 1024 ** 3}[match[2]]


class CoordinatedManifestTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.document = json.loads(MANIFEST.read_text())
        cls.items = cls.document["items"]
        cls.deployments = {item["metadata"]["name"]: item for item in cls.items if item["kind"] == "Deployment"}
        cls.settings = next(item["data"] for item in cls.items if item["kind"] == "ConfigMap" and item["metadata"]["name"] == "worker-settings")

    def pod(self, name):
        return self.deployments[name]["spec"]["template"]["spec"]

    def container(self, name):
        return self.pod(name)["containers"][0]

    def test_services_select_real_pods_and_only_expose_cluster_ports(self):
        self.assertEqual(set(self.deployments), {"postgres", "rabbitmq", "media", "worker-extract"})
        self.assertFalse(any(item["kind"] in {"Ingress", "Gateway", "HTTPRoute"} for item in self.items))
        services = [item for item in self.items if item["kind"] == "Service"]
        self.assertEqual({item["metadata"]["name"] for item in services}, {"postgres", "rabbitmq", "media"})
        for service in services:
            with self.subTest(service=service["metadata"]["name"]):
                spec = service["spec"]
                self.assertEqual(spec.get("type", "ClusterIP"), "ClusterIP")
                self.assertFalse(spec.get("externalIPs"))
                self.assertFalse(spec.get("loadBalancerIP"))
                self.assertTrue(spec["selector"])
                matches = [item for item in self.deployments.values() if all(item["spec"]["template"]["metadata"]["labels"].get(key) == value for key, value in spec["selector"].items())]
                self.assertEqual(len(matches), 1)
                self.assertEqual(matches[0]["metadata"]["name"], service["metadata"]["name"])
                ports = [port for container in matches[0]["spec"]["template"]["spec"]["containers"] for port in container.get("ports", [])]
                targets = {port["containerPort"] for port in ports} | {port["name"] for port in ports if "name" in port}
                for port in spec["ports"]:
                    self.assertNotIn("nodePort", port)
                    self.assertIn(port.get("targetPort", port["port"]), targets)

    def test_all_processes_run_unprivileged_with_read_only_roots(self):
        identities = {"postgres": (70, 70), "rabbitmq": (100, 101), "media": (65532, 65532), "worker-extract": (65532, 65532)}
        for name, (uid, gid) in identities.items():
            with self.subTest(deployment=name):
                pod = self.pod(name)
                self.assertIs(pod["automountServiceAccountToken"], False)
                for option in ("hostNetwork", "hostPID", "hostIPC"):
                    self.assertFalse(pod.get(option, False))
                security = pod["securityContext"]
                self.assertIs(security["runAsNonRoot"], True)
                self.assertEqual((security["runAsUser"], security["runAsGroup"], security["fsGroup"]), (uid, gid, gid))
                self.assertEqual(security["seccompProfile"]["type"], "RuntimeDefault")
                for container in pod["containers"] + pod.get("initContainers", []):
                    context = container["securityContext"]
                    self.assertIs(context["allowPrivilegeEscalation"], False)
                    self.assertIs(context["readOnlyRootFilesystem"], True)
                    self.assertFalse(context.get("privileged", False))
                    self.assertIn("ALL", context["capabilities"]["drop"])
                    self.assertFalse(context["capabilities"].get("add"))
                    self.assertFalse(any(port.get("hostPort") for port in container.get("ports", [])))

    def test_resources_and_writable_volumes_are_bounded(self):
        for name in self.deployments:
            pod = self.pod(name)
            volumes = {volume["name"]: volume for volume in pod["volumes"]}
            for volume in volumes.values():
                with self.subTest(deployment=name, volume=volume["name"]):
                    self.assertNotIn("hostPath", volume)
                    if "emptyDir" in volume:
                        self.assertGreater(quantity(volume["emptyDir"]["sizeLimit"]), 0)
            for container in pod["containers"] + pod.get("initContainers", []):
                with self.subTest(deployment=name, container=container["name"]):
                    for resource in ("cpu", "memory", "ephemeral-storage"):
                        request = quantity(container["resources"]["requests"][resource])
                        limit = quantity(container["resources"]["limits"][resource])
                        self.assertGreater(request, 0)
                        self.assertLessEqual(request, limit)
                    for mount in container.get("volumeMounts", []):
                        volume = volumes[mount["name"]]
                        if not mount.get("readOnly", False):
                            self.assertIn("emptyDir", volume)
                        if "secret" in volume:
                            self.assertIs(mount["readOnly"], True)
                            self.assertEqual(volume["secret"]["defaultMode"] & 0o027, 0)

    def test_source_is_imported_into_shared_local_storage_before_consumer(self):
        pod = self.pod("worker-extract")
        worker = self.container("worker-extract")
        self.assertEqual(worker["envFrom"], [{"configMapRef": {"name": "worker-settings"}}])
        self.assertEqual(self.settings["FRAMORYX_PROFILE"], "local")
        self.assertEqual(self.settings["FRAMORYX_CONSUMER_ENABLED"], "true")
        imports = [container for container in pod["initContainers"] if container["name"] == "import-source"]
        self.assertEqual(len(imports), 1)
        initializer = imports[0]
        self.assertEqual(initializer["image"], worker["image"])
        env = environment(initializer)
        self.assertEqual(env["FRAMORYX_PROFILE"]["value"], "local")
        self.assertNotIn("FRAMORYX_CONSUMER_ENABLED", env)
        self.assertFalse(initializer.get("envFrom"))
        storage_path = self.settings["FRAMORYX_LOCAL_STORAGE_ROOT"]
        self.assertEqual(env["FRAMORYX_LOCAL_STORAGE_ROOT"]["value"], storage_path)
        mounts = {mount["mountPath"]: mount for mount in initializer["volumeMounts"]}
        worker_mounts = {mount["mountPath"]: mount for mount in worker["volumeMounts"]}
        self.assertEqual(mounts[storage_path]["name"], worker_mounts[storage_path]["name"])
        fixture = mounts["/fixture"]
        self.assertIs(fixture["readOnly"], True)
        volume = next(volume for volume in pod["volumes"] if volume["name"] == fixture["name"])
        self.assertEqual(volume["configMap"]["name"], "video-fixture")
        command = " ".join(initializer["command"])
        self.assertIn("local-storage import-source --bucket videos-local --key video.mkv", command)
        self.assertIn("< /fixture/video.mkv", command)

    def test_coordination_requires_mtls_with_runtime_secret_material(self):
        media = environment(self.container("media"))
        self.assertEqual(media["SERVER_SSL_ENABLED"]["value"], "true")
        self.assertEqual(media["SERVER_SSL_CLIENTAUTH"]["value"], "need")
        address = urlparse(self.settings["FRAMORYX_COORDINATION_BASE_URL"])
        self.assertEqual((address.scheme, address.hostname, address.port), ("https", "media", int(media["SERVER_PORT"]["value"])))
        files = {"FRAMORYX_COORDINATION_CA_FILE", "FRAMORYX_COORDINATION_CERT_FILE", "FRAMORYX_COORDINATION_KEY_FILE"}
        for name in files:
            self.assertTrue(self.settings[name].startswith("/tls/"))
        for name, secret_name in (("worker-extract", "worker-tls"), ("media", "media-tls")):
            pod = self.pod(name)
            mount = next(mount for mount in pod["containers"][0]["volumeMounts"] if mount["mountPath"] == "/tls")
            volume = next(volume for volume in pod["volumes"] if volume["name"] == mount["name"])
            self.assertEqual(volume["secret"]["secretName"], secret_name)
        self.assertFalse(any(item["kind"] == "Secret" for item in self.items))
        serialized = json.dumps(self.document).lower()
        self.assertNotIn("begin private key", serialized)
        self.assertNotRegex(serialized, r"ca[._-](?:private[._-])?key")

    def test_credentials_are_secret_references_and_environment_values_are_strings(self):
        credentials = {"postgres": {"POSTGRES_PASSWORD"}, "rabbitmq": {"RABBITMQ_DEFAULT_PASS"}, "media": {"DATABASE_PASSWORD", "RABBIT_MQ_PASSWORD", "SERVER_SSL_KEYSTOREPASSWORD", "SERVER_SSL_TRUSTSTOREPASSWORD"}, "worker-extract": {"FRAMORYX_BROKER_URL"}}
        for name, expected in credentials.items():
            entries = environment(self.container(name))
            for key in expected:
                with self.subTest(deployment=name, credential=key):
                    self.assertNotIn("value", entries[key])
                    reference = entries[key]["valueFrom"]["secretKeyRef"]
                    self.assertEqual(reference["name"], "lab-credentials")
                    self.assertTrue(reference["key"])
            for container in self.pod(name)["containers"] + self.pod(name).get("initContainers", []):
                for entry in container.get("env", []):
                    if "value" in entry:
                        self.assertIsInstance(entry["value"], str)
        for key, value in self.settings.items():
            self.assertIsInstance(value, str)
            self.assertNotRegex(key, r"PASSWORD|_PASS$|BROKER_URL|TOKEN|SECRET")

    def test_ack_and_lease_budgets_match_enabled_recovery_flow(self):
        parts = ("FRAMORYX_COORDINATION_REQUEST_TIMEOUT", "FRAMORYX_PROCESSING_TIMEOUT", "FRAMORYX_RECONCILIATION_TIMEOUT", "FRAMORYX_BROKER_RETRY_DELAY", "FRAMORYX_BROKER_PUBLISH_TIMEOUT", "FRAMORYX_PROCESSING_LEASE_MARGIN")
        ack_timeout = duration(self.settings["FRAMORYX_BROKER_ACK_TIMEOUT"])
        self.assertLess(sum(duration(self.settings[name]) for name in parts), ack_timeout)
        rabbit_args = environment(self.container("rabbitmq"))["RABBITMQ_SERVER_ADDITIONAL_ERL_ARGS"]["value"]
        broker_timeout = re.search(r"\bconsumer_timeout\s+([0-9]+)\b", rabbit_args)
        self.assertIsNotNone(broker_timeout)
        self.assertEqual(int(broker_timeout[1]), ack_timeout)
        media = environment(self.container("media"))
        for flag in ("FRAMORYX_COORDINATION_ENABLED", "FRAMORYX_COORDINATION_HTTP_ENABLED", "FRAMORYX_COORDINATION_HTTP_OUTCOMESENABLED", "FRAMORYX_COORDINATION_RECOVERY_ENABLED", "OUTBOX_RELAY_ENABLED"):
            self.assertEqual(media[flag]["value"], "true")
        self.assertEqual(int(media["FRAMORYX_COORDINATION_RECOVERY_MAXATTEMPTS"]["value"]), 2)
        lease = duration(media["FRAMORYX_COORDINATION_LEASEDURATION"]["value"])
        renewal = duration(self.settings["FRAMORYX_PROCESSING_RENEW_INTERVAL"])
        margin = duration(self.settings["FRAMORYX_PROCESSING_LEASE_MARGIN"])
        request = duration(self.settings["FRAMORYX_COORDINATION_REQUEST_TIMEOUT"])
        self.assertLess(renewal + request + margin, lease)


if __name__ == "__main__":
    unittest.main()
