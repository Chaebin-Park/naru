import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import windows_product_manifest as native


def successful_events(expected):
    """Synthetic counter tests only; these events are never native evidence."""
    packages = {}
    for key in expected:
        package, name = key.split("/Test", 1)
        name = "Test" + name
        family = name.split("/", 1)[0]
        packages.setdefault(package, {}).setdefault(family, []).append(name)
    events = []
    for package, families in packages.items():
        events.append({"Action": "start", "Package": package})
        for family, names in families.items():
            for _ in range(expected[package + "/" + family]):
                events.append({"Action": "run", "Package": package, "Test": family})
                for name in names:
                    if name != family:
                        events.extend({"Action": action, "Package": package, "Test": name} for action in ("run", "pass"))
                events.append({"Action": "pass", "Package": package, "Test": family})
        events.append({"Action": "pass", "Package": package})
    return events


class ProductManifestTests(unittest.TestCase):
    def setUp(self):
        self.manifest = native.read_manifest()
        self.batches = native.batches(self.manifest)

    def test_exact_ordinary_and_repeated_obligations(self):
        self.assertEqual([sum(b["expected"].values()) for b in self.batches], [86, 8, 16, 110])
        self.assertEqual(sum(len(leaves) for families in self.manifest["packages"].values() for leaves in families.values()), 102)
        for batch in self.batches:
            self.assertEqual(native.verify_events(successful_events(batch["expected"]), batch["expected"], 0), batch["expected"])

    def test_every_missing_leaf_and_family_is_rejected(self):
        for batch in self.batches:
            for key in batch["expected"]:
                package, name = key.split("/Test", 1)
                events = [e for e in successful_events(batch["expected"]) if e.get("Test") != "Test" + name]
                with self.subTest(batch=batch["name"], key=key), self.assertRaises(ValueError):
                    native.verify_events(events, batch["expected"], 0)

    def test_fail_skip_duplicate_and_wrong_package_rejected(self):
        for batch in self.batches:
            expected = batch["expected"]
            original = successful_events(expected)
            for action in ("fail", "skip", "pause", "cont"):
                events = copy.deepcopy(original)
                events[3]["Action"] = action
                with self.subTest(batch=batch["name"], action=action), self.assertRaises(ValueError):
                    native.verify_events(events, expected, 0)
            for index in (0, 1, 2, 3, len(original) - 1):
                with self.subTest(batch=batch["name"], index=index), self.assertRaises(ValueError):
                    native.verify_events(original[:index] + [original[index]] + original[index:], expected, 0)
            events = copy.deepcopy(original)
            events[2]["Package"] = "example.invalid/substitute"
            with self.assertRaises(ValueError):
                native.verify_events(events, expected, 0)
            with self.assertRaises(ValueError):
                native.verify_events(original, expected, 1)

    def test_ten_repetitions_cannot_be_replaced_by_aggregate_counts(self):
        expected = self.batches[-1]["expected"]
        for count in (9, 11):
            with self.assertRaises(ValueError):
                native.verify_events(successful_events({key: count for key in expected}), expected, 0)
        events = successful_events(expected)
        leaf = next(e["Test"] for e in events if "/" in e.get("Test", ""))
        first, second = [i for i, e in enumerate(events) if e.get("Test") == leaf and e["Action"] == "run"][:2]
        pair = events[second:second + 2]
        del events[second:second + 2]
        events[first:first] = pair
        with self.assertRaises(ValueError):
            native.verify_events(events, expected, 0)

    def test_manifest_names_counts_predecessor_and_budgets_are_fixed(self):
        mutations = []
        for key, value in (("ordinary_count", True), ("repetition_count", 9), ("predecessor_source", "0" * 40)):
            m = copy.deepcopy(self.manifest)
            m[key] = value
            mutations.append(m)
        for mode in ("missing", "renamed", "duplicate", "different_repeat", "shorter_budget"):
            m = copy.deepcopy(self.manifest)
            leaves = m["packages"][native.PREFIX + "runner"]["TestWindowsCheckOwnership"]
            if mode == "missing":
                leaves.pop()
            elif mode == "renamed":
                leaves[0] = "a_different_case"
            elif mode == "duplicate":
                leaves[1] = leaves[0]
            elif mode == "different_repeat":
                m["repetition_scopes"][native.PREFIX + "runner"][0] = "TestWindowsCheckOwnership/launch_failure"
            else:
                m["budgets"]["natural_drain_seconds"] = 1
            mutations.append(m)
        for m in mutations:
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "manifest.json"
                path.write_text(json.dumps(m), encoding="utf-8")
                with self.assertRaises(ValueError):
                    native.read_manifest(path)

    def test_finite_native_budgets_fit_the_workflow(self):
        budget = self.manifest["budgets"]
        seconds = sum(b["timeout_seconds"] + budget["command_margin_seconds"] for b in self.batches) + budget["predecessor_build_seconds"]
        self.assertEqual(seconds, 19594)
        workflow = Path(__file__).resolve().parents[1] / ".github/workflows/windows-verification.yml"
        text = workflow.read_text(encoding="utf-8")
        self.assertIn(f"timeout-minutes: {15 + (seconds + 59) // 60}", text)
        self.assertIn("fetch-depth: 0", text)
        self.assertIn("windows-product-w2-${{ github.sha }}", text)


class ProductSourceTests(unittest.TestCase):
    """Real Git source checks with synthetic Go streams, not native proof."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.repo = Path(directory.name)
        self.git("init", "-q")
        (self.repo / ".gitignore").write_text(".omx/\n", encoding="utf-8")
        (self.repo / "source.go").write_text("package fixture\n", encoding="utf-8")
        self.git("add", ".")
        self.git("commit", "-qm", "Synthetic source fixture")
        self.manifest = native.read_manifest()
        self.batches = native.batches(self.manifest)
        self.output = self.repo / ".omx/evidence"
        self.output.mkdir(parents=True)
        self.binary = self.output / "predecessor.exe"
        self.binary.write_bytes(b"synthetic counter control, not an executable")
        self.commands = []

    def git(self, *args):
        return subprocess.check_output(["git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", *args], cwd=self.repo, text=True).strip()

    def mutate(self, kind):
        if kind in ("dirty", "staged", "tree"):
            (self.repo / "source.go").write_text("package changed\n", encoding="utf-8")
        if kind in ("staged", "tree"):
            self.git("add", "source.go")
        if kind in ("head", "tree"):
            self.git("commit", "--allow-empty", "-qm", "Changed source")
        if kind == "untracked":
            (self.repo / "new.go").write_text("package fixture\n", encoding="utf-8")
        if kind == "binary":
            self.binary.write_bytes(b"changed predecessor")

    def run_acceptance(self, after_run=None, after_report=None, predecessor_error=None, wrong_platform=False):
        check_output, run = subprocess.check_output, subprocess.run
        predecessor = {"source": native.PREDECESSOR, "binary": str(self.binary), "sha256": hashlib.sha256(self.binary.read_bytes()).hexdigest()}

        def query(command, **kwargs):
            if command[0] == "go":
                return {("env", "GOHOSTOS"): "linux" if wrong_platform else "windows", ("env", "GOHOSTARCH"): "amd64",
                        ("env", "GOOS"): "windows", ("env", "GOARCH"): "amd64", ("version",): "go version go1.23.12 windows/amd64"}[tuple(command[1:])]
            if command[0] == "sh":
                return "synthetic shell"
            return check_output(command, **{**kwargs, "cwd": self.repo})

        def execute(command, **kwargs):
            if command[:2] != ["go", "test"]:
                return run(command, **kwargs)
            batch = self.batches[len(self.commands)]
            self.commands.append(command)
            self.assertEqual(kwargs["env"]["NARU_W2_PREDECESSOR_SOURCE"], native.PREDECESSOR)
            self.assertEqual(kwargs["env"]["NARU_W2_PREDECESSOR_BINARY"], str(self.binary))
            for event in successful_events(batch["expected"]):
                kwargs["stdout"].write((json.dumps(event) + "\n").encode("utf-8"))
            if after_run:
                after_run()
            return subprocess.CompletedProcess(command, 0)

        def report(message, **kwargs):
            if after_report and "matched run/pass pairs" in message:
                after_report()

        with patch.dict(os.environ, {"GOTOOLCHAIN": "local"}), \
                patch.object(subprocess, "check_output", side_effect=query), \
                patch.object(subprocess, "run", side_effect=execute), \
                patch.object(native, "prepare_predecessor", side_effect=predecessor_error, return_value=predecessor), \
                patch("builtins.print", side_effect=report):
            native.run_batches(self.manifest, self.output)

    def assert_failed(self):
        self.assertFalse((self.output / "results.json").exists())
        self.assertTrue((self.output / "failure.json").exists())

    def test_clean_snapshot_and_all_four_batches(self):
        self.run_acceptance()
        self.assertEqual(len(self.commands), 4)
        metadata = json.loads((self.output / "source-and-tools.json").read_text())
        self.assertEqual(metadata["commit"], self.git("rev-parse", "HEAD"))
        self.assertEqual(metadata["worktree_status"], "")
        self.assertEqual(len(json.loads((self.output / "results.json").read_text())), 4)

    def test_dirty_source_rejects_before_execution_and_removes_stale_success(self):
        for kind in ("dirty", "staged", "untracked"):
            with self.subTest(kind=kind):
                self.git("reset", "--hard", "-q", "HEAD")
                (self.repo / "new.go").unlink(missing_ok=True)
                self.mutate(kind)
                (self.output / "results.json").write_text('[{"batch":"old"}]')
                with self.assertRaises(ValueError):
                    self.run_acceptance()
                self.assert_failed()
                self.assertEqual(self.commands, [])

    def test_source_changes_during_batches_reject_even_when_events_pass(self):
        for kind in ("dirty", "head", "tree", "binary"):
            with self.subTest(kind=kind):
                self.git("reset", "--hard", "-q", "HEAD")
                self.commands.clear()
                with self.assertRaises(ValueError):
                    self.run_acceptance(after_run=lambda: self.mutate(kind))
                self.assert_failed()

    def test_final_report_callback_cannot_hide_source_or_binary_drift(self):
        for kind in ("head", "binary"):
            with self.subTest(kind=kind):
                self.commands.clear()
                def final_mutation():
                    if len(self.commands) == 4:
                        self.mutate(kind)
                with self.assertRaises(ValueError):
                    self.run_acceptance(after_report=final_mutation)
                self.assert_failed()

    def test_predecessor_build_or_platform_failure_cannot_reuse_success(self):
        for scenario in ("predecessor", "platform"):
            (self.output / "results.json").write_text('[{"batch":"old"}]')
            with self.subTest(scenario=scenario), self.assertRaises(ValueError):
                self.run_acceptance(predecessor_error=ValueError("predecessor unavailable") if scenario == "predecessor" else None,
                                    wrong_platform=scenario == "platform")
            self.assert_failed()
            self.assertEqual(self.commands, [])


if __name__ == "__main__":
    unittest.main()
