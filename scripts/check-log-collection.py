#!/usr/bin/env python3
"""Exercise the optional log stack against an isolated dccd simulator."""
import argparse
import base64
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parent.parent


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def wait_for(check, description, timeout=90):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            result = check()
            if result:
                return result
        except (OSError, ValueError):
            pass
        time.sleep(.5)
    raise RuntimeError("timeout: " + description)


def request(base, path, method="GET", body=None, authorization=None):
    headers = {"Content-Type": "application/json"}
    if authorization:
        headers["Authorization"] = authorization
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method, headers=headers)
    with urllib.request.urlopen(req, timeout=5) as response:
        content = response.read()
        return response.status, json.loads(content) if content else None


def exercise(dccd, directory):
    logs = directory / "logs"
    logs.mkdir(mode=0o750)
    logfile = logs / "dccd.log"
    project = "trainpilot-logs-" + uuid.uuid4().hex[:12]
    password = uuid.uuid4().hex
    env = dict(os.environ, TRAINPILOT_LOG_DIR=str(logs), TRAINPILOT_INSTANCE=project,
               TRAINPILOT_GRAFANA_PASSWORD=password, TRAINPILOT_GRAFANA_PORT=str(free_port()),
               TRAINPILOT_LOG_BUFFER_LIMIT="4M")
    grafana = "http://127.0.0.1:" + env["TRAINPILOT_GRAFANA_PORT"]
    admin = "Basic " + base64.b64encode(("admin:" + password).encode()).decode()
    compose_args = ["docker", "compose", "-p", project, "-f", str(ROOT / "monitoring/docker-compose.yml"),
                    "-f", str(ROOT / "monitoring/logs.compose.yml")]

    def compose(*args):
        subprocess.run([*compose_args, *args], env=env, check=True, timeout=180)

    port = free_port()
    api = "http://127.0.0.1:" + str(port)
    config = json.loads((ROOT / "deploy/config.production.json").read_text())
    config.update(http={"listen": "127.0.0.1:" + str(port)}, station={"driver": "simulator"},
                  logging={"file": str(logfile), "format": "json", "level": "info"})
    config["admin"]["socket"] = str(directory / "admin.sock")
    config["database"]["path"] = str(directory / "state.db")
    config_path = directory / "config.json"
    config_path.write_text(json.dumps(config))
    server = None
    start = str(time.time_ns() - 10_000_000_000)

    def query(expression):
        params = urllib.parse.urlencode({"query": expression, "start": start, "end": str(time.time_ns()),
                                         "limit": 5000})
        _, response = request(grafana, "/api/datasources/proxy/uid/trainpilot-loki/loki/api/v1/query_range?" + params,
                              authorization=admin)
        assert response["status"] == "success"
        return response["data"]["result"]

    selector = '{service="trainpilot",instance="' + project + '"}'

    def local_records():
        return [json.loads(line) for line in logfile.read_text().splitlines() if line.startswith("{")]

    def command(operation):
        previous = {record.get("operation_id") for record in local_records()}
        if operation == "emergency_stop":
            status, _ = request(api, "/api/v1/emergency-stop", "POST", authorization=token)
        else:
            status, _ = request(api, "/api/v1/track-power", "PUT", {"enabled": False}, token)
        assert status == 204
        assert request(api, "/readyz") == (200, {"status": "ready"})

        def find():
            return next((record["operation_id"] for record in local_records()
                         if record.get("operation_id") not in previous and record.get("component") == "control"
                         and record.get("operation") == operation and record.get("phase") == "result"
                         and record.get("result") == "success"), None)

        return wait_for(find, "local " + operation, 10)

    def correlated(operation_id):
        streams = query(selector + ' | json | operation_id="' + operation_id + '"')
        seen = set()
        for stream in streams:
            # LogQL's json parser adds extracted fields to returned streams.
            for _, line in stream["values"]:
                record = json.loads(line)
                assert record["operation_id"] == operation_id
                seen.add((record["component"], record["phase"]))
        required = {(component, phase) for component in ("api", "control", "station")
                    for phase in ("requested", "result")}
        return required <= seen

    def check_labels(operation_id):
        streams = query(selector + ' |= "' + operation_id + '"')
        assert streams
        for stream in streams:
            assert set(stream["stream"]) == {"service", "instance", "level", "component"}

    with (directory / "console.log").open("w") as console:
        try:
            compose("up", "-d", "--no-deps", "loki", "fluent-bit", "grafana")
            server = subprocess.Popen([str(dccd), "serve", "--config", str(config_path)],
                                      stdout=console, stderr=console, cwd=directory)
            wait_for(lambda: request(api, "/readyz")[0] == 200 and (directory / "admin.sock").exists(),
                     "simulator readiness", 20)
            assert request(api, "/api/v1/system/info")[1]["station"]["driver"] == "simulator"
            subprocess.run([str(dccd), "user", "bootstrap", "--socket", str(directory / "admin.sock"),
                            "--username", "log-demo", "--role", "administrator", "--password-stdin"],
                           input=password + "\n", text=True, check=True, capture_output=True, timeout=15)
            token = "Bearer " + request(api, "/api/v1/auth/login", "POST",
                                       {"username": "log-demo", "password": password, "clientId": "log-demo"})[1]["accessToken"]
            wait_for(lambda: request(grafana, "/api/datasources/uid/trainpilot-loki", authorization=admin)[1]["type"] == "loki",
                     "Grafana Loki datasource")
            try:
                request(grafana, "/api/datasources/uid/trainpilot-loki")
                raise AssertionError("unauthenticated datasource access")
            except urllib.error.HTTPError as error:
                assert error.code in (401, 403)

            first = command("emergency_stop")
            wait_for(lambda: correlated(first), "correlated STOP in Grafana")
            check_labels(first)
            print("Grafana: API, control and station STOP phases, four bounded labels")

            compose("stop", "loki")
            outage = command("emergency_stop")
            off = command("track_power_off")
            # Leave time for the failing delivery and persist its filesystem chunk.
            time.sleep(3)
            compose("stop", "-t", "5", "fluent-bit")
            stopped = command("emergency_stop")
            command("track_power_off")
            compose("start", "loki", "fluent-bit")
            for operation_id in (outage, off, stopped):
                wait_for(lambda: correlated(operation_id), "log replay after outage/collector restart", 120)
            print("Loki and collector stopped: STOP/OFF and readiness succeeded; backlog recovered")

            logfile.rename(logs / "dccd.log.1")
            server.send_signal(signal.SIGHUP)
            wait_for(logfile.exists, "SIGHUP log reopen", 10)
            rotated = command("emergency_stop")
            wait_for(lambda: correlated(rotated), "rotated log in Grafana")
            print("Rotation: SIGHUP reopened file and collector followed new inode")

            # Force filesystem backlog eviction using the reduced 4 MiB test limit.
            compose("stop", "loki")
            marker = uuid.uuid4().hex
            for batch in range(8):
                with logfile.open("a") as output:
                    for index in range(160):
                        output.write(json.dumps({"time": "demo", "msg": "synthetic saturation probe",
                                                 "level": "unbounded-level", "component": "unbounded-component",
                                                 "probe": marker, "batch": batch, "index": index,
                                                 "padding": "x" * 8192}) + "\n")
                time.sleep(1.2)
            command("emergency_stop")
            command("track_power_off")
            compose("start", "loki")
            recovered = command("emergency_stop")
            wait_for(lambda: correlated(recovered), "STOP after saturation", 120)
            probe = selector + ' |= "' + marker + '"'
            streams = wait_for(lambda: query(probe), "remaining saturation backlog", 120)
            count = sum(len(stream["values"]) for stream in streams)
            assert count < 8 * 160, "bounded buffer did not evict records"
            for stream in streams:
                assert stream["stream"]["level"] == "other"
                assert stream["stream"]["component"] == "other"
            print("Saturation: bounded backlog lost old records, label fallback, STOP/OFF and readiness succeeded")
        except Exception:
            compose("logs", "--tail", "80")
            raise
        finally:
            if server is not None:
                server.terminate()
                try:
                    server.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
            compose("down", "-v")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dccd", type=Path, required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="tp-logs-") as directory:
        exercise(args.dccd.resolve(), Path(directory))
