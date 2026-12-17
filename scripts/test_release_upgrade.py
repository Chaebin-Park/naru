import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("upgrade", Path(__file__).with_name("release_upgrade.py"))
upgrade = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(upgrade)


class ReleaseUpgrade(unittest.TestCase):
    def test_releases(self):
        self.assertEqual(tuple(upgrade.PINS), ("0.4.0", "0.5.0", "0.6.0"))
        for version, pins in upgrade.PINS.items():
            targets = ["darwin_arm64", "darwin_amd64", "linux_arm64", "linux_amd64"]
            expected = {f"naru_{version}_{t}.tar.gz" for t in targets}
            self.assertEqual(set(pins), expected | {f"naru_{version}_windows_amd64.zip"})
            for pin in pins.values():
                self.assertRegex(pin, r"^[a-f0-9]{64}$")

    def test_reject_before_execution(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(upgrade, "exercise") as exercise:
            args = ["upgrade", "--target", upgrade.native_target(), "--archives", temp]
            with patch("sys.argv", args):
                with self.assertRaises(FileNotFoundError):
                    upgrade.main()
                for name in upgrade.PINS["0.4.0"]:
                    (Path(temp) / name).write_bytes(b"substitute")
                with self.assertRaisesRegex(ValueError, "digest mismatch"):
                    upgrade.main()
                args[2] = "wrong"
                with self.assertRaisesRegex(ValueError, "target mismatch"):
                    upgrade.main()
            exercise.assert_not_called()

    def test_interrupted_writer(self):
        with tempfile.TemporaryDirectory() as temp:
            active = Path(temp) / "active"
            active.write_bytes(b"old")
            upgrade.interrupt_stage(active, b"new data")
            self.assertEqual(active.read_bytes(), b"old")
            self.assertEqual((Path(temp) / "incoming").read_bytes(), b"new ")

    def test_status_must_agree(self):
        for state in ("missing", "fail", "stale", "pass"):
            report = {"checks": [{"state": state}], "satisfied": state == "pass"}
            upgrade.verify_status(json.dumps(report), state)
            with self.assertRaises(ValueError):
                upgrade.verify_status(json.dumps(report), "fail" if state == "pass" else "pass")
            report["satisfied"] = not report["satisfied"]
            with self.assertRaises(ValueError):
                upgrade.verify_status(json.dumps(report), state)


if __name__ == "__main__":
    unittest.main()
