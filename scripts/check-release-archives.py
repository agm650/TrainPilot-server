#!/usr/bin/env python3
"""Check the actual release archives, including checksums and source assets."""
import argparse
import hashlib
from pathlib import Path, PurePosixPath
import tarfile

TARGETS = {"linux_386", "linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"}
BINARIES = {"bin/dccd", "bin/dccctl", "bin/dcc-api-conformance", "bin/trainpilot-bench"}


def required_files(source):
    result = {"README.md", "CHANGELOG.md", "config.json", "benchmarks/README.md",
              "scripts/install-linux.sh", "scripts/test-turnouts.sh", "scripts/benchmark-prepare-users.sh"}
    for directory in ("docs", "deploy", "api", "benchmarks/profiles", "benchmarks/fixtures"):
        result.update(str(p.relative_to(source)) for p in (source / directory).rglob("*") if p.is_file() and not any(part.startswith(".") for part in p.relative_to(source).parts))
    return result


def check(dist, source):
    archives = sorted(dist.glob("*.tar.gz"))
    targets = {target for target in TARGETS if any(p.name.endswith("_" + target + ".tar.gz") for p in archives)}
    if targets != TARGETS or len(archives) != len(TARGETS):
        raise ValueError("expected exactly five platform archives: " + str(sorted(TARGETS)))
    manifests = list(dist.glob("*sha512-checksums.txt"))
    if len(manifests) != 1:
        raise ValueError("expected one SHA-512 manifest")
    checksums = {}
    for line in manifests[0].read_text().splitlines():
        digest, name = line.split(maxsplit=1)
        name = name.lstrip("*")
        if Path(name).name != name or name in checksums:
            raise ValueError("invalid or duplicate checksum filename")
        checksums[name] = digest
    assets = required_files(source)
    for archive in archives:
        if hashlib.sha512(archive.read_bytes()).hexdigest() != checksums.get(archive.name):
            raise ValueError("checksum mismatch: " + archive.name)
        with tarfile.open(archive) as stream:
            files = {}
            roots = set()
            for entry in stream:
                path = PurePosixPath(entry.name)
                if path.is_absolute() or ".." in path.parts or not path.parts:
                    raise ValueError("unsafe archive member: " + entry.name)
                roots.add(path.parts[0])
                if entry.isdir():
                    continue
                if not entry.isfile() or len(path.parts) < 2:
                    raise ValueError("unexpected non-regular member: " + entry.name)
                name = str(PurePosixPath(*path.parts[1:]))
                if name in files:
                    raise ValueError("duplicate member: " + name)
                files[name] = entry
            if len(roots) != 1:
                raise ValueError("expected one archive root")
            missing = (assets | BINARIES) - files.keys()
            if missing:
                raise ValueError(archive.name + " missing: " + ", ".join(sorted(missing)))
            for name in BINARIES:
                if not files[name].mode & 0o111 or files[name].size == 0:
                    raise ValueError("non-executable or empty binary: " + name)
            for name in assets:
                if stream.extractfile(files[name]).read() != (source / name).read_bytes():
                    raise ValueError("asset differs from source: " + name)
        print(archive.name + ": content and SHA-512 OK")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=Path("dist"))
    parser.add_argument("--source", type=Path, default=Path(__file__).resolve().parent.parent)
    args = parser.parse_args()
    try:
        check(args.dist, args.source)
    except (OSError, ValueError, tarfile.TarError) as error:
        parser.exit(1, str(error) + "\n")
