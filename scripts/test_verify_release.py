"""Synthetic policy tests; the test-owned gh stub never verifies or signs artifacts."""

import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

SCRIPT = Path(__file__).with_name("verify-release.py").resolve()
SPEC = importlib.util.spec_from_file_location("verify_release", SCRIPT)
VERIFY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VERIFY)
SOURCE = "a" * 40
REPOSITORY_ID = "1443888618"


def verified_row(repository_id=REPOSITORY_ID):
    # Deliberately synthetic: only the documented verified-output structure.
    return {"verificationResult": {
        "signature": {"certificate": {"sourceRepositoryIdentifier": repository_id}},
        "statement": {"predicate": {}},
    }}


@unittest.skipIf(os.name == "nt", "subprocess fixture requires POSIX executable scripts")
class ReleaseVerification(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        stub = self.bin / "gh"
        stub.write_text('''#!/usr/bin/env python3
import json
from pathlib import Path
import sys
import time
root = Path(__file__).parent.parent
(root / "argv.json").write_text(json.dumps(sys.argv[1:]))
sys.stdout.buffer.write((root / "stdout").read_bytes())
sys.stdout.buffer.flush()
sys.stderr.write("private-verifier-detail\\n")
time.sleep(float((root / "delay").read_text()))
sys.exit(int((root / "status").read_text()))
''', encoding="utf-8")
        stub.chmod(0o700)
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + str(Path(sys.executable).parent))
        self.artifact = self.root / "archive with spaces.tar.gz"
        self.artifact.write_bytes(b"synthetic artifact")
        self.bundle = self.root / "bundle.jsonl"
        # The helper must never parse the unverified bundle itself.
        self.bundle.write_bytes(b"not a bundle; the synthetic verifier owns this input")
        self.argv = self.root / "argv.json"
        self.configure([verified_row()])

    def configure(self, rows=None, *, raw=None, status=0, delay=0):
        self.argv.unlink(missing_ok=True)
        (self.root / "stdout").write_bytes(raw if raw is not None else json.dumps(rows).encode())
        (self.root / "status").write_text(str(status))
        (self.root / "delay").write_text(str(delay))

    def cli(self, *args):
        return subprocess.run([sys.executable, "-B", str(SCRIPT), *args], cwd=self.root,
                              env=self.env, capture_output=True, text=True, timeout=10,
                              check=False)

    def verify(self, *extra):
        return self.cli(str(self.artifact), "--source", SOURCE, "--version", "v1.2.3", *extra)

    def assert_rejected(self, result, *, invoked=True):
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")
        self.assertNotIn("private-verifier-detail", result.stderr)
        self.assertNotIn(str(self.root), result.stderr)
        self.assertEqual(self.argv.exists(), invoked)

    def assert_policy(self, *, validation=False, bundle=False, artifact=None):
        argv = json.loads(self.argv.read_text())
        self.assertEqual(argv[:3], ["attestation", "verify", str(artifact or self.artifact)])
        workflow = "release-attestation-validation.yml" if validation else "release.yml"
        ref = "refs/heads/ci/release-attestation-validation" if validation else "refs/tags/v1.2.3"
        expected = {
            "--repo": "Chaebin-Park/naru",
            "--cert-identity": f"https://github.com/Chaebin-Park/naru/.github/workflows/{workflow}@{ref}",
            "--cert-oidc-issuer": "https://token.actions.githubusercontent.com",
            "--signer-digest": SOURCE,
            "--source-digest": SOURCE,
            "--source-ref": ref,
            "--predicate-type": "https://slsa.dev/provenance/v1",
            "--format": "json",
        }
        if bundle:
            expected["--bundle"] = str(self.bundle)
        flags = argv[3:]
        self.assertEqual(flags.count("--deny-self-hosted-runners"), 1)
        flags.remove("--deny-self-hosted-runners")
        self.assertEqual(len(flags), 2 * len(expected))
        self.assertEqual(set(flags[::2]), set(expected))
        for flag, value in zip(flags[::2], flags[1::2]):
            self.assertEqual(flags.count(flag), 1)
            self.assertEqual(value, expected[flag])

    def test_production_constraints_and_unparsed_optional_bundle(self):
        for bundle in (False, True):
            with self.subTest(bundle=bundle):
                result = self.verify(*(["--bundle", str(self.bundle)] if bundle else []))
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn(REPOSITORY_ID, result.stdout)
                self.assertEqual(result.stderr, "")
                self.assert_policy(bundle=bundle)

    def test_validation_uses_only_its_workflow_and_branch(self):
        result = self.cli(str(self.artifact), "--source", SOURCE, "--validation")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assert_policy(validation=True)

    def test_dash_paths_are_absolute_argument_values_without_shell_expansion(self):
        self.artifact = self.root / "-archive;$(touch injected)"
        self.artifact.write_bytes(b"synthetic")
        self.bundle = self.root / "--repo=other"
        self.bundle.write_bytes(b"synthetic")
        result = self.cli("--source", SOURCE, "--version", "v1.2.3",
                          "--bundle=" + self.bundle.name, "--", self.artifact.name)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assert_policy(bundle=True)
        self.assertFalse((self.root / "injected").exists())

    def test_all_verified_certificates_must_match(self):
        self.configure([verified_row(), verified_row()])
        self.assertEqual(self.verify().returncode, 0)
        invalid = (None, "", "9", "01443888618", "1443888618 ", 1443888618,
                   1443888618.0, True, {}, [], [REPOSITORY_ID, "9"])
        for repository_id in invalid:
            for position in (0, 1):
                with self.subTest(repository_id=repository_id, position=position):
                    rows = [verified_row(), verified_row()]
                    rows[position] = verified_row(repository_id)
                    self.configure(rows)
                    self.assert_rejected(self.verify())
        row = verified_row()
        del row["verificationResult"]["signature"]["certificate"]["sourceRepositoryIdentifier"]
        self.configure([row])
        self.assert_rejected(self.verify())

    def test_predicate_identity_neither_grants_nor_denies_certificate_identity(self):
        for certified, claimed, accepted in (("9", REPOSITORY_ID, False), (REPOSITORY_ID, "9", True)):
            row = verified_row(certified)
            row["verificationResult"]["statement"]["predicate"] = {
                "buildDefinition": {"internalParameters": {"github": {"repository_id": claimed}}},
                "sourceRepositoryIdentifier": claimed,
            }
            self.configure([row])
            self.assertEqual(self.verify().returncode == 0, accepted)

    def test_missing_and_nonobject_intermediates_reject_the_entire_array(self):
        path = ("verificationResult", "signature", "certificate")
        for depth in range(len(path)):
            for value in (None, [], "certificate", 1, True):
                with self.subTest(depth=depth, value=value):
                    row = verified_row()
                    parent = row
                    for key in path[:depth]:
                        parent = parent[key]
                    parent[path[depth]] = value
                    self.configure([verified_row(), row])
                    self.assert_rejected(self.verify())
            row = verified_row()
            parent = row
            for key in path[:depth]:
                parent = parent[key]
            del parent[path[depth]]
            self.configure([row])
            self.assert_rejected(self.verify())

    def test_empty_nonarray_and_heterogeneous_results_fail(self):
        for rows in (None, [], {}, verified_row(), "1443888618", 1, True,
                     [None], [verified_row(), None], [False, verified_row()],
                     [verified_row(), []], [verified_row(), "1443888618"]):
            with self.subTest(rows=rows):
                self.configure(rows)
                self.assert_rejected(self.verify())

    def test_duplicate_keys_at_every_level_are_rejected(self):
        raw = json.dumps([verified_row()])
        duplicates = [
            raw.replace('"verificationResult": {', '"verificationResult": {}, "verificationResult": {'),
            raw.replace('"signature": {', '"signature": {}, "signature": {'),
            raw.replace('"certificate": {', '"certificate": {}, "certificate": {'),
            raw.replace('"predicate": {}', '"predicate": {"nested": {"x": 1, "x": 2}}'),
        ]
        field = '"sourceRepositoryIdentifier": "1443888618"'
        for other in ('"9"', 'null', '"1443888618"'):
            duplicates.append(raw.replace(field, f'"sourceRepositoryIdentifier": {other}, ' + field))
            duplicates.append(raw.replace(field, field + f', "sourceRepositoryIdentifier": {other}'))
        for payload in duplicates:
            with self.subTest(payload=payload):
                self.configure(raw=payload.encode())
                self.assert_rejected(self.verify())

    def test_malformed_utf8_json_constants_and_excessive_output_fail(self):
        valid = json.dumps([verified_row()]).encode()
        for raw in (b"", b" ", b"[", valid[:-1], valid + b"junk", valid + b"\xff",
                    b"\xef\xbb\xbf" + valid, valid + valid,
                    b"[" * 1100 + b"0" + b"]" * 1100,
                    valid + b" " * VERIFY.MAX_JSON_BYTES):
            self.configure(raw=raw)
            self.assert_rejected(self.verify())
        for constant in (b"NaN", b"Infinity", b"-Infinity"):
            self.configure(raw=valid.replace(b'"predicate": {}', b'"predicate": {"x": ' + constant + b'}'))
            self.assert_rejected(self.verify())

    def test_verifier_failure_precedes_even_valid_or_partial_json(self):
        for raw in (json.dumps([verified_row()]).encode(), b"[", b"", b"\xff"):
            self.configure(raw=raw, status=42)
            result = self.verify()
            self.assert_rejected(result)
            self.assertEqual(result.returncode, 42)
            self.assertIn("gh exited with status 42", result.stderr)

    def test_timeout_discards_valid_output_and_missing_verifier_fails(self):
        self.configure([verified_row()], delay=5)
        with mock.patch.dict(os.environ, self.env), mock.patch.object(VERIFY, "TIMEOUT_SECONDS", 0.2):
            with contextlib.redirect_stdout(io.StringIO()) as output, contextlib.redirect_stderr(io.StringIO()) as error:
                code = VERIFY.main([str(self.artifact), "--source", SOURCE, "--version", "v1.2.3"])
        self.assertEqual(code, 124)
        self.assertEqual(output.getvalue(), "")
        self.assertIn("timed out", error.getvalue())
        self.configure([verified_row()])
        self.env["PATH"] = str(self.root / "absent-bin")
        self.assert_rejected(self.verify(), invoked=False)

    def test_invalid_or_overriding_arguments_never_invoke_verifier(self):
        base = [str(self.artifact), "--source", SOURCE, "--version", "v1.2.3"]
        invalid = [[], [str(self.artifact)], [str(self.artifact), "--source", SOURCE],
                   [str(self.artifact), "--version", "v1.2.3"]]
        for source in ("a" * 39, "a" * 41, "A" * 40, "g" * 40, SOURCE + "\n"):
            invalid.append([str(self.artifact), "--source", source, "--version", "v1.2.3"])
        for version in ("v01.2.3", "1.2.3", "v1.2", "v1.2.3-rc1", "v1.2.3\n", "refs/heads/main"):
            invalid.append([str(self.artifact), "--source", SOURCE, "--version", version])
        for extra in (["--validation"], ["--repo", "other/repo"], ["--repo-id", "9"],
                      ["--source-ref", "refs/heads/main"], ["--cert-identity", "other"],
                      ["--source", "b" * 40], ["--version", "v4.5.6"], ["--jq", "."],
                      ["--format", "json"], ["--bundle", str(self.bundle), "--bundle", str(self.bundle)],
                      ["--", "extra"], ["--timeout", "0"], ["--custom-trusted-root", str(self.bundle)]):
            invalid.append(base + extra)
        invalid.extend([
            [str(self.artifact), "--sour", SOURCE, "--version", "v1.2.3"],
            [str(self.artifact), "--source", SOURCE, "--validation", "--validation"],
        ])
        for args in invalid:
            with self.subTest(args=args):
                self.assert_rejected(self.cli(*args), invoked=False)

    def test_missing_or_directory_paths_fail_without_echoing_them(self):
        for path in (self.root / "private-missing-file", self.root):
            self.assert_rejected(self.cli(str(path), "--source", SOURCE, "--version", "v1.2.3"), invoked=False)
            self.assert_rejected(self.verify("--bundle", str(path)), invoked=False)


if __name__ == "__main__":
    unittest.main()
