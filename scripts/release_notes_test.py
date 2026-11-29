import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("release_notes", Path(__file__).with_name("release-notes.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

class Notes(unittest.TestCase):
    def test_exact_dated_version_only(self):
        text = "## Unreleased\nFuture\n## v2.0.0 - 2026-11-29\nFixed release.\n## v1.0.0 - 2026-01-01\nOld."
        self.assertIn("Fixed release.", module.notes("v2.0.0", text))
        self.assertNotIn("Future", module.notes("v2.0.0", text))
        for tag in ("v2.0.1", "../../bad", "v2.0.0;echo bad"):
            with self.assertRaises(ValueError):
                module.notes(tag, text)

if __name__ == "__main__":
    unittest.main()
