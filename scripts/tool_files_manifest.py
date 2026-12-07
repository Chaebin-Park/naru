#!/usr/bin/env python3
"""Collect source-bound native acceptance for explicit tool artifact files."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import tempfile
import time

from symlink_files_manifest import expected_tests, test_command, verify_capabilities, verify_required
from windows_launcher_manifest import check_source, load_events, unique_object


MANIFEST = Path(__file__).with_name("tool-files-manifest.json")
PREDECESSOR = "a437cbfbdf2ef5ecab915400ddfc875e8f46babd"
BUDGETS = {
    "predecessor_prepare_seconds": 900,
    "predecessor_build_seconds": 600,
    "mandatory_go_timeout": "12m",
    "mandatory_outer_seconds": 900,
    "capability_go_timeout": "2m",
    "capability_outer_seconds": 150,
    "job_margin_seconds": 300,
}
VERSIONS = {
    "darwin": {"go1.27.4"},
    "linux": {"go1.23.12", "go1.27.4"},
    "windows": {"go1.23.12"},
}
TEST_NAME = re.compile(
    r"github\.com/Chaebin-Park/naru/internal/\w+/TestToolArtifactBinding\w*(?:/\w+)*"
)


def read_manifest(path=MANIFEST):
    manifest = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
    if (set(manifest) != {"schema", "task", "predecessor_source", "budgets", "required", "capability_only"}
            or type(manifest["schema"]) is not int or manifest["schema"] != 1
            or manifest["task"] != "NARU-073" or manifest["predecessor_source"] != PREDECESSOR
            or manifest["budgets"] != BUDGETS):
        raise ValueError("unsupported tool artifact acceptance manifest")
    for field in ("required", "capability_only"):
        if set(manifest[field]) != set(VERSIONS):
            raise ValueError("incomplete native platform requirements")
    for host in VERSIONS:
        names = manifest["required"][host]
        if (not isinstance(names, list) or not names
                or any(not isinstance(name, str) or not TEST_NAME.fullmatch(name) for name in names)
                or len(names) != len(set(names))):
            raise ValueError("invalid or duplicate mandatory tool artifact cases")
        probes = manifest["capability_only"][host]
        if not isinstance(probes, dict) or not probes or set(probes) & set(names):
            raise ValueError("invalid capability requirements")
        for name, diagnostics in probes.items():
            if (not TEST_NAME.fullmatch(name) or not isinstance(diagnostics, list) or not diagnostics
                    or any(not isinstance(value, str) or not value for value in diagnostics)):
                raise ValueError("invalid capability probe or diagnostic")
            for value in diagnostics:
                re.compile(value)
    return manifest


def bounded(command, deadline, cap=30, cwd=None, env=None):
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise TimeoutError("predecessor preparation or identity deadline exceeded")
    result = subprocess.run(
        command, cwd=cwd, env=env, text=True, capture_output=True,
        check=True, timeout=min(cap, remaining),
    )
    if time.monotonic() >= deadline:
        raise TimeoutError("predecessor preparation or identity deadline exceeded")
    return result.stdout


def native_toolchain(deadline):
    target, arch, host, host_arch = bounded(
        ["go", "env", "GOOS", "GOARCH", "GOHOSTOS", "GOHOSTARCH"], deadline,
    ).splitlines()
    native = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}.get(platform.system())
    version = bounded(["go", "version"], deadline).strip()
    if (target != host or arch != host_arch or host != native
            or version.split()[2] not in VERSIONS.get(host, set())
            or os.environ.get("GOTOOLCHAIN") != "local"):
        raise ValueError("tool artifact acceptance requires the approved native Go toolchain")
    return host, arch, version


def build_identity(binary, deadline):
    info = bounded(["go", "version", "-m", str(binary)], deadline)
    lines = info.splitlines()
    if not lines or ": " not in lines[0]:
        raise ValueError("missing predecessor Go build information")
    version = lines[0].rsplit(": ", 1)[1].strip()
    settings = {}
    module_path = ""
    for line in lines[1:]:
        fields = line.strip().split("\t")
        if len(fields) == 2 and fields[0] == "build":
            key, separator, value = fields[1].partition("=")
            if separator:
                if key in settings:
                    raise ValueError("duplicate predecessor build setting")
                settings[key] = value
        elif len(fields) == 2 and fields[0] == "path":
            module_path = fields[1]
    if module_path != "github.com/Chaebin-Park/naru/cmd/naru":
        raise ValueError("unexpected predecessor program")
    return version, settings, info


def prepare_predecessor(output_dir):
    """Build only the pinned clean ancestor under one finite preparation budget."""
    deadline = time.monotonic() + BUDGETS["predecessor_prepare_seconds"]
    host, arch, version = native_toolchain(deadline)
    bounded(["git", "merge-base", "--is-ancestor", PREDECESSOR, "HEAD"], deadline)
    output_dir.mkdir(parents=True, exist_ok=True)
    metadata_path = output_dir / "predecessor.json"
    metadata_path.unlink(missing_ok=True)
    binary_dir = output_dir.parent / "tool-files-predecessor"
    binary_dir.mkdir(parents=True, exist_ok=True)
    binary = (binary_dir / ("naru.exe" if host == "windows" else "naru")).resolve()
    binary.unlink(missing_ok=True)
    env = dict(os.environ, GOTOOLCHAIN="local", GOENV="off", GOWORK="off", GOFLAGS="", CGO_ENABLED="0")
    for name in ("GOOS", "GOARCH"):
        env.pop(name, None)
    with tempfile.TemporaryDirectory(prefix="naru-tool-predecessor-") as directory:
        checkout = Path(directory)
        bounded(["git", "clone", "--quiet", "--no-hardlinks", "--no-checkout",
                 str(Path.cwd()), str(checkout)], deadline, 120)
        bounded(["git", "checkout", "--quiet", "--detach", PREDECESSOR], deadline, cwd=checkout)
        source, tree = bounded(["git", "rev-parse", "HEAD", "HEAD^{tree}"], deadline, cwd=checkout).splitlines()
        if source != PREDECESSOR or bounded(["git", "status", "--porcelain"], deadline, cwd=checkout):
            raise ValueError("predecessor is not a clean pinned source snapshot")
        command = ["go", "build", "-trimpath", "-buildvcs=true", "-o", str(binary), "./cmd/naru"]
        bounded(command, deadline, BUDGETS["predecessor_build_seconds"], cwd=checkout, env=env)
        if bounded(["git", "status", "--porcelain"], deadline, cwd=checkout):
            raise ValueError("predecessor build changed its source")
        build_version, settings, build_info = build_identity(binary, deadline)
        if (settings.get("vcs.revision") != PREDECESSOR or settings.get("vcs.modified") != "false"
                or settings.get("GOOS") != host or settings.get("GOARCH") != arch
                or build_version != version.split()[2]):
            raise ValueError("predecessor build identity mismatch")
        digest = hashlib.sha256(binary.read_bytes()).hexdigest()
    # Cleanup belongs to the same deadline; late cleanup cannot publish success.
    if time.monotonic() >= deadline:
        raise TimeoutError("predecessor cleanup exceeded preparation deadline")
    metadata = {
        "schema": 1, "source": source, "tree": tree, "worktree_status": "",
        "binary": str(binary), "sha256": digest, "host": host, "arch": arch,
        "go": version, "command": command, "build_info": build_info,
    }
    metadata_path.write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
    return metadata


def verify_predecessor(metadata, host, arch):
    deadline = time.monotonic() + 30
    binary = Path(metadata["binary"])
    if (type(metadata.get("schema")) is not int or metadata["schema"] != 1
            or metadata.get("source") != PREDECESSOR or metadata.get("worktree_status") != ""
            or not binary.is_absolute() or not binary.is_file()
            or metadata.get("host") != host or metadata.get("arch") != arch
            or not re.fullmatch(r"[0-9a-f]{64}", metadata.get("sha256", ""))):
        raise ValueError("invalid predecessor metadata")
    bounded(["git", "merge-base", "--is-ancestor", PREDECESSOR, "HEAD"], deadline)
    tree = bounded(["git", "rev-parse", PREDECESSOR + "^{tree}"], deadline).strip()
    version, settings, info = build_identity(binary, deadline)
    if (metadata.get("tree") != tree or metadata.get("build_info") != info
            or metadata.get("go", "").split()[2:] != [version, host + "/" + arch]
            or version not in VERSIONS[host]
            or settings.get("vcs.revision") != PREDECESSOR or settings.get("vcs.modified") != "false"
            or settings.get("GOOS") != host or settings.get("GOARCH") != arch
            or hashlib.sha256(binary.read_bytes()).hexdigest() != metadata["sha256"]):
        raise ValueError("predecessor binary or source identity changed")
    if time.monotonic() >= deadline:
        raise TimeoutError("predecessor identity deadline exceeded")
    return {
        "NARU_TOOL_PREDECESSOR_BINARY": str(binary),
        "NARU_TOOL_PREDECESSOR_SOURCE": PREDECESSOR,
        "NARU_TOOL_PREDECESSOR_SHA256": metadata["sha256"],
    }


def clear_success(output_dir):
    for name in ("results.json", "capability-results.json"):
        (output_dir / name).unlink(missing_ok=True)


def run(output_dir, prepare_only=False):
    output_dir.mkdir(parents=True, exist_ok=True)
    clear_success(output_dir)
    for name in ("failure.json", "capability-events.jsonl", "capability-stderr.log"):
        (output_dir / name).unlink(missing_ok=True)
    source, batch, command, exit_code = {}, "preflight", [], None
    try:
        manifest = read_manifest()
        source = check_source()
        host, arch, version = native_toolchain(time.monotonic() + 30)
        supplied = os.environ.get("NARU_TOOL_PREDECESSOR_METADATA")
        if supplied and not prepare_only:
            metadata_path = Path(supplied)
            if not metadata_path.is_absolute():
                raise ValueError("predecessor metadata path must be absolute")
            predecessor = json.loads(metadata_path.read_text(encoding="utf-8"), object_pairs_hook=unique_object)
        else:
            predecessor = prepare_predecessor(output_dir)
        env = dict(os.environ, NARU_TOOL_ACCEPTANCE="1",
                   **verify_predecessor(predecessor, host, arch))
        metadata_path = (output_dir / "predecessor.json").resolve()
        metadata_path.write_text(json.dumps(predecessor, indent=2) + "\n", encoding="utf-8")
        env["NARU_TOOL_PREDECESSOR_METADATA"] = str(metadata_path)
        check_source(source)
        if prepare_only:
            print(json.dumps({"source": PREDECESSOR, "sha256": predecessor["sha256"],
                              "metadata": str(metadata_path)}))
            return
        expected = expected_tests(manifest["required"][host])
        probes = manifest["capability_only"][host]
        command = test_command(expected, BUDGETS["mandatory_go_timeout"])
        capability_command = test_command(probes, BUDGETS["capability_go_timeout"])
        metadata = {**source, "go": version, "host": host, "arch": arch,
                    "platform": platform.platform(), "command": command, "required": expected,
                    "capability_command": capability_command, "capability_only": probes,
                    "predecessor": predecessor}
        (output_dir / "source-and-obligations.json").write_text(
            json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        batch = "required"
        verify_predecessor(predecessor, host, arch)
        check_source(source)
        with (output_dir / "events.jsonl").open("w", encoding="utf-8") as output, \
                (output_dir / "stderr.log").open("w", encoding="utf-8") as errors:
            result = subprocess.run(command, env=env, stdout=output, stderr=errors,
                                    timeout=BUDGETS["mandatory_outer_seconds"], check=False)
        exit_code = result.returncode
        check_source(source)
        verify_predecessor(predecessor, host, arch)
        counts = verify_required(load_events(output_dir / "events.jsonl"), expected, exit_code)
        batch, command, exit_code = "capability", capability_command, None
        with (output_dir / "capability-events.jsonl").open("w", encoding="utf-8") as output, \
                (output_dir / "capability-stderr.log").open("w", encoding="utf-8") as errors:
            result = subprocess.run(command, env=env, stdout=output, stderr=errors,
                                    timeout=BUDGETS["capability_outer_seconds"], check=False)
        exit_code = result.returncode
        check_source(source)
        verify_predecessor(predecessor, host, arch)
        capabilities = verify_capabilities(load_events(output_dir / "capability-events.jsonl"), probes, exit_code)
        check_source(source)
        capability_summary = {
            **source, "go": version, "host": host, "arch": arch, "command": command,
            "exit_code": exit_code,
            "passed_probes": sum(v["status"] == "PASS" for v in capabilities.values()),
            "unavailable_probes": sum(v["status"] == "UNAVAILABLE" for v in capabilities.values()),
            "results": capabilities,
        }
        summary = {**source, "go": version, "host": host, "arch": arch,
                   "required_run_pass_pairs": len(counts), "counts": counts,
                   "predecessor_source": PREDECESSOR, "predecessor_sha256": predecessor["sha256"]}
        (output_dir / "capability-results.json").write_text(
            json.dumps(capability_summary, indent=2) + "\n", encoding="utf-8")
        (output_dir / "results.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
        print(json.dumps({"source": source["commit"], "host": host, "required_run_pass_pairs": len(counts),
                          "passed_probes": capability_summary["passed_probes"],
                          "unavailable_probes": capability_summary["unavailable_probes"]}))
    except (OSError, ValueError, KeyError, IndexError, TypeError, subprocess.SubprocessError, re.error) as error:
        clear_success(output_dir)
        failure = {**source, "batch": batch, "command": command, "exit_code": exit_code, "error": str(error)}
        (output_dir / "failure.json").write_text(json.dumps(failure, indent=2) + "\n", encoding="utf-8")
        raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", type=Path, required=True)
    parser.add_argument("--prepare-only", action="store_true")
    arguments = parser.parse_args()
    run(arguments.output_dir, arguments.prepare_only)
