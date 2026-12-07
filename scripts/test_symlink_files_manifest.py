"""A passing parent or extra child cannot replace required native evidence."""

import copy
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import symlink_files_manifest as native
from symlink_files_manifest import requirements, verify_required


class SymlinkManifestTests(unittest.TestCase):
    def setUp(self):
        self.package = "fixture/fileset"
        self.family = self.package + "/TestSymlinkFileBinding"
        self.expected = {self.family: 1, self.family + "/content": 1}
        self.events = [
            {"Package": self.package, "Action": "start"},
            {"Package": self.package, "Test": "TestSymlinkFileBinding", "Action": "run"},
            {"Package": self.package, "Test": "TestSymlinkFileBinding/content", "Action": "run"},
            {"Package": self.package, "Test": "TestSymlinkFileBinding/content", "Action": "pass"},
            {"Package": self.package, "Test": "TestSymlinkFileBinding", "Action": "pass"},
            {"Package": self.package, "Action": "pass"},
        ]

    def test_complete_obligation_and_extra_child(self):
        events = copy.deepcopy(self.events)
        events[3:3] = [dict(Package=self.package, Test="TestSymlinkFileBinding/content/extra", Action=action)
                       for action in ("run", "pass")]
        self.assertEqual(verify_required(events, self.expected, 0), self.expected)

    def test_parent_pass_cannot_replace_missing_leaf(self):
        with self.assertRaises(ValueError):
            verify_required([e for e in self.events if e.get("Test") != "TestSymlinkFileBinding/content"], self.expected, 0)

    def test_child_failure_skip_and_process_failure_are_not_projected_away(self):
        for action in ("skip", "fail"):
            with self.subTest(action=action), self.assertRaises(ValueError):
                verify_required(self.events + [dict(Package=self.package, Test="unlisted", Action=action)], self.expected, 0)
        with self.assertRaises(ValueError):
            verify_required(self.events, self.expected, 1)

    def test_duplicate_missing_package_and_inverted_events(self):
        variants = [self.events + self.events, self.events[:-1], list(reversed(self.events))]
        for events in variants:
            with self.subTest(events=events), self.assertRaises(ValueError):
                verify_required(events, self.expected, 0)

    def test_platform_obligations_retain_both_callers_and_real_windows_cases(self):
        for host in ("darwin", "linux", "windows"):
            expected = requirements(host)
            for suffix in ("runner/TestSymlinkBindingLifecycle/check_after_changed",
                           "runner/TestSymlinkBindingLifecycle/surface_after_changed",
                           "cli/TestSymlinkBindingCLI/privacy",
                           "fileset/TestSymlinkFileBindingUnicodeExclusions/git/literal/target_unselected",
                           "fileset/TestSymlinkFileBindingUnicodeExclusions/walk/literal/target_unselected",
                           "fileset/TestSymlinkFileBindingInvalidUTF8Patterns/exclude"):
                self.assertIn("github.com/Chaebin-Park/naru/internal/" + suffix, expected)
        windows = requirements("windows")
        for case in ("junction_root", "junction_ancestor", "sharing_denied", "case_alias", "raw_reparse_model"):
            self.assertIn("github.com/Chaebin-Park/naru/internal/fileset/TestSymlinkBindingWindows/" + case, windows)


PACKAGE = "github.com/Chaebin-Park/naru/internal/fileset"
FAMILY = "TestSymlinkBindingCapabilities"
SHORT_NAME = "TestSymlinkBindingWindowsShortNameCapability"
DIAGNOSTICS = {
    FAMILY + "/case_alias": "case-insensitive alias unavailable on this filesystem",
    FAMILY + "/normalization_alias": "normalization alias unavailable on this filesystem",
    FAMILY + "/case_sensitive": "case-sensitive distinct-name capability unavailable",
}


def capability_events(unavailable=(), windows=False):
    """Synthetic event fixtures only; never evidence of native execution."""
    events = [dict(Package=PACKAGE, Action="start"), dict(Package=PACKAGE, Test=FAMILY, Action="run")]

    def probe(test, diagnostic):
        events.append(dict(Package=PACKAGE, Test=test, Action="run"))
        if test in unavailable:
            events.append(dict(Package=PACKAGE, Test=test, Action="output",
                               Output="    fixture_test.go:12: " + diagnostic + "\n"))
            events.append(dict(Package=PACKAGE, Test=test, Action="output", Output="--- SKIP: " + test + " (0.00s)\n"))
        events.append(dict(Package=PACKAGE, Test=test, Action="skip" if test in unavailable else "pass"))

    for test, diagnostic in DIAGNOSTICS.items():
        probe(test, diagnostic)
    events.append(dict(Package=PACKAGE, Test=FAMILY, Action="pass"))
    if windows:
        probe(SHORT_NAME, "8.3 alias capability unavailable: Access is denied.")
    events.append(dict(Package=PACKAGE, Action="pass"))
    return events


class SymlinkCapabilityTests(unittest.TestCase):
    def setUp(self):
        self.probes = {PACKAGE + "/" + test: [message] for test, message in DIAGNOSTICS.items()}
        self.events = capability_events()

    def verify(self, events, exit_code=0):
        return native.verify_capabilities(events, self.probes, exit_code)

    def test_mixed_available_and_unavailable_retains_actual_diagnostics(self):
        unavailable = [FAMILY + "/case_alias", FAMILY + "/normalization_alias"]
        events = capability_events(unavailable)
        original = copy.deepcopy(events)
        report = self.verify(events)
        self.assertEqual(events, original, "validation must not rewrite retained skip evidence")
        self.assertEqual(set(report), set(self.probes), "parent passes are not capability coverage")
        for test, diagnostic in DIAGNOSTICS.items():
            result = report[PACKAGE + "/" + test]
            self.assertEqual(result, {"status": "UNAVAILABLE", "diagnostic": diagnostic}
                             if test in unavailable else {"status": "PASS"})

    def test_all_available_and_all_unavailable(self):
        for unavailable in ((), tuple(DIAGNOSTICS)):
            with self.subTest(unavailable=unavailable):
                report = self.verify(capability_events(unavailable))
                self.assertEqual([r["status"] for r in report.values()],
                                 ["UNAVAILABLE" if unavailable else "PASS"] * 3)

    def test_each_probe_is_required_even_with_passing_parent(self):
        for test in DIAGNOSTICS:
            with self.subTest(test=test), self.assertRaises(ValueError):
                self.verify([e for e in self.events if e.get("Test") != test])
        with self.assertRaises(ValueError):
            self.verify([e for e in self.events if e.get("Test") not in DIAGNOSTICS])

    def test_failures_and_nonzero_process_are_not_unavailable(self):
        events = capability_events([FAMILY + "/case_alias"])
        next(e for e in events if e["Action"] == "skip")["Action"] = "fail"
        with self.assertRaises(ValueError):
            self.verify(events)
        for exit_code in (1, 70, -9):
            with self.subTest(exit_code=exit_code), self.assertRaises(ValueError):
                self.verify(self.events, exit_code)

    def test_unrelated_missing_or_misattributed_skip_diagnostic_is_rejected(self):
        for replacement in ("symlink privilege unavailable", "", DIAGNOSTICS[FAMILY + "/normalization_alias"]):
            events = capability_events([FAMILY + "/case_alias"])
            events[3]["Output"] = "    fixture_test.go:12: " + replacement + "\n"
            with self.subTest(replacement=replacement), self.assertRaises(ValueError):
                self.verify(events)
        events = capability_events([FAMILY + "/case_alias"])
        events.insert(4, dict(events[3], Output="    fixture_test.go:13: unrelated later skip\n"))
        with self.assertRaises(ValueError):
            self.verify(events)
        for test in (FAMILY, FAMILY + "/unlisted"):
            events = self.events[:-2] + [dict(Package=PACKAGE, Test=test, Action="skip")] + self.events[-2:]
            with self.subTest(test=test), self.assertRaises(ValueError):
                self.verify(events)

    def test_duplicate_out_of_order_and_unfinished_events_are_rejected(self):
        variants = [[], self.events[:-1], self.events[:-2], self.events[:3] + self.events[4:],
                    list(reversed(self.events)), self.events[:2] + self.events[3:4] + self.events[2:3] + self.events[4:]]
        for index in range(len(self.events)):
            variants.append(self.events[:index] + [self.events[index]] + self.events[index:])
        for events in variants:
            with self.subTest(events=events), self.assertRaises(ValueError):
                self.verify(events)

    def test_unexpected_case_package_and_scheduling_events_are_rejected(self):
        for action in ("pause", "cont", "unknown"):
            events = self.events[:3] + [dict(self.events[2], Action=action)] + self.events[3:]
            with self.subTest(action=action), self.assertRaises(ValueError):
                self.verify(events)
        for package, test in ((PACKAGE, FAMILY + "/extra"), ("fixture/other", FAMILY)):
            events = self.events[:-2] + [dict(Package=package, Test=test, Action=action)
                                         for action in ("run", "pass")] + self.events[-2:]
            with self.subTest(package=package, test=test), self.assertRaises(ValueError):
                self.verify(events)

    def test_duplicate_keys_and_truncated_json_are_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "events.jsonl"
            for content in ('{"Action":"run","Action":"pass"}\n', '{"Action":', '\n'):
                path.write_text(content, encoding="utf-8")
                with self.subTest(content=content), self.assertRaises(ValueError):
                    native.load_events(path)

    def test_manifest_schedules_exact_probes_for_every_host(self):
        for host in ("darwin", "linux", "windows"):
            with self.subTest(host=host):
                probes = native.capabilities(host)
                expected = set(self.probes)
                if host == "windows":
                    expected.add(PACKAGE + "/" + SHORT_NAME)
                self.assertEqual(set(probes), expected)
                self.assertFalse(set(probes) & set(requirements(host)))
                report = native.verify_capabilities(capability_events(DIAGNOSTICS, host == "windows"), probes, 0)
                self.assertEqual(sum(r["status"] == "UNAVAILABLE" for r in report.values()), 3)

    def test_windows_short_name_missing_failure_and_unavailability(self):
        probes = native.capabilities("windows")
        key = PACKAGE + "/" + SHORT_NAME
        for diagnostic in ("8.3 alias capability unavailable: Access is denied.", "filesystem did not generate an 8.3 alias"):
            events = capability_events([SHORT_NAME], windows=True)
            next(e for e in events if e.get("Test") == SHORT_NAME and "fixture_test" in e.get("Output", ""))["Output"] = (
                "    symlink_windows_test.go:212: " + diagnostic + "\n")
            with self.subTest(diagnostic=diagnostic):
                self.assertEqual(native.verify_capabilities(events, probes, 0)[key],
                                 {"status": "UNAVAILABLE", "diagnostic": diagnostic})
        with self.assertRaises(ValueError):
            native.verify_capabilities(self.events, probes, 0)
        events = capability_events(windows=True)
        next(e for e in events if e.get("Test") == SHORT_NAME and e["Action"] == "pass")["Action"] = "fail"
        with self.assertRaises(ValueError):
            native.verify_capabilities(events, probes, 0)


class SymlinkCapabilityBatchTests(unittest.TestCase):
    """Mock source/tool invocations; these tests cannot run native acceptance."""

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.output = Path(directory.name)
        self.source = {"commit": "fixture-commit", "tree": "fixture-tree", "worktree_status": ""}
        self.required = {PACKAGE + "/TestRequired": 1}
        self.calls = []

    def run_fixture(self, host="linux", capability_exit=0, mutate=False):
        def source(expected=None):
            self.calls.append(("source", expected))
            if expected is not None:
                self.assertEqual(expected, self.source)
            if mutate and any(kind == "capability" for kind, _ in self.calls):
                raise ValueError("native source HEAD/tree changed during acceptance")
            return self.source

        def execute(command, **kwargs):
            capability = "SymlinkBindingCapabilities" in command[-1]
            self.calls.append(("capability" if capability else "required", command))
            self.assertIn("-count=1", command)
            self.assertEqual(kwargs["env"]["NARU_SYMLINK_ACCEPTANCE"], "1")
            if capability:
                self.assertEqual(command[5:-2], [PACKAGE])
                self.assertIn("-timeout=2m", command)
                self.assertEqual(kwargs["timeout"], 150)
                self.assertEqual(bool(re.fullmatch(command[-1], SHORT_NAME)), host == "windows")
                events = capability_events([FAMILY + "/case_alias"], windows=host == "windows")
            else:
                events = [dict(Package=PACKAGE, Action="start"),
                          dict(Package=PACKAGE, Test="TestRequired", Action="run"),
                          dict(Package=PACKAGE, Test="TestRequired", Action="pass"),
                          dict(Package=PACKAGE, Action="pass")]
            kwargs["stdout"].write("".join(json.dumps(e) + "\n" for e in events))
            kwargs["stderr"].write("fixture stderr\n")
            return subprocess.CompletedProcess(command, capability_exit if capability else 0)

        system = {"linux": "Linux", "darwin": "Darwin", "windows": "Windows"}[host]
        version = "go1.27.4" if host == "darwin" else "go1.23.12"
        with patch.dict(os.environ, {"GOTOOLCHAIN": "local"}), \
                patch.object(native, "check_source", side_effect=source), \
                patch.object(native, "requirements", return_value=self.required), \
                patch.object(native.platform, "system", return_value=system), \
                patch.object(native.platform, "platform", return_value="fixture-host"), \
                patch.object(native.subprocess, "check_output", side_effect=[
                    f"{host}\namd64\n{host}\namd64\n", f"go version {version} {host}/amd64\n"]), \
                patch.object(native.subprocess, "run", side_effect=execute), patch("builtins.print"):
            native.run(self.output)

    def test_distinct_source_identified_batches_and_honest_reports(self):
        for host in ("darwin", "linux", "windows"):
            with self.subTest(host=host):
                self.calls.clear()
                self.run_fixture(host)
                executions = [(i, kind) for i, (kind, _) in enumerate(self.calls) if kind != "source"]
                self.assertEqual([kind for _, kind in executions], ["required", "capability"])
                for index, _ in executions:
                    self.assertEqual(self.calls[index - 1], ("source", self.source))
                    self.assertEqual(self.calls[index + 1], ("source", self.source))
                report = json.loads((self.output / "capability-results.json").read_text(encoding="utf-8"))
                self.assertEqual(report["commit"], self.source["commit"])
                self.assertEqual(report["tree"], self.source["tree"])
                self.assertEqual(report["host"], host)
                self.assertEqual(report["passed_probes"], 3 if host == "windows" else 2)
                self.assertEqual(report["unavailable_probes"], 1)
                self.assertEqual(report["results"][PACKAGE + "/" + FAMILY + "/case_alias"]["status"], "UNAVAILABLE")
                self.assertIn("SymlinkBindingCapabilities", report["command"][-1])
                self.assertEqual(report["exit_code"], 0)
                required = json.loads((self.output / "results.json").read_text(encoding="utf-8"))
                self.assertEqual(required["required_run_pass_pairs"], 1)
                self.assertEqual(required["counts"], self.required)
                self.assertIn('"skip"', (self.output / "capability-events.jsonl").read_text(encoding="utf-8"))
                for name in ("events.jsonl", "stderr.log", "capability-stderr.log"):
                    self.assertTrue((self.output / name).read_text(encoding="utf-8"))

    def test_capability_process_or_source_failure_invalidates_success(self):
        for options in ({"capability_exit": 1}, {"mutate": True}):
            with self.subTest(options=options):
                self.calls.clear()
                for name in ("results.json", "capability-results.json"):
                    (self.output / name).write_text('{"old": "success"}', encoding="utf-8")
                with self.assertRaises(ValueError):
                    self.run_fixture(**options)
                self.assertFalse((self.output / "results.json").exists())
                self.assertFalse((self.output / "capability-results.json").exists())
                self.assertTrue((self.output / "failure.json").exists())
                self.assertTrue((self.output / "capability-events.jsonl").exists())


if __name__ == "__main__":
    unittest.main()
