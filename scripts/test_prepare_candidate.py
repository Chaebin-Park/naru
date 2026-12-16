"""Regression checks for candidate source isolation; only temporary repositories."""
import os
import json
from pathlib import Path
import platform
import hashlib
import base64
import shutil
import sys
import zipfile
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).with_name('prepare-candidate.sh').resolve()
HERE = Path(__file__).resolve().parent
GO = os.environ.get("NARU_RELEASE_GO", shutil.which("go"))
TARGETS = ("darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64")


def compiler():
    if not GO or not Path(GO).is_absolute():
        raise RuntimeError("absolute compiler required")
    token = subprocess.check_output([GO, "version"], timeout=10, text=True).split()[2]
    if token != os.environ.get("NARU_TEST_GO_VERSION", token):
        raise RuntimeError("test compiler mismatch")
    return token


def git(root, *args):
    return subprocess.check_output(["git", "-c", "user.name=Test", "-c",
        "user.email=test@example.invalid", "-c", "commit.gpgsign=false", *args],
        cwd=root, text=True, timeout=10).strip()


def source(root):
    root.mkdir()
    git(root, "init", "-q")
    (root / "cmd/naru").mkdir(parents=True)
    (root / "cmd/releaseinventory").mkdir()
    shutil.copyfile(HERE.parent / "cmd/releaseinventory/main.go", root / "cmd/releaseinventory/main.go")
    (root / "LICENSE").write_text("Synthetic fixture\n")
    (root / "go.mod").write_text("module github.com/Chaebin-Park/naru\n\ngo 1.23\n")
    (root / "cmd/naru/main.go").write_text(
        'package main\nimport ("fmt";"os")\nfunc main(){if p:=os.Getenv("TEST_EXEC_MARK");p!=""{'
        'os.WriteFile(p,nil,0600)};fmt.Println("committed-source")}\n')
    git(root, "add", ".")
    git(root, "commit", "-qm", "fixture")


def module(base, path, version):
    folder = base / "proxy" / path / "@v"
    folder.mkdir(parents=True, exist_ok=True)
    mod = f"module {path}\n\ngo 1.23\n"
    (folder / (version + ".mod")).write_text(mod)
    (folder / (version + ".info")).write_text(
        '{"Version":"' + version + '","Time":"2026-01-01T00:00:00Z"}')
    lines = []
    with zipfile.ZipFile(folder / (version + ".zip"), "w") as archive:
        for name, text in [("dep.go", "package dep\n"), ("go.mod", mod)]:
            key = f"{path}@{version}/{name}"
            archive.writestr(key, text)
            lines.append(f"{hashlib.sha256(text.encode()).hexdigest()}  {key}\n")
    return "h1:" + base64.b64encode(hashlib.sha256("".join(lines).encode()).digest()).decode()


def fixtures(base):
    compiler()
    root = base / "repo"
    source(root)
    env = dict(os.environ, GOPROXY=(base / "proxy").as_uri(), GOSUMDB="off",
               GOMODCACHE=str(base / "modcache"), CGO_ENABLED="0", GONOPROXY="none")
    original = "example.org/dep"
    other = "example.org/second"
    mod = root / "go.mod"
    text = mod.read_text() + f"\nrequire {other} v1.0.0\nrequire {original} v1.0.0\n"
    main = root / "cmd/naru/main.go"
    main.write_text(main.read_text().replace('import (', f'import (_ "{other}";_ "{original}";'))
    for path, ver in [(original, "v1.0.0"), (other, "v1.0.0"), (original, "v1.1.0"), ("example.org/fork", "v1.1.0")]:
        (base / (path.split("/")[1] + ver)).write_text(module(base, path, ver))

    def build(name, target, replace="", *flags):
        mod.write_text(text + replace + "\n")
        system, arch = target.split("/")
        subprocess.run([GO, "build", "-mod=mod", "-trimpath", "-buildvcs=false", *flags,
                        "-o", str(base / name), "./cmd/naru"], cwd=root, check=True,
                       env=dict(env, GOOS=system, GOARCH=arch), timeout=90)
        if compiler() != subprocess.check_output([GO, "version", str(base / name)],
                                                  text=True, timeout=10).split()[-1]:
            raise RuntimeError("wrong fixture compiler")

    for target in TARGETS:
        build(target.replace("/", "-"), target)
    native = "/".join(subprocess.check_output([GO, "env", "GOHOSTOS", "GOHOSTARCH"],
                                             text=True, timeout=10).split())
    build("private", native, "", "-gcflags=example.org/dep=-trimpath=/private/sentinel")
    for name, path in [("same", original), ("fork", "example.org/fork")]:
        build(name, native, f"replace {original} => {path} v1.1.0")
    local = root / "local"
    local.mkdir()
    (local / "go.mod").write_text("module example.org/dep\n\ngo 1.23\n")
    (local / "dep.go").write_text("package dep\n")
    build("local", native, f"replace {original} => ./local")
    for name, path, ver in [("dep", original, "v1.0.0"), ("second", other, "v1.0.0"),
                            ("dep", original, "v1.1.0"), ("fork", "example.org/fork", "v1.1.0")]:
        if f"{path} {ver} " + (base / (name + ver)).read_text() not in (root / "go.sum").read_text():
            raise RuntimeError("wrong module checksum")


TOKEN = compiler()

class CandidateIsolation(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix='naru-candidate-test-')
        self.addCleanup(self.tmp.cleanup)
        self.base = Path(self.tmp.name)
        self.repo = self.base / 'repo'
        source(self.repo)
        self.output = self.base / 'output with spaces $'
        self.expected = 'committed-source'
        self.version = None
        self.env = dict(os.environ, GOWORK='off', GOFLAGS='', GOENV='off', GOTOOLCHAIN='local')
        self.main = self.repo / 'cmd/naru/main.go'

    def git(self, *args):
        return subprocess.check_output(['git', *args], cwd=self.repo, text=True, timeout=10)

    def build(self):
        args = ['sh', str(SCRIPT), str(self.output)]
        if self.version:
            args.append(self.version)
        r = subprocess.run(args, cwd=self.repo,
                           env=self.env, capture_output=True, text=True, timeout=120)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        osname = {'Darwin':'darwin','Linux':'linux'}[platform.system()]
        arch = {'arm64':'arm64','aarch64':'arm64','x86_64':'amd64'}[platform.machine()]
        actual = subprocess.check_output([str(self.output / f'naru-{osname}-{arch}')], text=True)
        self.assertEqual(actual.strip(), self.expected)
        self.assertEqual((self.output/'REVISION').read_text().strip(), self.git('rev-parse','HEAD').strip())

    def test_explicit_release_version(self):
        self.version = 'v0.2.0'
        self.build()
        self.assertEqual((self.output/'VERSION').read_text().strip(), self.version)

    def test_invalid_release_version_creates_no_output(self):
        r = subprocess.run(['sh',str(SCRIPT),str(self.output),'v0.2.0 -X injected'],
                           cwd=self.repo,env=self.env,capture_output=True,text=True,timeout=10)
        self.assertNotEqual(r.returncode,0)
        self.assertFalse(self.output.exists())

    def test_ignored_go_source_is_excluded(self):
        (self.repo/'.git/info/exclude').write_text('cmd/naru/ignored.go\n')
        (self.repo/'cmd/naru/ignored.go').write_text('package main\nimport "fmt"\nfunc init(){fmt.Println("ignored-source-injected")}\n')
        self.assertEqual(self.git('status','--porcelain'), '')
        self.build()

    def test_ambient_source_overrides_are_disabled(self):
        self.env.update(GOFLAGS='-overlay='+str(self.base/'missing-overlay.json'),
                        GOWORK=str(self.base/'missing-workspace.work'),
                        GOTOOLCHAIN='not-an-installed-toolchain')
        self.build()

    def test_valid_overlay_cannot_replace_source(self):
        replacement = self.base/'replacement.go'
        replacement.write_text('package main\nimport "fmt"\nfunc main(){fmt.Println("overlay-source")}\n')
        overlay = self.base/'overlay.json'
        overlay.write_text(json.dumps({'Replace': {str(self.main): str(replacement)}}))
        self.env['GOFLAGS'] = '-overlay='+str(overlay)
        self.build()

    def test_ambient_attributes_cannot_omit_committed_source(self):
        extra = self.repo/'cmd/naru/extra.go'
        extra.write_text('package main\nimport "fmt"\nfunc init(){fmt.Println("committed-init")}\n')
        self.git('add', '.')
        self.git('-c','user.name=Test','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm','extra source')
        attributes = self.base/'attributes'
        attributes.write_text('cmd/naru/extra.go export-ignore\n')
        self.git('config','core.attributesFile',str(attributes))
        self.expected = 'committed-init\ncommitted-source'
        self.build()

    def test_git_replacement_does_not_substitute_revision(self):
        original = self.git('rev-parse','HEAD').strip()
        self.main.write_text('package main\nimport "fmt"\nfunc main(){fmt.Println("replacement-source")}\n')
        self.git('add','.')
        self.git('-c','user.name=Test','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm','replacement')
        replacement = self.git('rev-parse','HEAD').strip()
        self.git('checkout','--detach',original)
        self.git('replace',original,replacement)
        self.build()

    def test_live_edit_after_snapshot_does_not_enter_build(self):
        wrapper = self.base/'bin';wrapper.mkdir()
        # The script records its toolchain after capturing source. Change only the
        # original fixture when that command runs, then invoke the real compiler.
        import shlex
        (wrapper/'go').write_text('#!/bin/sh\nif [ "$1" = version ]; then\n'
            + 'printf %s '+shlex.quote('package main\nimport "fmt"\nfunc main(){fmt.Println("late-source")}\n')
            + ' > '+shlex.quote(str(self.main))+'\nfi\nexec '+shlex.quote(GO)+' "$@"\n')
        (wrapper/'go').chmod(0o700)
        self.env['NARU_RELEASE_GO']=str(wrapper/'go')
        self.env['PATH']=str(wrapper)+os.pathsep+self.env['PATH']
        self.build()
        self.assertIn('late-source', self.main.read_text())

    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        repo = Path(tmp.name)/'source with spaces'
        source(repo)
        cls.spaced_output = Path(tmp.name)/'output $ with spaces'
        subprocess.run(['sh',str(SCRIPT),str(cls.spaced_output)],cwd=repo,check=True,timeout=120)
        cls.default_version = (cls.spaced_output/'VERSION').read_text().strip()
        cls.revision = subprocess.check_output(['git','rev-parse','HEAD'],cwd=repo,text=True,timeout=10).strip()

    def test_component_inventory_matches_all_targets(self):
        self.verify(self.spaced_output, self.revision)

    def verify(self, root, revision):
        files = sorted(p for p in root.iterdir() if p.name != 'SHA256SUMS')
        self.assertEqual(len(files), 15)
        self.assertEqual((root/'SHA256SUMS').read_text(), ''.join(
            hashlib.sha256(p.read_bytes()).hexdigest() + '  ' + p.name + '\n' for p in files))
        for target in TARGETS:
            name = 'naru-' + target.replace('/', '-') + ('.exe' if target.startswith('windows') else '')
            data = json.loads((root/(name+'.components.json')).read_bytes())
            self.assertEqual(data['source'], dict(version=(root/'VERSION').read_text().strip(), revision=revision))
            self.assertEqual(data['target'], dict(zip(('goos','goarch'),target.split('/'))))
            self.assertEqual(data['binary']['sha256'], hashlib.sha256((root/name).read_bytes()).hexdigest())
            self.assertEqual(data['dependencies'], [])
            self.assertEqual(data['go_version'], TOKEN)
            self.assertEqual(subprocess.check_output([GO,'version',str(root/name)],text=True,timeout=10).split()[-1], TOKEN)

    def test_candidate_version_binding(self):
        self.assertEqual(self.default_version, 'candidate-' + self.revision[:12])

    def test_paths_preserve_arguments(self):
        self.assertTrue(self.spaced_output.is_dir())

    def test_inventory_failure_stops_candidate(self):
        import shlex
        wrapper = self.base/'fault'
        wrapper.write_text('#!/bin/sh\n' + shlex.quote(GO) + ' "$@" || exit 1\n'
                           'for arg do case "$arg" in */naru-darwin-arm64) echo bad > "$arg";; esac; done\n')
        wrapper.chmod(0o700)
        self.env['NARU_RELEASE_GO'] = str(wrapper)
        r = subprocess.run(['sh',str(SCRIPT),str(self.output)],cwd=self.repo,env=self.env,
                           capture_output=True,text=True,timeout=120)
        self.assertNotEqual(r.returncode,0)
        self.assertIn('invalid executable',r.stderr)
        self.assertFalse((self.output/'SHA256SUMS').exists())
        self.assertFalse((self.output/'naru-darwin-amd64').exists())

if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] != "--fixtures":
        unittest.main()
    base = Path(sys.argv[2])
    if any(base.iterdir()):
        raise RuntimeError("fixture directory must be empty")
    try:
        fixtures(base)
    finally:
        # Go makes downloaded module directories read-only.
        for path in (base / "modcache").rglob("*"):
            if path.is_dir():
                path.chmod(0o700)
