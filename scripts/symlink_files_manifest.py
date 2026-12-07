#!/usr/bin/env python3
"""Count native symlink-binding acceptance against a committed source snapshot."""

import argparse
import json
import os
from pathlib import Path
import platform
import subprocess

from windows_launcher_manifest import check_source, load_events, unique_object, verify_events


MANIFEST = Path(__file__).with_name("symlink-files-manifest.json")


def requirements(host):
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if manifest["schema"] != 1 or manifest["task"] != "NARU-072":
        raise ValueError("unsupported symlink acceptance manifest")
    names = manifest["required"][host]
    if not names or len(names) != len(set(names)):
        raise ValueError("empty or duplicate symlink acceptance requirements")
    expected = {name: 1 for name in names}
    # Count the family lifecycle as well as every named obligation.
    for name in names:
        package, test = name.split("/Test", 1)
        expected[package + "/Test" + test.split("/", 1)[0]] = 1
    return expected


def verify_required(events, expected, exit_code):
    # Extra subcases may strengthen an obligation, but never replace it. Keep
    # all failure/skip events so projection cannot hide incomplete acceptance.
    selected = []
    for event in events:
        if not isinstance(event, dict):
            raise ValueError("invalid native event")
        if event.get("Action") in ("skip", "fail"):
            raise ValueError("native symlink acceptance skipped or failed: " + str(event))
        key = str(event.get("Package")) + "/" + str(event.get("Test"))
        if not event.get("Test") or key in expected:
            selected.append(event)
    return verify_events(selected, expected, exit_code)


def run(output_dir):
    output_dir.mkdir(parents=True, exist_ok=True)
    for name in ("results.json", "failure.json"):
        (output_dir / name).unlink(missing_ok=True)
    try:
        source = check_source()
        target, arch, host, host_arch = subprocess.check_output(
            ["go", "env", "GOOS", "GOARCH", "GOHOSTOS", "GOHOSTARCH"], text=True,
        ).splitlines()
        native = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}.get(platform.system())
        version = subprocess.check_output(["go", "version"], text=True).strip()
        versions = {"darwin": {"go1.27.4"}, "linux": {"go1.23.12", "go1.27.4"}, "windows": {"go1.23.12"}}
        if target != host or arch != host_arch or host != native or version.split()[2] not in versions.get(host, set()):
            raise ValueError("acceptance requires the approved native Go toolchain")
        if os.environ.get("GOTOOLCHAIN") != "local":
            raise ValueError("GOTOOLCHAIN=local is required")
        expected = requirements(host)
        packages = sorted({name.split("/Test", 1)[0] for name in expected})
        families = sorted({name.split("/Test", 1)[1].split("/", 1)[0] for name in expected})
        command = ["go", "test", "-count=1", "-timeout=12m", "-json", *packages,
                   "-run", "^Test(" + "|".join(families) + ")$"]
        metadata = {**source, "go": version, "host": host, "arch": arch, "command": command,
                    "required": expected, "platform": platform.platform()}
        (output_dir / "source-and-obligations.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        env = dict(os.environ, NARU_SYMLINK_ACCEPTANCE="1")
        check_source(source)
        with (output_dir / "events.jsonl").open("w", encoding="utf-8") as output, (output_dir / "stderr.log").open("w", encoding="utf-8") as errors:
            result = subprocess.run(command, env=env, stdout=output, stderr=errors, timeout=900, check=False)
        check_source(source)
        counts = verify_required(load_events(output_dir / "events.jsonl"), expected, result.returncode)
        check_source(source)
        summary = {**source, "go": version, "host": host, "required_run_pass_pairs": len(counts), "counts": counts}
        (output_dir / "results.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        print(json.dumps({"source": source["commit"], "host": host, "required_run_pass_pairs": len(counts)}))
    except (OSError, ValueError, KeyError, IndexError, subprocess.SubprocessError) as error:
        (output_dir / "failure.json").write_text(json.dumps({"error": str(error)}, indent=2) + "\n", encoding="utf-8")
        raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", required=True, type=Path)
    run(parser.parse_args().output_dir)
