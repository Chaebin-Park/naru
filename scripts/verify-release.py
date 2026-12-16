#!/usr/bin/env python3
"""Verify release provenance, then require the canonical certified repository ID."""

import argparse
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

REPOSITORY = "Chaebin-Park/naru"
# Established independently through GitHub's repository API, never from a bundle.
REPOSITORY_ID = "1443888618"
ISSUER = "https://token.actions.githubusercontent.com"
PREDICATE = "https://slsa.dev/provenance/v1"
VALIDATION_REF = "refs/heads/ci/release-attestation-validation"
TIMEOUT_SECONDS = 120
MAX_JSON_BYTES = 4 * 1024 * 1024


class ArgumentParser(argparse.ArgumentParser):
    def error(self, message):
        # Unknown arguments can contain private paths; do not echo their values.
        super().error("invalid arguments; run --help for usage")


class StoreOnce(argparse.Action):
    def __call__(self, parser, namespace, values, option_string=None):
        if getattr(namespace, self.dest) is not None:
            parser.error("repeated argument")
        setattr(namespace, self.dest, True if self.nargs == 0 else values)


def arguments(argv):
    parser = ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("artifact", help="local artifact file (use -- before a leading-dash name)")
    parser.add_argument("--source", required=True, action=StoreOnce,
                        help="independently approved full 40-character lowercase commit SHA")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--version", action=StoreOnce, help="approved production version vX.Y.Z")
    mode.add_argument("--validation", action=StoreOnce, nargs=0,
                      help="use only the fixed isolated validation workflow and branch")
    parser.add_argument("--bundle", action=StoreOnce, help="local attestation bundle file")
    args = parser.parse_args(argv)
    if re.fullmatch(r"[0-9a-f]{40}", args.source) is None:
        parser.error("invalid source")
    if args.version is not None and re.fullmatch(
            r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version) is None:
        parser.error("invalid version")
    return args


def local_file(value):
    path = Path(value).resolve(strict=True)
    if not path.is_file():
        raise ValueError("expected a regular file")
    # Absolute paths cannot become gh options, including names beginning with '-'.
    return str(path)


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result


def invalid_constant(value):
    raise ValueError("non-JSON constant")


def verify_repository_id(raw):
    """Inspect only unfiltered JSON from a successful cryptographic verifier."""
    if len(raw) > MAX_JSON_BYTES:
        raise ValueError("verifier output exceeds the JSON limit")
    try:
        rows = json.loads(raw.decode("utf-8"), object_pairs_hook=unique_object,
                          parse_constant=invalid_constant)
    except (ValueError, RecursionError) as error:
        raise ValueError("verifier output is not unambiguous UTF-8 JSON") from error
    if not isinstance(rows, list) or not rows:
        raise ValueError("verifier output must be a nonempty array")
    for row in rows:
        certificate = row
        for key in ("verificationResult", "signature", "certificate"):
            if not isinstance(certificate, dict):
                raise ValueError("verified certificate is missing or malformed")
            certificate = certificate.get(key)
        if not isinstance(certificate, dict):
            raise ValueError("verified certificate is missing or malformed")
        repository_id = certificate.get("sourceRepositoryIdentifier")
        if not isinstance(repository_id, str) or repository_id != REPOSITORY_ID:
            raise ValueError("verified certificate repository ID must be 1443888618")
    return len(rows)


def main(argv=None):
    args = arguments(argv)
    try:
        artifact = local_file(args.artifact)
        bundle = local_file(args.bundle) if args.bundle is not None else None
    except (OSError, ValueError, RuntimeError):
        print("Release verification failed: artifact and bundle must be existing regular files.",
              file=sys.stderr)
        return 2
    return verify(args, artifact, bundle)


def verify(args, artifact, bundle, *, root=None, env=None, gh="gh", cwd=None):
    """Share production policy with the offline kit without adding CLI overrides."""
    workflow = "release-attestation-validation.yml" if args.validation else "release.yml"
    ref = VALIDATION_REF if args.validation else "refs/tags/" + args.version
    command = [
        gh, "attestation", "verify", artifact,
        "--repo", REPOSITORY,
        "--cert-identity", f"https://github.com/{REPOSITORY}/.github/workflows/{workflow}@{ref}",
        "--cert-oidc-issuer", ISSUER,
        "--signer-digest", args.source, "--source-digest", args.source,
        "--source-ref", ref, "--predicate-type", PREDICATE,
        "--deny-self-hosted-runners", "--format", "json",
    ]
    if bundle is not None:
        command.extend(["--bundle", bundle])
    if root is not None:
        if bundle is None or args.validation:
            raise ValueError("offline verification requires a production bundle")
        command.extend(["--custom-trusted-root", root])
    try:
        # Spool to a private temporary file so subprocess capture cannot consume
        # unbounded memory. Only the bounded result of a successful gh is parsed.
        with tempfile.TemporaryFile() as output:
            result = subprocess.run(command, stdin=subprocess.DEVNULL, stdout=output,
                                    stderr=subprocess.DEVNULL, timeout=TIMEOUT_SECONDS,
                                    check=False, env=env, cwd=cwd)
            if result.returncode != 0:
                print("Release verification failed: gh exited with status "
                      f"{result.returncode}.", file=sys.stderr)
                return result.returncode if result.returncode > 0 else 128 - result.returncode
            output.seek(0)
            count = verify_repository_id(output.read(MAX_JSON_BYTES + 1))
    except subprocess.TimeoutExpired:
        print("Release verification failed: gh timed out.", file=sys.stderr)
        return 124
    except OSError:
        print("Release verification failed: cannot run gh or read its output.", file=sys.stderr)
        return 1
    except ValueError as error:
        print(f"Release verification failed: {error}.", file=sys.stderr)
        return 1
    if root is None:
        print(f"Verified release provenance and repository ID {REPOSITORY_ID} ({count} certificates).")
    return 0


if __name__ == "__main__":
    sys.exit(main())
