#!/usr/bin/env python3
"""Run or validate the independently specified native Windows W1 acceptance."""

import argparse
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys


DEFAULT_MANIFEST = Path(__file__).with_name("windows-launcher-w1-manifest.json")


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def read_manifest(path=DEFAULT_MANIFEST):
    manifest = json.loads(Path(path).read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if manifest["schema"] != 1 or manifest["package"] != "github.com/Chaebin-Park/naru/internal/runner":
        raise ValueError("unsupported native manifest identity")
    families = manifest["families"]
    if len(families) != 9 or sum(map(len, families.values())) != 95:
        raise ValueError("W1 requires all nine families and 95 independently specified leaves")
    for family, leaves in families.items():
        if not re.fullmatch(r"TestWindowsLauncher[A-Za-z]+", family) or not leaves or len(leaves) != len(set(leaves)):
            raise ValueError(f"invalid or duplicate family/leaves: {family}")
        for leaf in leaves:
            if not re.fullmatch(r"[A-Za-z0-9_]+(?:/[A-Za-z0-9_]+)*", leaf):
                raise ValueError(f"invalid leaf: {family}/{leaf}")
    if any(type(manifest[key]) is not int or manifest[key] != count for key, count in (
            ("ordinary_count", 1), ("repetition_count", 10), ("churn_rounds", 32))):
        raise ValueError("W1 invocation counts changed")
    scopes = manifest["repetition_scopes"]
    if len(scopes) != len(set(scopes)):
        raise ValueError("duplicate repetition scope")
    all_names = [f"{family}/{leaf}" for family, leaves in families.items() for leaf in leaves]
    for scope in scopes:
        if not any(name == scope or name.startswith(scope + "/") for name in all_names):
            raise ValueError(f"repetition scope selects no mandatory leaf: {scope}")
    budget = manifest["budgets"]
    if any(type(value) is not int or value <= 0 for value in budget.values()):
        raise ValueError("native budgets must be positive finite integer seconds/counts")
    if (budget["natural_drain_seconds"], budget["cleanup_seconds"], budget["protected_death_seconds"],
            budget["churn_rounds"], budget["churn_launches_per_round"]) != (5, 5, 10, 32, 4):
        raise ValueError("native observation, cleanup or churn obligations changed")
    return manifest


def batches(manifest):
    families = manifest["families"]
    budget = manifest["budgets"]
    ordinary_case = sum(budget[key] for key in (
        "startup_seconds", "natural_drain_seconds", "cleanup_seconds", "join_assertion_seconds"))
    death_case = ordinary_case + budget["protected_death_seconds"] + budget["death_handshake_seconds"]
    churn_case = budget["churn_rounds"] * budget["churn_launches_per_round"] * budget["churn_launch_seconds"]
    churn_case += budget["churn_warmup_seconds"]

    def build(name, selected, count, pattern):
        expected = {}
        seconds = budget["batch_compile_seconds"]
        for family, leaves in selected.items():
            expected[f"{manifest['package']}/{family}"] = count
            for leaf in leaves:
                expected[f"{manifest['package']}/{family}/{leaf}"] = count
                per_case = ordinary_case
                if family == "TestWindowsLauncherControllerDeath":
                    per_case = death_case
                elif family == "TestWindowsLauncherHandleChurn":
                    per_case = churn_case
                seconds += per_case * count
        return {"name": name, "count": count, "pattern": pattern, "timeout_seconds": seconds, "expected": expected}

    result = [build("ordinary", families, 1, "^TestWindowsLauncher(ABI|IO|LaunchContext|ExitAndCompletion|Cancellation|InheritanceAndIsolation|ControllerDeath|FailuresAndNesting|HandleChurn)$")]
    for family, label in (
        ("TestWindowsLauncherExitAndCompletion", "foreground"),
        ("TestWindowsLauncherCancellation", "startup"),
        ("TestWindowsLauncherControllerDeath", "death"),
        ("TestWindowsLauncherFailuresAndNesting", "rollback"),
    ):
        selected = [leaf for leaf in families[family] if any(
            f"{family}/{leaf}" == scope or f"{family}/{leaf}".startswith(scope + "/")
            for scope in manifest["repetition_scopes"])]
        heads = sorted({leaf.split("/", 1)[0] for leaf in selected})
        # The selected groups have complete descendant coverage. Reject a new
        # partial group rather than accidentally running uncounted extra leaves.
        if set(selected) != {leaf for leaf in families[family] if leaf.split("/", 1)[0] in heads}:
            raise ValueError(f"partial repetition group: {family}")
        pattern = f"^{family}$/^({'|'.join(heads)})$"
        result.append(build(label, {family: selected}, 10, pattern))
    if sum(len(batch["expected"]) - 1 for batch in result[1:]) != 30:
        raise ValueError("W1 requires 30 repeated leaves, excluding the three nesting/host-denial leaves")
    return result


def verify_events(events, expected, exit_code):
    if exit_code != 0:
        raise ValueError(f"native go test exited {exit_code}")
    active, counts, package_started, package_passed = set(), {}, set(), set()
    packages = {key.split("/Test", 1)[0] for key in expected}
    family_leaves = {}
    for key in expected:
        package, test = key.split("/Test", 1)
        family = package + "/Test" + test.split("/", 1)[0]
        family_leaves.setdefault(family, set())
        if key != family:
            family_leaves[family].add(key)
    iteration_passes = {}
    for number, event in enumerate(events, 1):
        if not isinstance(event, dict):
            raise ValueError(f"event {number} is not an object")
        action, package, test = event.get("Action"), event.get("Package"), event.get("Test")
        if action in ("skip", "fail"):
            raise ValueError(f"native acceptance {action}: {package}/{test}")
        if action not in ("start", "run", "pause", "cont", "output", "pass") or package not in packages:
            raise ValueError(f"invalid event {number}: {event}")
        if not test:
            if action == "start":
                if package in package_started:
                    raise ValueError(f"duplicate package start: {package}")
                package_started.add(package)
            elif action == "pass":
                if package not in package_started or package in package_passed or any(key.startswith(package + "/") for key in active):
                    raise ValueError(f"inconsistent package pass: {package}")
                package_passed.add(package)
            elif action != "output":
                raise ValueError(f"invalid package event: {action}")
            continue
        key = f"{package}/{test}"
        if key not in expected:
            raise ValueError(f"unexpected native case: {key}")
        if package not in package_started or package in package_passed:
            raise ValueError(f"test outside package lifecycle: {key}")
        family = f"{package}/{test.split('/', 1)[0]}"
        if action == "run":
            if key in active:
                raise ValueError(f"duplicate run without pass: {key}")
            parent = test.rsplit("/", 1)[0]
            # t.Run accepts slash-containing names without emitting intermediate
            # parent events. The top-level family must still be active.
            if parent != test and family not in active:
                raise ValueError(f"leaf ran outside its family: {key}")
            if key == family:
                iteration_passes[family] = set()
            elif key in iteration_passes[family]:
                raise ValueError(f"duplicate leaf in one family invocation: {key}")
            active.add(key)
        elif action == "pass":
            if key not in active or any(other.startswith(key + "/") for other in active):
                raise ValueError(f"pass without matching run, or before children: {key}")
            active.remove(key)
            if key == family:
                if iteration_passes[family] != family_leaves[family]:
                    missing = sorted(family_leaves[family] - iteration_passes[family])
                    raise ValueError(f"family invocation omitted required leaves: {missing}")
            else:
                iteration_passes[family].add(key)
            counts[key] = counts.get(key, 0) + 1
        elif action in ("pause", "cont"):
            # The acceptance deliberately avoids parallel tests and ambient
            # mutation races. An unexpected scheduling sequence is not accepted.
            raise ValueError(f"unexpected parallel acceptance event: {key}")
        elif action != "output":
            raise ValueError(f"invalid test event: {action}")
    if active or not package_started or package_started != package_passed:
        raise ValueError(f"incomplete event stream: active={sorted(active)} packages={package_passed}")
    for key, count in expected.items():
        if counts.get(key) != count:
            raise ValueError(f"required run/pass count {key}: got {counts.get(key, 0)}, want {count}")
    # No extra leaf can silently substitute for or supplement the approved batch.
    if set(counts) != set(expected):
        raise ValueError(f"unexpected native cases: {sorted(set(counts) - set(expected))}")
    return counts


def load_events(path):
    events = []
    for number, line in enumerate(Path(path).read_text(encoding="utf-8-sig").splitlines(), 1):
        if not line.strip():
            raise ValueError(f"blank native JSON event at line {number}")
        events.append(json.loads(line, object_pairs_hook=unique_object))
    return events


def check_source(expected=None):
    """Require a committed snapshot; ignored local evidence remains permitted."""
    try:
        commit, tree = subprocess.check_output(["git", "rev-parse", "HEAD", "HEAD^{tree}"], text=True).splitlines()
        status = subprocess.check_output([
            "git", "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none",
        ], text=True)
    except (OSError, subprocess.SubprocessError) as error:
        raise ValueError(f"cannot verify native source: {error}") from error
    if status:
        raise ValueError(f"native source must be clean and committed:\n{status}")
    source = {"commit": commit, "tree": tree, "worktree_status": status}
    if expected is not None and source != expected:
        raise ValueError("native source HEAD/tree changed during acceptance")
    return source


def run_batches(manifest, output_dir):
    def query(*args):
        return subprocess.check_output(["go", *args], text=True).strip()

    output_dir.mkdir(parents=True, exist_ok=True)
    results_path = output_dir / "results.json"
    # A rerun must not retain a previous success if preflight or execution fails.
    results_path.unlink(missing_ok=True)
    (output_dir / "failure.json").unlink(missing_ok=True)
    batch_name, command, exit_code = "preflight", [], None
    try:
        source = check_source()
        if (query("env", "GOHOSTOS"), query("env", "GOHOSTARCH"), query("env", "GOOS"), query("env", "GOARCH"), query("version")) != (
            "windows", "amd64", "windows", "amd64", "go version go1.23.12 windows/amd64"
        ):
            raise ValueError("W1 acceptance requires native Windows amd64 with Go 1.23.12")
        if os.environ.get("GOTOOLCHAIN") != "local":
            raise ValueError("GOTOOLCHAIN=local is required")
        metadata = {
            **source,
            "platform": platform.platform(),
            "go": query("version"),
            "toolchain": os.environ["GOTOOLCHAIN"],
            "shell_path": shutil.which("sh"),
            "shell_version": subprocess.check_output(["sh", "--version"], text=True).strip(),
        }
        (output_dir / "source-and-tools.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        selected = batches(manifest)
        (output_dir / "expanded-manifest.json").write_text(json.dumps(selected, indent=2) + "\n", encoding="utf-8")
        results = []
        for batch in selected:
            batch_name, exit_code = batch["name"], None
            command = ["go", "test", f"-count={batch['count']}", f"-timeout={batch['timeout_seconds']}s", "-json", "./internal/runner", "-run", batch["pattern"]]
            check_source(source)
            print(" ".join(command), flush=True)
            path = output_dir / (batch_name + ".jsonl")
            with path.open("wb") as output:
                run = subprocess.run(command, stdout=output, stderr=subprocess.STDOUT, timeout=batch["timeout_seconds"] + 30, check=False)
            exit_code = run.returncode
            check_source(source)
            counts = verify_events(load_events(path), batch["expected"], exit_code)
            check_source(source)
            results.append({"batch": batch_name, "exit_code": exit_code, "command": command, "counts": counts})
            print(f"{batch_name}: {sum(counts.values())} matched run/pass pairs; zero skips/failures", flush=True)
        batch_name = "final source verification"
        check_source(source)
        results_path.write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        results_path.unlink(missing_ok=True)
        failure = {"batch": batch_name, "command": command, "exit_code": exit_code, "error": str(error)}
        (output_dir / "failure.json").write_text(json.dumps(failure, indent=2) + "\n", encoding="utf-8")
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("describe", "verify", "run"))
    parser.add_argument("--manifest", type=Path, default=DEFAULT_MANIFEST)
    parser.add_argument("--batch", choices=("ordinary", "foreground", "startup", "death", "rollback"))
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
        print(f"native manifest rejected: {error}", file=sys.stderr)
        sys.exit(1)
