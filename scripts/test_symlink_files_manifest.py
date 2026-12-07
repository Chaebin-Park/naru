"""A passing parent or extra child cannot replace required native evidence."""

import copy
import unittest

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
                           "cli/TestSymlinkBindingCLI/privacy"):
                self.assertIn("github.com/Chaebin-Park/naru/internal/" + suffix, expected)
        windows = requirements("windows")
        for case in ("junction_root", "junction_ancestor", "sharing_denied", "case_alias", "raw_reparse_model"):
            self.assertIn("github.com/Chaebin-Park/naru/internal/fileset/TestSymlinkBindingWindows/" + case, windows)


if __name__ == "__main__":
    unittest.main()
