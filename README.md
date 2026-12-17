# naru

[한국어](README.ko.md)

naru runs repository checks and records which inputs each result applies to. A completion or pre-push gate can then require fresh passing receipts for the current files.

## Install and get started

You need Go 1.23 or newer. Install the [latest published version](https://github.com/Chaebin-Park/naru/releases/latest), then run the remaining commands from the project directory.

```sh
go install github.com/Chaebin-Park/naru/cmd/naru@latest
naru init
naru check
naru status
```

After `naru init`, review `.naru/config.yaml` before you rely on the result. Give each check its command and input globs so that a change to any file the command relies on invalidates its receipt. Include build configuration and dependency manifests where applicable. A mode selects the required checks. Run `naru mode <name>` to change the mode for this working copy.

### Read the result

| Result | Action |
| --- | --- |
| Pass | The receipt matches the current declared inputs and check definition. |
| Missing or stale | Run the required checks again. |
| Fail | Inspect the check output, correct the failure and rerun it. |
| Invalid or interrupted | Inspect the execution records and follow the [recovery procedure](docs/execution-records.md). |

The gate also blocks on unsatisfied requirements such as NOT VERIFIED. It evaluates existing evidence only. Run `naru check` to generate new evidence.

### If you are blocked

- **A tool, shell or workdir seems to be missing.** Run `naru doctor --json` to inspect local prerequisites without running checks. See [Check prerequisites](#check-prerequisites).
- **A check selects the wrong files.** Run `naru inputs test` to preview a check's inputs without running it. See [Preview inputs](#preview-inputs).
- **A check was interrupted or reports `owner_lost`.** Inspect it before clearing state. See [Project checks and recovery](#project-checks-and-recovery).
- **Your platform or agent may not be covered.** See [Downloads and support](#downloads-and-support) for the verified scope.

## Configure checks

### Preview inputs

In v0.4.0, run `naru inputs test` to preview the files selected for a named check without executing it.

- `naru inputs --json test` returns complete, sorted relative-path inventories. Text output shows at most 20 paths per category.
- Exit 1 means no inputs matched.
- Git-ignored files and pruned runtime state are not inventoried.
- This is a listing preview, not a check result or automatic dependency discovery.

How files are listed:

- Deleted tracked files are omitted from the current input set.
- Other Git-entry inspection errors, such as inaccessible paths or cyclic symlink ancestors, stop listing and verification. Listing happens before input/exclude filtering, so such errors can also block checks that do not select the affected path.
- Input and exclusion globs preserve literal Unicode spelling. Matching does not normalize Unicode or fold case. After upgrading, rerun checks whose Unicode patterns previously selected the wrong files.

### Check prerequisites

Use `naru doctor --json` (v0.4.0) to inspect local prerequisites for the current mode, or add `--mode code` to pick a mode. It checks declared tools/OS, the shell, workdirs and input counts. It does not execute checks, version probes or repairs. Optional hook files receive JSON syntax checks only.

`ready: true` means these prerequisites are present. It does not mean checks passed or agent hooks loaded.

| Exit code | Meaning |
| --- | --- |
| 0 | Ready |
| 1 | Missing prerequisite |
| 64 | Usage, configuration or mode error |
| 70 | Inspection or output failure |

To ask for help without exposing project details, run `naru doctor --share` (v0.7.0) on its own. It prints a JSON summary of readiness, exit code and counts of checks, issues and warnings. It omits project text, paths, commands and error details. Review the counts before sharing. Detailed `doctor --json` output and check logs can still contain sensitive data.

### Timeouts

NARU v0.4.0 binds the effective check timeout to its evidence.

- Equivalent durations such as `30s` and `30000ms` match when other inputs stay unchanged. Different durations invalidate prior results.
- Pack files are also hashed, so editing a pack manifest invalidates its evidence even for an equivalent timeout spelling.
- Timeouts must be at least `1ms`.

After upgrading from v0.3.0, rerun checks and refresh relay/surface evidence through their normal workflows, even when using the default timeout. Do not edit saved evidence to restore a pass.

## Enforce the result

Use `naru status --json` for automation or `naru status --markdown` for a report. The two flags are mutually exclusive.

**Agent hooks.** Use the [Claude Code and Codex examples](examples/agent-hooks/README.md) to configure hooks for your agent. Confirm hook execution with a missing receipt and again after a passing check.

**Git hooks.** Git hooks can use `naru gate pre-push`. Run `naru hooks install` at the Git project root to install the pre-push hook.

- Repeating `install` keeps a current script intact.
- `naru hooks update` (v0.7.0) migrates an existing original script, and `naru hooks uninstall` (v0.7.0) removes a recognized script. Both refuse edited hooks and custom hook managers.
- Linked worktrees share the hook. Avoid concurrent edits.
- Only `install --force` replaces an unrelated regular hook without a backup.

**CI.** CI should run its own checks against its own checkout. The [GitHub team CI example](docs/team-ci.md) checks the merge candidate and reports `naru/team-ci` for same-repository Go PRs. Policy changes require a trusted review of the current head and base. Configure a required status separately to block merges.

## Bind execution context

By default, environment values, process platform, link targets and tool files outside `inputs` are not part of a check's evidence. Add a `bind` block (v0.4.0) to an individual check or surface to require fresh evidence for them. `doctor` and `inputs` still report prerequisites and file selection only. See [configuration, compatibility and limits](docs/context-binding.md).

### Public environment values and platform

```yaml
bind: {version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}], platform: [os, arch]}
```

Either `env` or `platform` may be omitted.

- Only declare finite values safe to disclose. Rejected values block execution without entering context hashes, records or diagnostics. Ordinary command output is not redacted.
- On Windows, missing `SYSTEMROOT` becomes present-empty and requires `""` in its allowlist if declared.
- Bound checks cannot use relay.
- Binding observes the launch boundary. A→B→A changes, shell overrides, undeclared dependencies, tool identity and hostile local changes remain outside the guarantee.

### Symlink targets inside the project

Add `symlinks: in-root-files` inside `bind` (with `version: 1`), alone or alongside public context. A selected link then depends on the bytes and executable-bit metadata of one eligible regular target inside the project, even outside `inputs`.

- Chains, directory links, excluded/ignored/private targets, nested repositories and path aliases are rejected.
- This mode also restricts ordinary selected paths and reads to 256 links, 256 MiB per file and 512 MiB per observation.
- It adds directory inspection and content reads. It is not an atomic snapshot or filesystem sandbox.

See the [detailed path rules and limits](docs/context-binding.md#symlink-file-dependencies).

### Project tool files

```yaml
bind: {version: 1, tools: [{path: tools/checker}]}
```

Declare 1–32 eligible regular files relative to the project root, including files outside `inputs`. Their bytes and executable metadata must remain fresh even if the command does not use them.

- This does not resolve `PATH`, run a version probe or prove tool usage.
- Excluded files, tool symlinks and path aliases are rejected. Eligible hard links are allowed.
- Selected files, bound link targets and tools share the 512 MiB observation budget, including repeated reads.
- Add `symlinks: in-root-files` separately to observe selected link targets. Tools alone retains selected link-text semantics.
- Omitting both file-binding options preserves earlier hashing.

See the [tool artifact rules](docs/context-binding.md#explicit-tool-artifact-files).

## Project checks and recovery

- **Packs.** Use the repository-local packs for Android, Spring Boot or Web as examples. Each pack requires its own build tools and has documented input and export limits. [Packs](docs/packs.md)
- **Baselines and relay.** Inspect candidate surface diffs before approving a baseline. Human-relayed checks retain their distinct evidence source and validity conditions. [Baselines](docs/baselines.md) · [Relay](docs/relay.md)
- **Local state.** Keep local check logs and receipts out of version control.
- **Interrupted checks.** If a check is interrupted or reports `owner_lost`, inspect it before clearing state. The v0.4.0 Windows runner distinguishes confirmed cleanup from uncertain ownership. `process_incomplete` remains nonpassing even after confirmed cleanup permits a retry. [Execution records and recovery](docs/execution-records.md)
- **Unix cleanup diagnostics.** These distinguish a process group still present after 100 ms, a denied probe, and an output drain timeout. Unconfirmed cleanup still requires manual recovery.

## Downloads and support

### Verify a download

Download the archive for your operating system and architecture from the release page. For an attested release:

1. Establish the expected inputs independently of the download, following the trust policy.
2. From a separately reviewed local checkout, run `scripts/verify-release.py` to verify `SHA256SUMS` and each archive against the approved version, full source commit, workflow identity and immutable repository ID `1443888618`.
3. Compare the archive's SHA-256 digest with the verified manifest before extracting it.

[Releases](https://github.com/Chaebin-Park/naru/releases) · [Release trust policy](docs/release-trust.md)

Starting with v0.5.0, each verified archive includes `GO-COMPONENTS.json`. Compare its `binary.sha256` with the extracted executable to check that the Go module list belongs to that file. See [inventory scope](docs/release-trust.md#go-component-inventory).

For disconnected systems, use the [offline kit guide](docs/offline-release.md). The source scripts require GitHub CLI 2.96.0 and an independently authenticated root fingerprint.

Upgrade notes: [v0.9.0](docs/release-notes-v0.9.0.md) · [v0.8.0](docs/release-notes-v0.8.0.md) · [v0.7.0](docs/release-notes-v0.7.0.md) · [v0.6.0](docs/release-notes-v0.6.0.md)

### Support matrix

The table records v0.3.0 coverage reviewed on 2026-12-01. All check commands require POSIX `sh` and the project's own tools.

| Platform | Verified scope | Remaining limits |
| --- | --- | --- |
| macOS arm64 | Native full tests, temporary installation, check/cancellation/recovery fixtures | One host and its local filesystem. [Evidence](docs/reliability-performance.md) |
| Linux amd64 / Ubuntu 24.04 | Full race suite with Go 1.23.12 and 1.27.4, including execution/recovery fixtures | Recorded CI environment. [Evidence](docs/linux-verification.md) |
| Windows amd64 / Git Bash | Paths with spaces/Korean text, check, cancellation/timeout, inspected recovery and local pre-push | Descendants can survive cancellation. Full suite and keyboard Ctrl-C remain unverified. [Evidence](docs/windows-verification.md) |
| Linux arm64 / Rocky Linux 9.8, XFS | Native status measurements | Full installation/check/cancellation/recovery lifecycle remains unverified. [Evidence](docs/linux-status-measurement.md) |
| macOS amd64 | Cross-built archive | Runtime remains unverified. |

Limits that apply across the table:

- **Filesystems.** Coverage is limited to the recorded hosts and fixtures. The Linux ARM64 experiment records XFS. Other filesystem types were not separately qualified, and network filesystems are unverified.
- **Cancellation.** Cancellation can require inspected manual recovery on all platforms. [Recovery](docs/execution-records.md#interrupted-owners-and-manual-recovery)
- **Agent hosts.** Live hook evidence covers Claude Code 2.1.318 and Codex CLI 0.166.0 on the recorded macOS setup, including stale blocking/recheck and NOT VERIFIED outcomes. Other versions and agent hosts need their own live verification. [Agent evidence](docs/verification.md)
- **Performance.** Results apply to their recorded workloads. A matched Linux warm comparison at source `c15a6d6` measured ordinary status p95 at 0.792 seconds and reader-guarded collection at 3.409 seconds (10,000 files, 100 MiB, three checks, 30 samples each). Ordinary status met the proposed two-second target on that fixture. Guarded time includes monitoring overhead. [Measurement results](docs/linux-status-measurement.md)

### Windows process ownership

NARU v0.4.0 connects both Windows amd64 checks and extractors to creation-time Job Object ownership. A shell exit alone cannot establish completion. Remaining processes, transport failures and cleanup uncertainty prevent verified success. Actual keyboard Ctrl-C remains unverified, and the v0.3.0 support table above is unchanged.

On 2026-12-07, source `834fddf` passed 102 native product cases and 80 repeated executions, plus 395 retained launcher executions, with no skips or failures.

[Verified source and limits](docs/windows-verification.md#verified-w2-snapshot--2026-12-07) · [Completion and recovery contract](docs/windows-launcher.md#product-integration-w2) · [Acceptance requirements](docs/windows-verification.md#windows-product-acceptance-w2)

### Test an upgrade and rollback

You need Python 3.10+, Git and sh on PATH. On Windows use Python and Git Bash. From a reviewed checkout, run the script with the target that matches your platform in the [native workflow](.github/workflows/release-upgrade.yml):

```sh
python3 -I -B scripts/release_upgrade.py --target darwin_arm64
```

The script downloads the published v0.4.0, v0.5.0 and v0.6.0 archives and checks all three against [reviewed SHA-256 digests](scripts/upgrade-digests.json) before execution. Use `--archives DIR` to supply all three archives locally.

What it tests, in a temporary Git project:

- Direct upgrades from both older versions to v0.6.0 and back, swapping binaries.
- Successful and failed receipts in both directions, input changes and recovery.
- Retry after a staging process exits with a partial file.
- That configuration and the existing hook stay intact.

It leaves your installation alone. It does not simulate power loss.

## Contribute

See the [contribution guide](CONTRIBUTING.md) and [changelog](CHANGELOG.md). The project is distributed under the [MIT License](LICENSE).
