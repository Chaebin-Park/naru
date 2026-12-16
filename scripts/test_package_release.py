"""Verify the release archive allowlist, checksums and refusal paths."""

import hashlib
import json
import os
import shutil
import stat
from unittest import mock
from test_prepare_candidate import GO, TARGETS, compiler, git, source
import importlib.util
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
import zipfile

SCRIPT = Path(__file__).with_name("package-release.py")
SPEC = importlib.util.spec_from_file_location("package_release", SCRIPT)
PACKAGING = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PACKAGING)
VERSION = "v1.2.3"
BINARIES = (
    "naru-darwin-amd64", "naru-darwin-arm64", "naru-linux-amd64",
    "naru-linux-arm64", "naru-windows-amd64.exe",
)
METADATA = ("LICENSE", "REVISION", "VERSION", "TOOLCHAIN", "BUILD_SETTINGS")
ARCHIVES = (
    "naru_1.2.3_darwin_amd64.tar.gz", "naru_1.2.3_darwin_arm64.tar.gz",
    "naru_1.2.3_linux_amd64.tar.gz", "naru_1.2.3_linux_arm64.tar.gz",
    "naru_1.2.3_windows_amd64.zip",
)


class ReleasePackaging(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.token = compiler()
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        base = Path(tmp.name)
        cls.repo = base / "source"
        source(cls.repo)
        cls.rev = git(cls.repo, "rev-parse", "HEAD")
        cls.release = base / "release $ with spaces"
        cls.marker = base / "unexpected-execution"
        fake = base / "releaseinventory"
        fake.write_text('#!/bin/sh\ntouch "$TEST_EXEC_MARK"\nexit 1\n')
        fake.chmod(0o700)
        env = dict(os.environ, PATH=str(base)+os.pathsep+os.environ["PATH"],
                   TEST_EXEC_MARK=str(cls.marker))
        subprocess.run([sys.executable, "-B", str(SCRIPT.resolve()), str(cls.release), VERSION],
                       cwd=cls.repo, env=env, check=True, timeout=120)
        cls.tools = PACKAGING.toolchain()
        private = base / "private"
        private.mkdir()
        cls.helper = PACKAGING.build_validator(cls.repo, cls.rev, private, cls.tools)
        cls.original = base / "original"
        cls.original.mkdir()
        for name, binary in zip(ARCHIVES, BINARIES):
            file = cls.release / name
            if name.endswith(".zip"):
                with zipfile.ZipFile(file) as z:
                    members = {key: z.read(key) for key in z.namelist()}
            else:
                with tarfile.open(file) as z:
                    members = {key: z.extractfile(key).read() for key in z.getnames()}
            for key in METADATA:
                (cls.original/key).write_bytes(members[key])
            (cls.original/binary).write_bytes(members["naru.exe" if name.endswith(".zip") else "naru"])
            (cls.original/(binary+".components.json")).write_bytes(members["GO-COMPONENTS.json"])

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.candidate = self.root / "candidate"
        shutil.copytree(self.original, self.candidate)
        self.output = self.root / "release"
        self.manifest = self.candidate / "SHA256SUMS"
        self.rehash()

    def rehash(self):
        self.manifest.write_text(self.sums(self.candidate, [p.name for p in self.candidate.iterdir()
                                                          if p != self.manifest]))

    def package(self):
        PACKAGING.package(self.candidate, self.output, self.rev, VERSION, self.helper, self.tools)

    def test_cli_packages_source_bound_inventories(self):
        self.assertFalse(self.marker.exists())
        self.assertEqual((self.release/"SHA256SUMS").read_text(), self.sums(self.release, ARCHIVES))
        self.assertEqual((self.original/"REVISION").read_text(), self.rev+"\n")
        self.assertEqual((self.original/"VERSION").read_text(), VERSION+"\n")

    def test_exact_archives_members_and_checksums(self):
        original = PACKAGING.write_archive

        def change_after_validation(path, members):
            (self.candidate/"LICENSE").write_text("too late")
            original(path, members)

        with mock.patch.object(PACKAGING, "write_archive", change_after_validation):
            self.package()
        self.assertEqual({p.name for p in self.output.iterdir()}, {"SHA256SUMS", *ARCHIVES})
        self.assertEqual((self.output / "SHA256SUMS").read_text(), self.sums(self.output, ARCHIVES))
        for name, binary, target in zip(ARCHIVES, BINARIES, TARGETS):
            archive = self.output / name
            exe = "naru.exe" if name.endswith(".zip") else "naru"
            expected = sorted((*METADATA, "GO-COMPONENTS.json", exe))
            if name.endswith(".zip"):
                with zipfile.ZipFile(archive) as z:
                    self.assertEqual(sorted(z.namelist()), expected)
                    for item in z.infolist():
                        self.assertEqual(item.external_attr >> 16, stat.S_IFREG |
                                         (0o755 if item.filename == exe else 0o644))
                    files = {key: z.read(key) for key in expected}
            else:
                with tarfile.open(archive) as z:
                    self.assertEqual(sorted(z.getnames()), expected)
                    for item in z.getmembers():
                        self.assertTrue(item.isreg())
                        self.assertEqual(item.mode, 0o755 if item.name == exe else 0o644)
                        self.assertEqual((item.uid,item.gid,item.uname,item.gname),(0,0,"",""))
                    files = {key: z.extractfile(key).read() for key in expected}
            for key in METADATA:
                self.assertEqual(files[key], (self.original/key).read_bytes())
            self.assertEqual(files[exe], (self.original/binary).read_bytes())
            report = files["GO-COMPONENTS.json"]
            self.assertEqual(report, (self.original/(binary+".components.json")).read_bytes())
            data = json.loads(report)
            self.assertEqual(data["binary"], dict(filename=exe,sha256=hashlib.sha256(files[exe]).hexdigest()))
            self.assertEqual(data["target"], dict(zip(("goos","goarch"),target.split("/"))))
            copy = self.root / binary
            copy.write_bytes(files[exe])
            self.assertEqual(subprocess.check_output([GO,"version",str(copy)],text=True,timeout=10).split()[-1],self.token)
            self.assertEqual(report, subprocess.check_output([str(self.helper),"--binary",str(copy),
                "--target",target,"--revision",self.rev,"--version",VERSION,"--go-version",self.token],timeout=10))

    def invalid(self):
        self.rehash()
        with self.assertRaises((ValueError,OSError,subprocess.CalledProcessError)):
            self.package()
        self.assertFalse(self.output.exists())

    def test_inventory_mismatch_is_rejected(self):
        for name in ("VERSION","REVISION","TOOLCHAIN",BINARIES[0]):
            path = self.candidate/name
            path.write_bytes(path.read_bytes()+b"extra")
            self.invalid()
            shutil.copyfile(self.original/name,path)
        path = self.candidate/(BINARIES[0]+".components.json")
        path.write_bytes((self.original/(BINARIES[1]+".components.json")).read_bytes())
        self.invalid()

    def test_missing_or_malformed_inventory_is_rejected(self):
        path = self.candidate/(BINARIES[0]+".components.json")
        raw = path.read_bytes()
        for bad in (b"{}",raw+b" ",raw+b"{}",b'{"schema":1,'+raw[1:],b'{"new":true,'+raw[1:],
                    raw.replace(b'"dependencies":[]',b'"dependencies":[{}]')):
            path.write_bytes(bad)
            self.invalid()
        path.unlink()
        self.invalid()
        path.symlink_to(self.original/path.name)
        self.invalid()
        path.unlink()
        os.link(self.original/path.name,path)
        self.invalid()

    def test_archive_readback_rejects_member_or_byte_changes(self):
        original = PACKAGING.write_archive
        members = {key:b"sample" for key in (*METADATA,"GO-COMPONENTS.json","naru")}
        for suffix in (".zip",".tar.gz"):
            for key in [*members,"missing","path"]:
                file = self.root/("test"+suffix)
                altered = members.copy()
                if key == "missing":
                    del altered["LICENSE"]
                elif key == "path":
                    altered["../LICENSE"] = altered.pop("LICENSE")
                else:
                    altered[key] += b"x"
                original(file,altered)
                with self.assertRaises(ValueError):
                    PACKAGING.readback(file,file.read_bytes(),members)
                file.unlink()

        for suffix in (".zip", ".tar.gz"):
            for fault in ("duplicate", "link", "mode"):
                file = self.root / ("bad" + suffix)
                if suffix == ".zip":
                    with zipfile.ZipFile(file, "w") as z:
                        info = zipfile.ZipInfo("naru")
                        info.external_attr = (stat.S_IFLNK | 0o755 if fault == "link" else
                                              stat.S_IFREG | (0o644 if fault == "mode" else 0o755)) << 16
                        z.writestr(info, b"")
                        if fault == "duplicate":
                            with self.assertWarns(UserWarning):
                                z.writestr(info, b"")
                else:
                    with tarfile.open(file, "w:gz") as z:
                        info = tarfile.TarInfo("naru")
                        info.mode = 0o644 if fault == "mode" else 0o755
                        if fault == "link":
                            info.type = tarfile.SYMTYPE
                        z.addfile(info)
                        if fault == "duplicate":
                            z.addfile(info)
                with self.assertRaises(ValueError):
                    PACKAGING.readback(file, file.read_bytes(), {"naru": b""})

        def corrupt(path, data):
            original(path,dict(data, LICENSE=b"corrupted"))
        with mock.patch.object(PACKAGING,"write_archive",corrupt), self.assertRaises(ValueError):
            self.package()
        self.assertFalse((self.output/"SHA256SUMS").exists())

    def test_validator_blob_ignores_git_replacements(self):
        repo = self.root/"repo"
        source(repo)
        rev = git(repo,"rev-parse","HEAD")
        path = "cmd/releaseinventory/main.go"
        (repo/path).write_text("invalid source")
        git(repo,"commit","-qam","replacement")
        for suffix in ("",":"+path):
            git(repo,"replace",git(repo,"rev-parse",rev+suffix),git(repo,"rev-parse","HEAD"+suffix))
        PACKAGING.build_validator(repo,rev,self.root,self.tools)

    def test_validator_source_ignores_ignored_and_late_edits(self):
        repo = self.root/"repo"
        source(repo)
        rev = git(repo,"rev-parse","HEAD")
        path = repo/"cmd/releaseinventory/main.go"
        (repo/".git/info/exclude").write_text("ignored.go\n")
        path.with_name("ignored.go").write_text("invalid sibling")
        path.write_text("invalid working source")
        real = subprocess.run

        def late(*args,**kwargs):
            if args[0][0] == GO:
                path.write_text("another edit")
            return real(*args,**kwargs)
        with mock.patch.object(subprocess,"run",late):
            PACKAGING.build_validator(repo,rev,self.root,self.tools)
        self.assertEqual(path.read_text(),"another edit")

    def test_validator_source_failure_has_no_fallback(self):
        repo = self.root/"repo"
        source(repo)
        rev = git(repo,"rev-parse","HEAD")
        path = repo/"cmd/releaseinventory/main.go"
        path.unlink()
        for label in ("missing","symlink"):
            if label == "symlink":
                path.symlink_to("ignored.go")
            git(repo,"add","-A")
            git(repo,"commit","-qm",label)
            with self.assertRaises(ValueError):
                PACKAGING.build_validator(repo,git(repo,"rev-parse","HEAD"),self.root,self.tools)
        env = dict(self.tools[0], NARU_RELEASE_GO="/usr/bin/false")
        with self.assertRaises(subprocess.CalledProcessError):
            PACKAGING.build_validator(repo,rev,self.root,(env,*self.tools[1:]))
        self.helper = self.root/"missing"
        self.invalid()
        self.assertFalse(self.marker.exists())

    @staticmethod
    def sums(directory, names):
        return "".join(
            hashlib.sha256((directory / name).read_bytes()).hexdigest() + f"  {name}\n"
            for name in sorted(names)
        )

    def test_unknown_entry_is_rejected(self):
        (self.candidate / ".private").write_text("unexpected input")
        with self.assertRaisesRegex(ValueError, "exactly the expected"):
            self.package()
        self.assertFalse(self.output.exists())

    def test_symlink_is_rejected(self):
        candidate_binary = self.candidate / BINARIES[0]
        moved = self.root / BINARIES[0]
        candidate_binary.rename(moved)
        candidate_binary.symlink_to(moved)
        with self.assertRaises((ValueError, OSError)):
            self.package()
        self.assertFalse(self.output.exists())

    def test_manifest_cannot_name_paths_outside_candidate(self):
        with self.manifest.open("a", encoding="ascii") as manifest:
            manifest.write("a" * 64 + "  ../outside\n")
        with self.assertRaisesRegex(ValueError, "checksum manifest"):
            self.package()
        self.assertFalse(self.output.exists())

    def test_existing_output_is_preserved(self):
        self.output.mkdir()
        sentinel = self.output / "existing"
        sentinel.write_bytes(b"preserve me")
        with self.assertRaises(FileExistsError):
            self.package()
        self.assertEqual(list(self.output.iterdir()), [sentinel])
        self.assertEqual(sentinel.read_bytes(), b"preserve me")

    def test_revision_mismatch_is_rejected(self):
        (self.candidate / "REVISION").write_text("d" * 40 + "\n")
        with self.assertRaisesRegex(ValueError, "revision changed"):
            self.package()
        self.assertFalse(self.output.exists())

    def test_cli_refuses_parent_traversal(self):
        result = subprocess.run(
            [sys.executable, str(SCRIPT), str(self.root / ".." / "release"), VERSION],
            capture_output=True, text=True, check=False,
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn("without parent traversal", result.stderr)


if __name__ == "__main__":
    unittest.main()
