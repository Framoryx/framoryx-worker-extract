#!/usr/bin/env python3
import argparse
import base64
import importlib.util
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys

SPEC = importlib.util.spec_from_file_location("coordinated_flow", Path(__file__).with_name("check-coordinated-flow.py"))
CORE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CORE)

REPOSITORY = Path(__file__).resolve().parents[2]
NAMESPACE = "framoryx-coordinated"
RESOURCES = REPOSITORY / "deploy/k8s/coordinated/resources.json"
CLUSTER_CONFIG = REPOSITORY / "deploy/kind/cluster.yaml"
GRAFANA = [REPOSITORY / "deploy/k8s/local/grafana-deployment.yaml", REPOSITORY / "deploy/k8s/local/grafana-service.yaml"]
WORKER_PLACEHOLDER = "framoryx-worker-extract:coordinated"
MEDIA_PLACEHOLDER = "framoryx-srv-media:coordinated"
WORKER_DEPLOYMENT = "worker-extract"
WORKER_BINARY = "/usr/local/bin/framoryx-worker-extract"
NODE_LABEL = "io.x-k8s.kind.cluster"
SECURED = {"media": "media", WORKER_DEPLOYMENT: "worker"}


def encode(data):
    return base64.b64encode(data).decode()


class Harness(CORE.Harness):
    def __init__(self, args):
        super().__init__(args)
        self.cluster = "framoryx-coord-" + self.run_id[:12]
        self.context = "kind-" + self.cluster
        self.kubeconfig = self.root / "kubeconfig"
        self.cluster_owned = False
        self.created_tags = []
        self.worker_tag = "framoryx-worker-extract:coord-" + self.run_id[:12]
        self.media_tag = "framoryx-srv-media:coord-" + self.run_id[:12]
        self.worker_deployment = None
        self.queue = "framoryx.extraction.requests"
        self.quarantine = "framoryx.extraction.quarantine"

    def run(self, args, *, data=b"", timeout=60, check=True):
        return CORE.command(args, data=data, timeout=timeout, check=check)

    def kubectl(self, *args, data=b"", timeout=60, check=True, namespaced=True):
        base = ["kubectl", "--kubeconfig", str(self.kubeconfig), "--context", self.context, "--request-timeout=" + str(min(timeout, 30)) + "s"]
        if namespaced:
            base += ["--namespace", NAMESPACE]
        return self.run(base + list(args), data=data, timeout=timeout, check=check)

    def require_tools(self):
        for tool in ["docker", "kind", "kubectl", "openssl", "keytool"]:
            if shutil.which(tool) is None:
                raise CORE.ValidationError("Ferramenta obrigatória ausente: " + tool)
        self.run(["docker", "info"], timeout=30)

    def render_video(self):
        frames = b"".join(self.smoke.solid_png(color) for color in self.smoke.FRAME_COLORS)
        name = "framoryx-coordinated-ffmpeg-" + self.run_id
        if self.run(["docker", "container", "inspect", name], check=False).returncode == 0:
            raise CORE.ValidationError("Nome de container já existente")
        self.containers.append(name)
        args = ["docker", "run", "--rm", "-i", "--name", name, "--label", CORE.LABEL + "=" + self.run_id,
                "--network", "none", "--read-only", "--user", "65532:65532", "--entrypoint", "/usr/bin/ffmpeg",
                self.args.worker_image, "-nostdin", "-v", "error", "-f", "png_pipe", "-framerate", "4", "-c:v", "png",
                "-i", "pipe:0", "-c:v", "ffv1", "-f", "matroska", "pipe:1"]
        if os.environ.get("GITHUB_RUN_ID"):
            args[args.index("--network"):args.index("--network")] = ["--label", "framoryx.ci-run=" + os.environ["GITHUB_RUN_ID"] + "-" + os.environ.get("GITHUB_RUN_ATTEMPT", "1")]
        video = self.run(args, data=frames, timeout=120).stdout
        if not video.startswith(self.smoke.MATROSKA_MAGIC):
            raise CORE.ValidationError("Vídeo de fixture não é Matroska")
        self.video = video

    def create_cluster(self):
        existing = self.run(["kind", "get", "clusters"], timeout=30).stdout.decode().split()
        if self.cluster in existing:
            raise CORE.ValidationError("Nome de cluster já existente; nenhum recurso alterado")
        if self.args.report_dir:
            report = Path(self.args.report_dir)
            report.mkdir(parents=True, exist_ok=True)
            (report / "cluster-name.txt").write_text(self.cluster + "\n")
        self.cluster_owned = True
        self.run(["kind", "create", "cluster", "--name", self.cluster, "--config", str(CLUSTER_CONFIG),
                  "--kubeconfig", str(self.kubeconfig), "--wait", "180s"], timeout=300)

    def load_images(self):
        for source, tag in [(self.args.worker_image, self.worker_tag), (self.args.media_image, self.media_tag)]:
            if self.run(["docker", "image", "inspect", tag], check=False).returncode == 0:
                raise CORE.ValidationError("Tag de imagem do laboratório já existente")
            self.run(["docker", "image", "inspect", source])
            self.run(["docker", "tag", source, tag])
            self.created_tags.append(tag)
            self.run(["kind", "load", "docker-image", tag, "--name", self.cluster], timeout=300)
        for image in [self.args.postgres_image, self.args.rabbitmq_image]:
            if self.run(["docker", "image", "inspect", image], check=False).returncode == 0:
                self.run(["kind", "load", "docker-image", image, "--name", self.cluster], timeout=300)

    def secrets(self):
        pki = self.root / "pki"
        uri = "amqp://framoryx:" + self.password + "@rabbitmq:5672/"
        objects = [
            {"metadata": {"name": "media-tls"}, "data": {"server.p12": encode((pki / "server.p12").read_bytes()), "trust.p12": encode((pki / "trust.p12").read_bytes())}},
            {"metadata": {"name": "worker-tls"}, "data": {name: encode((pki / name).read_bytes()) for name in ["ca.pem", "client.pem", "client.key"]}},
            {"metadata": {"name": "lab-credentials"}, "stringData": {"database-password": self.password, "broker-password": self.password, "worker-broker-uri": uri, "tls-store-password": self.password}},
        ]
        for secret in objects:
            secret.update({"apiVersion": "v1", "kind": "Secret", "type": "Opaque"})
            secret["metadata"]["namespace"] = NAMESPACE
            self.kubectl("create", "-f", "-", data=json.dumps(secret).encode())

    def fixture(self):
        config = {"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "video-fixture", "namespace": NAMESPACE}, "binaryData": {"video.mkv": encode(self.video)}}
        self.kubectl("create", "-f", "-", data=json.dumps(config).encode())

    def resources(self):
        document = json.loads(RESOURCES.read_text())
        if document.get("kind") != "List" or not isinstance(document.get("items"), list):
            raise CORE.ValidationError("Manifesto coordenado deve ser uma List")
        images = {WORKER_PLACEHOLDER: self.worker_tag, MEDIA_PLACEHOLDER: self.media_tag}
        named = {"postgres": self.args.postgres_image, "rabbitmq": self.args.rabbitmq_image}
        namespaces, deferred, applied = [], None, []
        for item in document["items"]:
            spec = item.get("spec", {}).get("template", {}).get("spec", {})
            for container in spec.get("containers", []) + spec.get("initContainers", []):
                if container.get("image") in images:
                    container["image"] = images[container["image"]]
                elif container.get("name") in named:
                    container["image"] = named[container["name"]]
            if item.get("kind") == "Namespace":
                namespaces.append(item)
            elif item.get("kind") == "Deployment" and item.get("metadata", {}).get("name") == WORKER_DEPLOYMENT:
                deferred = item
            else:
                applied.append(item)
        if deferred is None:
            raise CORE.ValidationError("Deployment do worker ausente no manifesto")
        return namespaces, applied, deferred

    def apply(self, items):
        self.kubectl("apply", "-f", "-", data=json.dumps({"apiVersion": "v1", "kind": "List", "items": items}).encode(), timeout=120)

    def rollout(self, name, seconds):
        self.kubectl("rollout", "status", "deployment/" + name, "--timeout=" + str(seconds) + "s", timeout=seconds + 30)

    def port_forward(self, role, service, target):
        port = CORE.free_port()
        args = ["kubectl", "--kubeconfig", str(self.kubeconfig), "--context", self.context, "--namespace", NAMESPACE,
                "port-forward", "--address", "127.0.0.1", "service/" + service, str(port) + ":" + str(target)]
        self.start(role, args, dict(os.environ))
        return port

    def sql(self, text):
        result = self.kubectl("exec", "-i", "deployment/postgres", "-c", "postgres", "--", "psql", "-X", "-v", "ON_ERROR_STOP=1",
                              "-U", "framoryx", "-d", "framoryx", "-At", data=text.encode())
        return result.stdout.decode().strip()

    def run_worker(self, args, data=b""):
        return self.kubectl("exec", "-i", "deployment/" + WORKER_DEPLOYMENT, "-c", "worker", "--", WORKER_BINARY, *args, data=data, timeout=120)

    def workspace_is_empty(self):
        listing = self.kubectl("exec", "deployment/" + WORKER_DEPLOYMENT, "-c", "worker", "--", "find", "/work", "-mindepth", "1", "-print")
        return listing.stdout.strip() == b""

    def events(self, event):
        output = self.kubectl("logs", "deployment/" + WORKER_DEPLOYMENT, "-c", "worker", "--tail=-1").stdout.decode(errors="replace")
        entries = []
        for line in output.splitlines():
            try:
                entry = json.loads(line)
            except json.JSONDecodeError:
                raise CORE.ValidationError("Worker emitiu log fora do padrão JSON") from None
            if not isinstance(entry, dict):
                raise CORE.ValidationError("Log JSON do worker não é objeto")
            if entry.get("event") == event:
                entries.append(entry)
        return entries

    def verify_security(self):
        for deployment, container_name in SECURED.items():
            selector = json.loads(self.kubectl("get", "deployment", deployment, "-o", "json").stdout)["spec"]["selector"]["matchLabels"]
            labels = ",".join(key + "=" + value for key, value in sorted(selector.items()))
            pods = json.loads(self.kubectl("get", "pods", "-l", labels, "-o", "json").stdout)["items"]
            if not pods:
                raise CORE.ValidationError("Pod ausente para verificação de segurança")
            for pod in pods:
                spec = pod["spec"]
                if spec.get("automountServiceAccountToken") is not False:
                    raise CORE.ValidationError("Pod monta token de service account")
                pod_context = spec.get("securityContext", {})
                container = next((item for item in spec["containers"] if item["name"] == container_name), None)
                if container is None:
                    raise CORE.ValidationError("Container esperado ausente no pod")
                context = container.get("securityContext", {})
                user = context.get("runAsUser", pod_context.get("runAsUser"))
                non_root = context.get("runAsNonRoot", pod_context.get("runAsNonRoot"))
                if user != 65532 or non_root is not True or context.get("readOnlyRootFilesystem") is not True or \
                        context.get("allowPrivilegeEscalation") is not False or "ALL" not in context.get("capabilities", {}).get("drop", []):
                    raise CORE.ValidationError("Contexto de segurança do pod não atende ao exigido")
        services = json.loads(self.kubectl("get", "services", "-o", "json").stdout)["items"]
        if any(service["spec"].get("type", "ClusterIP") != "ClusterIP" for service in services):
            raise CORE.ValidationError("Serviço exposto fora do cluster")
        if json.loads(self.kubectl("get", "ingresses", "-o", "json").stdout)["items"]:
            raise CORE.ValidationError("Ingress inesperado no laboratório")

    def prepare(self):
        self.require_tools()
        self.pki()
        self.render_video()
        self.create_cluster()
        self.load_images()
        namespaces, applied, deferred = self.resources()
        if namespaces:
            self.apply(namespaces)
        else:
            self.kubectl("create", "namespace", NAMESPACE, namespaced=False)
        self.secrets()
        self.fixture()
        self.apply(applied)
        for path in GRAFANA:
            self.kubectl("apply", "-f", str(path), timeout=120)
        self.rollout("grafana", 420)
        for name in ["postgres", "rabbitmq", "media"]:
            self.rollout(name, 180)
        self.base_url = "https://127.0.0.1:" + str(self.port_forward("media-forward", "media", 8443))
        self.rabbit_url = "http://127.0.0.1:" + str(self.port_forward("rabbit-forward", "rabbitmq", 15672))
        CORE.wait_until(lambda: self.api("lookup", {"jobId": "not-present"})[0] == 404, "serviço de mídia e TLS mútuo no cluster", timeout=120, processes=self.monitored_processes())
        CORE.wait_until(lambda: self.rabbit("GET", "/api/overview"), "RabbitMQ no cluster", timeout=90, processes=self.monitored_processes())
        self.rabbit("PUT", "/api/queues/%2F/" + self.quarantine, {"durable": True, "auto_delete": False, "arguments": {}})
        self.sql("INSERT INTO media_videos VALUES ('video','owner','videos-local','video.mkv',NULL,1700000000,0,3600,0);")
        self.seed_job("normal")
        self.initial_message = self.dispatch("normal")
        print("Outbox real publicou o aviso antes da inicialização do worker no cluster.", flush=True)
        self.apply([deferred])
        self.rollout(WORKER_DEPLOYMENT, 180)
        CORE.wait_until(lambda: self.rabbit("GET", "/api/queues/%2F/" + self.queue).get("consumers") == 1, "consumidor conectado no cluster", processes=self.monitored_processes())
        self.verify_security()

    def diagnostics(self):
        if not self.cluster_owned or not self.kubeconfig.exists():
            return []
        failures = []
        commands = {"kind-pods.log": ["get", "pods,deployments,services,events", "-o", "wide"]}
        for name in ["postgres", "rabbitmq", "media", WORKER_DEPLOYMENT, "grafana"]:
            commands["kind-" + name + ".log"] = ["logs", "deployment/" + name, "--all-containers", "--prefix", "--tail=-1"]
        for file_name, args in commands.items():
            try:
                result = self.kubectl(*args, timeout=60, check=False)
                (self.root / file_name).write_bytes(result.stdout + result.stderr)
            except (OSError, CORE.ValidationError):
                failures.append("Não foi possível coletar diagnóstico do cluster")
        return failures

    def delete_cluster(self):
        if not self.cluster_owned:
            return []
        failures = []
        try:
            self.run(["kind", "delete", "cluster", "--name", self.cluster, "--kubeconfig", str(self.kubeconfig)], timeout=180)
        except (OSError, CORE.ValidationError, subprocess.SubprocessError):
            failures.append("Remoção do cluster pelo kind falhou; removendo somente nós próprios")
        try:
            nodes = self.run(["docker", "ps", "-aq", "--filter", "label=" + NODE_LABEL + "=" + self.cluster], timeout=30).stdout.decode().split()
            for node in nodes:
                self.run(["docker", "rm", "--force", "--volumes", node], timeout=60, check=False)
            if self.run(["docker", "ps", "-aq", "--filter", "label=" + NODE_LABEL + "=" + self.cluster], timeout=30).stdout.decode().split():
                failures.append("Nós do cluster próprio permaneceram presentes")
        except (OSError, CORE.ValidationError, subprocess.SubprocessError):
            failures.append("Não foi possível confirmar a remoção dos nós próprios")
        return failures

    def remove_tags(self):
        failures = []
        for tag in reversed(self.created_tags):
            try:
                self.run(["docker", "image", "rm", tag], timeout=60)
            except CORE.ValidationError:
                failures.append("Tag de imagem do laboratório permaneceu presente")
        return failures

    def cleanup(self):
        failures = []
        for step in [self.diagnostics, self.delete_cluster, self.remove_tags]:
            try:
                failures += step()
            except (OSError, CORE.ValidationError, subprocess.SubprocessError):
                failures.append("Etapa de encerramento falhou; limpeza continua")
        try:
            super().cleanup()
        except (OSError, CORE.ValidationError) as error:
            failures.append(str(error))
        if failures:
            raise CORE.ValidationError("; ".join(failures))
        print("Cluster, tags próprias, port-forwards e PKI do laboratório removidos.")


def main(argv=None):
    parser = argparse.ArgumentParser()
    parser.add_argument("--worker-image", required=True)
    parser.add_argument("--media-image", required=True)
    parser.add_argument("--postgres-image", default="postgres:18-alpine")
    parser.add_argument("--rabbitmq-image", default="rabbitmq:4.4.1-management-alpine")
    parser.add_argument("--report-dir")
    args = parser.parse_args(argv)
    previous = {sig: signal.signal(sig, CORE.interrupted) for sig in [signal.SIGINT, signal.SIGTERM]}
    harness = None
    result = 0
    try:
        harness = Harness(args)
        harness.prepare()
        harness.scenarios()
    except (CORE.ValidationError, OSError, subprocess.SubprocessError, CORE.Interrupted, KeyError, ValueError) as error:
        print("Validação coordenada no Kubernetes reprovada: " + str(error), file=sys.stderr)
        result = 1
    finally:
        for sig in previous:
            signal.signal(sig, signal.SIG_IGN)
        try:
            if harness is not None:
                harness.cleanup()
        except (CORE.ValidationError, OSError) as error:
            print("Falha no encerramento do laboratório Kubernetes: " + str(error), file=sys.stderr)
            result = 1
        for sig, handler in previous.items():
            signal.signal(sig, handler)
    return result


if __name__ == "__main__":
    sys.exit(main())
