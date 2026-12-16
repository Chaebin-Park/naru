"""Build and package five unpublished, source-bound release archives."""

import argparse
import hashlib
import io
import json
import os
import shutil
from pathlib import Path
import re
import stat
import subprocess
import tarfile
import tempfile
import zipfile

PLATFORMS = (
    ("darwin", "amd64"),
    ("darwin", "arm64"),
    ("linux", "amd64"),
    ("linux", "arm64"),
    ("windows", "amd64"),
)
METADATA = ("LICENSE", "REVISION", "VERSION", "TOOLCHAIN", "BUILD_SETTINGS")
CHECKSUMS = "SHA256SUMS"


def binary_name(system, architecture):
    extension = ".exe" if system == "windows" else ""
    return f"naru-{system}-{architecture}{extension}"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def checksums(files):
    return "".join(f"{digest(files[name])}  {name}\n" for name in sorted(files)).encode("ascii")


def capture(path):
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or not info.st_size:
            raise ValueError(f"expected nonempty regular file: {path.name}")
        data = stream.read()
        if len(data) != info.st_size:
            raise ValueError("incomplete file")
        return data


def toolchain():
    go = os.environ.get("NARU_RELEASE_GO", shutil.which("go"))
    if not go or not os.path.isabs(go) or not os.access(go, os.X_OK):
        raise ValueError("absolute Go executable required")
    env = dict(os.environ, NARU_RELEASE_GO=go, GOENV="off", GOFLAGS="", GOWORK="off",
               GOTOOLCHAIN="local", GIT_NO_REPLACE_OBJECTS="1")
    for key in ("GOROOT", "GOOS", "GOARCH", "GO111MODULE"):
        env.pop(key, None)
    compiler, system, arch = subprocess.check_output(
        [go, "env", "GOVERSION", "GOHOSTOS", "GOHOSTARCH"], env=env, text=True, timeout=10
    ).splitlines()
    expected = f"go version {compiler} {system}/{arch}\n".encode("ascii")
    if subprocess.check_output([go, "version"], env=env, timeout=10) != expected:
        raise ValueError("unexpected compiler host")
    return env, compiler, system, arch, expected


def build_validator(root, revision, private, tools):
    env, _, system, arch, _ = tools

    def git(*args):
        return subprocess.check_output(["git", "--no-replace-objects", *args], cwd=root,
                                       env=env, timeout=10)

    path = "cmd/releaseinventory/main.go"
    entry = git("ls-tree", "-z", "--full-tree", revision, "--", path)
    match = re.fullmatch(rb"100(?:644|755) blob ([0-9a-f]{40})\tcmd/releaseinventory/main\.go\0", entry)
    if not match:
        raise ValueError("expected a committed regular inventory validator")
    oid = match[1].decode("ascii")
    source = git("cat-file", "blob", oid)
    if len(source) != int(git("cat-file", "-s", oid)):
        raise ValueError("incomplete validator source")
    (private / "main.go").write_bytes(source)
    helper = private / "releaseinventory"
    subprocess.run([env["NARU_RELEASE_GO"], "build", "-trimpath", "-buildvcs=false",
                    "-o", str(helper), "main.go"], cwd=private, check=True, timeout=90,
                   env=dict(env, GOOS=system, GOARCH=arch, CGO_ENABLED="0", GO111MODULE="off"))
    return helper


def validate_candidate(candidate, revision, version, helper, tools):
    binaries = {binary_name(*target) for target in PLATFORMS}
    names = set(METADATA) | binaries | {name + ".components.json" for name in binaries}
    if {entry.name for entry in candidate.iterdir()} != names | {CHECKSUMS}:
        raise ValueError("candidate must contain exactly the expected binaries, inventories and metadata")
    files = {name: capture(candidate / name) for name in names}
    if files["REVISION"] != (revision + "\n").encode("ascii"):
        raise ValueError("candidate revision changed during build")
    if files["VERSION"] != (version + "\n").encode("ascii") or files["TOOLCHAIN"] != tools[-1]:
        raise ValueError("unexpected version or toolchain")
    if capture(candidate / CHECKSUMS) != checksums(files):
        raise ValueError("candidate checksum manifest does not match candidate files")
    with tempfile.TemporaryDirectory() as temp:
        for system, arch in PLATFORMS:
            name = binary_name(system, arch)
            binary = Path(temp) / name
            binary.write_bytes(files[name])
            report = subprocess.check_output(
                [str(helper), "--binary", str(binary), "--target", f"{system}/{arch}",
                 "--revision", revision, "--version", version, "--go-version", tools[1]], timeout=10)
            if (report != files[name + ".components.json"] or
                    json.loads(report)["binary"]["sha256"] != digest(files[name])):
                raise ValueError("component inventory mismatch")
    return files


def mode(name):
    return 0o755 if name in ("naru", "naru.exe") else 0o644


def write_archive(path, members):
    if path.suffix == ".zip":
        with zipfile.ZipFile(path, "x") as bundle:
            for name, data in members.items():
                info = zipfile.ZipInfo(name)
                info.create_system = 3
                info.external_attr = (stat.S_IFREG | mode(name)) << 16
                bundle.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
    else:
        with path.open("xb") as stream, tarfile.open(fileobj=stream, mode="w:gz") as bundle:
            for name, data in members.items():
                info = tarfile.TarInfo(name)
                info.size, info.mode = len(data), mode(name)
                bundle.addfile(info, io.BytesIO(data))


def readback(path, data, members):
    stream = io.BytesIO(data)
    if path.suffix == ".zip":
        with zipfile.ZipFile(stream) as bundle:
            if sorted(bundle.namelist()) != sorted(members):
                raise ValueError("unexpected ZIP members")
            for item in bundle.infolist():
                name = item.filename
                if (item.orig_filename != name or item.create_system != 3 or
                        item.external_attr >> 16 != (stat.S_IFREG | mode(name)) or
                        item.file_size != len(members[name]) or bundle.read(item) != members[name]):
                    raise ValueError("ZIP payload mismatch")
    else:
        with tarfile.open(fileobj=stream, mode="r:gz") as bundle:
            if sorted(bundle.getnames()) != sorted(members):
                raise ValueError("unexpected tar members")
            for item in bundle.getmembers():
                if (item.type != tarfile.REGTYPE or item.mode != mode(item.name) or
                        item.uid or item.gid or item.uname or item.gname or
                        item.size != len(members[item.name]) or
                        bundle.extractfile(item).read() != members[item.name]):
                    raise ValueError("tar payload mismatch")


def package(candidate, output, revision, version, helper, tools):
    files = validate_candidate(candidate, revision, version, helper, tools)
    output.mkdir()
    expected = {}
    for system, arch in PLATFORMS:
        name = binary_name(system, arch)
        extension = ".zip" if system == "windows" else ".tar.gz"
        archive = f"naru_{version[1:]}_{system}_{arch}{extension}"
        members = {"naru.exe" if system == "windows" else "naru": files[name],
                   **{key: files[key] for key in METADATA},
                   "GO-COMPONENTS.json": files[name + ".components.json"]}
        write_archive(output / archive, members)
        expected[archive] = members
    if {p.name for p in output.iterdir()} != set(expected):
        raise ValueError("unexpected release files")
    archives = {name: capture(output / name) for name in expected}
    for name, data in archives.items():
        readback(output / name, data, expected[name])
    manifest = output / CHECKSUMS
    stream = manifest.open("xb")
    try:
        with stream:
            stream.write(checksums(archives))
        if ({p.name for p in output.iterdir()} != set(expected) | {CHECKSUMS} or
                capture(manifest) != checksums(archives)):
            raise ValueError("invalid release output")
    except BaseException:
        manifest.unlink(missing_ok=True)
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new absolute directory outside the checkout")
    parser.add_argument("version", help="explicit vMAJOR.MINOR.PATCH version")
    args = parser.parse_args()
    if not re.fullmatch(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version):
        parser.error("release version must be vMAJOR.MINOR.PATCH")
    if not args.output.is_absolute() or ".." in args.output.parts:
        parser.error("output must be an absolute path without parent traversal")

    try:
        root = Path(subprocess.check_output(["git", "rev-parse", "--show-toplevel"], text=True).strip()).resolve()
        output = args.output.parent.resolve(strict=True) / args.output.name
        if output == root or root in output.parents:
            parser.error("output must be outside the source checkout")
        if output.exists() or output.is_symlink():
            parser.error("output already exists")
        revision = subprocess.check_output(
            ["git", "--no-replace-objects", "rev-parse", "HEAD"], cwd=root, text=True
        ).strip()
        if not re.fullmatch("[0-9a-f]{40}", revision):
            raise ValueError("invalid commit")
        tools = toolchain()
        with tempfile.TemporaryDirectory(prefix="naru-release-") as temporary:
            helper = build_validator(root, revision, Path(temporary), tools)
            candidate = Path(temporary) / "candidate"
            prepare = Path(__file__).resolve().with_name("prepare-candidate.sh")
            subprocess.run(
                ["sh", str(prepare), str(candidate), args.version], cwd=root, check=True, env=tools[0]
            )
            package(candidate, output, revision, args.version, helper, tools)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        parser.exit(1, f"release packaging failed: {error}\n")
    print(f"Unpublished release archives: {output}")


if __name__ == "__main__":
    main()
