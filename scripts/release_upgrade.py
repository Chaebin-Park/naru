"""Exercise the pinned public releases in a disposable native Git project."""

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zipfile

PINS = json.loads(Path(__file__).with_name("upgrade-digests.json").read_text())
BASELINES = ("0.4.0", "0.5.0")
CURRENT = "0.6.0"
BASE = "https://github.com/Chaebin-Park/naru/releases/download"
LIMIT = 32 * 1024 * 1024


def require(ok, message):
    if not ok:
        raise ValueError(message)


def native_target():
    machine = platform.machine().lower()
    arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
    return platform.system().lower() + "_" + arch[machine]


def binary(version, target, folder):
    windows = target == "windows_amd64"
    name = f"naru_{version}_{target}" + (".zip" if windows else ".tar.gz")
    pin = PINS[version][name]
    if folder is None:
        stream = urllib.request.urlopen(f"{BASE}/v{version}/{name}", timeout=60)
    else:
        stream = (folder / name).open("rb")
    with stream:
        data = stream.read(LIMIT + 1)
    require(len(data) <= LIMIT and hashlib.sha256(data).hexdigest() == pin,
            f"archive digest mismatch: {name}")
    print(name, pin, flush=True)
    # Read only the executable from the authenticated archive. Never extract paths.
    if windows:
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            return archive.read("naru.exe")
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as archive:
        with archive.extractfile("naru") as exe:
            return exe.read()


def verify_status(raw, expected):
    report = json.loads(raw)
    checks = report["checks"]
    require(len(checks) == 1 and checks[0]["state"] == expected
            and report["satisfied"] is (expected == "pass"), f"expected {expected}: {report}")


def interrupt_stage(active, incoming):
    # Exit a disposable writer after a partial write, before replacing the live file.
    staged = active.with_name("incoming")
    previous = active.read_bytes()
    prefix = incoming[:len(incoming) // 2]
    writer = ("import os, sys, pathlib; "
              "pathlib.Path(sys.argv[1]).write_bytes(sys.stdin.buffer.read()); os._exit(73)")
    result = subprocess.run([sys.executable, "-I", "-B", "-c", writer, staged],
                            input=prefix, timeout=30)
    require(result.returncode == 73 and staged.read_bytes() == prefix
            and active.read_bytes() == previous, "interrupted staging changed active binary")
    print("interrupted staging preserved active binary")


def exercise(root, baseline, old, new):
    project = root / "project"
    project.mkdir()
    active = root / ("naru.exe" if os.name == "nt" else "naru")
    env = {k: v for k, v in os.environ.items() if not k.upper().startswith(("GIT_", "NARU_"))}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)

    def run(*args, code=0):
        p = subprocess.run(args, env=env, cwd=project, timeout=30, stdin=subprocess.DEVNULL,
                           capture_output=True)
        require(p.returncode == code, f"{args} expected {code}, got {p.returncode}: "
                f"{p.stdout!r} {p.stderr!r}")
        return p.stdout

    run("git", "init", "--quiet", "--template=")
    config = project / ".naru/config.yaml"
    config.parent.mkdir()
    config.write_bytes(b"version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks:\n  c:\n"
                       b"    inputs: [in.txt]\n    timeout: 10s\n    run: 'test \"$(cat in.txt)\" != bad'\n")
    hook = project / ".git/hooks/pre-push"
    hook.parent.mkdir(exist_ok=True)
    hook.write_bytes(b"#!/bin/sh\n# Existing hook\nexit 0\n")
    hook.chmod(0o700)
    source = project / "in.txt"
    source.write_bytes(b"original\n")

    def snapshot():
        return [(f.read_bytes(), f.stat().st_mode) for f in (config, hook, project / ".git/config")]

    preserved = snapshot()

    def swap(data, version):
        staged = root / "incoming"
        staged.write_bytes(data)
        require(staged.read_bytes() == data, "incomplete staged executable")
        staged.chmod(0o700)
        staged.replace(active)
        require(active.read_bytes() == data and run(active, "version").strip() ==
                f"naru v{version}".encode(), "wrong active executable")
        print("active", version)

    def status(state):
        verify_status(run(active, "status", "--json", code=int(state != "pass")), state)
        require(snapshot() == preserved, "config or hook changed")
        print("status", state)

    swap(old, baseline)
    status("missing")
    run(active, "check", "c")
    status("pass")
    interrupt_stage(active, new)
    status("pass")
    swap(new, CURRENT)
    status("pass")
    run(active, "check", "c")
    status("pass")
    source.write_bytes(b"bad\n")
    status("stale")
    run(active, "check", "c", code=1)
    status("fail")
    swap(old, baseline)
    status("fail")
    source.write_bytes(b"original\n")
    status("stale")
    run(active, "check", "c")
    status("pass")
    source.write_bytes(b"edited before upgrade\n")
    swap(new, CURRENT)
    status("stale")
    run(active, "check", "c")
    status("pass")
    interrupt_stage(active, old)
    status("pass")
    swap(old, baseline)
    status("pass")
    swap(new, CURRENT)
    source.write_bytes(b"edited before rollback\n")
    swap(old, baseline)
    status("stale")
    run(active, "check", "c")
    status("pass")


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--target", required=True)
    parser.add_argument("--archives", type=Path, help="use local archives without downloading")
    args = parser.parse_args()
    require(args.target == native_target(), "runner target mismatch")
    binaries = {v: binary(v, args.target, args.archives) for v in (*BASELINES, CURRENT)}
    for baseline in BASELINES:
        with tempfile.TemporaryDirectory() as temp:
            exercise(Path(temp), baseline, binaries[baseline], binaries[CURRENT])
        print("PASS baseline", baseline, "to", CURRENT, args.target)
    print("PASS upgrade and rollback", args.target)


if __name__ == "__main__":
    main()
