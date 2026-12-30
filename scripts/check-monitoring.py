#!/usr/bin/env python3
"""Check supplied Prometheus config and Grafana provisioning in disposable containers."""
import base64
import json
from pathlib import Path
import subprocess
import time
import urllib.error
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parent.parent / "deploy/monitoring"


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def main():
    print(docker("run", "--rm", "-v", str(ROOT / "prometheus") + ":/etc/prometheus:ro", "--entrypoint", "/bin/promtool", "prom/prometheus:v3.5.0", "check", "config", "/etc/prometheus/prometheus.example.yml"))
    print(docker("run", "--rm", "-v", str(ROOT / "prometheus") + ":/etc/prometheus:ro", "-w", "/etc/prometheus", "--entrypoint", "/bin/promtool", "prom/prometheus:v3.5.0", "test", "rules", "trainpilot-operations-rules.test.yml"))
    operations = json.loads((ROOT / "grafana/dashboards/trainpilot-operations.json").read_text())
    queries = [target["expr"].replace("$instance", "sim").replace("$__rate_interval", "1m")
               for panel in operations["panels"] for target in panel["targets"]]
    subprocess.run(["docker", "run", "--rm", "-i", "--entrypoint", "/bin/sh", "prom/prometheus:v3.5.0",
                    "-ec", 'while IFS= read -r expr; do /bin/promtool --experimental promql format "$expr" >/dev/null; done'],
                   input="\n".join(queries) + "\n", text=True, check=True)
    print(f"{len(queries)} operations dashboard PromQL expressions parsed")
    name = "trainpilot-grafana-" + uuid.uuid4().hex[:12]
    password = uuid.uuid4().hex
    authorization = "Basic " + base64.b64encode(("admin:" + password).encode()).decode()
    docker("run", "--rm", "-d", "--name", name, "-p", "127.0.0.1::3000", "-e", "GF_SECURITY_ADMIN_PASSWORD=" + password,
           "-e", "GF_AUTH_ANONYMOUS_ENABLED=false", "-e", "GF_USERS_ALLOW_SIGN_UP=false",
           "-v", str(ROOT / "grafana/provisioning") + ":/etc/grafana/provisioning:ro",
           "-v", str(ROOT / "grafana/dashboards") + ":/var/lib/grafana/dashboards/trainpilot:ro", "grafana/grafana:11.6.0")
    try:
        base = "http://" + docker("port", name, "3000/tcp").splitlines()[0]
        def get(path):
            req = urllib.request.Request(base + path, headers={"Authorization": authorization})
            with urllib.request.urlopen(req, timeout=3) as response:
                return json.load(response)
        expected = [json.loads(p.read_text()) for p in sorted((ROOT / "grafana/dashboards").glob("*.json"))]
        deadline = time.monotonic() + 50
        while True:
            try:
                assert get("/api/health")["database"] == "ok"
                assert get("/api/datasources/uid/trainpilot-prometheus")["type"] == "prometheus"
                for dashboard in expected:
                    loaded = get("/api/dashboards/uid/" + dashboard["uid"])
                    assert loaded["meta"]["provisioned"] is True
                    assert loaded["dashboard"]["title"] == dashboard["title"]
                    assert len(loaded["dashboard"]["panels"]) == len(dashboard["panels"])
                break
            except (OSError, urllib.error.URLError, AssertionError):
                if time.monotonic() >= deadline:
                    raise
                time.sleep(.5)
        print("Prometheus config, operational alert tests and all provisioned Grafana dashboards OK")
    except Exception:
        print(docker("logs", name))
        raise
    finally:
        docker("rm", "-f", name)


if __name__ == "__main__":
    main()
