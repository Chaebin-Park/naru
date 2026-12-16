#!/usr/bin/env python3
"""Prepare a production release kit online or verify a transferred kit offline."""

import contextlib
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile

SPEC = importlib.util.spec_from_file_location("verify_release", Path(__file__).with_name("verify-release.py"))
policy = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(policy)

ROOT = "public-good.jsonl"
MANIFEST = "SHA256SUMS"
MAX_EVIDENCE = 8 * 1024 * 1024
MAX_ARCHIVE = 128 * 1024 * 1024
TARGETS = ("darwin_amd64.tar.gz", "darwin_arm64.tar.gz", "linux_amd64.tar.gz",
           "linux_arm64.tar.gz", "windows_amd64.zip")


def arguments(argv):
    parser = policy.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("mode", choices=("prepare", "verify"))
    for name in ("source", "version", "kit", "assets", "root-sha256", "output"):
        parser.add_argument("--" + name, action=policy.StoreOnce,
                            required=name in ("source", "version", "kit"))
    args = parser.parse_args(argv)
    if not re.fullmatch(r"[0-9a-f]{40}", args.source) or not re.fullmatch(
            r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version):
        parser.error("invalid release identity")
    if args.mode == "prepare":
        if not args.assets or args.output is not None or args.root_sha256 is not None:
            parser.error("prepare requires assets")
    elif args.assets is not None or not args.output or not re.fullmatch(
            r"[0-9a-f]{64}", args.root_sha256 or ""):
        parser.error("verify requires output and root hash")
    args.validation = False
    return args


def digest(data):
    return hashlib.sha256(data).hexdigest()


def capture(path, limit=MAX_EVIDENCE):
    if not stat.S_ISREG(path.lstat().st_mode):
        raise ValueError("regular input required")
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as stream:
        info = os.fstat(stream.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or not 0 < info.st_size <= limit:
            raise ValueError("invalid input size or type")
        data = stream.read(limit + 1)
        if len(data) != info.st_size:
            raise ValueError("incomplete input")
        return data


@contextlib.contextmanager
def isolated():
    # Keep authenticated downloads separate from both TUF export and verification.
    with tempfile.TemporaryDirectory() as temp:
        env = {k: os.environ[k] for k in ("PATH", "HOME", "TMPDIR") if k in os.environ}
        env.update(GH_CONFIG_DIR=temp + "/config", XDG_CACHE_HOME=temp + "/cache",
                   GH_NO_UPDATE_NOTIFIER="1", GH_PROMPT_DISABLED="1", GH_HOST="github.com")
        yield temp, env


def public_root(raw):
    # gh 2.96.0 exports Public Good first, then GitHub. Preserve the exact first line.
    lines = raw.split(b"\n")
    if len(lines) != 3 or lines[-1] or b"\r" in raw:
        raise ValueError("incomplete root export")
    for line, issuer in zip(lines, ("https://fulcio.sigstore.dev", "fulcio.githubapp.com")):
        check_record(line, issuer)
    return lines[0] + b"\n"


def check_record(line, issuer):
    record = json.loads(line.decode("utf-8"), object_pairs_hook=policy.unique_object,
                        parse_constant=policy.invalid_constant)
    if (not isinstance(record, dict) or
            record.get("mediaType") != "application/vnd.dev.sigstore.trustedroot+json;version=0.1" or
            not isinstance(record.get("certificateAuthorities"), list) or
            not record["certificateAuthorities"] or
            any(not isinstance(ca, dict) or ca.get("uri") != issuer
                for ca in record["certificateAuthorities"])):
        raise ValueError("unexpected root export")


def export(gh):
    with isolated() as (cwd, env), tempfile.TemporaryFile() as out:
        subprocess.run([gh, "attestation", "trusted-root", "--hostname", "github.com"],
                       check=True, stdin=subprocess.DEVNULL, stdout=out, stderr=subprocess.DEVNULL,
                       env=env, cwd=cwd, timeout=policy.TIMEOUT_SECONDS)
        if out.tell() > MAX_EVIDENCE:
            raise ValueError("oversized root export")
        out.seek(0)
        return public_root(out.read())


def download(gh, path):
    with tempfile.TemporaryDirectory() as temp:
        subprocess.run([gh, "attestation", "download", str(path), "--hostname", "github.com",
                        "--repo", policy.REPOSITORY], check=True, cwd=temp, stdin=subprocess.DEVNULL,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=policy.TIMEOUT_SECONDS)
        return capture(Path(temp) / ("sha256:" + digest(path.read_bytes()) + ".jsonl"))


def publish(output, files):
    # The caller supplies a protected parent. Never overwrite a previous kit.
    output.mkdir(mode=0o700)
    try:
        for name, data in files.items():
            with (output / name).open("xb") as stream:
                stream.write(data)
    except BaseException:
        shutil.rmtree(output)
        raise


def process(args, gh):
    preparing = args.mode == "prepare"
    folder = Path(args.assets if preparing else args.kit)
    destination = Path(args.kit if preparing else args.output)
    archives = [f"naru_{args.version[1:]}_{target}" for target in TARGETS]
    subjects = [MANIFEST, *archives]
    expected = set(subjects)
    if not preparing:
        expected.update([ROOT, *(name + ".jsonl" for name in subjects)])
    if folder.is_symlink() or {p.name for p in folder.iterdir()} != expected:
        raise ValueError("unexpected input files")
    if destination.exists() or destination.is_symlink():
        raise ValueError("output exists")
    root = export(gh) if preparing else capture(folder / ROOT)
    if not preparing:
        if digest(root) != args.root_sha256:
            raise ValueError("untrusted root")
        if root.count(b"\n") != 1 or not root.endswith(b"\n"):
            raise ValueError("invalid root")
        check_record(root[:-1], "https://fulcio.sigstore.dev")
    files = {}
    with tempfile.TemporaryDirectory() as temp:
        private = Path(temp)
        (private / ROOT).write_bytes(root)
        for name in subjects:
            artifact = private / name
            files[name] = capture(folder / name, MAX_EVIDENCE if name == MANIFEST else MAX_ARCHIVE)
            artifact.write_bytes(files[name])
            bundle = private / (name + ".jsonl")
            evidence = download(gh, artifact) if preparing else capture(folder / bundle.name)
            bundle.write_bytes(evidence)
            with isolated() as (cwd, env):
                if policy.verify(args, str(artifact), str(bundle), root=str(private / ROOT),
                                 gh=gh, cwd=cwd, env=env):
                    raise ValueError("invalid provenance")
            if preparing:
                files[bundle.name] = evidence
    manifest = "".join(f"{digest(files[name])}  {name}\n" for name in archives).encode("ascii")
    if files[MANIFEST] != manifest:
        raise ValueError("wrong archive set or digest")
    if preparing:
        files[ROOT] = root
    publish(destination, files)
    if preparing:
        print("Authenticate separately: Public Good SHA-256 " + digest(root))
    else:
        print("Verified six release files against the approved source, tag and trusted root.")


def main(argv=None):
    args = arguments(argv)
    try:
        gh = str(Path(shutil.which("gh") or "").resolve(strict=True))
        with isolated() as (cwd, env):
            version = subprocess.check_output([gh, "--version"], cwd=cwd, env=env, timeout=10,
                                              stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        if not version.startswith(b"gh version 2.96.0 "):
            raise ValueError("unsupported gh version")
        process(args, gh)
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError):
        print("Offline kit failed. Check gh 2.96.0, input files, approved identity, trust material "
              "and a new output directory.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
