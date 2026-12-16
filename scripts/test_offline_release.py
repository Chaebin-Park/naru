"""No network or signing keys. Model only gh's process boundary and outputs."""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

SCRIPT = Path(__file__).with_name("offline-release.py")
SPEC = importlib.util.spec_from_file_location("offline_release", SCRIPT)
kit = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(kit)
SOURCE = "b" * 40


def root(uri):
    return json.dumps({"mediaType": "application/vnd.dev.sigstore.trustedroot+json;version=0.1",
                       "certificateAuthorities": [{"uri": uri}]}).encode() + b"\n"


PUBLIC = root("https://fulcio.sigstore.dev")
GITHUB = root("fulcio.githubapp.com")
PIN = hashlib.sha256(PUBLIC).hexdigest()


class OfflineRelease(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.assets = self.base / "input files"
        self.assets.mkdir()
        self.folder = self.base / "kit"
        self.output = self.base / "verified"
        lines = []
        for target in ("darwin_amd64.tar.gz", "darwin_arm64.tar.gz", "linux_amd64.tar.gz",
                       "linux_arm64.tar.gz", "windows_amd64.zip"):
            name = "naru_1.2.3_" + target
            data = name.encode()
            (self.assets / name).write_bytes(data)
            lines.append(hashlib.sha256(data).hexdigest() + "  " + name + "\n")
        (self.assets / "SHA256SUMS").write_text("".join(lines))
        common = ["--version", "v1.2.3", "--source", SOURCE, "--kit", str(self.folder)]
        self.prepare = ["prepare", *common, "--assets", str(self.assets)]
        self.verify = ["verify", *common, "--output", str(self.output), "--root-sha256", PIN]
        self.export = PUBLIC + GITHUB
        self.export_failed = False
        self.version = b"gh version 2.96.0 (test)\n"
        self.repo_id = "1443888618"
        self.calls = []

    def gh(self, command, **kwargs):
        action = command[2]
        self.calls.append(action)
        cwd = Path(kwargs["cwd"])
        if action != "download":
            env = kwargs["env"]
            self.assertFalse(any("TOKEN" in key for key in env))
            self.assertFalse(Path(env["GH_CONFIG_DIR"]).exists())
            self.assertFalse(Path(env["XDG_CACHE_HOME"]).exists())
        if action == "trusted-root":
            self.assertEqual(command[1:], ["attestation", "trusted-root", "--hostname", "github.com"])
            kwargs["stdout"].write(self.export)
            if self.export_failed:
                raise subprocess.CalledProcessError(1, command)
        elif action == "download":
            digest = hashlib.sha256(Path(command[3]).read_bytes()).hexdigest()
            (cwd / ("sha256:" + digest + ".jsonl")).write_bytes(b"fixture")
        else:
            self.assertEqual(action, "verify")
            self.assertIn("--deny-self-hosted-runners", command)
            def arg(flag):
                return command[command.index(flag) + 1]
            self.assertEqual(arg("--repo"), "Chaebin-Park/naru")
            self.assertEqual(arg("--signer-digest"), SOURCE)
            self.assertEqual(arg("--source-digest"), SOURCE)
            self.assertEqual(arg("--source-ref"), "refs/tags/v1.2.3")
            self.assertEqual(arg("--predicate-type"), "https://slsa.dev/provenance/v1")
            self.assertEqual(arg("--cert-oidc-issuer"), "https://token.actions.githubusercontent.com")
            self.assertEqual(arg("--cert-identity"),
                             "https://github.com/Chaebin-Park/naru/.github/workflows/release.yml@refs/tags/v1.2.3")
            self.assertEqual(Path(arg("--custom-trusted-root")).read_bytes(), PUBLIC)
            self.assertEqual(Path(arg("--bundle")).read_bytes(), b"fixture")
            self.assertNotEqual(Path(command[3]).parent, self.folder)
            cert = {"sourceRepositoryIdentifier": self.repo_id}
            kwargs["stdout"].write(json.dumps([{"verificationResult": {
                "signature": {"certificate": cert}}}]).encode())
        return subprocess.CompletedProcess(command, 0)

    def invoke(self, args, ok):
        self.calls.clear()
        out, err = io.StringIO(), io.StringIO()
        with mock.patch.object(kit.shutil, "which", return_value="/bin/sh"), \
                mock.patch.object(subprocess, "check_output", return_value=self.version), \
                mock.patch.object(subprocess, "run", self.gh), \
                contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            status = kit.main(args)
        self.assertEqual(status == 0, ok, err.getvalue())
        if not ok:
            self.assertEqual(out.getvalue(), "")
            self.assertNotIn(str(self.base), err.getvalue())
            self.assertFalse(self.output.exists())
        return out.getvalue()

    def test_roundtrip(self):
        self.assertIn(PIN, self.invoke(self.prepare, True))
        self.assertEqual(len(list(self.folder.iterdir())), 13)
        self.assertEqual(self.calls.count("download"), 6)
        self.invoke(self.verify, True)
        self.assertEqual(self.calls, ["verify"] * 6)
        for file in self.assets.iterdir():
            self.assertEqual((self.output / file.name).read_bytes(), file.read_bytes())
        self.assertEqual(len(list(self.output.iterdir())), 6)

    def test_export_rejects_partial_reversed_and_noncanonical_inputs(self):
        for data in (PUBLIC, PUBLIC + GITHUB.rstrip(), GITHUB + PUBLIC, PUBLIC * 2,
                     PUBLIC + GITHUB * 2, b'{"a":1,"a":2}\n' + GITHUB):
            self.export = data
            self.invoke(self.prepare, False)
            self.assertFalse(self.folder.exists())
        self.export = PUBLIC + GITHUB
        self.export_failed = True
        self.invoke(self.prepare, False)
        self.assertFalse(self.folder.exists())

    def test_root_and_identity_fail_closed(self):
        self.invoke(self.prepare, True)
        self.invoke(self.verify[:-1] + ["0" * 64], False)
        self.assertEqual(self.calls, [])
        path = self.folder / "public-good.jsonl"
        for bad in (GITHUB, PUBLIC + GITHUB, PUBLIC.replace(b"{", b"{ ", 1)):
            path.write_bytes(bad)
            self.invoke(self.verify, False)
            self.assertEqual(self.calls, [])
        path.write_bytes(PUBLIC)
        self.repo_id = "123"
        self.invoke(self.verify, False)
        self.assertEqual(self.calls, ["verify"])

    def test_manifest_exact_bytes_even_if_verifier_accepts(self):
        self.invoke(self.prepare, True)
        manifest = self.folder / "SHA256SUMS"
        data = manifest.read_bytes()
        for raw in (data + data, data[:-1], data.replace(b"naru_", b"../naru_")):
            manifest.write_bytes(raw)
            self.invoke(self.verify, False)
        manifest.write_bytes(data)
        next(self.folder.glob("*.zip")).write_bytes(b"changed")
        self.invoke(self.verify, False)

    def test_kit_layout_and_output_preservation(self):
        self.invoke(self.prepare, True)
        self.invoke(self.prepare, False)
        extra = self.folder / "trusted.sha256"
        extra.write_text(PIN)
        self.invoke(self.verify, False)
        extra.unlink()
        path = self.folder / "SHA256SUMS.jsonl"
        path.unlink()
        self.invoke(self.verify, False)
        path.symlink_to(self.assets / "SHA256SUMS")
        self.invoke(self.verify, False)
        path.unlink()
        path.write_bytes(b"fixture")
        os.link(path, self.base / "alias")
        self.invoke(self.verify, False)
        (self.base / "alias").unlink()
        self.output.mkdir()
        with self.assertRaises(FileExistsError):
            kit.publish(self.output, {"file": b"ignored"})
        self.assertEqual(list(self.output.iterdir()), [])

    def test_no_fallback(self):
        self.version = b"gh version 2.96.1 (test)\n"
        self.invoke(self.prepare, False)
        self.assertEqual(self.calls, [])
        for args in (self.verify[:-2], self.verify + ["--source", SOURCE],
                     self.verify + ["--validation"], self.prepare + ["--root-sha256", PIN]):
            with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
                kit.arguments(args)


if __name__ == "__main__":
    unittest.main()
