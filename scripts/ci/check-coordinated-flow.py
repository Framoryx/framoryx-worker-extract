#!/usr/bin/env python3
import argparse
import base64
import datetime
import importlib.util
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

LABEL = "framoryx.validation.coordinated"
IDENTITY = "spiffe://framoryx.local/worker-test"


class ValidationError(Exception):
    pass


class Interrupted(BaseException):
    pass


def command(args, *, data=b"", env=None, timeout=60, check=True):
    try:
        result = subprocess.run(args, input=data, capture_output=True, env=env, timeout=timeout, check=False)
    except subprocess.TimeoutExpired:
        raise ValidationError("Prazo excedido pelo comando: " + Path(args[0]).name) from None
    if check and result.returncode:
        raise ValidationError("Comando de validação falhou: " + Path(args[0]).name)
    return result


def wait_until(check, description, timeout=60, processes=()):
    deadline = time.monotonic() + timeout
    last_failure = ""
    while time.monotonic() < deadline:
        for process in processes:
            if process.poll() is not None:
                raise ValidationError("Processo encerrou antes de " + description)
        try:
            result = check()
            if result:
                return result
        except (OSError, urllib.error.URLError, ValidationError) as error:
            last_failure = type(error).__name__
            if isinstance(error, urllib.error.URLError) and isinstance(error.reason, ssl.SSLCertVerificationError):
                last_failure += ": " + error.reason.verify_message
        time.sleep(0.2)
    raise ValidationError("Prazo excedido: " + description + (" (" + last_failure + ")" if last_failure else ""))


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def interrupted(signum, frame):
    raise Interrupted("Execução interrompida")


class Harness:
    def __init__(self, args):
        self.args = args
        self.run_id = uuid.uuid4().hex
        self.containers = []
        self.processes = []
        self.handles = []
        self.password = uuid.uuid4().hex
        self.headers = {"x-correlation-id": str(uuid.uuid4()), "x-journal-id": str(uuid.uuid4()), "x-session-id": str(uuid.uuid4())}
        self.headers["traceparent"] = "00-" + uuid.uuid4().hex + "-" + uuid.uuid4().hex[:16] + "-01"
        spec = importlib.util.spec_from_file_location("extraction_smoke", Path(__file__).with_name("check-extraction.py"))
        self.smoke = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.smoke)
        self.root = Path(tempfile.mkdtemp(prefix="framoryx-coordinated-"))

    def container(self, role, image, ports, environment):
        name = "framoryx-coordinated-" + role + "-" + self.run_id
        if command(["docker", "container", "inspect", name], check=False).returncode == 0:
            raise ValidationError("Nome de container já existente")
        self.containers.append(name)
        args = ["docker", "create", "--name", name, "--label", LABEL + "=" + self.run_id]
        if os.environ.get("GITHUB_RUN_ID"):
            args += ["--label", "framoryx.ci-run=" + os.environ["GITHUB_RUN_ID"] + "-" + os.environ.get("GITHUB_RUN_ATTEMPT", "1")]
        for port in ports:
            args += ["--publish", "127.0.0.1::" + str(port)]
        for key, value in environment.items():
            args += ["--env", key + "=" + value]
        command(args + [image], timeout=180)
        command(["docker", "start", name])
        result = {}
        for port in ports:
            address = command(["docker", "port", name, str(port) + "/tcp"]).stdout.decode().strip()
            if not address.startswith("127.0.0.1:"):
                raise ValidationError("Porta do laboratório não está limitada a loopback")
            result[port] = int(address.rsplit(":", 1)[1])
        return name, result

    def start(self, role, args, environment):
        stdout = (self.root / (role + ".stdout.log")).open("wb")
        stderr = (self.root / (role + ".stderr.log")).open("wb")
        self.handles += [stdout, stderr]
        process = subprocess.Popen(args, stdin=subprocess.DEVNULL, stdout=stdout, stderr=stderr, env=environment, start_new_session=True)
        self.processes.append(process)
        return process

    def monitored_processes(self):
        return self.processes

    def run_worker(self, args, data=b""):
        return command([self.args.worker, *args], data=data, env=self.local_env)

    def workspace_is_empty(self):
        return not any((self.root / "scratch").iterdir())

    def sql(self, text):
        result = command(["docker", "exec", "-i", self.postgres, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "framoryx", "-d", "framoryx", "-At"], data=text.encode())
        return result.stdout.decode().strip()

    def api(self, operation, body):
        data = json.dumps(body).encode()
        request = urllib.request.Request(self.base_url + "/internal/v1/extraction-coordination/" + operation, data=data, headers={"Content-Type": "application/json"}, method="POST")
        try:
            with urllib.request.urlopen(request, context=self.tls, timeout=10) as response:
                return response.status, json.load(response)
        except urllib.error.HTTPError as error:
            return error.code, json.load(error)

    def rabbit(self, method, path, body=None):
        auth = base64.b64encode(("framoryx:" + self.password).encode()).decode()
        request = urllib.request.Request(self.rabbit_url + path, data=None if body is None else json.dumps(body).encode(), headers={"Authorization": "Basic " + auth, "Content-Type": "application/json"}, method=method)
        with urllib.request.urlopen(request, timeout=10) as response:
            data = response.read()
            return json.loads(data) if data else None

    def pki(self):
        pki = self.root / "pki"
        pki.mkdir(mode=0o700)
        command(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=Framoryx validation CA", "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign,cRLSign", "-keyout", str(pki / "ca.key"), "-out", str(pki / "ca.pem")])
        for role, extensions in [("server", "subjectAltName=IP:127.0.0.1,DNS:localhost,DNS:media\nextendedKeyUsage=serverAuth\n"), ("client", "subjectAltName=URI:" + IDENTITY + "\nextendedKeyUsage=clientAuth\n")]:
            extension = pki / (role + ".ext")
            extension.write_text("basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n" + extensions)
            command(["openssl", "req", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=" + role, "-keyout", str(pki / (role + ".key")), "-out", str(pki / (role + ".csr"))])
            command(["openssl", "x509", "-req", "-in", str(pki / (role + ".csr")), "-CA", str(pki / "ca.pem"), "-CAkey", str(pki / "ca.key"), "-CAcreateserial", "-days", "1", "-extfile", str(extension), "-out", str(pki / (role + ".pem"))])
        command(["openssl", "pkcs12", "-export", "-name", "server", "-inkey", str(pki / "server.key"), "-in", str(pki / "server.pem"), "-certfile", str(pki / "ca.pem"), "-out", str(pki / "server.p12"), "-passout", "pass:" + self.password])
        command(["keytool", "-importcert", "-noprompt", "-alias", "ca", "-file", str(pki / "ca.pem"), "-keystore", str(pki / "trust.p12"), "-storetype", "PKCS12", "-storepass", self.password])
        self.tls = ssl.create_default_context(cafile=str(pki / "ca.pem"))
        self.tls.load_cert_chain(str(pki / "client.pem"), str(pki / "client.key"))
        return pki

    def prepare(self):
        for tool in ["docker", "java", "keytool", "openssl"]:
            if shutil.which(tool) is None:
                raise ValidationError("Ferramenta obrigatória ausente: " + tool)
        java = command(["java", "-version"])
        if '"25' not in (java.stdout + java.stderr).decode():
            raise ValidationError("O laboratório exige Java 25")
        command(["docker", "info"])
        pki = self.pki()
        self.postgres, postgres_ports = self.container("postgres", self.args.postgres_image, [5432], {"POSTGRES_USER": "framoryx", "POSTGRES_PASSWORD": self.password, "POSTGRES_DB": "framoryx"})
        self.broker, broker_ports = self.container("rabbit", self.args.rabbitmq_image, [5672, 15672], {"RABBITMQ_DEFAULT_USER": "framoryx", "RABBITMQ_DEFAULT_PASS": self.password})
        wait_until(lambda: command(["docker", "exec", self.postgres, "pg_isready", "-U", "framoryx"], check=False).returncode == 0, "PostgreSQL pronto")
        self.rabbit_url = "http://127.0.0.1:" + str(broker_ports[15672])
        wait_until(lambda: self.rabbit("GET", "/api/overview"), "RabbitMQ pronto", timeout=90)
        self.queue = "framoryx.extraction.requests"
        self.quarantine = "framoryx.extraction.quarantine"
        self.rabbit("PUT", "/api/queues/%2F/" + self.quarantine, {"durable": True, "auto_delete": False, "arguments": {}})
        port = free_port()
        self.base_url = "https://127.0.0.1:" + str(port)
        environment = dict(os.environ, DATABASE_URL="jdbc:postgresql://127.0.0.1:" + str(postgres_ports[5432]) + "/framoryx", DATABASE_USERNAME="framoryx", DATABASE_PASSWORD=self.password, RABBIT_MQ_HOST="127.0.0.1", RABBIT_MQ_PORT=str(broker_ports[5672]), RABBIT_MQ_USERNAME="framoryx", RABBIT_MQ_PASSWORD=self.password, OUTBOX_RELAY_ENABLED="true", OUTBOX_POLL_INTERVAL="100ms", OUTBOX_CLAIM_DURATION="15s", OUTBOX_RETRY_DELAY="1s")
        options = {"server.address": "127.0.0.1", "server.port": str(port), "server.ssl.enabled": "true", "server.ssl.key-store": str(pki / "server.p12"), "server.ssl.key-store-password": self.password, "server.ssl.key-store-type": "PKCS12", "server.ssl.trust-store": str(pki / "trust.p12"), "server.ssl.trust-store-password": self.password, "server.ssl.trust-store-type": "PKCS12", "server.ssl.client-auth": "need", "framoryx.coordination.enabled": "true", "framoryx.coordination.lease-duration": "3s", "framoryx.coordination.archive-bucket": "archives-local", "framoryx.coordination.http.enabled": "true", "framoryx.coordination.http.outcomes-enabled": "true", "framoryx.coordination.http.executors[0]": IDENTITY, "framoryx.coordination.recovery.enabled": "true", "framoryx.coordination.recovery.max-attempts": "2"}
        self.media = self.start("media", ["java", "-jar", self.args.media_jar] + ["--" + key + "=" + value for key, value in options.items()], environment)
        wait_until(lambda: self.api("lookup", {"jobId": "not-present"})[0] == 404, "serviço de mídia e TLS mútuo", timeout=120, processes=[self.media])
        print("Serviço de mídia pronto com TLS mútuo validado.", flush=True)
        self.local_env = dict(os.environ, FRAMORYX_PROFILE="local", FRAMORYX_LOCAL_STORAGE_ROOT=str(self.root / "storage"))
        frames = b"".join(self.smoke.solid_png(color) for color in self.smoke.FRAME_COLORS)
        self.video = command([self.args.ffmpeg, "-nostdin", "-v", "error", "-f", "png_pipe", "-framerate", "4", "-c:v", "png", "-i", "pipe:0", "-c:v", "ffv1", "-f", "matroska", "pipe:1"], data=frames).stdout
        command([self.args.worker, "local-storage", "import-source", "--bucket", "videos-local", "--key", "video.mkv"], data=self.video, env=self.local_env)
        (self.root / "scratch").mkdir()
        worker_env = dict(self.local_env, FRAMORYX_CONSUMER_ENABLED="true", FRAMORYX_BROKER_URL="amqp://framoryx:" + self.password + "@127.0.0.1:" + str(broker_ports[5672]) + "/", FRAMORYX_BROKER_QUEUE=self.queue, FRAMORYX_BROKER_QUARANTINE_QUEUE=self.quarantine, FRAMORYX_BROKER_CONSUMER_TAG="validation-" + self.run_id, FRAMORYX_BROKER_RETRY_DELAY="1s", FRAMORYX_BROKER_DIAL_TIMEOUT="5s", FRAMORYX_BROKER_PUBLISH_TIMEOUT="5s", FRAMORYX_BROKER_ACK_TIMEOUT="2m", FRAMORYX_COORDINATION_BASE_URL=self.base_url, FRAMORYX_COORDINATION_REQUEST_TIMEOUT="1s", FRAMORYX_COORDINATION_MAX_RESPONSE_BYTES="65536", FRAMORYX_COORDINATION_CA_FILE=str(pki / "ca.pem"), FRAMORYX_COORDINATION_CERT_FILE=str(pki / "client.pem"), FRAMORYX_COORDINATION_KEY_FILE=str(pki / "client.key"), FRAMORYX_FFMPEG_EXECUTABLE=self.args.ffmpeg, FRAMORYX_FFPROBE_EXECUTABLE=self.args.ffprobe, FRAMORYX_PROCESSING_WORKSPACE=str(self.root / "scratch"), FRAMORYX_PROCESSING_MAX_INPUT_BYTES="16777216", FRAMORYX_PROCESSING_MAX_FRAMES="100", FRAMORYX_PROCESSING_TIMEOUT="30s", FRAMORYX_PROCESSING_RENEW_INTERVAL="500ms", FRAMORYX_PROCESSING_LEASE_MARGIN="250ms", FRAMORYX_RECONCILIATION_TIMEOUT="5s", FRAMORYX_RECONCILIATION_RETRY_INTERVAL="100ms", OTEL_EXPORTER_OTLP_ENDPOINT="http://127.0.0.1:1", OTEL_EXPORTER_OTLP_TIMEOUT="100", OTEL_BSP_SCHEDULE_DELAY="100", OTEL_METRIC_EXPORT_INTERVAL="1000")
        self.sql("INSERT INTO media_videos VALUES ('video','owner','videos-local','video.mkv',NULL,1700000000,0,3600,0);")
        self.seed_job("normal")
        self.initial_message = self.dispatch("normal")
        print("Outbox real publicou o aviso antes da inicialização do consumidor.", flush=True)
        self.worker = self.start("worker", [self.args.worker], worker_env)
        wait_until(lambda: self.rabbit("GET", "/api/queues/%2F/" + self.queue).get("consumers") == 1, "consumidor conectado", processes=self.monitored_processes())

    def seed_job(self, job):
        self.sql("BEGIN; INSERT INTO extraction_jobs (id,video_id,requested_by,requested_at_seconds,requested_at_nanos,mode,image_format,frame_interval_seconds,frame_interval_nanos) VALUES ('" + job + "','video','owner',1700000000,0,'sampling','png',0,500000000); INSERT INTO extraction_segments VALUES ('" + job + "',0,0,0,1,0); COMMIT;")

    def dispatch(self, job):
        message = str(uuid.uuid4())
        self.sql("INSERT INTO extraction_dispatch_intents (message_id,job_id,created_at_seconds,created_at_nanos,context_version,correlation_id,journal_id,session_id,traceparent) VALUES ('" + message + "','" + job + "',1700000000,0,1,'" + self.headers["x-correlation-id"] + "','" + self.headers["x-journal-id"] + "','" + self.headers["x-session-id"] + "','" + self.headers["traceparent"] + "');")
        wait_until(lambda: self.sql("SELECT count(*) FROM extraction_dispatch_intents WHERE message_id='" + message + "' AND published_at IS NOT NULL") == "1", "publicação real da outbox", processes=self.monitored_processes())
        return message

    def publish(self, job, message, invalid=False):
        properties = {"message_id": message, "type": "framoryx.extraction.requested.v1", "content_type": "application/json", "content_encoding": "UTF-8", "delivery_mode": 2, "headers": self.headers}
        result = self.rabbit("POST", "/api/exchanges/%2F/amq.default/publish", {"properties": properties, "routing_key": self.queue, "payload": "inválido" if invalid else json.dumps({"schemaVersion": 1, "jobId": job}), "payload_encoding": "string"})
        if result != {"routed": True}:
            raise ValidationError("Publicação de fixture não foi roteada")

    def events(self, event):
        for handle in self.handles:
            handle.flush()
        entries = []
        for path in self.root.glob("worker.*.log"):
            for line in path.read_text(errors="replace").splitlines():
                try:
                    entry = json.loads(line)
                except json.JSONDecodeError:
                    raise ValidationError("Worker emitiu log fora do padrão JSON") from None
                if not isinstance(entry, dict):
                    raise ValidationError("Log JSON do worker não é objeto")
                if entry.get("event") == event:
                    entries.append(entry)
        return entries

    def acknowledged(self, count):
        wait_until(lambda: len(self.events("worker.delivery.acknowledged")) >= count, "ACK após estado persistido", processes=self.monitored_processes())
        wait_until(lambda: all(self.rabbit("GET", "/api/queues/%2F/" + self.queue).get(key, -1) == 0 for key in ["messages_ready", "messages_unacknowledged"]), "fila original sem entregas pendentes", processes=self.monitored_processes())

    def completed(self, job):
        def check():
            status, body = self.api("lookup", {"jobId": job})
            return body if status == 200 and body.get("kind") == "completed" else None
        completion = wait_until(check, "conclusão persistida de " + job, processes=self.monitored_processes())
        if self.sql("SELECT count(*) FROM execution_outcomes WHERE job_id='" + job + "' AND kind='completed'") != "1":
            raise ValidationError("Conclusão não encontrada no PostgreSQL")
        result = completion["result"]
        archive = result["archive"]
        args = ["local-storage", "get-archive", "--bucket", archive["bucket"], "--key", archive["key"]]
        if archive.get("versionId"):
            args += ["--version", archive["versionId"]]
        data = self.run_worker(args).stdout
        self.smoke.validate_archive(data, "png", 2)
        if result["frameCount"] != 2 or result["archiveSizeBytes"] != len(data):
            raise ValidationError("Medidas persistidas divergem do ZIP real")
        if self.run_worker(["local-storage", "get-source", "--bucket", "videos-local", "--key", "video.mkv"]).stdout != self.video:
            raise ValidationError("Origem alterada")
        return completion, data

    def acquire(self, job):
        status, body = self.api("acquire", {"jobId": job, "acquisitionKey": str(uuid.uuid4())})
        if status != 200 or body.get("kind") != "active":
            raise ValidationError("Aquisição de fixture não autorizada")
        return body

    def expire(self, job):
        wait_until(lambda: self.sql("SELECT count(*) FROM extraction_jobs j JOIN execution_reservations r ON r.id=j.current_attempt_id WHERE j.id='" + job + "' AND r.lease_expires_at <= clock_timestamp()") == "1", "expiração real pelo relógio PostgreSQL", timeout=10)

    def scenarios(self):
        message = self.initial_message
        original, data = self.completed("normal")
        self.acknowledged(1)
        self.publish("normal", message)
        self.acknowledged(2)
        repeated, repeated_data = self.completed("normal")
        if repeated != original or data != repeated_data or self.sql("SELECT count(*) FROM execution_reservations WHERE job_id='normal'") != "1":
            raise ValidationError("Duplicata criou nova tentativa ou alterou o resultado")
        self.publish("unused", str(uuid.uuid4()), invalid=True)
        wait_until(lambda: len(self.events("worker.delivery.quarantined")) == 1, "quarentena confirmada", processes=self.monitored_processes())
        parked = self.rabbit("POST", "/api/queues/%2F/" + self.quarantine + "/get", {"count": 1, "ackmode": "ack_requeue_true", "encoding": "auto"})
        if len(parked) != 1 or parked[0]["payload"] != "inválido" or parked[0]["properties"].get("delivery_mode") != 2:
            raise ValidationError("Mensagem inválida não foi preservada na quarentena")
        self.acknowledged(2)
        self.seed_job("recovery")
        old = self.acquire("recovery")
        renewed_status, renewed = self.api("renew", {"jobId": "recovery", "attemptId": old["job"]["attemptId"]})
        if renewed_status != 200 or renewed.get("kind") != "active" or datetime.datetime.fromisoformat(renewed["leaseExpiresAt"].replace("Z", "+00:00")) < datetime.datetime.fromisoformat(old["leaseExpiresAt"].replace("Z", "+00:00")):
            raise ValidationError("Renovação real não reconheceu a tentativa autorizada")
        self.expire("recovery")
        self.dispatch("recovery")
        new, _ = self.completed("recovery")
        self.acknowledged(3)
        if self.sql("SELECT count(*) FROM execution_reservations WHERE job_id='recovery'") != "2" or old["destination"] == new["result"]["archive"]:
            raise ValidationError("Recuperação não criou tentativa e destino exclusivos")
        old_result = {"jobId": "recovery", "videoId": "video", "attemptId": old["job"]["attemptId"], "archive": old["destination"], "frameCount": 2, "archiveSizeBytes": 1, "processingDurationNs": 1}
        if self.api("complete", old_result)[0] != 409:
            raise ValidationError("Resultado obsoleto foi aceito")
        self.seed_job("exhaustion")
        for _ in range(2):
            self.acquire("exhaustion")
            self.expire("exhaustion")
        self.dispatch("exhaustion")
        wait_until(lambda: self.api("lookup", {"jobId": "exhaustion"})[1].get("kind") == "failed", "exhaustão durável", processes=self.monitored_processes())
        self.acknowledged(4)
        if self.sql("SELECT count(*) FROM execution_outcomes WHERE job_id='exhaustion' AND kind='failed' AND failure_code='attempts_exhausted'") != "1" or self.sql("SELECT count(*) FROM execution_reservations WHERE job_id='exhaustion'") != "2":
            raise ValidationError("Exhaustão não foi persistida ou excedeu o máximo")
        if self.sql("SELECT count(*) FROM execution_outcomes WHERE job_id='exhaustion' AND kind='completed'") != "0":
            raise ValidationError("Exhaustão publicou conclusão")
        for event in ["worker.delivery.acknowledged", "worker.delivery.quarantined"]:
            for entry in self.events(event):
                for header, field in [("x-correlation-id", "correlationId"), ("x-journal-id", "journalId"), ("x-session-id", "sessionId")]:
                    if entry.get(field) != self.headers[header]:
                        raise ValidationError("Log de settlement perdeu identificador de jornada")
                if not entry.get("requestId"):
                    raise ValidationError("Log de settlement sem requestId")
        if not self.workspace_is_empty():
            raise ValidationError("Workspace contém arquivos residuais")
        print("Coordenação real aprovada: outbox → RabbitMQ → worker → PostgreSQL/ZIP, duplicata, quarentena, lease expirado e máximo de tentativas.")

    def cleanup(self):
        failures = []
        for process in reversed(self.processes):
            if process.poll() is None:
                try:
                    os.killpg(process.pid, signal.SIGTERM)
                    process.wait(timeout=15)
                except (OSError, subprocess.TimeoutExpired):
                    try:
                        os.killpg(process.pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                    try:
                        process.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        failures.append("Processo do laboratório permaneceu ativo")
        for handle in self.handles:
            try:
                handle.close()
            except OSError:
                failures.append("Não foi possível fechar log do laboratório")
        try:
            if self.args.report_dir:
                report = Path(self.args.report_dir)
                report.mkdir(parents=True, exist_ok=True)
                for path in self.root.glob("*.log"):
                    text = path.read_text(errors="replace").replace(self.password, "[redigido]")
                    (report / path.name).write_text(text)
        except OSError:
            failures.append("Não foi possível preservar relatório; limpeza continua")
        for name in reversed(self.containers):
            try:
                command(["docker", "info"])
                inspected = command(["docker", "inspect", "--format", '{{ index .Config.Labels "' + LABEL + '" }}', name], check=False)
                if inspected.returncode == 0:
                    if inspected.stdout.decode().strip() != self.run_id:
                        failures.append("Container com rótulo divergente preservado")
                        continue
                    command(["docker", "rm", "--force", "--volumes", name], timeout=60)
                if command(["docker", "container", "inspect", name], check=False).returncode == 0:
                    failures.append("Container do laboratório permaneceu presente")
            except (OSError, subprocess.SubprocessError, ValidationError):
                failures.append("Não foi possível confirmar a remoção de container próprio")
        shutil.rmtree(self.root)
        if failures:
            raise ValidationError("; ".join(failures))
        print("Processos e containers próprios encerrados; diretório de PKI removido.")


def main(argv=None):
    parser = argparse.ArgumentParser()
    for name in ["media-jar", "worker", "ffmpeg", "ffprobe"]:
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--postgres-image", default="postgres:18-alpine")
    parser.add_argument("--rabbitmq-image", default="rabbitmq:4.4.1-management-alpine")
    parser.add_argument("--report-dir")
    args = parser.parse_args(argv)
    for name in ["media_jar", "worker", "ffmpeg", "ffprobe"]:
        value = Path(getattr(args, name))
        if not value.is_absolute() or not value.is_file():
            parser.error("Caminho absoluto existente obrigatório: " + name)
    previous = {sig: signal.signal(sig, interrupted) for sig in [signal.SIGINT, signal.SIGTERM]}
    harness = None
    result = 0
    try:
        harness = Harness(args)
        harness.prepare()
        harness.scenarios()
    except (ValidationError, OSError, subprocess.SubprocessError, Interrupted) as error:
        print("Validação coordenada reprovada: " + str(error), file=sys.stderr)
        result = 1
    finally:
        for sig in previous:
            signal.signal(sig, signal.SIG_IGN)
        try:
            if harness is not None:
                harness.cleanup()
        except (ValidationError, OSError) as error:
            print("Falha no encerramento do laboratório: " + str(error), file=sys.stderr)
            result = 1
        for sig, handler in previous.items():
            signal.signal(sig, handler)
    return result


if __name__ == "__main__":
    sys.exit(main())
