import hashlib
import importlib.util
import io
from pathlib import Path
import tarfile
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("checker", Path(__file__).with_name("check-release-archives.py"))
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class ArchiveChecks(unittest.TestCase):
    def test_complete_and_incomplete_archives(self):
        for missing in (False, True):
            with self.subTest(missing=missing), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                source = root / "source"
                source.mkdir()
                assets = checker.required_files(source)
                assets.add("docs/COMMANDS.md")
                for name in assets:
                    p = source / name
                    p.parent.mkdir(parents=True, exist_ok=True)
                    p.write_bytes(b"asset")
                dist = root / "dist"
                dist.mkdir()
                sums = []
                for target in checker.TARGETS:
                    archive = dist / ("TrainPilot_test_" + target + ".tar.gz")
                    with tarfile.open(archive, "w:gz") as stream:
                        for name in assets | checker.BINARIES:
                            if missing and name == "docs/COMMANDS.md":
                                continue
                            payload = b"binary" if name in checker.BINARIES else b"asset"
                            entry = tarfile.TarInfo("TrainPilot_test/" + name)
                            entry.size = len(payload)
                            entry.mode = 0o755 if name in checker.BINARIES else 0o644
                            stream.addfile(entry, io.BytesIO(payload))
                    sums.append(hashlib.sha512(archive.read_bytes()).hexdigest() + "  " + archive.name)
                (dist / "test_sha512-checksums.txt").write_text("\n".join(sums))
                if missing:
                    with self.assertRaisesRegex(ValueError, "docs/COMMANDS.md"):
                        checker.check(dist, source)
                else:
                    checker.check(dist, source)
                    next(dist.glob("*.tar.gz")).write_bytes(b"corrupt")
                    with self.assertRaisesRegex(ValueError, "checksum mismatch"):
                        checker.check(dist, source)


if __name__ == "__main__":
    unittest.main()
