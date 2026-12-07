"""Synthetic protocol regressions; none of these events are native evidence."""

import copy
import contextlib
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import tool_files_manifest as native
from test_windows_product_manifest import successful_events


def capability_events(probes, unavailable=()):
    events = successful_events(native.expected_tests(probes))
    for key in unavailable:
        package, test = key.split("/Test", 1)
        test = "Test" + test
        index = next(i for i, event in enumerate(events)
                     if event.get("Test") == test and event["Action"] == "pass")
        events[index]["Action"] = "skip"
        events.insert(index, {
            "Package": package, "Test": test, "Action": "output",
            "Output": "    fixture_test.go:12: " + probes[key][0] + "\n",
        })
    return events


class ToolManifestTests(unittest.TestCase):
    def setUp(self):
        self.manifest = native.read_manifest()

    def test_identity_shape_and_budget_mutations_reject(self):
        variants = []
        for key, value in (("schema", True), ("task", "NARU-072"),
                           ("predecessor_source", "0" * 40), ("extra", 1)):
            candidate = copy.deepcopy(self.manifest)
            candidate[key] = value
            variants.append(candidate)
        for mutation in ("duplicate", "bad_name", "missing_platform", "budget", "capability"):
            candidate = copy.deepcopy(self.manifest)
            if mutation == "duplicate":
                candidate["required"]["linux"].append(candidate["required"]["linux"][0])
            elif mutation == "bad_name":
                candidate["required"]["linux"][0] = "unrelated/test"
            elif mutation == "missing_platform":
                del candidate["required"]["windows"]
            elif mutation == "budget":
                candidate["budgets"]["predecessor_prepare_seconds"] = 899
            else:
                candidate["capability_only"]["linux"] = {}
            variants.append(candidate)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "manifest.json"
            for candidate in variants:
                path.write_text(json.dumps(candidate), encoding="utf-8")
                with self.subTest(candidate=candidate), self.assertRaises(ValueError):
                    native.read_manifest(path)
            path.write_text('{"schema":1,"schema":1}', encoding="utf-8")
            with self.assertRaises(ValueError):
                native.read_manifest(path)

    def test_every_frozen_obligation_is_required(self):
        for host, names in self.manifest["required"].items():
            expected = native.expected_tests(names)
            events = successful_events(expected)
            self.assertEqual(native.verify_required(events, expected, 0), expected)
            for key in expected:
                package, name = key.split("/Test", 1)
                missing = [e for e in events
                           if (e.get("Package"), e.get("Test")) != (package, "Test" + name)]
                with self.subTest(host=host, missing=key), self.assertRaises(ValueError):
                    native.verify_required(missing, expected, 0)

    def test_failure_skip_duplicates_inversion_and_process_failure_reject(self):
        expected = native.expected_tests(self.manifest["required"]["linux"])
        events = successful_events(expected)
        for action in ("fail", "skip"):
            with self.subTest(action=action), self.assertRaises(ValueError):
                native.verify_required(events + [{"Package": "unlisted", "Test": "TestExtra",
                                                  "Action": action}], expected, 0)
        for variant in (events + events, list(reversed(events)), events[:-1]):
            with self.assertRaises(ValueError):
                native.verify_required(variant, expected, 0)
        with self.assertRaises(ValueError):
            native.verify_required(events, expected, 1)

    def test_capability_unavailability_is_separate_and_strict(self):
        for host, probes in self.manifest["capability_only"].items():
            unavailable = [next(iter(probes))]
            events = capability_events(probes, unavailable)
            before = copy.deepcopy(events)
            results = native.verify_capabilities(events, probes, 0)
            self.assertEqual(events, before)
            self.assertEqual(results[unavailable[0]]["status"], "UNAVAILABLE")
            self.assertEqual(sum(v["status"] == "PASS" for v in results.values()), len(probes) - 1)
            for variant in ([], events + events, list(reversed(events)), events[:-1]):
                with self.subTest(host=host), self.assertRaises(ValueError):
                    native.verify_capabilities(variant, probes, 0)
            altered = copy.deepcopy(events)
            next(e for e in altered if e["Action"] == "output")["Output"] = "    fixture_test.go:12: setup failed\n"
            with self.assertRaises(ValueError):
                native.verify_capabilities(altered, probes, 0)
            with self.assertRaises(ValueError):
                native.verify_capabilities(events, probes, 1)

    def test_unlisted_event_corruption_cannot_hide_behind_required_projection(self):
        expected = native.expected_tests(self.manifest["required"]["linux"])
        events = successful_events(expected)
        parent = next(key for key in expected if "/" not in key.split("/Test", 1)[1])
        package, test = parent.split("/Test", 1)
        test = "Test" + test
        index = next(i for i, event in enumerate(events)
                     if event.get("Package") == package and event.get("Test") == test
                     and event["Action"] == "pass")
        child = test + "/additional_valid_case"
        good = [{"Package": package, "Test": child, "Action": action}
                for action in ("run", "pass")]
        self.assertEqual(native.verify_required(events[:index] + good + events[index:], expected, 0), expected)
        bad = [
            [{"Package": package, "Test": child, "Action": "unexpected"}],
            [{"Package": package, "Test": child}],
            [good[0]], [good[1]], good + good,
            [{"Package": package, "Test": child, "Action": "output", "Output": 4}],
        ]
        bad.extend([[{"Package": package, "Test": value, "Action": "output", "Output": "fixture"}]
                    for value in (None, False, 0, 7, [], {}, "")])
        for extra in bad:
            with self.subTest(extra=extra), self.assertRaises(ValueError):
                native.verify_required(events[:index] + extra + events[index:], expected, 0)
        with self.assertRaises(ValueError):
            native.verify_required(events + good, expected, 0)

    def test_native_and_predecessor_obligations_are_explicit(self):
        prefix = "github.com/Chaebin-Park/naru/internal/"
        for names in self.manifest["required"].values():
            for name in (
                "runner/TestToolArtifactBindingLifecycle/check_after_changed",
                "runner/TestToolArtifactBindingLifecycle/surface_after_changed",
                "observation/TestToolArtifactBindingCompatibility/pack_raw_bytes",
                "cli/TestToolArtifactBindingPredecessor/parser_rejection",
                "cli/TestToolArtifactBindingPredecessor/legacy_bait_no_fallback",
                "fileset/TestToolArtifactBindingBudget/triple_role",
            ):
                self.assertIn(prefix + name, names)
        windows = self.manifest["required"]["windows"]
        for leaf in ("file_symlink", "junction_ancestor", "case_alias", "sharing_denied",
                     "default_mode", "winsymlink_0", "raw_attribute_model"):
            self.assertIn(prefix + "fileset/TestToolArtifactBindingWindows/" + leaf, windows)

    def test_workflows_prepare_once_before_tests_and_preserve_finite_budgets(self):
        workflows = Path(__file__).resolve().parent.parent / ".github" / "workflows"
        linux = (workflows / "linux-verification.yml").read_text(encoding="utf-8")
        windows = (workflows / "windows-verification.yml").read_text(encoding="utf-8")
        paths = windows.split("  paths:\n", 1)[1].split("  product:\n", 1)[0]
        product = windows.split("  product:\n", 1)[1]
        symlinks = 900 + 150
        tools = sum(self.manifest["budgets"][key] for key in (
            "predecessor_prepare_seconds", "mandatory_outer_seconds", "capability_outer_seconds"))
        margin = self.manifest["budgets"]["job_margin_seconds"]
        launcher = json.loads((native.MANIFEST.parent / "windows-launcher-w1-manifest.json").read_text())
        # The established W1 budget is independently asserted by its own validator tests.
        from windows_launcher_manifest import batches
        w1 = sum(batch["timeout_seconds"] + 30 for batch in batches(launcher))
        for workflow, reserved, first_test in (
            (linux, 1800, "run: sh scripts/ci-go-verify.sh"),
            (paths, w1 + 900, "run: go vet ./..."),
        ):
            with self.subTest(first_test=first_test):
                minutes = (reserved + symlinks + tools + margin + 59) // 60
                self.assertIn(f"timeout-minutes: {minutes}\n", workflow)
                self.assertIn("fetch-depth: 0", workflow)
                self.assertIn("ref: ${{ github.sha }}", workflow)
                self.assertIn("persist-credentials: false", workflow)
                self.assertEqual(workflow.count("--prepare-only"), 1)
                self.assertLess(workflow.index("--prepare-only"), workflow.index(first_test))
                for name in ("METADATA", "BINARY", "SOURCE", "SHA256"):
                    self.assertIn("NARU_TOOL_PREDECESSOR_" + name, workflow)
                self.assertIn("GITHUB_ENV", workflow)
                self.assertIn("Retain native tool artifact evidence\n        if: always()", workflow)
                self.assertIn("Count native symlink dependency acceptance", workflow)
        self.assertIn("timeout-minutes: 342", product)
        self.assertNotIn("tool_files_manifest.py", product)
        web = (workflows / "ci-smoke.yml").read_text(encoding="utf-8")
        self.assertIn("timeout-minutes: 10", web)
        self.assertIn("fetch-depth: 0", web)


class ToolAcceptanceBatchTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.output = Path(directory.name)
        self.manifest = native.read_manifest()
        self.source = {"commit": "fixture-commit", "tree": "fixture-tree", "worktree_status": ""}
        self.predecessor = {"source": native.PREDECESSOR, "sha256": "a" * 64,
                            "binary": str(self.output / "predecessor"), "go": "go version go1.23.12 linux/amd64"}
        self.calls = []

    def run_fixture(self, failure="", prepare_only=False, reuse=False):
        self.calls = []
        expected = native.expected_tests(self.manifest["required"]["linux"])
        probes = self.manifest["capability_only"]["linux"]

        def source(previous=None):
            if previous is not None:
                self.assertEqual(previous, self.source)
            if failure == "source" and self.calls:
                raise ValueError("source changed")
            return self.source

        def identity(metadata, host, arch):
            self.assertEqual((metadata, host, arch), (self.predecessor, "linux", "amd64"))
            if failure == "predecessor" and self.calls:
                raise ValueError("predecessor binary changed")
            return {"NARU_TOOL_PREDECESSOR_BINARY": metadata["binary"],
                    "NARU_TOOL_PREDECESSOR_SOURCE": metadata["source"],
                    "NARU_TOOL_PREDECESSOR_SHA256": metadata["sha256"]}

        def execute(command, **kwargs):
            is_capability = "Capabilities" in command[-1]
            self.calls.append("capability" if is_capability else "required")
            self.assertEqual(kwargs["env"]["NARU_TOOL_PREDECESSOR_SOURCE"], native.PREDECESSOR)
            self.assertEqual(kwargs["env"]["NARU_TOOL_PREDECESSOR_SHA256"], "a" * 64)
            self.assertEqual(kwargs["timeout"], 150 if is_capability else 900)
            self.assertIn("-timeout=2m" if is_capability else "-timeout=12m", command)
            if failure == "subprocess":
                raise subprocess.TimeoutExpired(command, kwargs["timeout"])
            events = capability_events(probes, [next(iter(probes))]) if is_capability else successful_events(expected)
            if is_capability and failure == "missing_capability":
                events = []
            if not is_capability and failure == "skip":
                events.append({"Package": "unexpected", "Test": "TestExtra", "Action": "skip"})
            for event in events:
                kwargs["stdout"].write(json.dumps(event) + "\n")
            return subprocess.CompletedProcess(command, 1 if failure == "exit" else 0)

        supplied = self.output / "provided.json"
        if reuse:
            supplied.write_text(json.dumps(self.predecessor), encoding="utf-8")
        with patch.object(native, "check_source", side_effect=source), \
                patch.object(native, "native_toolchain", return_value=("linux", "amd64", "go version go1.27.4 linux/amd64")), \
                patch.object(native.platform, "platform", return_value="synthetic-linux"), \
                patch.object(native, "prepare_predecessor", return_value=self.predecessor) as prepare, \
                patch.object(native, "verify_predecessor", side_effect=identity), \
                patch.object(native.subprocess, "run", side_effect=execute), \
                patch.dict(os.environ, {"NARU_TOOL_PREDECESSOR_METADATA": str(supplied) if reuse else ""}), \
                contextlib.redirect_stdout(io.StringIO()):
            if failure == "prepare":
                prepare.side_effect = ValueError("predecessor unavailable")
            native.run(self.output, prepare_only)
            self.assertEqual(prepare.call_count, 0 if reuse else 1)

    def test_success_requires_both_batches_and_retains_unavailability(self):
        self.run_fixture()
        self.assertEqual(self.calls, ["required", "capability"])
        required = json.loads((self.output / "results.json").read_text())
        capability = json.loads((self.output / "capability-results.json").read_text())
        self.assertEqual(required["predecessor_source"], native.PREDECESSOR)
        self.assertEqual(capability["unavailable_probes"], 1)
        self.assertEqual(required["commit"], self.source["commit"])

    def test_failed_rerun_cannot_reuse_either_success(self):
        for failure in ("source", "predecessor", "prepare", "subprocess", "missing_capability", "skip", "exit"):
            self.run_fixture()
            with self.subTest(failure=failure), self.assertRaises((ValueError, subprocess.SubprocessError)):
                self.run_fixture(failure)
            for name in ("results.json", "capability-results.json"):
                self.assertFalse((self.output / name).exists())
            self.assertTrue((self.output / "failure.json").exists())

    def test_prepare_only_does_not_run_acceptance(self):
        self.run_fixture(prepare_only=True)
        self.assertEqual(self.calls, [])
        self.assertTrue((self.output / "predecessor.json").exists())
        self.assertFalse((self.output / "results.json").exists())

    def test_verified_reuse_preserves_actual_build_toolchain(self):
        self.run_fixture(reuse=True)
        retained = json.loads((self.output / "predecessor.json").read_text())
        self.assertEqual(retained["go"], "go version go1.23.12 linux/amd64")
        self.assertEqual(self.calls, ["required", "capability"])


class ToolPredecessorIdentityTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.binary = Path(directory.name) / "naru"
        self.binary.write_bytes(b"synthetic binary")
        self.info = (str(self.binary) + ": go1.23.12\n"
                     "\tpath\tgithub.com/Chaebin-Park/naru/cmd/naru\n"
                     "\tbuild\tGOOS=linux\n\tbuild\tGOARCH=amd64\n"
                     "\tbuild\tvcs.revision=" + native.PREDECESSOR + "\n\tbuild\tvcs.modified=false\n")
        self.metadata = {
            "schema": 1, "source": native.PREDECESSOR, "tree": "b" * 40, "worktree_status": "",
            "binary": str(self.binary), "sha256": hashlib.sha256(self.binary.read_bytes()).hexdigest(),
            "host": "linux", "arch": "amd64", "go": "go version go1.23.12 linux/amd64", "build_info": self.info,
        }

    def command(self, args, deadline, **kwargs):
        if args[:2] == ["git", "merge-base"]:
            return ""
        if args[:2] == ["git", "rev-parse"]:
            return "b" * 40 + "\n"
        if args[:3] == ["go", "version", "-m"]:
            return self.info
        self.fail("unexpected identity subprocess: " + repr(args))

    def test_valid_identity_then_mutated_source_metadata_or_binary_reject(self):
        with patch.object(native, "bounded", side_effect=self.command):
            env = native.verify_predecessor(self.metadata, "linux", "amd64")
            self.assertEqual(env["NARU_TOOL_PREDECESSOR_SHA256"], self.metadata["sha256"])
            for key, value in (("schema", True), ("source", "0" * 40), ("tree", "0" * 40),
                               ("worktree_status", "dirty"), ("host", "windows"),
                               ("sha256", "0" * 64), ("go", "go version go1.27.4 linux/amd64"),
                               ("build_info", "unverified")):
                metadata = dict(self.metadata, **{key: value})
                with self.subTest(key=key), self.assertRaises(ValueError):
                    native.verify_predecessor(metadata, "linux", "amd64")
            self.binary.write_bytes(b"changed")
            with self.assertRaises(ValueError):
                native.verify_predecessor(self.metadata, "linux", "amd64")

    def test_subprocess_uses_remaining_deadline_and_late_success_rejects(self):
        completed = subprocess.CompletedProcess(["fixture"], 0, stdout="ok")
        with patch.object(native.time, "monotonic", side_effect=[20, 21]), \
                patch.object(native.subprocess, "run", return_value=completed) as run:
            self.assertEqual(native.bounded(["fixture"], 50, cap=600), "ok")
            self.assertEqual(run.call_args.kwargs["timeout"], 30)
        for times in ([50], [20, 51]):
            with patch.object(native.time, "monotonic", side_effect=times), \
                    patch.object(native.subprocess, "run", return_value=completed), \
                    self.assertRaises(TimeoutError):
                native.bounded(["fixture"], 50)


if __name__ == "__main__":
    unittest.main()
