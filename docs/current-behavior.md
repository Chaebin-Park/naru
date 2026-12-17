# Current behavior baseline

This document preserves the NARU-006 baseline from 2026-11-04 and dated additions below. The original NARU-004 baseline was recorded against `a2cc4c0` plus NARU-001. The historical verification result at the end remains unchanged. For the v0.3.0 platform and agent scope reviewed on 2026-12-01, use the current [English](../README.md#downloads-and-support) and [Korean](../README.ko.md#다운로드와-지원-범위) support matrices. Current schema, storage order, limits, and recovery are detailed in [execution records](execution-records.md).

Terms: [glossary](glossary.md). Live agent evidence: [verification](verification.md).

## Offline release verification (NARU-078)

From v0.6.0 the [offline release scripts](offline-release.md) prepare a 13-file transfer directory and verify six production subjects using an independently authenticated root digest, version and commit. Archive contents and online verifier arguments are unchanged.

## Go component inventories (NARU-077)

Beginning with v0.5.0, platform archives contain seven files including [the Go inventory](release-trust.md#go-component-inventory). Consumers with a six-member allowlist must add `GO-COMPONENTS.json` for these archives. CLI configuration and receipts are unchanged.

## Explicit tool artifact binding (NARU-073)

NARU v0.4.0 accepts per-check/surface `bind.tools: [{path: tools/checker}]` with `version: 1`, alone or with environment, platform and symlink binding. Declare 1–32 eligible project-root regular files, including files outside input globs. Their complete content and executable metadata enter before/after/current observations under `before-after-tool-files-v1`. This is artifact freshness, not executable lookup, version attestation or proof of actual use. `requires.tools` is unchanged.

Strict native spelling, portable paths, inventory exclusions and plain ancestors apply to tools and selected entries. Tool symlinks and nested repositories reject; eligible hard links are allowed. Selected inputs, bound targets and tools share one 512 MiB observation budget, including repeated roles. Tools alone preserves selected link-text semantics; explicit combined symlink mode binds eligible targets. File counts remain selected-only, and empty selections remain unsatisfied. Earlier modes retain their encodings when tools are omitted.

Before denial persists before log I/O and prevents launch; after/current failures, approval reinspection, unsupported-policy/no-fallback and recovery precedence remain conservative. Raw pack-byte edits still invalidate evidence even when canonical tool declarations are equal. See [full contract](context-binding.md#explicit-tool-artifact-files). The task requires its own exact-source native manifests and identified actual-predecessor evidence; older platform results do not prove it.

## Symlink file dependencies (NARU-072)

NARU v0.4.0 accepts per-check/surface `bind.symlinks: in-root-files`, alone or with public execution context. Selected links bind one eligible in-project regular target's bytes and executable metadata, including targets outside input globs. Default and env/platform-only hashing retain their existing contracts. Opted-in paths must satisfy exact entry spelling, plain-ancestor and portable-name rules; excluded/private targets, chains, nested repositories and unsupported types are rejected before content open. Fixed path, link and content-read bounds also apply to ordinary selected files.

Input/exclusion globs now preserve literal UTF-8 spelling instead of re-encoding individual bytes. This corrects selection for Unicode patterns in both default and bound modes, including exclusion of indirect targets. Matching remains case-sensitive and performs no Unicode normalization; unchanged selections retain the existing default hash contract.

Schema 2 uses `before-after-symlink-files-v1`. Before denial is durable `not-run`; after/current failures remain unsatisfied, starting policy and recovery precedence are preserved, and failed extractors publish no candidate. Baseline and policy consumers reobserve dependencies. Relay remains unavailable for any bound check. See [full rules and limits](context-binding.md#symlink-file-dependencies). NARU-072 requires its own native acceptance and predecessor evidence; historical platform results do not establish them.

## Owned Windows product execution (NARU-069)

NARU v0.4.0 connects both checks and extractors on Windows amd64
to the creation-time-owned launcher, without an uncontained fallback. Actual
exit status, transport errors, natural completion and cleanup certainty stay
separate. A five-second natural drain with remaining members records
`process_incomplete`; confirmed disposal permits retry but cannot restore verified
success. Uncertain disposal retains `owner_lost` and manual recovery. Incomplete
or uncertain execution skips after-input observation.

Both callers sample parent cancellation after observation and finalization,
immediately before publication, including when observation fails. Cancellation
after publication does not rewrite history. Failed output/log/state finalization
cannot publish success or claim durable cancellation. Public-context capture and
historical recovery requirements remain in force. See the
[product contract](windows-launcher.md#product-integration-w2) and
[mandatory native acceptance](windows-verification.md#windows-product-acceptance-w2).
The NARU-069 task gate and exact-source native evidence govern completion;
the older platform results below do not certify this integration.

## Native Windows launcher (NARU-067 preparation)

NARU-067 introduced an internal Windows amd64 launcher with creation-time Job List
ownership, explicit standard-handle transport, separate natural-drain and
cleanup deadlines, and independent completion facts. At that snapshot it was
unwired to both checks and extractors, leaving product behavior unchanged.
Its 95-leaf native acceptance
and counted repetitions passed on exact implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce`
with Windows Go 1.23.12: 395 leaf executions across five batches, zero skips or
failures. Cross-vet is not runtime evidence. See the [launcher contract and verified snapshot](windows-launcher.md).

## Public context binding (NARU-066)

NARU v0.4.0 adds optional per-check/surface `bind`, including pack entries, with strict finite public environment allowlists and process OS/architecture selectors. Unbound definitions, digests, records and diagnostic behavior remain unchanged. Both launchers use the environment captured for their before observation; after/current observations capture fresh context. Bound local evidence uses schema 2 `before-after-public-context-v1`, and expected-policy mismatch blocks before pass. Context denial is durable `not-run` without prerequisite metadata; failures cannot reuse old success.

Baseline/policy approval revalidates bound freshness. Context failures cannot publish ready surface snapshots. Bound relay is rejected before export, authority changes and pending/accepted decisions, with submission admission repeated after copy. Pure policy definitions and semantic surface digests remain separate from observed values. See [public context binding](context-binding.md) for bounds, Windows rules, privacy and limits. Native context verification and predecessor-binary rejection require their own evidence; historical platform results below do not establish them.

## Native Windows lifecycle (NARU-041)

Native Windows runner context cancellation, timeout, same-check concurrent
execution rejection, inspected recovery and actual installed local pre-push
passed on 2026-11-09. Child and grandchild processes survived both cancellation
and timeout; `owner_lost` kept status unsatisfied and blocked restart. After the
test inspected/cleaned its own processes, preserved the current record and reran
the check, status passed. See [native observations](windows-verification.md).
This supersedes the unverified lifecycle boundary in the NARU-040 entry below;
automatic descendant cleanup and keyboard Ctrl-C delivery remain unverified.

## Native Windows paths (NARU-040)

Native Windows amd64/Go 1.23.12 vet and the real-process CLI path lifecycle
passed on 2026-11-09 with Git Bash. Both spaces and Korean executable/project
paths cover version/init and missing/pass/stale/fail/recovery, including exact
input counts. See the [environment and acceptance matrix](windows-verification.md).
This advances runtime evidence only for those cases; cancellation, descendant
cleanup, concurrency and actual Windows pre-push remain unverified.

## Policy addition (NARU-012)

The [policy contract](policy.md) adds strict rule indexing, executable fixtures, complete findings, explicit bootstrap and reduction-only approval. Policy authority is separate from contract baselines and ordinary check receipts. Missing coverage, stale candidates and changed definitions block approval; this task does not integrate policy commands into Stop/pre-push automatically. The older command table below remains historical for non-policy commands.

## Relay addition (NARU-014)

[Human relay](relay.md) uses schema 3 `human-relay-v1` evidence in the current check slot. Existing schema 2 local runs and legacy compatibility keep their meanings. Requests supersede current evidence with pending authority; accepted artifact-backed results remain subject to current input/definition, expiry and artifact hash checks. Provenance stays human-relayed; CI runs its own actual checks.

## Input preview (NARU-060)

`naru inputs [--json] <check>` uses the same file selector as content hashing. It reports the listing source, input/exclude/reserved patterns, and sorted root-relative selected, excluded and unmatched paths. Exclusions apply to candidates matching an input; other candidates are unmatched. Files omitted by Git ignore rules or directory pruning are not exhaustively inventoried. Text lists at most 20 paths per category; JSON contains complete arrays.

No configured command, selected-input content hashing or receipt evaluation runs (configuration loading still validates and hashes configured pack files), and no runtime state is written. A listing can change before the next command; success is not proof of readable contents, dependency completeness, passing checks or an atomic snapshot. Existing symlink hashing semantics are unchanged. Exit codes are 0 for a nonempty listing, 1 for empty inputs, 64 for usage/config errors and 70 for listing/output errors. Parsed `--json` requests return schema 1 with an error code/message when unsuccessful; argument-parser errors retain stderr usage behavior. The command is included in native Linux and targeted Windows verification.

## Local prerequisite diagnosis (NARU-061)

`naru doctor --share` is a standalone JSON summary (schema 1, scope `prerequisite-summary`). It exposes only `ready`, `exit_code`, and aggregate counts `checks`, `issues` and `warnings`. Issues count per-check findings. Configuration errors can have zero inspected checks and zero issues, so inspect the exit code. No user-provided strings are copied. This does not sanitize any other output.

`naru doctor [--mode M] [--json]` reports schema 1 with scope `local-check-prerequisites`, mode/source, per-check selected input counts and issues, optional hook-file states and warnings. Mode selection uses the normal precedence; an unreadable stored mode is reported when neither an explicit flag nor environment mode overrides it. Prerequisites reuse `environment.Inspect`: supported OS, implicit POSIX shell and declared executables on this process's PATH. Each check reports its first unavailable environment prerequisite, directory availability and file-list selection.

The command does not execute check commands, version probes, hooks, receipt evaluation, installation or repair, and does not write runtime state. Directory inspection does not probe execution permissions. It does not establish selected-file readability/content identity, dependency completeness, tool versions, service health, policy/baseline satisfaction or live hook loading. Configuration loading retains normal pack validation and hashing. Optional `.claude/settings.json` and `.codex/hooks.json` are only checked for presence and a JSON object within 1 MiB; their contents are never printed. Missing files are informational; malformed, oversized, unreadable or nonregular files produce advisory warnings. The current process's `naru` PATH availability is also advisory. Agent processes can have a different environment.

Readiness covers declared local prerequisites only. Exit codes are 0 ready, 1 missing prerequisites, 64 usage/config/mode errors and 70 inspection/output failures. Text and parsed JSON requests share those results; argument-parser errors retain existing stderr usage behavior. JSON `ready` is false on any prerequisite/fatal issue. Warnings do not grant or revoke receipt satisfaction, and an empty input selection cannot be ready.

## Commands and exit codes

Flags precede positional arguments. Subcommand flag parsing uses Go's `flag` package. Invalid flags return 64; top-level `help`, `-h`, and `--help` return 0. Subcommand help currently returns 64.

| Command | Options and behavior | Exit codes |
| --- | --- | --- |
| `init` | `--force`; detect stack, create config; preserve existing config unless forced; unknown stack gets a failing placeholder | 0 created, 64 existing/usage, 70 write error |
| `check` | `--mode`, `--verbose`, `--evidence`; optional check names; sequential execution; named checks bypass mode selection; validate all names before running | 0 all pass, 1 failed/timeout/error/not-run, duplicate, input mismatch, recovery required, 64 config/name/evidence/empty inputs, 70 internal error, 130 interrupted |
| `status` | `--mode`, `--json`; evaluate without running checks | 0 satisfied, 1 unsatisfied, 64 config/usage error, 70 IO/output/internal error; corrupt evidence is invalid with exit 1 |
| `mode` | Show selection; `name` stores it; `--clear` removes stored choice | 0 success, 64 invalid choice/usage/config, 70 storage error |
| `gate stop` | Read hook JSON from stdin; check selected mode | 0 allow (including unverified escape), 2 block, 64 invalid gate invocation |
| `gate pre-tool` | Guard recognized edits to `.naru/` and mode changes; shell detection is heuristic | 0 allow, 2 block, 64 invalid gate invocation |
| `gate pre-push` | Require default-mode receipts and absence of unverified state; no execution of checks | 0 allow, 1 block, 64 invalid gate invocation |
| `hooks update`, `hooks uninstall` | Only exact current or legacy pre-push scripts. Update requires an existing hook. Removal accepts absence. Refuse custom managers, redirected hook directories and non-regular files. Unix installation and update refuse owner-disabled scripts. Keep exclusive access across linked worktrees. | 0 success, 1 refused/failed, 64 usage/config, 70 project lookup internal error |
| `hooks install` | `--force`; keep the current script, migrate the exact legacy script, preserve other hooks by default; refuse custom `core.hooksPath` and inherited Git directory overrides | 0 installed, 1 refused/failed, 64 usage/config, 70 project lookup internal error |
| `version`, `--version` | Build override, module version, then `dev` | 0 |

A check command's exit code is stored in the receipt. It is not necessarily the CLI exit code: a command exiting 3 produces a failed receipt with `exit_code: 3` and CLI exit 1.

## Mode and source selection

`check` (without explicit check names) and `status`: `--mode` > `NARU_MODE` > `.naru/state/mode` > `default_mode`. Stop uses the same order without a flag. Pre-push always uses `default_mode`, ignoring stored mode, `NARU_MODE`, `NARU_GATE`, and Stop repeat limits.

Evidence label: `--evidence` > `NARU_EVIDENCE` > `ci` when `CI` is nonempty > `local`. Allowed values are `local`, `agent-run`, `ci`. These labels do not authenticate the caller or prove that CI ran.

## Inputs and evaluation

The default input digest covers selected root-relative paths, file contents, executable bits, symlink target strings (without dereferencing target contents), and a definition fingerprint containing `run`, `workdir`, normalized effective timeout, `inputs`, and `exclude`, plus declared requirements and selected pack content when present. Unbound evidence does **not** include environment values or process platform. Optional public context binding adds declared finite selections and selected process platform. Actual toolchain identity/versions and Git HEAD remain outside the digest. Legacy receipts may retain HEAD as diagnostic metadata; schema 2 does not use it. Without file binding, files outside the declared inputs do not invalidate a receipt. The NARU-072 option above observes eligible indirect target dependencies; NARU-073 also observes explicitly declared tool artifacts.

Since NARU-062, equivalent timeout spellings such as `30s`/`30000ms` and omitted/default `10m` have equal fingerprints when other fingerprint inputs are unchanged; different effective durations differ, including fractional milliseconds. Pack content remains independently bound, so changing a selected pack manifest changes its fingerprint even for an equivalent timeout spelling. Configured timeouts must be at least 1ms to satisfy the execution record's positive `timeout_ms` contract. This applies to checks and surface extractors. Earlier timeout-free definitions no longer match, including when the default is unchanged. Existing records stay readable but cannot supply current evidence: rerun checks and refresh relay/candidate evidence through the normal workflows. Receipt schemas are unchanged and no stored evidence is rewritten.

Git listing includes tracked and non-ignored untracked files and expands nested repositories/submodules. Plain directories and roots ignored by an enclosing repository use a filesystem walk. `.naru/**` and Git metadata are always excluded. Deleted tracked entries are omitted; other entry-inspection errors, including inaccessible paths or cyclic symlink ancestors, abort listing instead of silently dropping inputs. Listing precedes input/exclude filtering, so errors for unmatched or excluded entries can prevent evaluation even though their contents do not enter the digest. Other Git listing failures are errors, not silent changes to listing semantics. Default symlink target-text hashing remains unchanged; the NARU-072 option above adds explicit target-content observations.

Execution state is checked under a per-check lock. Active executions are `running`; leftover running records with no owner are `interrupted`. Empty input sets, absent evidence, invalid/unsupported records, execution-time input changes/read errors, current stale inputs, and failed/cancelled results remain unsatisfied. Only a terminal pass with matched before/after/current evidence can pass. Status JSON schema 2 separates check satisfaction from NOT VERIFIED presence.

## Execution and compatibility

New executions persist running state before shell launch and terminal state after input re-evaluation and checked log completion. Prior state is archived immutably; schema 1 originals are read-only. Strict decoders reject missing/null/duplicate/unknown fields and inconsistent values. A valid legacy pass remains readable but requires a new run; it cannot supply missing after evidence. A corrupt new record never falls back to legacy success.

Cancellation records a terminal result and cannot revive old success. Crashed owners and unaccounted-for children require manual recovery; locks are not expired by PID or TTL. Background processes keeping output open past the wait bound preserve the command result but block verification/restart. [Execution records](execution-records.md) defines platform, process-group, power-loss, and A→B→A limits.

## Stop and push boundaries

Stop searches `CLAUDE_PROJECT_DIR`, hook payload `cwd`, then the process directory. Outside a naru project it allows. Bad config, failed evaluation, or unsatisfied checks block initially. A repeated identical block in the same active Stop chain gives up after the configured repeat allowance (default 3), reports NOT VERIFIED, and saves unverified state. Zero disables the repeat escape. Progress or a new chain resets counting. `NARU_GATE=off` allows with a warning before evaluation; it does not establish success.

Gate-state persistence/removal failures block Stop. A satisfied Stop clears breaker/unverified state and warns when the selected mode is narrower than default. Pre-push requires default-mode satisfaction and blocks if unverified state exists or cannot be inspected, even if malformed or a broken symlink. Pre-push does not clear that state. It examines the working tree, not every ref or commit being pushed. It is not a substitute for clean-checkout CI.

## Remaining limits

NARU-005 addresses strict record validation, same-check locking, cancellation history, before/after hashing, and JSON unverified visibility. It does not provide automatic orphan recovery, authenticated provenance, a filesystem snapshot, minimum-Go runtime evidence, Windows/Linux runtime evidence, or power-loss durability. Mode-read fallback semantics, relay, baseline, and later MVP features remain separate work.

## Regression evidence map

Test names below are executable evidence, not claims that all edge cases are covered.

| Contract | Tests |
| --- | --- |
| Missing/fail/pass/stale; subdirectory; Git/plain directory; status JSON | `TestStopGateFlow` |
| Mode choice, narrowed-mode warning, removed mode | `TestModeSelectsRequiredChecks`, `TestEmptyModeRejectedAndNarrowedModeReported`, `TestGateExplainsRemovedStoredMode` |
| Complete mode precedence (new) | `TestModePrecedenceAtCLI` |
| Evidence precedence and invalid source rejection (new) | `TestEvidencePrecedenceAtCLI` |
| Corrupt JSON blocks status/Stop/pre-push; explicit preserved-state recovery precedes rerun | `TestCorruptReceiptBlocksEvaluation` |
| Schema 1 field preservation and non-matching evidence rejection (new) | `TestReceiptV1Fixture` |
| Definition and input changes | `TestCheckDefinitionChangeIsStale`, `TestComputeTracksContentAndSalt`, `TestComputeTracksSymlinkTargets`, `TestExecutableBitIsAnInput` |
| Empty inputs; nested repositories; ignored roots | `TestEmptyInputsNeverPass`, `TestNestedRepositoriesAreHashed`, `TestRootIgnoredByEnclosingRepository` |
| Invalid config/usage; init behavior | `TestUsageErrors`, `TestGateOutsideProjectAllowsAndBrokenConfigBlocks`, config parse tests, init CLI tests |
| Timeout, cancellation, command exit mapping | `TestCheckTimeoutKillsProcess`, `TestTimeoutKillsProcessGroup`, `TestCancelKillsCheckAndRecordsCancellation`, `TestExitCodeMapping` |
| Stop escapes and progress reset | `TestGateProjectDirAndEscapeHatch`, `TestGateGivesUpAfterIdenticalBlocks`, `TestGateRepeatCounterResetsOnProgress`, `TestGateNeverGivesUpWhenConfigured` |
| State warning and edit guard | `TestGiveUpIsVisibleToHumanAndInStatus`, `TestPreToolGuardsNaruDirectory` |
| Pre-push states/overrides; hook subprocess and installation | `TestPrePushStates`, `TestPrePushIgnoresStopOverrides`, `TestPrePushBrokenUnverifiedSymlink`, `TestHooksInstallAndExecute`, hooks package tests |

New execution tests cover every required field, strict decoding, history collisions, state write/sync/close/directory-sync/rename failures, legacy preservation, duplicate OS processes, root aliases, parent kill with a surviving shell, cancellation/history, and input changes/read errors. `TestCLIExecutionLifecycle` verifies a fresh CLI's active/cancelled/recovered status, exit 130, duplicate exit 1, and Stop/pre-push consistency. At that historical boundary, `TestPrePushLocalRemote` had not run. It subsequently passed after explicit approval on 2026-11-06; see [MVP acceptance](mvp-acceptance.md#approved-actual-local-push-execution). Cross-platform vet is not runtime evidence. No physical power-loss or independent review result is claimed.

## NARU-004 verification result

On 2026-11-04, Go 1.27.3 on macOS arm64 passed the four added test functions (including nine precedence subcases), `gofmt -l .` (empty), `go vet ./...`, `go test -race -count=1 ./...`, Windows/Linux cross-platform vet, and `go build`. The built binary passed `naru check`: fmt, vet, test. The push integration opt-in was unset. Cross-platform vet is static analysis, not runtime verification. No new coverage percentage was measured.

## NARU-006 environment requirements

Optional `requires.tools` (PATH executable names) and `requires.os` (`darwin`, `linux`, `windows`) are checked before input hashing or command execution. Every check implicitly requires `sh`. Unavailable checks persist `not-run` with a reason and no command exit code. They cannot satisfy the gates; restoring the environment requires an explicit rerun. Existing Stop overrides remain NOT VERIFIED. Declared requirements enter the definition fingerprint; omitted requirements add no requirements field. NARU-062 subsequently changed all definitions to include the effective timeout. Tool versions, service health, installation, and remote execution are outside this task. See [execution records](execution-records.md#unavailable-prerequisites) for storage and compatibility details.

## NARU-007 surface foundation

An internal, in-memory schema 1 surface protocol now validates extractor output and produces canonical bytes and SHA-256 content digests. It preserves semantic values and separates input freshness from contract content. This adds no commands or configuration fields and does not alter existing gates. The later NARU-008–010 sections describe the now-implemented loading, execution and approval layers. See [surface contract](surface-contract.md).

## NARU-008 local packs

Config can select local packs and declare surfaces. Pack checks run through the existing check lifecycle; their fingerprints include the selected pack files. Invalid manifests and collisions block loading. Init remains explicit; surface execution is described in NARU-009 below. See [packs](packs.md).

## NARU-009 extraction and diff

Baseline extract/diff commands now create guarded candidates and compare them against read-only snapshots. Failures cannot reuse earlier ready candidates; current inputs and snapshot integrity are rechecked. No automatic baseline replacement or surface gate integration is added. See [baselines](baselines.md).

## NARU-010 approval

`baseline approve` requires terminal stdin/stderr, displays the diff, collects reviewer/reason and full digest confirmation (including an explicit empty marker), then rechecks candidate/input/baseline identity under the surface lock. Snapshot and approval metadata publish atomically in one record. Bare legacy snapshots remain readable but cannot produce unchanged without approval. Failed publication preserves prior bytes; cancellation before publication writes no approval. This is a review workflow, not human authentication or a mode-policy integration. See [baseline approval](baselines.md#interactive-approval).

## NARU-011 Spring Boot example

The repository now includes a limited Spring MVC public sample and local pack with four surfaces. The adapter uses fresh locked Maven exports for API/routes and bounded resource reads for SQL hashes/configuration keys. It does not alter the core evaluator or automatically connect surfaces to check modes. Fixture tests run through Go; actual Maven/CLI smoke is separate evidence. See [support scope](../packs/spring-boot/README.md).

## NARU-033: unresolved process groups

Checks and extractors inspect their Unix process group after the shell exits. Remaining members or inspection errors require manual recovery even when `exec.ExitError` hides `exec.ErrWaitDelay`. Check results retain cancellation/timeout/failure while input evidence becomes unreadable with `owner_lost`; extractor candidates become `recovery/owner_lost`. Caller cancellation retains exit 130. Inspection is bounded and read-only: it does not repeatedly signal a potentially reused group ID. This is not a process sandbox or automatic orphan cleanup.

## NARU-018.1: report evaluation time

Each status evaluation captures one UTC instant and applies it to every relay check in that report. Internal callers can supply the instant with `status.EvaluateAt` to compare reports at acceptance and expiry boundaries. Files and stored evidence are still read from the current workspace; this is not historical replay or an atomic filesystem snapshot. NARU-018 subsequently adds surface/policy aggregation and Markdown reporting, described below.

## NARU-018: common report integration

Opt-in `mode_surfaces` and `mode_policy` now join checks and relay evidence in the shared status decision. Extended reports use schema 3; check-only reports retain schema 2. CLI text/JSON/Markdown and both gate adapters consume the same requirements while retaining explicit Stop escapes and strict pre-push policy. See the [report contract and adapter matrix](common-report.md). Earlier numbered sections describe the scope of their historical tasks.
