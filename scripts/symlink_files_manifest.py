#!/usr/bin/env python3
"""Count native symlink-binding acceptance against a committed source snapshot."""

import argparse
import json
import os
from pathlib import Path
import platform
import re
import subprocess

from windows_launcher_manifest import check_source, load_events, unique_object, verify_events


MANIFEST = Path(__file__).with_name("symlink-files-manifest.json")


def read_manifest():
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if manifest["schema"] != 1 or manifest["task"] != "NARU-072":
        raise ValueError("unsupported symlink acceptance manifest")
    return manifest


def expected_tests(names):
    if not names or len(names) != len(set(names)):
        raise ValueError("empty or duplicate symlink acceptance requirements")
    expected = {name: 1 for name in names}
    # Count the family lifecycle as well as every named obligation.
    for name in names:
        package, test = name.split("/Test", 1)
        expected[package + "/Test" + test.split("/", 1)[0]] = 1
    return expected


def requirements(host):
    return expected_tests(read_manifest()["required"][host])


def capabilities(host):
    probes = read_manifest()["capability_only"][host]
    if not isinstance(probes, dict) or not probes:
        raise ValueError("empty or invalid capability requirements")
    for name, diagnostics in probes.items():
        if not re.fullmatch(r"github\.com/Chaebin-Park/naru/internal/fileset/Test\w+(?:/\w+)*", name):
            raise ValueError("invalid capability probe: " + name)
        if not isinstance(diagnostics, list) or not diagnostics or any(not isinstance(d, str) or not d for d in diagnostics):
            raise ValueError("missing capability unavailability diagnostics: " + name)
        for diagnostic in diagnostics:
            re.compile(diagnostic)
    return probes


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


def verify_capabilities(events, probes, exit_code):
    expected = expected_tests(probes)
    lifecycle, outputs, results = [], {}, {}
    for event in events:
        if not isinstance(event, dict):
            raise ValueError("invalid native capability event")
        action = event.get("Action")
        key = str(event.get("Package")) + "/" + str(event.get("Test"))
        if action == "run":
            outputs[key] = []
        elif action == "output" and event.get("Test"):
            if key not in outputs or not isinstance(event.get("Output"), str):
                raise ValueError("capability output outside test lifecycle: " + key)
            outputs[key].append(event["Output"])
        elif action in ("pass", "skip", "fail"):
            if action == "skip":
                # Only the last source-located diagnostic of this exact probe
                # can explain unavailability; a setup/parent skip cannot.
                diagnostics = re.findall(r"^[ \t]+\S+\.go:\d+: (.+)$", "".join(outputs.get(key, [])), re.MULTILINE)
                diagnostic = diagnostics[-1] if diagnostics else ""
                if key not in probes or not diagnostic or not any(re.fullmatch(pattern, diagnostic) for pattern in probes[key]):
                    raise ValueError(f"unexpected capability skip: {key}: {diagnostic}")
                results[key] = {"status": "UNAVAILABLE", "diagnostic": diagnostic}
                # Adapt only the terminal action for the existing strict
                # lifecycle validator. Its counts are not coverage claims;
                # original events and UNAVAILABLE results retain the skip.
                event = dict(event, Action="pass")
            elif action == "pass" and key in probes:
                results[key] = {"status": "PASS"}
            outputs.pop(key, None)
        lifecycle.append(event)
    verify_events(lifecycle, expected, exit_code)
    return results


def test_command(expected, timeout):
    packages = sorted({name.split("/Test", 1)[0] for name in expected})
    families = sorted({name.split("/Test", 1)[1].split("/", 1)[0] for name in expected})
    return ["go", "test", "-count=1", "-timeout=" + timeout, "-json", *packages,
            "-run", "^Test(" + "|".join(families) + ")$"]


def run(output_dir):
    output_dir.mkdir(parents=True, exist_ok=True)
    for name in ("results.json", "failure.json", "capability-results.json", "capability-events.jsonl", "capability-stderr.log"):
        (output_dir / name).unlink(missing_ok=True)
    source, batch, command, exit_code = {}, "preflight", [], None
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
        probes = capabilities(host)
        command = test_command(expected, "12m")
        capability_command = test_command(probes, "2m")
        metadata = {**source, "go": version, "host": host, "arch": arch, "command": command,
                    "required": expected, "platform": platform.platform(),
                    "capability_command": capability_command, "capability_only": probes}
        (output_dir / "source-and-obligations.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        env = dict(os.environ, NARU_SYMLINK_ACCEPTANCE="1")
        batch = "required"
        check_source(source)
        with (output_dir / "events.jsonl").open("w", encoding="utf-8") as output, (output_dir / "stderr.log").open("w", encoding="utf-8") as errors:
            result = subprocess.run(command, env=env, stdout=output, stderr=errors, timeout=900, check=False)
        exit_code = result.returncode
        check_source(source)
        counts = verify_required(load_events(output_dir / "events.jsonl"), expected, exit_code)
        batch, command, exit_code = "capability", capability_command, None
        check_source(source)
        with (output_dir / "capability-events.jsonl").open("w", encoding="utf-8") as output, (output_dir / "capability-stderr.log").open("w", encoding="utf-8") as errors:
            result = subprocess.run(command, env=env, stdout=output, stderr=errors, timeout=150, check=False)
        exit_code = result.returncode
        check_source(source)
        results = verify_capabilities(load_events(output_dir / "capability-events.jsonl"), probes, exit_code)
        check_source(source)
        passed = sum(result["status"] == "PASS" for result in results.values())
        unavailable = sum(result["status"] == "UNAVAILABLE" for result in results.values())
        capability_summary = {**source, "go": version, "host": host, "arch": arch, "command": command,
                              "exit_code": exit_code, "passed_probes": passed, "unavailable_probes": unavailable, "results": results}
        (output_dir / "capability-results.json").write_text(json.dumps(capability_summary, indent=2) + "\n", encoding="utf-8")
        summary = {**source, "go": version, "host": host, "required_run_pass_pairs": len(counts), "counts": counts}
        (output_dir / "results.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        print(json.dumps({"source": source["commit"], "host": host, "required_run_pass_pairs": len(counts),
                          "passed_probes": passed, "unavailable_probes": unavailable}))
    except (OSError, ValueError, KeyError, IndexError, subprocess.SubprocessError, re.error) as error:
        for name in ("results.json", "capability-results.json"):
            (output_dir / name).unlink(missing_ok=True)
        failure = {**source, "batch": batch, "command": command, "exit_code": exit_code, "error": str(error)}
        (output_dir / "failure.json").write_text(json.dumps(failure, indent=2) + "\n", encoding="utf-8")
        raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", required=True, type=Path)
    run(parser.parse_args().output_dir)
