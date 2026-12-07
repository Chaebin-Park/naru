import copy
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import windows_launcher_manifest as native


def successful_events(expected):
    """Synthetic validator input only; never native execution evidence."""
    package = "github.com/Chaebin-Park/naru/internal/runner"
    families = {}
    for key, count in expected.items():
        test = key[len(package) + 1:]
        family = test.split("/", 1)[0]
        families.setdefault(family, []).append((test, count))
    events = [{"Action": "start", "Package": package}]
    for family, names in families.items():
        count = expected[package + "/" + family]
        for _ in range(count):
            events.append({"Action": "run", "Package": package, "Test": family})
            for name, _ in names:
                if name != family:
                    events.extend({"Action": action, "Package": package, "Test": name} for action in ("run", "pass"))
            events.append({"Action": "pass", "Package": package, "Test": family})
    events.append({"Action": "pass", "Package": package})
    return events


class WindowsLauncherManifestTests(unittest.TestCase):
    def setUp(self):
        self.manifest = native.read_manifest()
        self.batches = native.batches(self.manifest)
        self.expected = self.batches[0]["expected"]
        self.events = successful_events(self.expected)

    def test_all_named_leaves_and_repetitions_are_required(self):
        self.assertEqual(len(self.expected), 104)
        self.assertEqual([sum(b["expected"].values()) for b in self.batches], [104, 30, 60, 60, 190])
        for batch in self.batches:
            with self.subTest(batch=batch["name"]):
                self.assertEqual(native.verify_events(successful_events(batch["expected"]), batch["expected"], 0), batch["expected"])
        rollback = self.batches[-1]["expected"]
        for excluded in ("compatible_nesting", "populated_disjoint_rejection", "production_host_denial"):
            self.assertFalse(any(key.endswith("/" + excluded) for key in rollback))
            self.assertTrue(any(key.endswith("/" + excluded) for key in self.expected))

    def test_each_missing_leaf_is_rejected_even_when_family_passes(self):
        for key in self.expected:
            package, test = key.split("/Test", 1)
            test = "Test" + test
            if "/" not in test:
                continue
            with self.subTest(test=test):
                events = [event for event in self.events if event.get("Test") != test]
                with self.assertRaises(ValueError):
                    native.verify_events(events, self.expected, 0)

    def test_missing_top_level_and_package_completion(self):
        for index in (0, 1, len(self.events) - 1):
            with self.subTest(index=index), self.assertRaises(ValueError):
                native.verify_events(self.events[:index] + self.events[index + 1:], self.expected, 0)

    def test_duplicate_and_out_of_order_sequences(self):
        for index in (0, 1, 2, 3, len(self.events) - 1):
            with self.subTest(index=index), self.assertRaises(ValueError):
                native.verify_events(self.events[:index] + [self.events[index]] + self.events[index:], self.expected, 0)
        events = copy.deepcopy(self.events)
        events[2], events[3] = events[3], events[2]
        with self.assertRaises(ValueError):
            native.verify_events(events, self.expected, 0)

    def test_skip_failure_and_nonzero_exit_are_rejected(self):
        for action in ("skip", "fail", "pause", "cont"):
            events = copy.deepcopy(self.events)
            events[3]["Action"] = action
            with self.subTest(action=action), self.assertRaises(ValueError):
                native.verify_events(events, self.expected, 0)
        for exit_code in (1, 70, -9):
            with self.subTest(exit_code=exit_code), self.assertRaises(ValueError):
                native.verify_events(self.events, self.expected, exit_code)

    def test_count_nine_or_eleven_cannot_satisfy_ten(self):
        expected = self.batches[1]["expected"]
        for count in (9, 11):
            events = successful_events({key: count for key in expected})
            with self.subTest(count=count), self.assertRaises(ValueError):
                native.verify_events(events, expected, 0)

    def test_total_counts_cannot_hide_duplicate_and_missing_iterations(self):
        expected = self.batches[1]["expected"]
        events = successful_events(expected)
        leaf = next(event["Test"] for event in events if "/" in event.get("Test", ""))
        first, second = [i for i, event in enumerate(events) if event.get("Test") == leaf and event["Action"] == "run"][:2]
        pair = events[second:second + 2]
        del events[second:second + 2]
        events[first:first] = pair
        # Every global count is still ten, but one invocation has two copies
        # and the next has none. Aggregate counts alone must not accept it.
        with self.assertRaises(ValueError):
            native.verify_events(events, expected, 0)

    def test_unexpected_package_or_case_is_not_substitution(self):
        events = copy.deepcopy(self.events)
        events[2]["Test"] += "_renamed"
        events[3]["Test"] += "_renamed"
        with self.assertRaises(ValueError):
            native.verify_events(events, self.expected, 0)
        events = self.events + [{"Action": action, "Package": "example.invalid/extra"} for action in ("start", "pass")]
        with self.assertRaises(ValueError):
            native.verify_events(events, self.expected, 0)
        events = copy.deepcopy(self.events)
        for event in events:
            event["Package"] = "example.invalid/other"
        with self.assertRaises(ValueError):
            native.verify_events(events, self.expected, 0)

    def test_manifest_cannot_drop_duplicate_or_change_repetition_counts(self):
        mutations = []
        missing = copy.deepcopy(self.manifest)
        missing["families"]["TestWindowsLauncherABI"].pop()
        mutations.append(missing)
        duplicate = copy.deepcopy(self.manifest)
        duplicate["families"]["TestWindowsLauncherABI"][1] = "structures"
        mutations.append(duplicate)
        fewer = copy.deepcopy(self.manifest)
        fewer["repetition_count"] = 9
        mutations.append(fewer)
        boolean_count = copy.deepcopy(self.manifest)
        boolean_count["ordinary_count"] = True
        mutations.append(boolean_count)
        for value in mutations:
            with tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "manifest.json"
                path.write_text(json.dumps(value), encoding="utf-8")
                with self.assertRaises(ValueError):
                    native.read_manifest(path)

    def test_duplicate_json_and_truncated_events(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "events.jsonl"
            for content in ('{"Action":"run","Action":"pass"}\n', '{"Action":', '\n'):
                path.write_text(content, encoding="utf-8")
                with self.subTest(content=content), self.assertRaises(ValueError):
                    native.load_events(path)
        with self.assertRaises(ValueError):
            native.verify_events([], self.expected, 0)

    def test_workflow_timeout_covers_finite_case_budgets(self):
        seconds = sum(batch["timeout_seconds"] + 30 for batch in self.batches)
        self.assertEqual(seconds, 14850)
        workflow = Path(__file__).resolve().parents[1] / ".github/workflows/windows-verification.yml"
        # Retain W1's full bound; add the existing reserve, symlink acceptance,
        # and the separately bounded tool artifact preparation/acceptance.
        combined = seconds + 900 + 900 + 150 + 900 + 900 + 150 + 300
        self.assertEqual(combined, 19050)
        paths = workflow.read_text(encoding="utf-8").split("  paths:\n", 1)[1].split("  product:\n", 1)[0]
        self.assertIn(f"timeout-minutes: {(combined + 59) // 60}", paths)


class WindowsLauncherSourceTests(unittest.TestCase):
    """Real Git snapshots with synthetic Go output; no native tests execute."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.repo = Path(directory.name)
        self.git("init", "-q")
        (self.repo / ".gitignore").write_text(".omx/\n.naru/state/\n", encoding="utf-8")
        (self.repo / "source.go").write_text("package fixture\n", encoding="utf-8")
        self.git("add", ".")
        self.git("commit", "-qm", "Synthetic source fixture")
        self.manifest = native.read_manifest()
        self.batches = native.batches(self.manifest)
        self.output = self.repo / ".naru/state/evidence"
        self.commands = []

    def git(self, *args):
        return subprocess.check_output([
            "git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
            "-c", "commit.gpgsign=false", *args,
        ], cwd=self.repo, text=True).strip()

    def mutate(self, kind):
        if kind in ("dirty", "staged", "tree"):
            (self.repo / "source.go").write_text("package changed\n", encoding="utf-8")
        if kind in ("staged", "tree"):
            self.git("add", "source.go")
        if kind in ("head", "tree"):
            self.git("commit", "--allow-empty", "-qm", "Changed source identity")
        if kind == "untracked":
            (self.repo / "new.go").write_text("package fixture\n", encoding="utf-8")

    def run_acceptance(self, after_run=None, after_verify=None, before_tests=None, after_report=None):
        check_output, run, verify = subprocess.check_output, subprocess.run, native.verify_events

        def query(command, **kwargs):
            if command[0] == "go":
                return {
                    ("env", "GOHOSTOS"): "windows", ("env", "GOHOSTARCH"): "amd64",
                    ("env", "GOOS"): "windows", ("env", "GOARCH"): "amd64",
                    ("version",): "go version go1.23.12 windows/amd64",
                }[tuple(command[1:])]
            if command[0] == "sh":
                if before_tests:
                    before_tests()
                return "synthetic shell"
            return check_output(command, **{**kwargs, "cwd": self.repo})

        def execute(command, **kwargs):
            if command[:2] != ["go", "test"]:
                return run(command, **kwargs)
            batch = self.batches[len(self.commands)]
            self.commands.append(command)
            for event in successful_events(batch["expected"]):
                kwargs["stdout"].write((json.dumps(event) + "\n").encode("utf-8"))
            if after_run:
                after_run()
            return subprocess.CompletedProcess(command, 0)

        def validate(*args):
            result = verify(*args)
            if after_verify:
                after_verify()
            return result

        def report(message, **kwargs):
            if after_report and "matched run/pass pairs" in message:
                after_report()

        with patch.dict(os.environ, {"GOTOOLCHAIN": "local"}), \
                patch.object(subprocess, "check_output", side_effect=query), \
                patch.object(subprocess, "run", side_effect=execute), \
                patch.object(native, "verify_events", side_effect=validate), \
                patch("builtins.print", side_effect=report):
            native.run_batches(self.manifest, self.output)

    def assert_source_failure(self):
        self.assertFalse((self.output / "results.json").exists())
        failure = json.loads((self.output / "failure.json").read_text(encoding="utf-8"))
        self.assertIn("source", failure["error"])

    def test_clean_committed_source_allows_ignored_evidence(self):
        (self.repo / ".omx").mkdir()
        (self.repo / ".omx/context").write_text("ignored", encoding="utf-8")
        self.run_acceptance()
        self.assertEqual(len(self.commands), 5)
        metadata = json.loads((self.output / "source-and-tools.json").read_text(encoding="utf-8"))
        self.assertEqual(metadata["commit"], self.git("rev-parse", "HEAD"))
        self.assertEqual(metadata["tree"], self.git("rev-parse", "HEAD^{tree}"))
        self.assertEqual(metadata["worktree_status"], "")
        self.assertEqual(len(json.loads((self.output / "results.json").read_text(encoding="utf-8"))), 5)

    def test_dirty_staged_and_untracked_source_rejected_before_execution(self):
        for kind in ("dirty", "staged", "untracked"):
            with self.subTest(kind=kind):
                self.commands.clear()
                self.git("reset", "--hard", "-q", "HEAD")
                self.mutate(kind)
                self.output.mkdir(parents=True, exist_ok=True)
                (self.output / "results.json").write_text('[{"batch":"old-success"}]', encoding="utf-8")
                with self.assertRaisesRegex(ValueError, "source"):
                    self.run_acceptance()
                self.assertEqual(self.commands, [])
                self.assert_source_failure()

    def test_source_mutation_during_batch_cannot_certify_success(self):
        for kind in ("dirty", "staged", "untracked", "head", "tree"):
            with self.subTest(kind=kind):
                self.commands.clear()
                self.git("reset", "--hard", "-q", "HEAD")
                (self.repo / "new.go").unlink(missing_ok=True)
                with self.assertRaisesRegex(ValueError, "source"):
                    self.run_acceptance(after_run=lambda: self.mutate(kind))
                self.assertEqual(len(self.commands), 1)
                self.assert_source_failure()

    def test_mutation_between_batches_stops_next_execution(self):
        with self.assertRaisesRegex(ValueError, "source"):
            self.run_acceptance(after_report=lambda: self.mutate("head"))
        self.assertEqual(len(self.commands), 1)
        self.assert_source_failure()

    def test_mutation_before_first_batch_stops_execution(self):
        with self.assertRaisesRegex(ValueError, "source"):
            self.run_acceptance(before_tests=lambda: self.mutate("untracked"))
        self.assertEqual(self.commands, [])
        self.assert_source_failure()

    def test_mutation_after_last_batch_invalidates_final_results(self):
        def mutate_last():
            if len(self.commands) == len(self.batches):
                self.mutate("dirty")

        with self.assertRaisesRegex(ValueError, "source"):
            self.run_acceptance(after_report=mutate_last)
        self.assertEqual(len(self.commands), 5)
        self.assert_source_failure()

    def test_mutation_during_validation_invalidates_batch_success(self):
        with self.assertRaisesRegex(ValueError, "source"):
            self.run_acceptance(after_verify=lambda: self.mutate("dirty"))
        self.assertEqual(len(self.commands), 1)
        self.assert_source_failure()


if __name__ == "__main__":
    unittest.main()
