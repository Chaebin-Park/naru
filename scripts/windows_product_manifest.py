#!/usr/bin/env python3
"""Run exact-source native Windows product acceptance and predecessor rejection."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tempfile

from windows_launcher_manifest import check_source, load_events, unique_object, verify_events


DEFAULT_MANIFEST = Path(__file__).with_name("windows-product-w2-manifest.json")
PREDECESSOR = "ce08ea08e0ca0225820ad89c5402821cc45a2762"
PREFIX = "github.com/Chaebin-Park/naru/internal/"
OBLIGATIONS_SHA256 = "44220742905f980cd037ec2035ecdbdccd63acb14a178b5355e642b741953c43"


def read_manifest(path=DEFAULT_MANIFEST):
    manifest = json.loads(Path(path).read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if type(manifest["schema"]) is not int or manifest["schema"] != 1 or manifest["predecessor_source"] != PREDECESSOR:
        raise ValueError("unsupported W2 manifest identity")
    for field, count in (("ordinary_count", 1), ("repetition_count", 10)):
        if type(manifest[field]) is not int or manifest[field] != count:
            raise ValueError("W2 invocation counts changed")
    packages = manifest["packages"]
    required = {PREFIX + "runner": (5, 81), PREFIX + "receipt": (1, 7), PREFIX + "cli": (2, 14)}
    if set(packages) != set(required):
        raise ValueError("W2 requires runner, receipt and CLI acceptance")
    all_leaves = set()
    for package, (families, leaves) in required.items():
        definitions = packages[package]
        if len(definitions) != families or sum(map(len, definitions.values())) != leaves:
            raise ValueError("W2 requires eight families and 102 mandatory leaves")
        for family, names in definitions.items():
            if not re.fullmatch(r"Test(?:Windows|ProcessCompletion)[A-Za-z]+", family) or not names or len(set(names)) != len(names):
                raise ValueError("invalid or duplicate W2 family/leaves")
            for name in names:
                if not re.fullmatch(r"[A-Za-z0-9_]+(?:/[A-Za-z0-9_]+)*", name):
                    raise ValueError("invalid W2 leaf name")
                all_leaves.add(package + "/" + family + "/" + name)
    repeated = manifest["repetition_scopes"]
    if set(repeated) != {PREFIX + "runner"}:
        raise ValueError("W2 repeats must select runner cases")
    names = repeated[PREFIX + "runner"]
    if len(names) != 8 or len(set(names)) != 8 or any(PREFIX + "runner/" + name not in all_leaves for name in names):
        raise ValueError("W2 requires eight unique repeated leaves")
    obligations = json.dumps({"packages": packages, "repetition_scopes": repeated}, sort_keys=True, separators=(",", ":")).encode("utf-8")
    if hashlib.sha256(obligations).hexdigest() != OBLIGATIONS_SHA256:
        raise ValueError("W2 approved names or repetition selections changed")
    budget = manifest["budgets"]
    expected = {"startup_seconds": 45, "natural_drain_seconds": 5, "cleanup_seconds": 5,
                "join_assertion_seconds": 45, "record_case_seconds": 2, "cli_case_seconds": 180,
                "batch_compile_seconds": 120, "cli_compile_seconds": 300,
                "predecessor_build_seconds": 180, "command_margin_seconds": 30}
    if budget != expected or any(type(v) is not int for v in budget.values()):
        raise ValueError("W2 finite budgets changed")
    return manifest


def batches(manifest):
    budget = manifest["budgets"]
    ordinary_seconds = sum(budget[key] for key in (
        "startup_seconds", "natural_drain_seconds", "cleanup_seconds", "join_assertion_seconds"))

    def build(package, families, label, count, pattern):
        expected = {}
        for family, leaves in families.items():
            expected[package + "/" + family] = count
            expected.update({package + "/" + family + "/" + leaf: count for leaf in leaves})
        suffix = package.rsplit("/", 1)[1]
        seconds = {"runner": ordinary_seconds, "receipt": budget["record_case_seconds"], "cli": budget["cli_case_seconds"]}[suffix]
        compile_seconds = budget["cli_compile_seconds"] if suffix == "cli" else budget["batch_compile_seconds"]
        return {"name": label, "package": package, "count": count, "pattern": pattern,
                "timeout_seconds": compile_seconds + seconds * count * sum(map(len, families.values())), "expected": expected}

    result = []
    for suffix in ("runner", "receipt", "cli"):
        package = PREFIX + suffix
        families = manifest["packages"][package]
        result.append(build(package, families, "ordinary-" + suffix, 1, "^(" + "|".join(families) + ")$"))
    selected = {}
    for name in manifest["repetition_scopes"][PREFIX + "runner"]:
        family, leaf = name.split("/", 1)
        selected.setdefault(family, []).append(leaf)
    # Exact depth filters must not select a non-repeated sibling in any family.
    segments = [set() for _ in range(3)]
    for family, leaves in selected.items():
        for leaf in leaves:
            for depth, segment in enumerate((family + "/" + leaf).split("/")):
                segments[depth].add(segment)
    pattern = "/".join("^(" + "|".join(sorted(segment)) + ")$" for segment in segments)
    for family, leaves in manifest["packages"][PREFIX + "runner"].items():
        matched = {leaf for leaf in leaves if all(part in segments[i] for i, part in enumerate((family + "/" + leaf).split("/")))}
        if matched != set(selected.get(family, [])):
            raise ValueError("repetition expression selects unapproved siblings")
    result.append(build(PREFIX + "runner", selected, "repeated-runner", 10, pattern))
    return result


def prepare_predecessor(manifest, output_dir):
    """Build the pinned ancestor in a clean temporary clone; never install it."""
    source = manifest["predecessor_source"]
    subprocess.run(["git", "merge-base", "--is-ancestor", source, "HEAD"], check=True, timeout=30)
    binary_dir = output_dir.parent / "windows-product-predecessor"
    binary_dir.mkdir(parents=True, exist_ok=True)
    binary = (binary_dir / "naru.exe").resolve()
    binary.unlink(missing_ok=True)
    with tempfile.TemporaryDirectory(prefix="naru-w2-predecessor-") as directory:
        checkout = Path(directory)
        subprocess.run(["git", "clone", "--quiet", "--no-hardlinks", "--no-checkout", str(Path.cwd()), str(checkout)], check=True, timeout=60)
        subprocess.run(["git", "checkout", "--quiet", "--detach", source], cwd=checkout, check=True, timeout=30)
        identity = subprocess.check_output(["git", "rev-parse", "HEAD", "HEAD^{tree}"], cwd=checkout, text=True).splitlines()
        if identity[0] != source or subprocess.check_output(["git", "status", "--porcelain"], cwd=checkout, text=True):
            raise ValueError("predecessor source is not the clean pinned snapshot")
        command = ["go", "build", "-trimpath", "-o", str(binary), "./cmd/naru"]
        subprocess.run(command, cwd=checkout, check=True, timeout=manifest["budgets"]["predecessor_build_seconds"])
        if subprocess.check_output(["git", "status", "--porcelain"], cwd=checkout, text=True):
            raise ValueError("predecessor build changed its source")
    metadata = {"source": source, "tree": identity[1], "sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
                "binary": str(binary), "command": command,
                "build_info": subprocess.check_output(["go", "version", "-m", str(binary)], text=True)}
    (output_dir / "predecessor.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
    return metadata


def run_batches(manifest, output_dir):
    output_dir.mkdir(parents=True, exist_ok=True)
    results_path = output_dir / "results.json"
    results_path.unlink(missing_ok=True)
    (output_dir / "failure.json").unlink(missing_ok=True)
    batch_name, command, exit_code = "preflight", [], None
    try:
        source = check_source()
        def query(*args):
            return subprocess.check_output(["go", *args], text=True).strip()
        native = (query("env", "GOHOSTOS"), query("env", "GOHOSTARCH"), query("env", "GOOS"), query("env", "GOARCH"), query("version"))
        if native != ("windows", "amd64", "windows", "amd64", "go version go1.23.12 windows/amd64") or os.environ.get("GOTOOLCHAIN") != "local":
            raise ValueError("W2 requires native Windows amd64 Go1.23.12 and GOTOOLCHAIN=local")
        metadata = {**source, "platform": platform.platform(), "go": native[-1], "toolchain": "local",
                    "shell_path": shutil.which("sh"), "shell_version": subprocess.check_output(["sh", "--version"], text=True).strip()}
        (output_dir / "source-and-tools.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        predecessor = prepare_predecessor(manifest, output_dir)
        check_source(source)
        environment = dict(os.environ, NARU_W2_PREDECESSOR_BINARY=predecessor["binary"], NARU_W2_PREDECESSOR_SOURCE=predecessor["source"])
        selected = batches(manifest)
        (output_dir / "expanded-manifest.json").write_text(json.dumps(selected, indent=2) + "\n", encoding="utf-8")
        results = []
        for batch in selected:
            batch_name, exit_code = batch["name"], None
            command = ["go", "test", f"-count={batch['count']}", f"-timeout={batch['timeout_seconds']}s", "-json", batch["package"], "-run", batch["pattern"]]
            check_source(source)
            if hashlib.sha256(Path(predecessor["binary"]).read_bytes()).hexdigest() != predecessor["sha256"]:
                raise ValueError("predecessor binary changed before acceptance")
            print(" ".join(command), flush=True)
            path = output_dir / (batch_name + ".jsonl")
            with path.open("wb") as output:
                run = subprocess.run(command, env=environment, stdout=output, stderr=subprocess.STDOUT,
                                     timeout=batch["timeout_seconds"] + manifest["budgets"]["command_margin_seconds"], check=False)
            exit_code = run.returncode
            check_source(source)
            counts = verify_events(load_events(path), batch["expected"], exit_code)
            if hashlib.sha256(Path(predecessor["binary"]).read_bytes()).hexdigest() != predecessor["sha256"]:
                raise ValueError("predecessor binary changed during acceptance")
            results.append({"batch": batch_name, "exit_code": exit_code, "command": command, "counts": counts})
            print(f"{batch_name}: {sum(counts.values())} matched run/pass pairs; zero skips/failures", flush=True)
        batch_name = "final source verification"
        check_source(source)
        if hashlib.sha256(Path(predecessor["binary"]).read_bytes()).hexdigest() != predecessor["sha256"]:
            raise ValueError("predecessor binary changed before final publication")
        results_path.write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        results_path.unlink(missing_ok=True)
        (output_dir / "failure.json").write_text(json.dumps({"batch": batch_name, "command": command, "exit_code": exit_code, "error": str(error)}, indent=2) + "\n", encoding="utf-8")
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("describe", "verify", "run"))
    parser.add_argument("--manifest", type=Path, default=DEFAULT_MANIFEST)
    parser.add_argument("--batch", choices=("ordinary-runner", "ordinary-receipt", "ordinary-cli", "repeated-runner"))
    parser.add_argument("--events", type=Path)
    parser.add_argument("--exit-code", type=int)
    parser.add_argument("--output-dir", type=Path)
    args = parser.parse_args()
    manifest = read_manifest(args.manifest)
    selected = batches(manifest)
    if args.action == "describe":
        print(json.dumps(selected, indent=2))
    elif args.action == "run":
        if args.output_dir is None:
            parser.error("run requires --output-dir")
        run_batches(manifest, args.output_dir)
    else:
        if args.batch is None or args.events is None or args.exit_code is None:
            parser.error("verify requires --batch, --events and --exit-code")
        batch = next(batch for batch in selected if batch["name"] == args.batch)
        counts = verify_events(load_events(args.events), batch["expected"], args.exit_code)
        print(f"{args.batch}: {sum(counts.values())} matched run/pass pairs")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError) as error:
        print(f"product manifest rejected: {error}", file=sys.stderr)
        sys.exit(1)
