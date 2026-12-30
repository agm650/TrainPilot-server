#!/usr/bin/env python3
"""Exercise a real service manager and logrotate on an ephemeral CI machine only."""
import argparse
import json
import os
from pathlib import Path
import platform
import subprocess
import tarfile
import tempfile
import time
import urllib.request


def run(command, **kwargs):
    return subprocess.run(command, check=True, **kwargs)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path, required=True)
    parser.add_argument("--manager", choices=("systemd", "sysvinit", "openrc"), required=True)
    args = parser.parse_args()
    if os.environ.get("GITHUB_ACTIONS") != "true" or platform.system() != "Linux" or os.geteuid() != 0:
        raise SystemExit("only run as root on an ephemeral GitHub Actions Linux runner/container")
    with tempfile.TemporaryDirectory(prefix="trainpilot-service-") as temporary:
        root = Path(temporary)
        with tarfile.open(args.archive) as archive:
            archive.extractall(root, filter="data")
        distribution, = root.iterdir()
        run(["sh", str(distribution / "scripts/install-linux.sh"), "--service", args.manager, "--source", str(distribution)])
        config = Path("/etc/dccd/config.json")
        data = json.loads(config.read_text())
        assert data["station"]["driver"] == "simulator"
        assert data["seedDemo"] is False and data["testAPI"] is False
        if args.manager == "systemd":
            run(["systemctl", "daemon-reload"])
            service = ["systemctl"]
            def control(action, check=True):
                return subprocess.run(service + [action, "dccd.service"], check=check)
        else:
            service = ["rc-service", "dccd"] if args.manager == "openrc" else ["/etc/init.d/dccd"]
            def control(action, check=True):
                return subprocess.run(service + [action], check=check)
        def health():
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                try:
                    with urllib.request.urlopen("http://127.0.0.1:8080/healthz", timeout=1) as response:
                        if json.load(response)["status"] == "ok":
                            return
                except OSError:
                    pass
                time.sleep(.1)
            raise RuntimeError("installed service did not become healthy")
        started = False
        try:
            control("start")
            started = True
            health()
            if args.manager == "systemd":
                run(["systemctl", "is-active", "--quiet", "dccd.service"])
            else:
                control("status")
            logfile = Path("/var/log/dccd/dccd.log")
            assert logfile.stat().st_size > 0
            run(["logrotate", "--force", "--state", str(root / "logrotate.state"), "/etc/logrotate.d/dccd"])
            assert logfile.with_name("dccd.log.1").exists()
            health()
            # logrotate creates the new path before HUP is delivered. Wait for
            # the server's acknowledgement rather than relying on a fixed sleep.
            deadline = time.monotonic() + 10
            while "log file reopened" not in logfile.read_text():
                if time.monotonic() >= deadline:
                    raise RuntimeError("postrotate did not reopen the active journal")
                time.sleep(.05)
            control("stop")
            started = False
            assert "shutdown requested" in logfile.read_text(), "shutdown missing from reopened log"
            control("start")
            started = True
            health()
            control("stop")
            started = False
        finally:
            if started:
                control("stop", check=False)
    print(args.manager + ": install/start/health/logrotate/restart/stop OK")


if __name__ == "__main__":
    main()
