# Current behavior baseline

This document preserves the NARU-006 baseline from 2026-11-04 alongside dated feature additions and historical verification records. The original NARU-004 baseline was recorded against `a2cc4c0` plus NARU-001, and its historical verification result remains unchanged at the end of this guide. For the v0.3.0 platform and agent scope reviewed on 2026-12-01, see the [English](../README.md#downloads-and-support) and [Korean](../README.ko.md#다운로드와-지원-범위) support matrices. See [execution records](execution-records.md) for current schema, storage order, limits and recovery, the [glossary](glossary.md) for terms, and [verification](verification.md) for live agent evidence.

## Team CI for GitHub (v0.9.0)

The [source example](team-ci.md) checks Go PRs targeting `main` and publishes a commit status from a separate trusted workflow. Policy changes require an authorized review tied to the current head and base. Re-run all jobs after review changes. It does not change local receipts, add a CLI command or enable repository merge restrictions.

## Offline release verification (NARU-078)

Starting with v0.6.0, the [offline release scripts](offline-release.md) prepare a 13-file transfer directory and verify six production subjects against an independently authenticated root digest, version and commit. Archive contents and online verifier arguments are unchanged.

## Go component inventories (NARU-077)

Starting with v0.5.0, platform archives contain seven files, including the [Go component inventory](release-trust.md#go-component-inventory). Consumers with a six-member allowlist must add `GO-COMPONENTS.json` for these archives. CLI configuration and receipts are unchanged.

## Explicit tool artifact binding (NARU-073)

NARU v0.4.0 accepts per-check and per-surface `bind.tools: [{path: tools/checker}]` with `version: 1`, either alone or alongside environment, platform and symlink binding. You can declare 1–32 eligible regular files relative to the project root, including files outside input globs. Their complete content and executable metadata enter before, after and current observations under `before-after-tool-files-v1`.

Tool binding checks artifact freshness. It does not search `PATH`, attest tool versions or prove that the command used the file. `requires.tools` is unchanged.

- Strict native spelling, portable paths, inventory exclusions and plain-ancestor rules apply to tools and selected entries.
- Tool symlinks and nested repositories are rejected. Eligible hard links are allowed.
- Selected inputs, bound targets and tools share one 512 MiB observation budget, including repeated roles.
- Using `bind.tools` without `bind.symlinks` keeps selected symlink target-text semantics. Combining it with explicit symlink mode binds eligible targets as well.
- File counts remain selected-only, empty selections remain unsatisfied, and omitting tools keeps earlier encodings unchanged.
- Before-run denial persists before log I/O and prevents command launch. After-run and current failures, approval reinspection, unsupported-policy handling, no-fallback rules and recovery precedence remain conservative.
- Raw pack-byte edits still invalidate evidence even when canonical tool declarations match.

See the [full tool artifact contract](context-binding.md#explicit-tool-artifact-files). This task requires its own exact-source native manifests and identified actual-predecessor evidence because older platform results do not prove it.

## Symlink file dependencies (NARU-072)

NARU v0.4.0 accepts per-check and per-surface `bind.symlinks: in-root-files`, either alone or with public execution context. Selected symlinks then bind the bytes and executable metadata of one eligible in-project regular target, including targets outside input globs. Default hashing and environment/platform-only hashing keep their existing contracts.

- Opted-in paths must follow exact entry spelling, plain-ancestor and portable-name rules.
- Excluded or private targets, symlink chains, nested repositories and unsupported file types are rejected before opening content.
- Fixed path, link and content-read bounds also apply to ordinary selected files.
- Input and exclusion globs preserve literal UTF-8 spelling instead of re-encoding individual bytes. This corrects matching for Unicode patterns in both default and bound modes, including exclusion of indirect targets. Matching remains case-sensitive with no Unicode normalization, and unchanged selections keep the existing default hash contract.

Schema 2 uses `before-after-symlink-files-v1`. Before-run denial writes durable `not-run`, after-run and current failures stay unsatisfied, starting policy and recovery precedence remain intact, and failed extractors publish no candidate. Baseline and policy consumers reobserve dependencies, and relay stays unavailable for any bound check. See the [full symlink dependency rules and limits](context-binding.md#symlink-file-dependencies). NARU-072 requires its own native acceptance and predecessor evidence because historical platform results do not establish them.

## Owned Windows product execution (NARU-069)

NARU v0.4.0 connects both checks and extractors on Windows amd64 to the creation-time-owned launcher with no uncontained fallback. Actual exit status, transport errors, natural completion and cleanup certainty stay separate.

- A five-second natural drain with remaining members records `process_incomplete`. Confirmed disposal permits retry without restoring verified success.
- Uncertain disposal keeps `owner_lost` and requires manual recovery.
- Incomplete or uncertain execution skips after-input observation.
- Both callers sample parent cancellation after observation and finalization, immediately before publication, including when observation fails. Cancellation after publication does not rewrite history.
- Failed output, log or state finalization cannot publish success or claim durable cancellation.
- Public-context capture and historical recovery rules remain in force.

See the [product contract](windows-launcher.md#product-integration-w2) and [mandatory native acceptance](windows-verification.md#windows-product-acceptance-w2). The NARU-069 task gate and exact-source native evidence govern completion because older platform results below do not certify this integration.

## Native Windows launcher (NARU-067 preparation)

NARU-067 introduced an internal Windows amd64 launcher with creation-time Job List ownership, explicit standard-handle transport, separate natural-drain and cleanup deadlines, and independent completion facts. At that snapshot it was unwired from both checks and extractors, leaving product behavior unchanged.

Its 95-leaf native acceptance suite and counted repetitions passed on exact implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` with Windows Go 1.23.12, completing 395 leaf executions across five batches with zero skips or failures. Cross-vet does not provide runtime evidence. See the [launcher contract and verified snapshot](windows-launcher.md).

## Public context binding (NARU-066)

NARU v0.4.0 adds optional per-check and per-surface `bind` (including pack entries) with strict finite public environment allowlists and process OS/architecture selectors. Unbound definitions, digests, records and diagnostics remain unchanged.

- Both launchers pass the environment captured during before-run observation. After-run and current observations capture fresh context.
- Bound local evidence uses schema 2 `before-after-public-context-v1`, and an expected-policy mismatch blocks before pass.
- Context denial persists durable `not-run` without prerequisite metadata. Failures cannot reuse old passing evidence.
- Baseline and policy approval revalidate bound freshness, and context failures prevent publishing ready surface snapshots.
- Bound relay is rejected before export, authority changes and pending/accepted decisions, and submission admission repeats that check after copy.
- Pure policy definitions and semantic surface digests remain separate from observed values.

See [public context binding](context-binding.md) for bounds, Windows rules, privacy and limits. Native context verification and predecessor-binary rejection require their own evidence because historical platform results below do not establish them.

## Native Windows lifecycle (NARU-041)

Native Windows runner context cancellation, timeout, same-check concurrent execution rejection, inspected recovery and actual installed local pre-push passed on 2026-11-09. Child and grandchild processes survived both cancellation and timeout, and `owner_lost` kept status unsatisfied and blocked restart. After the test inspected and cleaned up its own processes, preserved the current record and reran the check, status passed.

See [native observations](windows-verification.md). This supersedes the unverified lifecycle boundary in the NARU-040 entry below. Automatic descendant cleanup and keyboard Ctrl-C delivery remain unverified.

## Native Windows paths (NARU-040)

Native Windows amd64/Go 1.23.12 vet and the real-process CLI path lifecycle passed on 2026-11-09 with Git Bash. Executable and project paths containing spaces or Korean characters covered version, init, missing, pass, stale, fail and recovery, including exact input counts.

See the [environment and acceptance matrix](windows-verification.md). This advances runtime evidence for those cases only. Cancellation, descendant cleanup, concurrency and actual Windows pre-push remained unverified at this snapshot.

## Policy addition (NARU-012)

The [policy contract](policy.md) adds strict rule indexing, executable fixtures, complete findings, explicit bootstrap and reduction-only approval. Policy authority stays separate from contract baselines and ordinary check receipts. Missing coverage, stale candidates and changed definitions block approval. This task does not integrate policy commands into Stop or pre-push automatically, and the older command table below remains historical for non-policy commands.

## Relay addition (NARU-014)

[Human relay](relay.md) stores schema 3 `human-relay-v1` evidence in the current check slot while schema 2 local runs and legacy compatibility retain their meanings. Requests supersede current evidence with pending authority. Accepted artifact-backed results remain subject to current input, definition, expiry and artifact hash checks. Provenance stays `human-relayed`, and CI runs its own actual checks.

## Input preview (NARU-060)

`naru inputs [--json] <check>` uses the same file selector as content hashing. It reports the listing source, input/exclude/reserved patterns, and sorted root-relative selected, excluded and unmatched paths. Exclusions apply to candidates matching an input, while other candidates are reported as unmatched. Files omitted by Git ignore rules or directory pruning are not exhaustively inventoried. Text output lists at most 20 paths per category, and JSON output contains complete arrays.

- The command runs no configured check, skips selected-input content hashing and receipt evaluation, and writes no runtime state. Configuration loading still validates and hashes configured pack files.
- Listings can change before the next command runs. Success does not prove readable contents, dependency completeness, passing checks or an atomic snapshot. Existing symlink hashing semantics are unchanged.
- Exit codes are `0` for a nonempty listing, `1` for empty inputs, `64` for usage or configuration errors, and `70` for listing or output errors.
- Parsed `--json` requests return schema 1 with an error code and message when unsuccessful, while argument-parser errors keep stderr usage behavior.

This command is included in native Linux and targeted Windows verification.

## Local prerequisite diagnosis (NARU-061)

### Shareable summary (`naru doctor --share`)

`naru doctor --share` emits a standalone JSON summary (schema 1, scope `prerequisite-summary`) containing only `ready`, `exit_code` and aggregate counts `checks`, `issues` and `warnings`. Issues count per-check findings. Configuration errors can report zero inspected checks and zero issues, so callers must inspect the exit code. No user-provided strings are copied, and this flag does not sanitize any other output.

### Detailed diagnosis (`naru doctor [--mode M] [--json]`)

`naru doctor [--mode M] [--json]` reports schema 1 with scope `local-check-prerequisites`, mode and mode source, per-check selected input counts and issues, optional hook-file states and warnings. Mode selection follows normal precedence, and an unreadable stored mode is reported when neither an explicit flag nor `NARU_MODE` overrides it. Prerequisites reuse `environment.Inspect` to check supported OS, implicit POSIX shell and declared executables on the current process `PATH`. Each check reports its first unavailable environment prerequisite, working-directory availability and file-list selection.

- The command never executes check commands, version probes, hooks, receipt evaluation, installation or repair, and it writes no runtime state.
- Directory inspection does not probe execution permissions. Diagnosis does not establish selected-file readability or content identity, dependency completeness, tool versions, service health, policy or baseline satisfaction, or live hook loading.
- Configuration loading still performs normal pack validation and hashing.
- Optional `.claude/settings.json` and `.codex/hooks.json` files are checked only for presence and whether they hold a JSON object within 1 MiB, and their contents are never printed. Missing files are informational. Malformed, oversized, unreadable or non-regular files produce advisory warnings.
- Availability of `naru` on the current process `PATH` is also advisory because agent processes can run with a different environment.

Readiness covers declared local prerequisites only. Exit codes are `0` when ready, `1` for missing prerequisites, `64` for usage, configuration or mode errors, and `70` for inspection or output failures. Text and parsed JSON requests share these exit codes, while argument-parser errors keep existing stderr usage behavior. JSON `ready` is `false` on any prerequisite or fatal issue. Warnings neither grant nor revoke receipt satisfaction, and an empty input selection is never ready.

## Commands and exit codes

Flags must precede positional arguments. Subcommand flag parsing uses Go's `flag` package. Invalid flags return `64`, top-level `help`, `-h` and `--help` return `0`, and subcommand help currently returns `64`.

| Command | Options and behavior | Exit codes |
| --- | --- | --- |
| `init` | `--force`. Detect stack and create config. Preserve existing config unless forced. Unknown stacks get a failing placeholder. | `0` created, `64` existing or usage, `70` write error |
| `check` | `--mode`, `--verbose`, `--evidence` and optional check names. Runs sequentially. Named checks bypass mode selection and validate all names before running. | `0` all pass, `1` failed/timeout/error/not-run, duplicate, input mismatch or recovery required, `64` config/name/evidence/empty inputs, `70` internal error, `130` interrupted |
| `status` | `--mode`, `--json`. Evaluates without running checks. | `0` satisfied, `1` unsatisfied or corrupt evidence, `64` config/usage error, `70` IO/output/internal error |
| `mode` | Show selection, store `name`, or clear stored choice with `--clear`. | `0` success, `64` invalid choice/usage/config, `70` storage error |
| `gate stop` | Read hook JSON from stdin and evaluate the selected mode. | `0` allow (including unverified escape), `2` block, `64` invalid gate invocation |
| `gate pre-tool` | Guard recognized edits to `.naru/` and mode changes. Shell detection is heuristic. | `0` allow, `2` block, `64` invalid gate invocation |
| `gate pre-push` | Require default-mode receipts and no unverified state. Does not run checks. | `0` allow, `1` block, `64` invalid gate invocation |
| `hooks update`, `hooks uninstall` | Operate only on exact current or legacy pre-push scripts. Update requires an existing hook, while uninstall accepts absence. Refuse custom managers, redirected hook directories and non-regular files. Unix install and update refuse owner-disabled scripts. Keep exclusive access across linked worktrees. | `0` success, `1` refused/failed, `64` usage/config, `70` project lookup internal error |
| `hooks install` | `--force`. Keep the current script, migrate the exact legacy script and preserve other hooks by default. Refuse custom `core.hooksPath` and inherited Git directory overrides. | `0` installed, `1` refused/failed, `64` usage/config, `70` project lookup internal error |
| `version`, `--version` | Build override, module version, then `dev`. | `0` |

A check command's exit code is stored in the receipt and can differ from the CLI exit code. For example, a command exiting `3` produces a failed receipt with `exit_code: 3` and CLI exit `1`.

## Mode and source selection

For `check` (without explicit check names) and `status`, mode precedence is `--mode` > `NARU_MODE` > `.naru/state/mode` > `default_mode`. `gate stop` uses the same order without a CLI flag. `gate pre-push` always uses `default_mode` and ignores stored mode, `NARU_MODE`, `NARU_GATE` and Stop repeat limits.

Evidence label precedence is `--evidence` > `NARU_EVIDENCE` > `ci` (when `CI` is nonempty) > `local`. Allowed values are `local`, `agent-run` and `ci`. These labels do not authenticate the caller or prove that CI ran.

## Inputs and evaluation

### Default input digest

The default input digest covers selected root-relative paths, file contents, executable bits, symlink target strings (without dereferencing target contents) and a definition fingerprint. The definition fingerprint includes `run`, `workdir`, normalized effective timeout, `inputs`, `exclude`, declared requirements and selected pack content when present.

- Unbound evidence does **not** include environment values or process platform. Optional public context binding adds declared finite selections and selected process platform.
- Actual toolchain identity/versions and Git HEAD stay outside the digest. Legacy receipts may keep HEAD as diagnostic metadata, while schema 2 does not use it.
- Without file binding, files outside declared inputs do not invalidate a receipt. The NARU-072 option adds eligible indirect target dependencies, and NARU-073 adds explicitly declared tool artifacts.

### Timeout normalization (NARU-062)

Since NARU-062, equivalent timeout spellings such as `30s` and `30000ms` (or omitted and default `10m`) produce equal fingerprints when all other inputs match. Different effective durations produce different fingerprints, including fractional milliseconds. Pack content remains independently bound, so editing a selected pack manifest changes its fingerprint even if the effective timeout stays the same.

Configured timeouts must be at least 1ms for both checks and surface extractors to satisfy the execution record's positive `timeout_ms` contract. Earlier timeout-free definitions no longer match, even when the default timeout is unchanged. Existing records remain readable without supplying current evidence, so you must rerun checks and refresh relay or candidate evidence through normal workflows. Receipt schemas are unchanged and stored evidence is never rewritten.

### File listing

Git listing includes tracked and non-ignored untracked files and expands nested repositories and submodules. Plain directories and roots ignored by an enclosing repository fall back to a filesystem walk. `.naru/**` and Git metadata are always excluded.

Deleted tracked entries are omitted, while other entry-inspection errors (including inaccessible paths or cyclic symlink ancestors) abort listing instead of silently dropping inputs. Listing happens before input/exclude filtering, so errors on unmatched or excluded entries can prevent evaluation even though their contents never enter the digest. Other Git listing failures return errors instead of silently changing listing behavior. Default symlink target-text hashing remains unchanged unless the NARU-072 option is enabled.

### State evaluation

Execution state is checked under a per-check lock. Active executions report `running`, and leftover running records with no owner report `interrupted`. Empty input sets, absent evidence, invalid or unsupported records, execution-time input changes or read errors, stale current inputs, and failed or cancelled results remain unsatisfied. Only a terminal pass with matched before, after and current evidence can pass. Status JSON schema 2 separates check satisfaction from `NOT VERIFIED` presence.

## Execution and compatibility

New executions persist running state before shell launch and terminal state after input re-evaluation and checked log completion. Prior state is archived immutably, and schema 1 originals remain read-only. Strict decoders reject missing, null, duplicate or unknown fields as well as inconsistent values. A valid legacy pass remains readable and requires a new run because it cannot supply missing after-run evidence. A corrupt new record never falls back to legacy success.

Cancellation records a terminal result and cannot revive old success. Crashed owners and unaccounted-for children require manual recovery, and locks never expire by PID or TTL. Background processes holding output open past the wait bound preserve the command result while blocking verification and restart. See [execution records](execution-records.md) for platform, process-group, power-loss and A→B→A limits.

## Stop and push boundaries

### Stop gate

Stop searches `CLAUDE_PROJECT_DIR`, hook payload `cwd`, then the process working directory. Outside a naru project it allows immediately. Bad config, failed evaluation or unsatisfied checks block initially. A repeated identical block within the same active Stop chain gives up after the configured repeat allowance (default `3`), reports `NOT VERIFIED` and saves unverified state. Setting the allowance to `0` disables the repeat escape. Progress or a new chain resets counting. `NARU_GATE=off` allows with a warning before evaluation without establishing success.

Gate-state persistence or removal failures block Stop. A satisfied Stop clears breaker and unverified state and warns when the selected mode is narrower than `default_mode`.

### Pre-push gate

Pre-push requires `default_mode` satisfaction and blocks whenever unverified state exists or cannot be inspected, including malformed files or broken symlinks. Pre-push never clears that state. It examines the working tree rather than every ref or commit being pushed, so it cannot replace clean-checkout CI.

## Remaining limits

NARU-005 addresses strict record validation, same-check locking, cancellation history, before/after hashing and JSON unverified visibility. It does not provide automatic orphan recovery, authenticated provenance, a filesystem snapshot, minimum-Go runtime evidence, Windows/Linux runtime evidence or power-loss durability. Mode-read fallback semantics, relay, baseline and later MVP features are tracked as separate work.

## Regression evidence map

Test names below are executable evidence and do not claim exhaustive edge-case coverage.

| Contract | Tests |
| --- | --- |
| Missing, fail, pass, stale, subdirectory, Git/plain directory, status JSON | `TestStopGateFlow` |
| Mode choice, narrowed-mode warning, removed mode | `TestModeSelectsRequiredChecks`, `TestEmptyModeRejectedAndNarrowedModeReported`, `TestGateExplainsRemovedStoredMode` |
| Complete mode precedence (new) | `TestModePrecedenceAtCLI` |
| Evidence precedence and invalid source rejection (new) | `TestEvidencePrecedenceAtCLI` |
| Corrupt JSON blocks status/Stop/pre-push, explicit preserved-state recovery precedes rerun | `TestCorruptReceiptBlocksEvaluation` |
| Schema 1 field preservation and non-matching evidence rejection (new) | `TestReceiptV1Fixture` |
| Definition and input changes | `TestCheckDefinitionChangeIsStale`, `TestComputeTracksContentAndSalt`, `TestComputeTracksSymlinkTargets`, `TestExecutableBitIsAnInput` |
| Empty inputs, nested repositories, ignored roots | `TestEmptyInputsNeverPass`, `TestNestedRepositoriesAreHashed`, `TestRootIgnoredByEnclosingRepository` |
| Invalid config/usage and init behavior | `TestUsageErrors`, `TestGateOutsideProjectAllowsAndBrokenConfigBlocks`, config parse tests, init CLI tests |
| Timeout, cancellation, command exit mapping | `TestCheckTimeoutKillsProcess`, `TestTimeoutKillsProcessGroup`, `TestCancelKillsCheckAndRecordsCancellation`, `TestExitCodeMapping` |
| Stop escapes and progress reset | `TestGateProjectDirAndEscapeHatch`, `TestGateGivesUpAfterIdenticalBlocks`, `TestGateRepeatCounterResetsOnProgress`, `TestGateNeverGivesUpWhenConfigured` |
| State warning and edit guard | `TestGiveUpIsVisibleToHumanAndInStatus`, `TestPreToolGuardsNaruDirectory` |
| Pre-push states/overrides, hook subprocess and installation | `TestPrePushStates`, `TestPrePushIgnoresStopOverrides`, `TestPrePushBrokenUnverifiedSymlink`, `TestHooksInstallAndExecute`, hooks package tests |

New execution tests cover every required field, strict decoding, history collisions, state write/sync/close/directory-sync/rename failures, legacy preservation, duplicate OS processes, root aliases, parent kill with a surviving shell, cancellation and history, and input changes or read errors. `TestCLIExecutionLifecycle` verifies a fresh CLI's active, cancelled and recovered status, exit `130`, duplicate exit `1`, and Stop/pre-push consistency. At that historical boundary, `TestPrePushLocalRemote` had not run. It subsequently passed after explicit approval on 2026-11-06, as recorded in [MVP acceptance](mvp-acceptance.md#approved-actual-local-push-execution). Cross-platform vet does not provide runtime evidence, and no physical power-loss or independent review result is claimed.

## NARU-004 verification result

On 2026-11-04, Go 1.27.3 on macOS arm64 passed the four added test functions (including nine precedence subcases), `gofmt -l .` (empty), `go vet ./...`, `go test -race -count=1 ./...`, Windows/Linux cross-platform vet and `go build`. The built binary passed `naru check` across fmt, vet and test. The push integration opt-in was unset. Cross-platform vet is static analysis and does not verify runtime behavior. No new coverage percentage was measured.

## NARU-006 environment requirements

Optional `requires.tools` (PATH executable names) and `requires.os` (`darwin`, `linux`, `windows`) are checked before input hashing or command execution, and every check implicitly requires `sh`. Unavailable checks persist `not-run` with a reason and no command exit code. They cannot satisfy the gates, and restoring the environment requires an explicit rerun. Existing Stop overrides remain `NOT VERIFIED`. Declared requirements enter the definition fingerprint, while omitted requirements add no requirements field. NARU-062 subsequently changed all definitions to include the effective timeout. Tool versions, service health, installation and remote execution are outside this task. See [execution records](execution-records.md#unavailable-prerequisites) for storage and compatibility details.

## NARU-007 surface foundation

An internal, in-memory schema 1 surface protocol validates extractor output and produces canonical bytes and SHA-256 content digests. It preserves semantic values and separates input freshness from contract content. This added no commands or configuration fields and did not alter existing gates. The NARU-008 through NARU-010 sections below describe the implemented loading, execution and approval layers. See [surface contract](surface-contract.md).

## NARU-008 local packs

Config can select local packs and declare surfaces. Pack checks run through the existing check lifecycle, and their fingerprints include the selected pack files. Invalid manifests and collisions block loading. Init remains explicit, and surface execution is described in NARU-009 below. See [packs](packs.md).

## NARU-009 extraction and diff

Baseline extract and diff commands create guarded candidates and compare them against read-only snapshots. Failures cannot reuse earlier ready candidates, and current inputs and snapshot integrity are rechecked. No automatic baseline replacement or surface gate integration is added. See [baselines](baselines.md).

## NARU-010 approval

`baseline approve` requires terminal stdin and stderr, displays the diff, collects reviewer, reason and full digest confirmation (including an explicit empty marker), and rechecks candidate, input and baseline identity under the surface lock. Snapshot and approval metadata publish atomically in one record. Bare legacy snapshots remain readable and cannot produce `unchanged` without approval. Failed publication preserves prior bytes, and cancellation before publication writes no approval. This is a review workflow. It does not authenticate the reviewer or integrate with mode policies. See [baseline approval](baselines.md#interactive-approval).

## NARU-011 Spring Boot example

The repository includes a limited Spring MVC public sample and local pack with four surfaces. The adapter uses fresh locked Maven exports for API and routes and bounded resource reads for SQL hashes and configuration keys. It does not alter the core evaluator or automatically connect surfaces to check modes. Fixture tests run through Go, while actual Maven and CLI smoke runs are tracked as separate evidence. See [support scope](../packs/spring-boot/README.md).

## NARU-033: unresolved process groups

Checks and extractors inspect their Unix process group after the shell exits. Remaining members or inspection errors require manual recovery even when `exec.ExitError` hides `exec.ErrWaitDelay`. Check results retain cancellation, timeout or failure while input evidence becomes unreadable with `owner_lost`, and extractor candidates become `recovery/owner_lost`. Caller cancellation keeps exit `130`. Inspection is bounded and read-only so it never repeatedly signals a potentially reused group ID. It is neither a process sandbox nor automatic orphan cleanup.

## NARU-018.1: report evaluation time

Each status evaluation captures one UTC instant and applies it to every relay check in that report. Internal callers can supply the instant with `status.EvaluateAt` to compare reports at acceptance and expiry boundaries. Files and stored evidence are still read from the current workspace. This provides consistent evaluation timestamps without historical replay or an atomic filesystem snapshot. NARU-018 subsequently added surface and policy aggregation plus Markdown reporting, described below.

## NARU-018: common report integration

Opt-in `mode_surfaces` and `mode_policy` join checks and relay evidence in the shared status decision. Extended reports use schema 3, while check-only reports stay on schema 2. CLI text, JSON and Markdown outputs and both gate adapters consume the same requirements while keeping explicit Stop escapes and strict pre-push policy. See the [report contract and adapter matrix](common-report.md). Earlier numbered sections describe the scope of their historical tasks.
