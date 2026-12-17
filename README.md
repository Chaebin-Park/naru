# naru

[한국어](README.ko.md)

naru runs repository checks and records which inputs each result applies to. A completion or pre-push gate can then require fresh passing receipts for the current files.

## Install and get started

Install the [latest published version](https://github.com/Chaebin-Park/naru/releases/latest) with Go 1.23 or newer. Run the remaining commands from the project directory:

```sh
go install github.com/Chaebin-Park/naru/cmd/naru@latest
naru init
naru check
naru status
```

Review `.naru/config.yaml` after initialization. Define each check's command and input globs so that a change to any file the command relies on invalidates its receipt. Include build configuration and dependency manifests where applicable. A mode selects the required checks. Run `naru mode <name>` to change the mode for this working copy.

In v0.4.0, run `naru inputs test` to preview the files selected for a named check without executing it. `naru inputs --json test` returns complete, sorted relative-path inventories; text shows at most 20 paths per category. Exit 1 means no inputs matched. Git-ignored files and pruned runtime state are not inventoried. This is a listing preview, not a check result or automatic dependency discovery.

Deleted tracked files are omitted from the current input set. Other Git-entry inspection errors, such as inaccessible paths or cyclic symlink ancestors, stop listing and verification. Listing happens before input/exclude filtering, so such errors can also block checks that do not select the affected path.

Input and exclusion globs preserve literal Unicode spelling. After upgrading, rerun checks whose Unicode patterns previously selected the wrong files. Matching does not normalize Unicode or fold case.

Use `naru doctor --json` (v0.4.0) to inspect local prerequisites for the current mode, or add `--mode code`. It checks declared tools/OS, the shell, workdirs and input counts without executing checks, version probes or repairs. `ready: true` means these prerequisites are present; it does not mean checks passed or agent hooks loaded. Optional hook files receive JSON syntax checks only. Exit codes: 0 ready, 1 missing prerequisite, 64 usage/config/mode error, 70 inspection/output failure.

Use `naru hooks install` at the Git project root to install the pre-push hook. Repeating it keeps a current script intact. `naru hooks update` migrates an existing original script, and `naru hooks uninstall` removes a recognized script. Both refuse edited hooks and custom hook managers. Linked worktrees share the hook. Avoid concurrent edits. Only `install --force` replaces an unrelated regular hook without a backup.

Use `naru doctor --share` alone for a JSON summary of readiness, exit code and counts of checks, issues and warnings. It omits project text, paths, commands and error details. Review the counts before sharing. Detailed `doctor --json` output and check logs can still contain sensitive data.

NARU v0.4.0 binds the effective check timeout to its evidence. Equivalent durations such as `30s` and `30000ms` match when other inputs stay unchanged; different durations invalidate prior results. Pack files are also hashed, so editing a pack manifest invalidates its evidence even for an equivalent timeout spelling. Timeouts must be at least `1ms`. After upgrading from v0.3.0, rerun checks and refresh relay/surface evidence through their normal workflows, even when using the default timeout. Do not edit saved evidence to restore a pass.

## Bind public execution context

In v0.4.0, add `bind: {version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}], platform: [os, arch]}` to an individual check or surface to require fresh evidence for those public settings. Either `env` or `platform` may be omitted. Without `bind`, environment values and process platform remain unbound. `doctor` and `inputs` still report prerequisites and file selection only.

Only declare finite values safe to disclose. Rejected values block execution without entering context hashes, records or diagnostics; ordinary command output is not redacted. On Windows, missing `SYSTEMROOT` becomes present-empty and requires `""` in its allowlist if declared. Bound checks cannot use relay. Binding observes the launch boundary: A→B→A changes, shell overrides, undeclared dependencies, tool identity and hostile local changes remain outside the guarantee. [Configuration, compatibility and limits](docs/context-binding.md)

For file links, add `symlinks: in-root-files` inside `bind` (with `version: 1`), alone or alongside public context. A selected link then depends on the bytes and executable-bit metadata of one eligible regular target inside the project, even outside `inputs`. Chains, directory links, excluded/ignored/private targets, nested repositories and path aliases are rejected. This mode also restricts ordinary selected paths and reads: 256 links, 256 MiB per file and 512 MiB per observation. It adds directory inspection and content reads; it is not an atomic snapshot or filesystem sandbox. [Detailed path rules and limits](docs/context-binding.md#symlink-file-dependencies)

For a project tool artifact, use `bind: {version: 1, tools: [{path: tools/checker}]}`. Declare 1–32 eligible regular files relative to the project root, including files outside `inputs`. Their bytes and executable metadata must remain fresh even if the command does not use them. This does not resolve `PATH`, run a version probe or prove tool usage. Excluded files, tool symlinks and path aliases are rejected; eligible hard links are allowed. Selected files, bound link targets and tools share the 512 MiB observation budget, including repeated reads. Add `symlinks: in-root-files` separately to observe selected link targets; tools alone retains selected link-text semantics. Omitting both file-binding options preserves earlier hashing. [Tool artifact rules](docs/context-binding.md#explicit-tool-artifact-files)

## Read the result and enforce it

| Result | Action |
| --- | --- |
| Pass | The receipt matches the current declared inputs and check definition. |
| Missing or stale | Run the required checks again. |
| Fail | Inspect the check output, correct the failure and rerun it. |
| Invalid or interrupted | Inspect the execution records and follow the recovery procedure. |

Use `naru status --json` for automation or `naru status --markdown` for a report. The two flags are mutually exclusive. The gate also blocks on unsatisfied requirements such as NOT VERIFIED. The gate evaluates existing evidence. Run `naru check` to generate new evidence.

Use the [Claude Code and Codex examples](examples/agent-hooks/README.md) to configure hooks for your agent. Confirm hook execution with a missing receipt and again after a passing check. Git hooks can use `naru gate pre-push`. CI should run its own checks against its own checkout.

## Project checks and recovery

- Use the repository-local packs for Android, Spring Boot or Web as examples. Each pack requires its own build tools and has documented input and export limits. [Packs](docs/packs.md)
- Inspect candidate surface diffs before approving a baseline. Human-relayed checks retain their distinct evidence source and validity conditions. [Baselines](docs/baselines.md) · [Relay](docs/relay.md)
- Keep local check logs and receipts out of version control. If a check is interrupted or reports `owner_lost`, inspect it before clearing state. The v0.4.0 Windows runner distinguishes confirmed cleanup from uncertain ownership; `process_incomplete` remains nonpassing even after confirmed cleanup permits a retry. [Execution records and recovery](docs/execution-records.md)
- On Unix, cleanup diagnostics distinguish a process group still present after 100 ms, a denied probe, and an output drain timeout. Unconfirmed cleanup still requires manual recovery.

## Downloads and support

Download the archive for your operating system and architecture from the release page. For an attested release, use `scripts/verify-release.py` from a separately reviewed local checkout to verify `SHA256SUMS` and each archive against the approved version, full source commit, workflow identity and immutable repository ID `1443888618`. Then compare the archive's SHA-256 digest with the verified manifest before extracting it. Follow the trust policy to establish the expected inputs independently of the download. [Releases](https://github.com/Chaebin-Park/naru/releases) · [Release trust policy](docs/release-trust.md)

Starting with v0.5.0, each verified archive includes `GO-COMPONENTS.json`. Compare its `binary.sha256` with the extracted executable to check the Go module list belongs to that file. See [inventory scope](docs/release-trust.md#go-component-inventory).

For disconnected systems, use the [offline kit guide](docs/offline-release.md). The source scripts require GitHub CLI 2.96.0 and an independently authenticated root fingerprint.

See the [v0.6.0 upgrade notes](docs/release-notes-v0.6.0.md). The table records v0.3.0 coverage reviewed on 2026-12-01. All check commands require POSIX `sh` and the project's own tools.

| Platform | Verified scope | Remaining limits |
| --- | --- | --- |
| macOS arm64 | Native full tests, temporary installation, check/cancellation/recovery fixtures | One host and its local filesystem. [Evidence](docs/reliability-performance.md) |
| Linux amd64 / Ubuntu 24.04 | Full race suite with Go 1.23.12 and 1.27.4, including execution/recovery fixtures | Recorded CI environment. [Evidence](docs/linux-verification.md) |
| Windows amd64 / Git Bash | Paths with spaces/Korean text, check, cancellation/timeout, inspected recovery and local pre-push | Descendants can survive cancellation. Full suite and keyboard Ctrl-C remain unverified. [Evidence](docs/windows-verification.md) |
| Linux arm64 / Rocky Linux 9.8, XFS | Native status measurements | Full installation/check/cancellation/recovery lifecycle remains unverified. [Evidence](docs/linux-status-measurement.md) |
| macOS amd64 | Cross-built archive | Runtime remains unverified. |

Filesystem coverage is limited to the recorded hosts and fixtures. The Linux ARM64 experiment records XFS. Other filesystem types were not separately qualified, and network filesystems are unverified. Cancellation can require inspected manual recovery on all platforms. [Recovery](docs/execution-records.md#interrupted-owners-and-manual-recovery)

Live hook evidence covers Claude Code 2.1.318 and Codex CLI 0.166.0 on the recorded macOS setup, including stale blocking/recheck and NOT VERIFIED outcomes. Other versions and agent hosts need their own live verification. [Agent evidence](docs/verification.md)

Performance results apply to their recorded workloads. A matched Linux warm comparison at source `c15a6d6` measured ordinary status p95 at 0.792 seconds and reader-guarded collection at 3.409 seconds (10,000 files, 100 MiB, three checks, 30 samples each). Ordinary status met the proposed two-second target on that fixture; guarded time includes monitoring overhead. [Measurement results](docs/linux-status-measurement.md)

NARU v0.4.0 connects both Windows amd64 checks and extractors to
creation-time Job Object ownership. A shell exit alone cannot establish completion:
remaining processes, transport failures and cleanup uncertainty prevent verified
success. Actual keyboard Ctrl-C remains unverified; the v0.3.0 support table above
is unchanged. On 2026-12-07, source `834fddf` passed 102 native product cases
and 80 repeated executions, plus 395 retained launcher executions, with no
skips or failures. [Verified source and limits](docs/windows-verification.md#verified-w2-snapshot--2026-12-07).
[Completion and recovery contract](docs/windows-launcher.md#product-integration-w2) ·
[Acceptance requirements](docs/windows-verification.md#windows-product-acceptance-w2)

### Test an upgrade and rollback

Run `python3 -I -B scripts/release_upgrade.py --target darwin_arm64` from a reviewed checkout. Choose the matching target from the [native workflow](.github/workflows/release-upgrade.yml). You need Python 3.10+, Git and sh on PATH. On Windows use Python and Git Bash.

The script downloads the published v0.4.0, v0.5.0 and v0.6.0 archives and checks all three against [reviewed SHA-256 digests](scripts/upgrade-digests.json) before execution. Use `--archives DIR` to supply all three archives locally. The test swaps binaries in a temporary Git project, checks successful and failed receipts in both directions, changes inputs and verifies recovery. It checks that configuration and the existing hook stay intact. It leaves your installation alone. It tests direct upgrades from both older versions to v0.6.0 and back, including retry after a staging process exits with a partial file. It does not simulate power loss.

## Contribute

See the [contribution guide](CONTRIBUTING.md) and [changelog](CHANGELOG.md). The project is distributed under the [MIT License](LICENSE).
