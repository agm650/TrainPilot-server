import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

SOURCE = Path(__file__).resolve().parent.parent

class Installation(unittest.TestCase):
    def test_all_managers_preserve_existing_configuration(self):
        for manager in ("systemd", "sysvinit", "openrc"):
            with self.subTest(manager=manager), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                archive = root / "archive"
                shutil.copytree(SOURCE / "deploy", archive / "deploy")
                (archive / "bin").mkdir()
                for name in ("dccd", "dccctl", "dcc-api-conformance", "trainpilot-bench"):
                    (archive / "bin" / name).write_text("binary")
                destination = root / "installation"
                command = ["sh", str(SOURCE / "scripts/install-linux.sh"), "--service", manager, "--root", str(destination), "--source", str(archive)]
                subprocess.run(command, check=True, capture_output=True)
                config = destination / "etc/dccd/config.json"
                data = json.loads(config.read_text())
                self.assertFalse(data["testAPI"])
                self.assertFalse(data["seedDemo"])
                self.assertEqual(data["admin"]["socket"], "/run/dccd/admin.sock")
                policy = destination / "etc/logrotate.d/dccd"
                self.assertIn("dccd-reopen-logs", policy.read_text())
                self.assertEqual((destination / "etc/dccd/service-manager").read_text().strip(), manager)
                self.assertTrue((destination / "usr/local/libexec/dccd-reopen-logs").is_file())
                policy.write_text("preserve local retention")
                config.write_text("preserve this configuration")
                subprocess.run(command, check=True, capture_output=True)
                self.assertEqual(config.read_text(), "preserve this configuration")
                self.assertEqual(policy.read_text(), "preserve local retention")
                unit = "etc/systemd/system/dccd.service" if manager == "systemd" else "etc/init.d/dccd"
                self.assertTrue((destination / unit).is_file())

if __name__ == "__main__":
    unittest.main()
