#!/usr/bin/env python3
"""Short native archive test; always uses a private simulator and database."""
import argparse
import json
import os
from pathlib import Path, PurePosixPath
import platform
import signal
import socket
import subprocess
import tarfile
import tempfile
import time
import urllib.error
import urllib.request


def request(base, path, payload=None, token=None):
    data = None if payload is None else json.dumps(payload).encode()
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    with urllib.request.urlopen(urllib.request.Request(base + path, data=data, headers=headers), timeout=3) as response:
        body = response.read()
        return json.loads(body) if body else None


def wait_for(check, description):
    end = time.monotonic() + 12
    while time.monotonic() < end:
        try:
            if check():
                return
        except (OSError, urllib.error.URLError):
            pass
        time.sleep(.05)
    raise RuntimeError("timeout: " + description)


def run(dist, expected=None):
    machine = {"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64", "i386": "386", "i686": "386"}[platform.machine()]
    target = platform.system().lower() + "_" + machine
    candidates = list(dist.glob("*_" + target + ".tar.gz"))
    if len(candidates) != 1:
        raise ValueError("expected one native archive for " + target)
    with tempfile.TemporaryDirectory(prefix="tp-release-", dir="/tmp") as temporary:
        root = Path(temporary)
        with tarfile.open(candidates[0]) as archive:
            roots = set()
            for member in archive:
                path = PurePosixPath(member.name)
                if path.is_absolute() or ".." in path.parts or not path.parts:
                    raise ValueError("unsafe archive path")
                roots.add(path.parts[0])
                destination = root.joinpath(*path.parts)
                if member.isdir():
                    destination.mkdir(parents=True, exist_ok=True)
                    continue
                if not member.isfile():
                    raise ValueError("non-regular archive member")
                destination.parent.mkdir(parents=True, exist_ok=True)
                with destination.open("xb") as output:
                    output.write(archive.extractfile(member).read())
                destination.chmod(member.mode & 0o777)
        if len(roots) != 1:
            raise ValueError("multiple archive roots")
        distribution = root / roots.pop()
        binaries = distribution / "bin"
        identity = None
        for name in ("dccd", "dccctl", "dcc-api-conformance", "trainpilot-bench"):
            result = subprocess.run([str(binaries / name), "--version"], check=True, capture_output=True, text=True, timeout=8)
            value = result.stdout.strip().split(" version ", 1)[1]
            if identity is not None and identity != value:
                raise ValueError("inconsistent binary build identity")
            identity = value
        version = identity.split()[0]
        if expected is not None and version != expected:
            raise ValueError("binary version does not match tag")
        sock = socket.socket()
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
        sock.close()
        base = "http://127.0.0.1:" + str(port)
        cfg = json.loads((distribution / "deploy/config.production.json").read_text())
        assert cfg["testAPI"] is False and cfg["seedDemo"] is False
        cfg["station"] = {"driver": "simulator"}
        cfg["http"] = {"listen": "127.0.0.1:" + str(port)}
        cfg["admin"]["socket"] = str(root / "admin.sock")
        cfg["database"]["path"] = str(root / "state.db")
        cfg["logging"]["file"] = str(root / "dccd.log")
        config = root / "config.json"
        config.write_text(json.dumps(cfg))
        server = None
        console = (root / "console.log").open("w")

        def stop():
            nonlocal server
            if server is not None:
                if server.poll() is None:
                    server.terminate()
                try:
                    code = server.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
                    raise
                server = None
                if code != 0:
                    raise RuntimeError("server exited unsuccessfully: " + str(code))

        def start(path):
            nonlocal server
            server = subprocess.Popen([str(binaries / "dccd"), "serve", "--config", str(path)], stdout=console, stderr=console, cwd=root)
            wait_for(lambda: server.poll() is None and request(base, "/healthz")["status"] == "ok", "server health")
            info = request(base, "/api/v1/system/info")
            if info["serverVersion"] != version or info["build"]["version"] != version:
                raise ValueError("HTTP and binary versions differ")
            if info["station"]["driver"] != "simulator":
                raise ValueError("smoke test requires simulator")
            for field, value in (("commit", info["build"]["commit"]), ("built", info["build"]["date"])):
                if value not in identity:
                    raise ValueError("HTTP build metadata differs: " + field)

        def login():
            return request(base, "/api/v1/auth/login", {"username": "release-admin", "password": "release-smoke-password-1", "clientId": "release-smoke"})["accessToken"]

        try:
            start(config)
            subprocess.run([str(binaries / "dccd"), "user", "bootstrap", "--socket", str(root / "admin.sock"), "--username", "release-admin", "--role", "administrator", "--password-stdin"], input="release-smoke-password-1\n", text=True, check=True, capture_output=True, timeout=8)
            token = login()
            assert request(base, "/api/v1/locomotives", token=token)["items"] == []
            loco = request(base, "/api/v1/locomotives", {"name": "Release restoration", "dccAddress": 3, "addressKind": "short", "speedSteps": 128, "functions": [{"number": 2, "momentary": True}]}, token)
            backup = root / "backup.tar.gz"
            active = subprocess.run([str(binaries / "dccd"), "backup", "create", "--config", str(config), "--output", str(backup)], capture_output=True, text=True, timeout=8)
            if active.returncode == 0 or "in use" not in active.stderr:
                raise ValueError("active database backup was not refused")
            logfile = root / "dccd.log"
            logfile.rename(root / "dccd.log.1")
            server.send_signal(signal.SIGHUP)
            wait_for(logfile.exists, "file log reopen")
            assert request(base, "/healthz")["status"] == "ok"
            stop()
            if "shutdown requested" not in logfile.read_text():
                raise ValueError("shutdown did not reach reopened log")
            subprocess.run([str(binaries / "dccd"), "backup", "create", "--config", str(config), "--output", str(backup)], check=True, capture_output=True, timeout=10)
            restored = root / "restored"
            subprocess.run([str(binaries / "dccd"), "backup", "restore", "--input", str(backup), "--destination", str(restored)], check=True, capture_output=True, timeout=10)
            start(restored / "config.json")
            token = login()
            items = request(base, "/api/v1/locomotives", token=token)["items"]
            if len(items) != 1 or items[0]["id"] != loco["id"] or not items[0]["functions"][0]["momentary"]:
                raise ValueError("restored data differs")
            stop()
        finally:
            stop()
            console.close()
    print(target + ": archive startup, versions, bootstrap, HUP rotation and backup/restore OK")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=Path("dist"))
    parser.add_argument("--expected-version")
    args = parser.parse_args()
    run(args.dist, args.expected_version)
