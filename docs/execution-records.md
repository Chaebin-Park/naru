# Execution records and recovery

NARU-006 writes schema 2 records for new check executions while keeping configuration at version 1. Existing schema 1 receipts stay untouched in place and are never upgraded by inventing after-run evidence. Downgrading to an older binary is unsupported because an older version can reuse a legacy pass while ignoring newer cancellation or interruption state.

## Files and execution order

| Path | Meaning |
| --- | --- |
| `.naru/state/checks/<check>.json` | Single authoritative current execution, either running or terminal |
| `.naru/state/history/<check>/<run_id>.json` | Immutable copy of a prior current record |
| `.naru/state/locks/<check>.lock` | Permanent OS lock file (never unlink to unlock a check) |
| `.naru/logs/<check>-<run_id>.log` | Exclusive log file for one random 128-bit execution ID |
| `.naru/receipts/<check>.json` | Read-only legacy schema 1 evidence |

Each execution follows a strict sequence.

1. Validate the request, acquire the nonblocking per-check lock and reload configuration.
2. Hash inputs, create the unique log file, archive prior state and publish `running` **before** launching the shell. A duplicate request returns `1` without touching the active owner or its history.
3. Run the command and verify cleanup. If completion is neither incomplete nor uncertain, reload configuration and rehash inputs.
4. Sync and close the log, sample parent cancellation, and publish the terminal record.

Cancellation before launch leaves existing evidence intact. Cancellation after launch records `cancelled` only when finalization and publication succeed, whereas failed publication retains `running` authority.

State files are written through temporary files with checked writes, file sync, close, Unix directory-preparation sync and an atomic rename. All fallible preparation completes before publication so a preparation error never publishes terminal success. The final renamed directory entry is **not** claimed durable across physical power loss. Tests cover process termination and injected write, sync, close, directory-sync and rename failures without covering power failure or network filesystems. Non-Unix directory sync and Windows runtime replacement behavior remain unverified.

## Validity and compatibility

Schema 2 requires explicit nullable fields and rejects missing keys, unexpected nulls, unknown keys, duplicate JSON keys, trailing data, mismatched check or run identities, unsupported contracts and inconsistent result/input combinations. Command result, provenance label, execution phase and input validity are tracked separately, and provenance never authenticates who ran the command.

A check satisfies status only when its record is terminal, its command result is `pass`, its input validity is `matched`, and the current digest and file count still match. The default digest covers selected paths, file contents, executable bits, symlink target strings and the canonical check definition (`run`, `workdir`, `timeout`, `inputs`, `exclude`, sorted nonempty `requires` and selected pack content when present). Since NARU-062, `timeout` uses the normalized effective duration including the default, so older timeout-free evidence requires a fresh run. Unbound evidence excludes environment values and process platform. Optional [public context binding](context-binding.md) adds finite declared selections and selected process platform, `symlinks: in-root-files` adds eligible target bytes and executable metadata, and `tools` adds declared eligible project artifact files. Actual executable usage and tool versions remain outside the digest.

Before and after comparisons detect changes observed at those two boundaries, including reloaded command or input definitions. They do not create a filesystem snapshot, so A→B→A mutations and changes mid-read can escape detection. Checks that edit their own inputs need a clean rerun. A zero-exit command can still end as `input-changed` or `input-error`, which never counts as passing.

Structurally valid schema 1 receipts stay readable with their original result and provenance. A matching legacy pass reports `incompatible` (`policy_mismatch`) because it lacks after-run evidence, a mismatched hash reports `stale`, and corrupt legacy evidence reports `invalid`. Whenever a schema 2 state file exists, even corrupt or unsupported state blocks fallback to schema 1. Symlinks and special files in evidence paths are rejected, though this cannot stop a hostile same-user process from racing paths concurrently.

### Observation maintenance and regression coverage

`internal/observation.Check` and `internal/observation.Surface` share dispatch to the configured fileset encoder and return the digest, selected count and Git/walk source. `tools` takes precedence over symlink-only mode, while omitting file bindings keeps `fileset.Compute`. Both file-binding modes share the strict preflight and read budgets without altering semantic surface identity.

Check observations explicitly choose `Local` or `Relay` purpose, and neither observer probes prerequisites. Definitions stay pure config fingerprints, leaving callers responsible for prerequisite ordering, config reloads, failure mapping and publication. Bound `Local` observations add the versioned public context salt, while bound `Relay` observations reject before capture. Passing a concrete context reuses that snapshot for before observation and command launch, passing `nil` captures fresh context for bound definitions, and unbound observations never capture context.

`observation.TestUnboundCompatibility` locks literal fingerprints and digests recorded against the original config and fileset calls before migration. It covers Git and walk listing, exclusions and reserved paths, content and definition edits, normalized timeouts, pack assets, executable bits and symlink target strings across both `Local` and `Relay`. Executable-bit cases skip on Windows, and symlink cases skip there only when symlink creation is unavailable. The executable fixture intentionally uses mode `0700` (G302) solely to exercise the mode byte in the digest.

Each row below lists subtests of `TestObservationFailures`. Each fixture creates a real Git repository and corrupts its index, asserting `git ls-files failed` to confirm a **listing** error reaches the observation branch (this covers listing failures rather than selected-content read failures).

| Production site (11 total) | Failure regression | Preserved outcome |
| --- | --- | --- |
| `runner/execution.go` before | runner `check_before` | No launch, prior receipt bytes unchanged |
| `runner/execution.go` after | runner `check_after` | Command result retained, terminal inputs unreadable with no after digest |
| `runner/surface.go` before | runner `surface_before` | No launch, failed candidate, approved bytes unchanged |
| `runner/surface.go` after | runner `surface_after` | Successful extractor cannot publish ready candidate, approved bytes unchanged |
| `status/execution.go` current | status `local_current` | Prior pass cannot hide current error, receipt bytes unchanged |
| `status/surfaces.go` blocked fallback | status `surface_fallback` | Missing candidate stays blocked, progress observation returns error |
| `status/policy.go` blocked fallback | status `policy_fallback` | Missing candidate stays blocked, progress observation returns error |
| `status/relay.go` current | status `relay_current_without_local_tools` | Current error blocks pass without local execution prerequisites |
| `baseline/diff.go` inspection and revalidation | baseline `inspect`, `approve`, `initial_approval` | No new approval, candidate and existing approved bytes unchanged |
| `policy/check.go` source validation | policy `evaluate_source`, `approve_source` | Earlier successful source cannot be consumed, definition/candidate/approved bytes unchanged |
| `relay/relay.go` request and freshness | relay `request`, `submit_before_copy`, `submit_after_copy` | No new packet or acceptance, current and pending authority bytes unchanged (including after artifact copy) |

`runner.TestUnreadableAfterInputs` covers genuine content-read failures on non-root Unix, so skipping it elsewhere does not provide portable read-failure evidence. Existing execution, surface, baseline, policy and relay lifecycle tests keep their failure, recovery and definition-change checks. `TestCommonReportIntegration` keeps shared status, Stop and pre-push coverage, while `TestDoctorReadOnly`, `TestDoctorBoundaries`, `TestInputsPreview` and `TestInputsPreviewBoundaries` keep selection-only inspection coverage. The bounded native Windows workflow runs the new top-level tests alongside existing checks because cross-compilation never replaces native runtime tests.

## Status and exit codes

`status --json` uses schema 2 (or schema 3 when `mode_surfaces` or `mode_policy` is configured). Schema 2 keeps `mode`, `satisfied` and `checks` and includes `unverified: {present, reason}`. Each check row contains `check`, `state`, `reason`, `message`, `run_id`, `current_hash`, `provenance` and optional `record` (schema 2) or `receipt` (legacy), using `null` for missing run IDs or provenance. `satisfied` reflects the selected checks and does not clear `NOT VERIFIED`.

| State | Meaning |
| --- | --- |
| `pass`, `fail`, `stale`, `missing`, `empty` | Passed, failed, changed since the run, never run or zero input files |
| `running` | Another execution holds the check lock |
| `interrupted` | A `running` record remains after its owner exited or crashed |
| `cancelled` | A started execution recorded caller cancellation |
| `invalid`, `incompatible` | Evidence is corrupt, inconsistent or outside the current contract |
| `input-changed`, `input-error` | Execution inputs changed or could not be verified |

| Command | Exit codes |
| --- | --- |
| `naru status` | `0` satisfied, `1` structured unsatisfied state (including corrupt evidence), `64` configuration or usage error, `70` IO or internal error |
| `naru check` | `0` all pass, `1` failed command, duplicate, input mismatch or recovery-required state, `64` request, configuration or empty-input error, `70` storage or internal error, `130` caller cancellation |

Stop and pre-push reuse the same evaluator while enforcing their own mode and `NOT VERIFIED` rules. If caller cancellation happens alongside a failed log or terminal-state finalization, `check` returns the publication error (`70`) with interruption as a joined cause so exit `130` never claims a cancellation record exists when publication failed. Parent cancellation detected after successful or failed after-input observation still overrides the command result, while cancellation after terminal publication never rewrites the published record.

### Incomplete Windows process completion

In v0.4.0, both Windows amd64 callers use the [owned native launcher](windows-launcher.md#product-integration-w2). Job members still present after the five-second natural-drain boundary record `process_incomplete`. The known shell exit is kept, yet even `pass`/0 cannot satisfy `status`, Stop or pre-push. Schema 2 permits `process_incomplete` under `before-after-v1`, `before-after-public-context-v1`, `before-after-symlink-files-v1` and `before-after-tool-files-v1` only with unreadable inputs and null after-run evidence. After-input observation is skipped, and `status` reports `input-error`/`process_incomplete`.

Confirmed job disposal allows retrying once the terminal record is durable without moving that record. Uncertain disposal records `owner_lost` instead and blocks restart. Empty-job transport expiry alone counts as an execution error rather than ownership uncertainty. The immediate pre-W2 binary rejects `process_incomplete` as `invalid`/`invalid_receipt` with no legacy fallback, which is distinct from unsupported policy. Never run an older binary to bypass newer state.

## Interrupted owners and manual recovery

A free lock never proves that a crashed owner's child processes exited, so a leftover `running` record reports `interrupted` and **blocks automatic restart**. A terminal `owner_lost` reason also blocks restart, covering unresolved Unix process groups or output waits as well as Windows runs whose owned-job cleanup could not be confirmed. Historical Windows cancellation and timeout records retain that recovery requirement. Because a nonzero or signalled exit can hide `exec.ErrWaitDelay`, exit error alone never establishes cleanup. Unix inspection polls with signal `0` over a bounded settling interval and never sends extra terminating signals afterward because the OS could reuse the numeric group ID. Any uncertainty, including a surviving zombie or permission error, blocks restart while keeping the command's original result visible and unverified.

Follow these steps to recover from `interrupted`, `owner_lost` or corrupt state.

1. Inspect running processes manually and terminate any surviving processes that belong to the check. Never kill an arbitrary PID from stale metadata.
2. Move the affected `.naru/state/checks/<check>.json` outside `.naru/state/checks/` so the original record stays preserved for diagnosis. Use the same inspect-and-move step for corrupt state.
3. Leave `.naru/state/locks/<check>.lock` intact. Never delete permanent lock files.
4. Rerun `naru check`.

NARU provides no automated recovery subcommand, and historical records and schema 1 files remain untouched.

### Platform and locking boundaries

On macOS and Linux, cancellation sends `SIGKILL` to the shell's process group. A child spawned concurrently can still escape that signal, and the post-wait group check blocks restart whenever absence cannot be confirmed. Processes that leave the process group fall outside that guarantee (especially if they also close inherited output), whereas remaining members of the original group are caught even after closing output. Run finite, trusted foreground checks because NARU is not a process sandbox.

Windows still requires POSIX `sh`. The [historical Windows fixture](windows-verification.md) observed surviving child and grandchild processes before W2 and defines the published v0.3.0 support boundary, while owned-launcher behavior and its separate acceptance are documented above. Keyboard Ctrl-C delivery through Windows consoles remains unverified. Separate working-copy roots and different checks use independent locks, while symlink aliases of the same root share one lock. Network or distributed filesystems, external state deletion and mixing old and new binaries are unsupported.

Reference documentation covers [flock handle lifetime](https://man7.org/linux/man-pages/man2/flock.2.html), [LockFileEx](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-lockfileex) and [Go process execution](https://pkg.go.dev/os/exec#Cmd).

## Unavailable prerequisites

After locking and reloading config, the runner checks `requires.os`, implicit `sh` and `requires.tools` without executing probes. If a prerequisite is missing, NARU archives prior state and writes terminal `not-run` before opening a log. A subsequent log failure exits `70` without restoring an earlier pass, and input hashing and command execution are skipped.

Schema 2 includes optional `execution.unavailable: {reason, subject}` with reason `missing_tool` or `unsupported_platform`. A prerequisite `not-run` record has null exit code, zero duration, equal start and finish timestamps, input validity `unobserved`, an empty before digest and null after digest and reason. Other result types cannot carry `unavailable`. Older schema 2 records remain readable, while older binaries may reject these values and are unsupported for downgrade.

`status` reports `not-run` for saved unavailable records or when current prerequisites are missing and no `running` or `invalid` record takes precedence. Restoring the missing tool does not clear a saved `not-run` record, so you must rerun the check. A fresh project without evidence reports `missing` only when prerequisites are present. `check` returns `1` for unavailable prerequisites and `64` for malformed declarations, while `status`, Stop and pre-push keep their normal exit mappings.

Checking executable presence does not verify tool versions, service health, credentials or network connectivity, and NARU performs no automatic installation or remote execution. Environments can also change after inspection. Tests covering this contract are `TestUnavailableEnvironmentLifecycle`, `TestUnsupportedPlatformDoesNotRun`, `TestNotRunRecordValidation`, `TestUnavailableLogFailureCannotRestorePriorPass` and `TestUnavailableRequirementsCLI`.

## Public context policy

An env-only or platform-only `bind` selects `before-after-public-context-v1` inside schema 2, while unbound runs stay on `before-after-v1` with identical prior serialization. Expected policy is checked before a record can pass, even when digests match, and unknown policies stay unsupported with no legacy fallback.

The runner keeps its starting policy and pure definition throughout execution even if configuration changes mid-run. If a binding is added, removed or modified and after-observation succeeds, the run records `changed`/`definition_changed`. Rejected after-run context records `unreadable` with a bounded context reason, while an old-policy run that gains a rejected binding records `definition_unreadable`. The command result stays separate.

Before-run context denial writes terminal `not-run` with zero duration, null exit code, zero before digest, null after digest, `unobserved` validity and reason `context_env_absent`, `context_env_value` or `context_env_ambiguous`. It omits `execution.unavailable`, keeping prerequisite denials distinct. Denial persists before log I/O so log failures cannot restore prior passing evidence, and failed state publication blocks command launch. Current-context rejection reports unsatisfied `input-error` with a bounded reason.

See [public context binding](context-binding.md) for strict YAML limits, Windows `SYSTEMROOT` and lookup rules, privacy boundaries, native validation and boundary-observation limits. Coverage lives in `TestContextBindingLaunchSnapshot`, `TestContextBindingExecutionTransitions`, `TestContextBindingDenialPublication`, `TestContextBindingRecordValidation` and `TestContextBindingPolicyCompatibility`.

## Symlink file policy

Checks using `bind.symlinks: in-root-files` without `tools` use schema 2 policy `before-after-symlink-files-v1`, leaving default and public-context policies intact. This policy permits the existing environment reasons plus `binding_input_unreadable`, `binding_target_rejected` and `binding_limit_exceeded` while keeping record shape, null rules, recovery precedence and publication order unchanged. Before-run rejection publishes `not-run` before log I/O and failed storage prevents launch. After-run rejection records unreadable inputs with no after digest. If a declaration changes during execution, any reason unsupported by the starting policy maps to `definition_unreadable`.

Current evaluation rechecks target dependencies, and fixing a rejected target never clears a saved denial until you rerun the check. Unsupported contracts never fall back to legacy receipts, and a recognized but wrong policy cannot pass even with matching digests. Surface failures publish no ready candidate while keeping semantic surface identity separate from input freshness. See [dependency eligibility and limits](context-binding.md#symlink-file-dependencies).

## Explicit tool artifact policy

A nonempty `bind.tools` activates `before-after-tool-files-v1`, taking precedence over symlink and public-context policies. It permits the same finite environment and file-binding reasons as the symlink policy while preserving all record shape, phase, digest, cancellation, `process_incomplete` and `owner_lost` rules. The starting policy remains authoritative if declarations change during execution.

Before-run rejection writes durable `not-run` before log I/O and failed storage blocks launch. Read-only current evaluation never replaces saved authority, and restoring an artifact cannot clear a saved denial. Baseline and policy approval reobserve tool content after preview, failed extractors publish no usable snapshot, and bound relay remains rejected. Omitting `tools` keeps prior policy and encoding contracts intact, while older binaries reject new tool declarations or unsupported tool-policy state with no legacy fallback. See [artifact eligibility, budgets and compatibility](context-binding.md#explicit-tool-artifact-files).
