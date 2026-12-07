# Execution records and recovery

NARU-006 uses schema 2 for new executions. Configuration remains version 1. Existing schema 1 receipts are preserved in place; they are never upgraded by inventing after-input evidence. Downgrading to an older binary is unsupported because it can reuse an old success while ignoring newer cancellation or interruption state.

## Files and execution order

| Path | Meaning |
| --- | --- |
| `.naru/state/checks/<check>.json` | Single authoritative current execution, running or terminal |
| `.naru/state/history/<check>/<run_id>.json` | Immutable copy of a previous current record |
| `.naru/state/locks/<check>.lock` | Permanent OS lock file; never unlink it to unlock a check |
| `.naru/logs/<check>-<run_id>.log` | Exclusive new log for one random 128-bit execution ID |
| `.naru/receipts/<check>.json` | Read-only legacy evidence |

The runner validates the request, takes a nonblocking per-check lock, reloads configuration, hashes inputs, prepares a unique log, archives prior state, and publishes `running` **before** starting the shell. Completion establishes cleanup, then reloads configuration and hashes inputs again when completion is not incomplete or uncertain. It closes/syncs the log and samples parent cancellation immediately before publishing a terminal record. Cancellation after start writes `cancelled` only if finalization and publication succeed; failed publication retains running authority. Cancellation before start leaves existing evidence unchanged. A duplicate request returns 1 without replacing the owner or its history.

New state uses temporary files, checked writes, file sync, close, directory preparation sync on Unix, and an atomic final rename. All fallible preparation precedes publication, so a reported preparation error cannot publish terminal success. The final renamed directory entry is **not** claimed durable across physical power loss. Tests cover process termination and injected write/sync/close/directory-sync/rename failures, not power failure or network filesystems. Non-Unix directory sync and Windows runtime replacement behavior remain unverified.

## Validity and compatibility

Schema 2 requires explicit nullable fields and rejects missing keys, unexpected nulls, unknown keys, duplicate JSON keys, trailing JSON, incorrect check/run identity, unsupported contracts, and inconsistent result/input combinations. The command result, provenance label, execution phase, and input validity are separate fields. Provenance does not authenticate who ran the command.

A check passes only when its record is terminal, the command result is `pass`, input validity is `matched`, and the current hash and file count still match. The digest covers selected paths, content, executable bits, symlink target strings, and the canonical check definition: `run/workdir/timeout/inputs/exclude`, plus declared nonempty `requires` (sorted lists) and selected pack content when present. Since NARU-062, the timeout is the normalized effective duration, including the default; earlier timeout-free evidence requires a fresh run. Unbound evidence does not include environment values or process platform. Optional [public context binding](context-binding.md) adds finite declared selections and selected process platform; `symlinks: in-root-files` additionally binds eligible target content and executable metadata. `tools` additionally binds explicitly declared eligible project artifact files. Actual executable usage and tool versions remain outside the digest.

Before/after comparison detects changes observed at those two boundaries, including a reloaded command/input definition. It is not a snapshot: A→B→A changes and changes during a multi-file read can escape detection. Checks that mutate their own inputs need a clean rerun. A zero-exit command can produce `input-changed` or `input-error`; this is not a successful check.

A structurally valid schema 1 receipt remains readable with its original result and source. A matching legacy success is `incompatible` (`policy_mismatch`), because it has no after evidence. A different current hash is `stale`. Invalid old evidence is `invalid`. When a schema 2 state file exists, even corrupt or unsupported state prevents fallback to schema 1. Special files and symlinked evidence paths are rejected; this is not protection against a hostile local process changing paths concurrently.

### Observation maintenance and regression coverage

`internal/observation.Check` and `Surface` share dispatch to the configured
fileset encoder and return its digest, selected count and Git/walk source.
Tools take precedence over symlink-only mode; omitted file bindings retain
`fileset.Compute`. Each observation with tools or symlink file binding uses the shared strict
preflight and read budgets, without changing semantic surface identity. Checks explicitly select
Local or Relay purpose; neither observer probes prerequisites. Definitions remain
pure config fingerprints. Callers still own prerequisite ordering, config reloads,
failure mappings and publication. Bound Local observations add the versioned public
context salt; bound Relay observations reject before capture. A supplied concrete
context is used by both the before observation and launcher; nil means a fresh
capture for a bound definition. Unbound observations never capture context.

`observation.TestUnboundCompatibility` freezes literal fingerprints and hashes
verified against the original config/fileset calls before migration. It covers
Git and walk, exclusions/reserved paths, content/definition changes, normalized
timeouts, pack assets, executable bits and symlink target text. Local and Relay
observations must both match these literals. Executable-bit cases explicitly skip
on Windows; symlink cases skip there only when creation is unavailable. The
executable fixture intentionally uses owner-only `0700` (G302), solely to exercise
the mode byte in the digest.

Each row below names subtests of that package's `TestObservationFailures`. The
fixtures initialize and add to a real test-owned Git repository, then corrupt its
index. They assert `git ls-files failed` to prove a **listing** error reached the
observation branch; they are not selected-content read-failure evidence.

| Production site (11 total) | Failure regression | Preserved outcome |
| --- | --- | --- |
| `runner/execution.go` before | runner `check_before` | No launch; prior receipt bytes unchanged |
| `runner/execution.go` after | runner `check_after` | Command result retained; terminal inputs unreadable with no after digest |
| `runner/surface.go` before | runner `surface_before` | No launch; failed candidate, approved bytes unchanged |
| `runner/surface.go` after | runner `surface_after` | Successful extractor cannot publish ready candidate; approved bytes unchanged |
| `status/execution.go` current | status `local_current` | Prior pass cannot hide current error; receipt bytes unchanged |
| `status/surfaces.go` blocked fallback | status `surface_fallback` | Missing candidate stays blocked; progress observation returns error |
| `status/policy.go` blocked fallback | status `policy_fallback` | Missing candidate stays blocked; progress observation returns error |
| `status/relay.go` current | status `relay_current_without_local_tools` | Current error prevents pass without local execution prerequisites |
| `baseline/diff.go` inspection/revalidation | baseline `inspect`, `approve`, `initial_approval` | No new approval; candidate and existing approved bytes unchanged |
| `policy/check.go` source validation | policy `evaluate_source`, `approve_source` | Earlier successful source cannot be consumed; definition/candidate/approved bytes unchanged |
| `relay/relay.go` request/freshness | relay `request`, `submit_before_copy`, `submit_after_copy` | No new packet or acceptance; current/pending authority bytes unchanged, including after artifact copy |

`runner.TestUnreadableAfterInputs` retains genuine content-read coverage with an
explicit nonroot Unix requirement. Its skip is not portable read-failure evidence.
Existing execution, surface, baseline, policy and relay lifecycle tests retain
their failure/recovery and definition-change assertions. CLI
`TestCommonReportIntegration` retains shared status/Stop/pre-push decisions;
`TestDoctorReadOnly`, `TestDoctorBoundaries`, `TestInputsPreview` and
`TestInputsPreviewBoundaries` retain selection-only inspection. The bounded native
Windows workflow runs the new top-level tests alongside its existing checks;
cross-compilation alone does not establish native runtime coverage.

## Status and exit codes

`status --json` is schema 2. It retains `mode`, `satisfied`, and `checks`, and adds `unverified: {present, reason}`. Each row includes `check`, `state`, `reason`, `message`, `run_id`, `current_hash`, `provenance`, and optional `record` (schema 2) or `receipt` (legacy). Missing run IDs and provenance are null. `satisfied` describes the selected checks; it does not erase NOT VERIFIED state.

| State | Meaning |
| --- | --- |
| `pass`, `fail`, `stale`, `missing`, `empty` | Passed, failed, changed since the run, never run, or no input files |
| `running` | Another execution holds the check lock |
| `interrupted` | A running record remains after its owner disappeared |
| `cancelled` | A started execution recorded caller cancellation |
| `invalid`, `incompatible` | Evidence is corrupt/inconsistent or does not meet the current contract |
| `input-changed`, `input-error` | Execution inputs changed or could not be verified |

`status` returns 1 for structured unsatisfied states (including corrupt evidence), 64 for configuration/usage errors, and 70 for IO errors. `check` returns 1 for failed commands, duplicates, input mismatch, or recovery-required state; 64 for request/configuration/empty-input errors; 70 for storage/internal errors; and 130 for caller cancellation. Stop and pre-push use this same evaluator while retaining their mode/NOT VERIFIED policies.

Cancellation with failed log or terminal-state finalization returns the publication
error (70), retaining interruption as a joined cause. Exit 130 does not claim a
cancellation record exists when publication failed. Parent cancellation observed
after successful or failed after-input observation still wins the command result;
cancellation after terminal publication cannot rewrite it.

### Incomplete Windows process completion

In the development version, both Windows amd64 callers use the
[owned native launcher](windows-launcher.md#product-integration-w2). Remaining job
members at the five-second natural-drain boundary produce `process_incomplete`.
The original known shell exit is retained, but even `pass`/0 cannot satisfy status,
Stop or pre-push. Schema 2 permits this reason under `before-after-v1`,
`before-after-public-context-v1`, `before-after-symlink-files-v1` and
`before-after-tool-files-v1` only with unreadable inputs and null after
evidence. After-input observation is skipped. Status reports
`input-error`/`process_incomplete`.

Confirmed cleanup permits a new run after the terminal record is durable, without
moving that record. Uncertain cleanup instead records `owner_lost` and blocks
restart. Empty-job transport expiry alone is an execution error, not ownership
uncertainty. The immediate pre-W2 binary rejects `process_incomplete` as
`invalid`/`invalid_receipt`, without legacy fallback; this reason rejection is
distinct from unsupported policy. Do not use an old binary to bypass new state.

## Interrupted owners and manual recovery

A free lock does not prove that a crashed owner's children have exited. A leftover `running` record is therefore reported as interrupted and **blocks automatic restart**. A terminal `owner_lost` reason also blocks restart: this includes unresolved Unix process groups or output waits and Windows executions whose owned-job cleanup cannot be established. Historical Windows cancellation/timeout records keep their recovery requirement. A nonzero or signalled exit can hide `exec.ErrWaitDelay`, so that error alone does not determine cleanup. Unix inspection uses signal 0 with a bounded settling interval; it sends no additional terminating signal after waiting because the numeric group ID may have been reused. Uncertainty, including a surviving zombie or permission error, blocks restart. The command's original result remains visible; it is not accepted as verified.

For recovery, a human must first inspect and terminate the surviving processes belonging to that check. Do not kill an arbitrary PID from stale metadata. Preserve the affected `.naru/state/checks/<check>.json` outside the current-state directory, then rerun the check. Use the same preserve-and-move procedure for corrupt state after inspecting the cause. Do not delete the lock file. NARU does not automate this ownership decision or provide a recovery subcommand yet. Old history and schema 1 files remain unchanged.

On macOS/Linux, cancellation sends SIGKILL to the shell's process group. A child created concurrently can survive that signal; the subsequent group check blocks restart when cleanup cannot be confirmed. Processes that escape the process group are outside that lifecycle guarantee, especially when they also close inherited output. A remaining member of the original group is checked even if it has closed output. Run finite, trusted foreground checks. Existing background-command behavior must not be taken as a process sandbox. Windows still requires `sh`. The [historical Windows fixture](windows-verification.md) observed surviving child and grandchild processes before W2; it remains the published v0.3.0 support boundary. Development ownership and its separate acceptance are documented above. Keyboard Ctrl-C delivery through Windows consoles remains unverified. Separate working-copy roots and different checks have independent locks; symlink aliases of one root share the same lock. Network/distributed filesystems, external state deletion, and mixed old/new binaries are unsupported.

Implementation references: [flock handle lifetime](https://man7.org/linux/man-pages/man2/flock.2.html), [LockFileEx](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-lockfileex), [Go process execution](https://pkg.go.dev/os/exec#Cmd).

## Unavailable prerequisites

After locking and reloading configuration, the runner inspects `requires.os`, implicit `sh`, and `requires.tools`. It does not execute probes. When unavailable, it archives prior state and publishes terminal `not-run` before log I/O. A log failure returns 70 but cannot restore a previous successful record. Input hashing and command execution are skipped.

Schema 2 adds optional `execution.unavailable: {reason, subject}` with reason `missing_tool` or `unsupported_platform`. A prerequisite `not-run` record has null exit code, zero duration, equal start/finish times, input validity `unobserved`, an empty before digest and null after digest/reason. Other results cannot carry `unavailable`. Earlier schema 2 records remain readable; older binaries may reject these new values and are not supported for downgrade.

`status` reports `not-run` for saved unavailable records, or when the current prerequisites are missing and no running or invalid record takes precedence. A saved unavailable record remains unsatisfied after tools return; only a new successful run clears it. A fresh project without evidence is `missing` only when its prerequisites are available. `check` returns 1 for unavailable prerequisites; malformed declarations return 64. Status, Stop, and pre-push retain their existing policy and exit-code mappings.

Executable presence is not tool-version, service-health, credential, or connectivity verification. There is no automatic installation or remote execution. The environment can change after inspection. Tests: `TestUnavailableEnvironmentLifecycle`, `TestUnsupportedPlatformDoesNotRun`, `TestNotRunRecordValidation`, `TestUnavailableLogFailureCannotRestorePriorPass`, and `TestUnavailableRequirementsCLI`.

## Public context policy

An env/platform-only `bind` activates `before-after-public-context-v1` within schema 2. Unbound runs keep `before-after-v1` and exact previous serialization. Expected policy is checked before a record can pass, even if its digests match. Unknown policies remain unsupported and never fall back to legacy evidence.

The runner retains the starting policy and pure definition across configuration changes. Successful after observation of an added, removed or changed binding yields `changed/definition_changed`. Rejected after context yields `unreadable` with a bounded context reason; an old-policy run that gains a rejected binding uses `definition_unreadable`. The command result remains separate.

Before-context denial has terminal result `not-run`, zero duration, null exit code, zero before digest, null after digest, validity `unobserved` and reason `context_env_absent`, `context_env_value` or `context_env_ambiguous`. It omits `execution.unavailable`; prerequisite denial retains its existing shape. Denial is persisted before log I/O, so even log open/write/sync/close failure cannot restore earlier success. Failed state publication prevents launch. Both CLI and status handle the two denial forms. Current-context rejection is unsatisfied `input-error` with a bounded reason.

See [public context binding](context-binding.md) for strict YAML limits, Windows name/SYSTEMROOT behavior, privacy scope, native validation requirements and the boundary-observation limits. `TestContextBindingLaunchSnapshot`, `TestContextBindingExecutionTransitions`, `TestContextBindingDenialPublication`, `TestContextBindingRecordValidation` and `TestContextBindingPolicyCompatibility` cover the activated execution contract.

## Symlink file policy

Checks with `bind.symlinks: in-root-files` and no `tools` use schema 2 policy `before-after-symlink-files-v1`. Existing default and public-context policies retain their prior meanings. The new policy recognizes the existing environment reasons plus `binding_input_unreadable`, `binding_target_rejected` and `binding_limit_exceeded`. Record shape, null requirements, recovery precedence and publication ordering remain unchanged. Before rejection publishes `not-run` before log I/O; failed storage prevents launch. After rejection has unreadable inputs and no after digest. If a declaration changes during execution, a reason unsupported by the starting policy maps to `definition_unreadable`.

Current observation rechecks target dependencies. Restoring a rejected target does not replace a saved denial: rerun the check. Unsupported contracts never fall back to legacy receipts, and a recognized but wrong policy cannot pass even with matching digests. Surface failures preserve no ready candidate, while semantic surface identity remains separate from input freshness. See [dependency eligibility and limits](context-binding.md#symlink-file-dependencies).


## Explicit tool artifact policy

A nonempty `bind.tools` activates `before-after-tool-files-v1`, taking precedence
over symlink and public-context policies. It permits the same finite environment
and file-binding reasons as the symlink policy, without relaxing record shape,
phase, digest, cancellation, `process_incomplete` or `owner_lost` rules. The
starting policy remains authoritative if declarations change during execution.

Before rejection is durable `not-run` before log operations; failed storage
prevents launch. Read-only current observations never replace saved authority,
and restoring an artifact cannot clear a previously persisted denial. Baseline
and policy approval reobserve tool content after preview. A failed extractor
cannot publish a usable snapshot, and any bound relay remains rejected.
Omitting tools preserves the prior policy and encoding contracts; old binaries
reject new tool declarations or unsupported tool-policy state without using
legacy fallback. See [artifact eligibility, budgets and compatibility](context-binding.md#explicit-tool-artifact-files).
