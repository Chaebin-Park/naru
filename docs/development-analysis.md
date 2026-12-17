# Development analysis

This local Go analysis setup supports development inside the naru repository. It does not add a released CLI command, implement planned baseline or relay features, or publish GitHub issues.

## Setup and use

Put a compatible Go toolchain on your shell `PATH`. Although naru stays Go 1.23-compatible by policy, these **development tools** require newer toolchains. The verified setup uses Go 1.27.5 on macOS arm64, `golangci-lint` 2.15.0 (built with Go 1.27.0) and `govulncheck` 1.9.0 (module minimum Go 1.26). Application minimum-Go compatibility is verified separately.

```sh
sh scripts/setup-devtools.sh      # explicit local download/build, no system installation
sh scripts/devcheck.sh            # one scan; findings exit 1, incomplete scan exits 70
sh scripts/devcheck.sh -watch     # foreground: scan on change, poll every 2 seconds
```

`setup-devtools.sh` downloads the pinned `golangci-lint` archive, checks its published SHA-256 checksum and builds pinned `govulncheck` into `.naru/state/devtools/bin` without altering `go.mod` or your shell profile (standard Go module and build caches may still be populated). Setup supports macOS and Linux, while Windows setup and runtime are unverified. Normal scans perform no automatic downloads aside from the vulnerability database and standard Go module lookups.

`devcheck.sh` builds a temporary Go executable and preserves its exit code. Watch mode runs scans sequentially in the foreground, re-scanning on source changes and refreshing hourly to pick up vulnerability database updates. It is neither a daemon nor an editor hook. Stop it with Ctrl-C, and do not expect it to survive after an agent session ends. Overlapping runs can collide on `golangci-lint`'s lock, which reports an incomplete scan (`70`) instead of a clean result.

## Checks and feedback

`.golangci.yml` enables `govet`, `staticcheck`, `errcheck`, `ineffassign`, `unused` and `gosec` across both production and test code, with preset exclusions and per-rule issue caps disabled. `govulncheck` also includes test code and performs symbol-level analysis. Run `devcheck.sh` after every coherent code-edit batch, inspect its report and surface new issues with source locations per [AGENTS.md](../AGENTS.md).

The repository's `code` mode includes `analysis`, which runs the same scanner over Go files, module files, `.golangci.yml` and the wrapper script. Any finding fails the check. Never disable rules or exclude files just to clear the gate.

Each scan writes to a unique ignored directory under `.naru/state/`.

```text
.naru/state/devcheck-<unique>/
  report.json           # timestamps, input hash, completeness, tool versions, issues/errors
  issues.md             # readable issue list
  golangci-lint.json    # raw tool output
  golangci-lint.stderr
  govulncheck.json      # includes scanner/database metadata
  govulncheck.stderr
```

Terminal output lists the report path plus each finding's ID, priority, rule, location and message. Finding IDs derive from tool, rule, location and message, so recurring issues keep their ID unless line numbers shift. Reports are point-in-time snapshots rather than a full issue tracker. Absence from an incomplete scan never resolves an issue, and closing or triaging false positives requires a clean rescan and explicit decision record. Reports are never auto-deleted or uploaded.

| Priority | Meaning |
| --- | --- |
| `review` | Code-quality finding requiring inspection |
| `security-review` | `gosec` pattern warning (**not a confirmed vulnerability or CVSS severity**) |
| `dependency-review` | Module-level or package-level vulnerability without proven symbol reachability in that finding |
| `reachable-vulnerability` | `govulncheck` reports a vulnerable symbol reachable in the analyzed configuration |

All findings currently return exit `1`, including `dependency-review`. This conservative default acts as a development gate without claiming every warning is exploitable. Inspect the raw report and code before editing behavior. Narrow suppressions require rule-specific justification and a recorded decision rather than silently accepting a new baseline.

## Incomplete scans and limits

Missing tools, mismatched pinned versions, non-finding tool errors, malformed output, persistence failures or source edits mid-scan all make a scan incomplete (`70`). Vulnerability JSON is always parsed even on a zero exit code because exit status alone cannot confirm a clean scan, and an unreachable vulnerability database fails the scan. If files change during a scan, run another scan (watch mode detects the new hash on its next poll).

Watch mode hashes Go files, `go.mod`, `go.sum`, `.golangci.yml` and `scripts/devcheck.sh`, skipping hidden directories, `vendor` and `diagrams`. Because this is change detection rather than a filesystem snapshot or sandbox, A→B→A edits between polls can be missed. Build tags, environment changes, tool replacements and files outside that set require an explicit manual scan. Vulnerability findings reflect the active toolchain, platform, build configuration and vulnerability database at scan time.

A naru receipt records only its last completed scan, and `naru status` never refreshes vulnerability data. Always run a fresh scan before reporting completion or committing rather than relying on a cached pass. Local analysis supplements, without replacing, tests, code review, Linux/Windows runtime verification and clean-checkout CI.

Tool references are [golangci-lint installation](https://golangci-lint.run/docs/welcome/install/local/), [CLI output options](https://golangci-lint.run/docs/configuration/cli/) and [Go vulnerability management](https://go.dev/doc/security/vuln/).

## NARU-028 triage decisions

The initial 129 findings comprised 73 unchecked-error reports and 56 security-review reports. Each finding was reviewed per operation instead of accepted as a blanket baseline, with no linter or required check disabled.

| Category | Triage decision |
| --- | --- |
| Persistence errors | Stop now blocks on failed `NOT VERIFIED` writes or removals. Receipt replacement cleans up temporary files and joins cleanup errors. Logs verify header/footer writes, command-copy errors, sync and close before publishing a receipt. Regression tests first reproduced unsafe allowance, leaked temporary files and four log failure paths. |
| Output errors | CLI writers propagate errors to the exit-code boundary so successful commands never exit `0` after failed output. Gate allowance notices propagate errors, while already-blocking diagnostic paths retain their blocking exit code. Explicitly ignored formatting returns are limited to hash writers and string builders that cannot fail. |
| Permissions | Newly created private state, log and receipt directories and files use `0700` and `0600`. Test fixtures use private modes unless testing executable bits. Existing file modes are not migrated, and public scaffold configs plus executable Git hooks keep shareable modes. |
| `G204` | Annotated commands use fixed executable and argument sources except for intentionally trusted project check commands run via `sh -c`. NARU is not a sandbox for untrusted project commands, and test subprocesses use controlled fixture paths and arguments. |
| `G304` and `G703` | Annotated file operations target selected project files, validated receipt names, generated log paths, Git-reported hook paths or test-owned fixtures. These APIs do not promise confinement against a hostile local process, while hook installation still guards existing and special files. |
| `G122` | Development-source hashing performs change detection without a filesystem snapshot. Concurrent symlink swaps stay outside this boundary because adopting a newer root-scoped API would break the Go 1.23 minimum. That residual limit is documented explicitly. |

Security decisions live as rule-specific `#nosec` annotations on individual operations without excluding files or suppressing future findings, and should be re-reviewed whenever trust boundaries change. The initial count is a historical snapshot, and a fresh complete scan determines current findings. NARU-005 subsequently added strict execution records, locking, cancellation history and before/after verification, with remaining recovery and platform limits in [execution records](execution-records.md).

NARU-005 additions were rescanned as added. `G702` and `G703` findings on the subprocess test helper and selected repository root were reviewed per call site, and `G304` findings on new test log and history paths stayed scoped to test-owned fixtures with no global exclusions.

## NARU-063 Windows analysis review

A Windows amd64 scan surfaced five pre-existing findings absent from the host scan. Four `G703` findings cover fixed PID, barrier, receipt-preservation and marker paths under test-owned temporary directories (`DEV-6a2b90850fc5`, `DEV-6d3dea9f4788`, `DEV-b1cd1a548833`, `DEV-e6440b9fac85`). One `G103` finding (`DEV-d4f98ebc4b33`) covers `LockFileEx`, where the synchronous call uses the standard `syscall.Overlapped` layout kept alive via `runtime.KeepAlive`. Each site received a rule-specific justification with runtime behavior and scanner rules unchanged. None of these reviews claims hostile-filesystem confinement or general unsafe-pointer correctness.

Test-only Job List bindings document each native buffer's ABI and lifetime, and native fixtures assert amd64 struct sizes and offsets because cross-compilation never proves Windows runtime behavior. Separate Windows-targeted scans and native CI supplement the host scan. The process-list observer's `uintptr`-to-`DWORD` conversion (`DEV-5e7e44081ac4`, `G115`) is guarded by an explicit `1 < pid <= 2^32-1` range check documented at the call site, and observation handles hold no termination rights.

## NARU-069 completion and fixture review

The host scan reported 10 `gosec` findings and the Windows amd64 scan reported 29 including those same 10. Independent source review confirmed the existing trust boundaries. Configured shell commands are trusted project instructions, log names join validated check names with generated run IDs beneath the canonical project root, and native test paths and arguments belong to temporary fixtures. Every flagged call carries a rule-specific rationale (`G204`/`G702` for commands, `G304`/`G703` for paths). A follow-up Windows scan flagged parent-directory creation in the shared test writer (`G703`), reviewed under the same test-owned-path boundary. No rule, file or required check is globally excluded.

The generated-console fixture's `G103` annotation covers a bounded `DWORD` array passed synchronously to `GetConsoleProcessList` and retained via `runtime.KeepAlive`, with explicit numeric bounds protecting PID and wait-duration conversions. These reviews do not establish hostile local-filesystem confinement, general unsafe-pointer correctness or native runtime pass. Both a fresh host scan and an explicit Windows-target scan stay required, and native execution is recorded separately in the Windows acceptance workflow.
