# Changelog

Terms: [NARU glossary](docs/glossary.md). Command names and quoted session output keep their original spelling.

All notable changes to naru are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/) (pre-1.0: minor versions may change behaviour).

## [Unreleased]

## [0.9.0] - 2026-12-17

### Added

- The [team CI controller](docs/team-ci.md) checks policy approvals against trusted reviewer IDs and the current PR revisions. It reports the reviewer or recovery steps on the PR and records affected Git entries. Configure reviewers before upgrading and re-run all jobs after review changes.

## [0.8.0] - 2026-12-17

### Added

- A [team CI example](docs/team-ci.md) for same-repository Go PRs on GitHub. It binds format and test outcomes to the reviewed workflow, PR revisions and one run attempt. The trusted controller publishes `naru/team-ci`. Configure merge restrictions separately.

### Changed

- Reorganized the English and Korean quick starts, recovery guides, pack instructions and verification records. Existing CLI behavior and archive contents are unchanged in format.

## [0.7.0] - 2026-12-17

### Added

- Update or uninstall recognized Git pre-push hooks with `naru hooks update` and `naru hooks uninstall`. Repeated installation preserves a current script and migrates the original legacy script.
- Share aggregate prerequisite counts and readiness without project text using `naru doctor --share`.

### Changed

- Hook management refuses redirected hook directories. On Unix, normal installation and update refuse disabled scripts.

## [0.6.0] - 2026-12-16

### Added

- Prepare production verification kits online and verify them offline with `scripts/offline-release.py`. Require an independently authenticated root fingerprint and verify all six subjects before exporting the checked files.

## [0.5.0] - 2026-12-16

### Added

- Include `GO-COMPONENTS.json` in each platform archive. The inventory records the executable SHA-256, target, Go compiler, selected settings and contributing modules. Packaging checks each inventory against the binary and reads back all seven members before writing checksums.

## [0.4.1] - 2026-12-16

### Changed

- Distinguish Unix process group timeouts, permission failures and output drain timeouts in cleanup diagnostics. Uncertain ownership still blocks reuse and retry.

## [0.4.0] - 2026-12-15

### Security

- Build release archives and run current-toolchain CI with Go 1.27.5, including the [JSON processing security fix](https://pkg.go.dev/vuln/GO-2026-7038). Source installations use the local Go compiler.

### Added

- Bind 1–32 explicit project tool artifact files with `bind.tools`, including eligible files outside input globs. Recheck their bytes and executable metadata before, after and during current evaluation using schema 2 policy `before-after-tool-files-v1`. Tools-only preserves selected link-text semantics; combined symlink binding shares the same read budget. This does not discover or execute tools, attest versions or prove usage. See [tool artifact rules](docs/context-binding.md#explicit-tool-artifact-files).

- Add opt-in `bind.symlinks: in-root-files` for one-hop, in-project regular-file dependencies, including targets outside input globs. Bind target content and executable metadata, enforce path/eligibility/read limits, and preserve default hashing. Local schema 2 uses `before-after-symlink-files-v1`; unsafe observations produce durable denial without command launch. See [dependency rules](docs/context-binding.md#symlink-file-dependencies).

- Add optional per-check/surface public context binding with finite environment allowlists and process OS/architecture selectors. Capture one launch environment, enforce before/after/current freshness and durable context denial, preserve unbound evidence, and reject bound relay. Bound local records use schema 2 policy `before-after-public-context-v1`; declarations and limits are documented in [public context binding](docs/context-binding.md).

- Add `naru doctor [--mode M] [--json]` for read-only local prerequisite diagnostics and advisory hook-file checks, without executing configured checks, version probes or hooks, and without automatic repair.

- Add `naru inputs [--json] <check>` to preview declared file selection, exclusions and unmatched candidates without executing checks or writing runtime state.

- Compare ordinary and guarded Linux warm status on one prepared workload with alternating sample order, separate summaries and guard timing counters.

### Fixed

- Preserve UTF-8 literals in input/exclusion globs. Unicode exclusions also prevent indirect symlink-target reads before content opens; matching remains case-sensitive without Unicode normalization.

- Reject Git-entry inspection errors instead of silently omitting unreadable inputs and allowing a check to pass on the remaining files. Genuine deletion remains part of normal input change detection; listing errors block before input/exclude filtering.

- Preserve caller cancellation through final input observation and log finalization. Failed publication retains running authority and reports the storage error without claiming durable cancellation.

- Preserve manual-recovery guidance for abandoned running and terminal `owner_lost` records when context bindings change; rerunning cannot bypass that recovery requirement.

- Require immutable repository ID `1443888618` in every cryptographically verified release certificate, using a shared fail-closed verification helper and repository-ID conditions in both signing workflows.

- Bind normalized effective timeouts, including the default, to check and surface definitions. Different timeouts invalidate input-bound evidence; equivalent duration spellings match. Reject timeouts below 1ms, which cannot produce a positive execution-record timeout. Prior evidence requires a fresh run after upgrading.

- Track executable shell and Python test helpers in this repository's dogfood test receipt so helper edits invalidate previous results.

- Wake guarded Linux measurement collection on permission-event readiness instead of adding a fixed polling delay to file accesses.

### Changed

- Activate creation-time Job Object ownership for both Windows amd64 checks and extractors. Separate command result, process completion and cleanup certainty; confirmed cleanup permits retry after a durable terminal result, while uncertain ownership still requires manual recovery. Schema 2 accepts `process_incomplete` only with unreadable inputs and no after digest. Older binaries reject this new reason; existing records gain no ownership guarantee.

- Record exact-source native acceptance of both Windows product callers: 102 mandatory cases and 80 repeated executions, alongside 395 retained launcher executions. Preserve failed-attempt history and distinguish generated console events from unverified keyboard Ctrl-C. Published v0.3.0 support remains unchanged.

- Align English and Korean platform/agent support matrices with the published v0.3.0 evidence and distinguish historical measurements from current support claims.

## [0.3.0] - 2026-11-23

### Changed

- Consolidate English and Korean user guides, remove outdated planning images, and link verification records from the contribution guide.
- Verify the minimum Go toolchain alongside the current toolchain in native Linux CI.

### Distribution

- Package five archives from one source revision and attest them and the checksum manifest with GitHub Actions and Sigstore.

### Added

- Integrate controller-only isolated-guest input-cold status collection with guarded reset/probe/launch ordering, a fixed 100 ms gap bound and per-sample provenance; retain public CLI cold-cache refusal.

- Add opt-in Linux synthetic measurement reader guarding with fanotify TGID permission decisions, pre-existing descriptor/mapping rejection and fail-closed collection; cold-cache requests remain disabled.

- Bind synthetic warm/first-run status samples to a prepared workload manifest; reject observed input, configuration, receipt and binary changes without enabling cold-cache measurements.

- Support Linux warm-cache/first-run status measurements using monotonic wall time and wait4 peak RSS, with strict status validation; cold-cache requests remain disabled.

- Add a read-only Linux file-page residency probe with fixture identity checks and isolated-guest control documentation; cold-cache measurements remain disabled.

- Label status measurements as warm-cache or first-run; reject unsupported cold-cache requests and invalid sample counts.

- Add native Windows CI for executable/project paths with spaces and Korean text, including missing/pass/stale/fail/recovery receipt checks.
- Extend Windows acceptance CI with process-handle observations across cancellation/timeout, inspected recovery and opt-in actual local push/ref checks.

## [0.2.0] - 2026-11-06

### Changed

- Isolate candidate builds from ignored source, live edits, archive attributes, Git replacement objects and ambient Go overlays/workspaces; add regression coverage for revision attribution.

- Document isolated candidate installation, migration and explicit platform limits; add source-bound cross-builds and SHA256 manifests without publishing.

- Add a clean-source public Web CI smoke runner and pinned GitHub Actions workflow; verify actual remote failure/recovery on Ubuntu with Go 1.23.12.

- Add a reproducible 10,000-file/100MiB status workload and macOS CLI latency/RSS measurement tool; document bounded Linux execution evidence and remaining runtime gaps.

- Add opt-in `mode_policy` requirements to shared status and gate decisions, with private findings reduced to counts and evidence digests.

- Add opt-in `mode_surfaces` requirements shared by status, Stop and pre-push. Extended reports use schema 3; check-only reports retain schema 2.

- Add `status --markdown` to render the common status verdict, reasons, provenance and NOT VERIFIED warning as a shareable table.

- Evaluate relay validity at one captured instant per status report.

- New executions use strict schema 2 state with immutable history, per-check OS locks, recorded cancellation, and before/after input verification. Legacy receipts are preserved read-only and require rerunning before they can satisfy the new policy.
- `status --json` is schema 2 with execution IDs, reasons, provenance, and NOT VERIFIED presence. Corrupt evidence now returns a structured invalid row and exit 1; IO errors return 70.
- Interrupted owners and unaccounted-for background children block automatic restart pending manual recovery. Windows runtime/process-tree support and physical power-loss durability remain unverified.

### Fixed
- Reject symlink ancestors before copying Android and Web sample sources into fresh build directories.

- Block check and extractor restart when a Unix process group remains after cancellation, timeout or other exit, including when an exit error hides the output wait limit. Preserve cancellation exit 130 and require manual recovery when cleanup cannot be confirmed.

- Block Stop when NOT VERIFIED state cannot be saved or cleared, and reject failed allowance notices.
- Reject log write/sync/close failures before publishing a receipt; remove temporary receipts after failed replacements.
- Report output failures on otherwise successful CLI commands and create private execution state with owner-only permissions.

### Documentation

- Record the current CLI, receipt format, verification boundaries, and known safety gaps; add regression coverage for mode/source precedence, corrupt receipts, and schema 1 field preservation.

- Define MVP support priorities: macOS and Linux validation first, with Windows limitations and untested behavior stated explicitly.

- Defer waivers beyond the MVP and retain the existing NOT VERIFIED completion policy.

- Add a shared glossary and align Korean terminology across current feature and design documents.

### Added
- Bounded Node Web pack for shared runtime routes, local workspace lock dependencies and environment key names, with offline isolated npm preparation and strict failure handling. No registry runtime dependency or core Go behavior change.
- Bounded Android public-example pack for debug merged-manifest and resolved-dependency changes, with fresh isolated builds, strict exports and explicit tool/SDK requirements. No emulator, device operation or core Go behavior change.
- Input-bound human relay requests and strict artifact-backed submissions with separate schema 3 provenance, expiring single-check authority, replay rejection and independent CI reruns. Request issuance supersedes previous evidence; no remote command or transfer is performed.
- Codex `apply_patch` protection for policy/config/evidence paths, shared hook payload acceptance tests, and inactive Claude Code/Codex connection templates with installation/removal guidance. Recorded Claude Code and Codex live missing/pass, stale/recheck and NOT VERIFIED paths, including headless workspace-trust limitations.
- Thin policy index linking existing rules, rationale and executable fixtures; complete known/new/resolved classification, terminal-only initial bootstrap and shrink-only approval, with independent policy storage and fresh candidate revalidation. No implicit Stop/pre-push integration.
- Bounded Spring Boot 3.5.16 public-example pack with profile-specific API/routes, SQL hashes, configuration-key extraction, fresh build exports and synthetic failure fixtures. Requires external Java/Maven/Python; no new Go dependencies or automatic activation.
- Terminal-only `baseline approve` with exact-preview and input revalidation, explicit empty-result confirmation, atomic snapshot/review metadata publication, and conditional legacy snapshot compatibility. Reviewer identity is self-reported; macOS/Linux terminal support does not provide authentication.
- `baseline extract` and `baseline diff` with bounded extractor execution, before/after input verification, separate candidate authority, validated snapshots and deterministic item changes. Extraction keeps baselines read-only; the separate approval command publishes them.
- Repository-local pack manifests with namespaced checks/surfaces, restrictive requirement merging, bounded symlink-free loading and pack-content fingerprints.
- Internal surface extraction schema and deterministic JSON canonicalization with strict validation and synthetic fixtures. Used by pack loading, candidate extraction, comparison and approval.
- Per-check `requires.tools` and `requires.os`, with persisted `not-run` reasons, implicit shell availability checks, and explicit rerun after environment recovery. No tool installation, version probes, or service health checks.
- Development task gate with committed task records, isolated verification, required test evidence, and fail-closed begin/resume/close transitions. This does not install agent-host interception hooks.
- Repository-local development scanning with pinned golangci-lint/govulncheck tools, foreground watch mode, structured local issue reports, and a required analysis check. This is development tooling, not a released naru subcommand.
- `naru gate pre-push`: require fresh passing receipts for `default_mode` and no NOT VERIFIED record, independently of Stop overrides.
- `naru hooks install [--force]`: opt-in Git pre-push hook installation with existing-hook protection and hook-manager integration guidance.
- `AGENTS.md`: build, verification and contribution rules for coding agents working on this repository.

## [0.1.0] - 2026-11-03

First release: the core loop that gates an AI agent's "done" on receipts.

### Added
- `naru init` detects Go, Gradle, Maven, SwiftPM, Node, Python and Rust and writes `.naru/config.yaml` (inputs `**` plus stack excludes; fails closed when no build file is found).
- `naru check` runs checks with `sh -c`, timeouts that kill the whole process group, Ctrl-C handling, and atomic receipts bound to the content of each check's inputs and its full definition.
- `naru status` reports `pass`, `fail`, `stale`, `missing` or `empty` per check (`--json` available).
- `naru mode` selects which checks a task requires; every mode must require at least one check.
- `naru gate stop` (Claude Code Stop hook) blocks completion until the current files pass, finds the project via `$CLAUDE_PROJECT_DIR`, and stops endless block loops after `gate.max_repeats` identical blocks (default 3), reporting **NOT VERIFIED** to the user and in `naru status`.
- `naru gate pre-tool` (Claude Code PreToolUse hook) blocks agent writes to `.naru/` and agent mode changes.
- `NARU_GATE=off` escape hatch for humans.

### Known limitations
- The PreToolUse shell detection is a heuristic, not a security boundary; re-run checks in CI.
- Windows needs a POSIX `sh`, and timeouts there do not kill child processes.
- No baselines, policy index, relay, git hooks or CI templates yet.

[Unreleased]: https://github.com/Chaebin-Park/naru/compare/v0.6.0...HEAD
[0.6.0]: https://github.com/Chaebin-Park/naru/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/Chaebin-Park/naru/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/Chaebin-Park/naru/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/Chaebin-Park/naru/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/Chaebin-Park/naru/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/Chaebin-Park/naru/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Chaebin-Park/naru/releases/tag/v0.1.0
