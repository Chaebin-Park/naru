# Surface candidates, diffs and approval

`naru baseline extract <surface>` runs a declared surface extractor and saves a local candidate. `naru baseline diff <surface>` compares a fresh candidate with a read-only baseline. Place flags such as `--json` before the surface name. Neither command approves or replaces a baseline.

```sh
naru baseline extract --json dummy.contract
naru baseline diff --json dummy.contract
```

Declare a surface directly in `.naru/config.yaml` or through a [local pack](packs.md) using `run`, `inputs`, `workdir`, `timeout`, `requires`, optional `bind` and `extractor_version`. Stdout follows the [surface JSON contract](surface-contract.md), and stderr carries diagnostic text. Surfaces support trusted project extractors and do not perform automatic language or AST discovery.

## Execution and candidate state

The extractor receives the schema 1 request on stdin along with the `NARU_SURFACE` and `NARU_ROOT` environment variables, and runs under `sh -c`. NARU strips the internal `sha256:` prefix at the request boundary so surface input digests remain 64 lowercase hex characters, then reverses that conversion when checking freshness.

Extraction acquires the surface lock, reloads config and publishes `running` at `.naru/state/surfaces/<surface>.json` before inspecting prerequisites or launching a process. To reach `ready` with a snapshot, the run must satisfy all four checks.

- Declared OS and tools plus implicit `sh` are available, `workdir` stays inside the project root without symlinks, and observed inputs are nonempty.
- The process completes cleanly with bounded stdout (1 MiB) and valid extractor JSON.
- Reloaded definitions and inputs match their before-execution digest and file count.
- Candidate write, sync, close and atomic replacement all succeed.

Unavailable tools, invalid output, cancellation, timeout, execution failure, or changed or unreadable inputs record `failed` with a reason and no snapshot. Previous ready authority is replaced before launch and cannot return after failure. A storage error fails the command, and if final publication fails, the prior `running` state cannot satisfy diff. Candidate state tracks current authority without keeping an immutable execution-history archive.

### Process capture and cleanup

Output capture uses a bounded writer that does not expose `io.ReaderFrom` shortcuts. Exceeding the stdout limit cancels the process, and stderr retains a bounded tail for diagnostics.

On Unix, cancellation kills the shell process group, though detached processes stay outside that boundary. A leftover `running` record or a child holding inherited output open past the wait bound requires manual recovery because NARU never infers child exit from a free lock. Preserve the state file, inspect and stop surviving children, then move the affected candidate file before retrying. Never delete permanent lock files. Windows cancellation and process-tree runtime remain unverified in this baseline guide and can require manual recovery.

### Storage integrity and context binding

Candidate files use mode `0600` and directories use `0700`. Symlinks and special files in evidence paths are rejected. On read, NARU checks snapshot identities, duplicate keys, canonical bytes and content digests. These are local integrity checks without signatures or authorization. NARU provides no filesystem snapshot, no physical power-loss durability guarantee and no isolation from a hostile same-user process racing paths. Locks serialize cooperating surface operations, and an ordinary check lock with the same name may conservatively contend with a `surface-`-prefixed lock.

With [public context binding](context-binding.md), the before observation and extractor launch share one captured environment, while after and current observations capture fresh context. Changed or rejected context prevents publishing a ready snapshot. Diff and approval revalidate context, and blocked status fallbacks track progress without granting authority. Surface content `digest` stays purely semantic and excludes observed context.

## Diff and empty results

Approved baselines live at `.naru/baselines/<surface>.json`, storing both the snapshot and review metadata in one file. Ordinary extraction never writes to this path. Older bare snapshots remain readable for comparison and require explicit approval before they can report `unchanged`. A stored record does not authenticate who approved it.

Diff requires a `ready` candidate whose input digest matches current files, definitions and declared public context. Missing, failed, running, recovery-required or stale candidates never produce `unchanged`, and corrupt state returns an error instead of falling back to a missing baseline.

The diff report includes `surface_id`, `state`, `old_digest` (`null` if absent), `new_digest`, `input_digest`, `candidate_count`, `baseline_revision`, `definition_changed`, and sorted `added`, `removed` and `modified` arrays. Added and removed items carry values, and modified items carry before and after values.

| State | Meaning |
| --- | --- |
| `missing-baseline` | First candidate needs approval, including an explicitly empty first result |
| `changed` | Content or extractor definition changed and requires review |
| `approval-required` | Legacy bare snapshot has no review metadata |
| `unchanged` | Content digest matches the existing baseline and the candidate is current |

An explicit successful empty item list can report removals without silently accepting deletions. Empty stdout, extraction errors and malformed JSON cannot produce an empty candidate. Extractor version changes can report `changed` even when item values match, flagged by `definition_changed`. Different input digests with identical observed content are normal because input freshness and contract content stay separate.

## Interactive approval

```sh
naru baseline approve --json dummy.contract
```

Approval requires real terminal stdin and stderr on macOS or Linux, while stdout may be redirected. Other operating systems reject approval until terminal support exists. There is no `--yes` flag or noninteractive bypass. The command prints the full diff plus input and content digests to stderr, prompts for a self-reported reviewer and reason, and requires typing `approve <full-new-digest>`. An empty candidate requires `approve empty <full-new-digest>` so clearing every item is explicit.

Immediately before publishing, NARU reacquires the surface lock, reloads config, candidate and baseline, and recomputes input freshness. It compares the candidate content digest, input digest and exact baseline file revision against the preview. Any mismatch rejects approval without rerunning the extractor, so you must re-extract and review a fresh diff. Concurrent external edits are not isolated by a filesystem snapshot.

The schema 1 baseline file combines `snapshot` and `approval` in one record. Approval stores a random `id`, `old_digest` (`null` for the first baseline), `new_digest`, `input_digest`, `reviewer`, `reason` and UTC `approved_at`. Unknown or duplicate fields, invalid metadata and inconsistent digests are rejected. NARU writes, syncs and closes one temporary file before atomically renaming it into place, so a failure or interruption before publication leaves the prior baseline intact with no half-published metadata sidecar. If an interruption or output error occurs after atomic publication, the new baseline may already be on disk, so inspect the file or rerun diff before retrying. Physical power-loss durability is not guaranteed.

Terminal interaction is a review workflow and does not prove human identity. Another process running as the same user can drive a terminal or modify local files. NARU makes no claim of approval authentication, hostile-process isolation or automatic integration of surface results into existing check modes.

## Exit codes and current boundary

| Command | Exit codes |
| --- | --- |
| `baseline extract` | `0` ready candidate, `1` unavailable/failed/invalid extraction, duplicate or recovery required, `64` usage/config/empty inputs, `70` storage/internal error, `130` caller interruption |
| `baseline approve` | `0` published, `1` cancelled confirmation, stale/unavailable candidate or busy lock, `64` nonterminal or usage/config, `70` invalid review/storage/internal error, `130` interruption |
| `baseline diff` | `0` unchanged, `1` missing baseline, change, approval needed or unavailable/stale candidate, `64` usage/config, `70` corrupt evidence/IO/internal error |

For `baseline diff`, diagnostics about unavailable candidates go to stderr while successful comparisons can emit JSON to stdout.

A candidate alone does not satisfy existing check modes or hooks. There is no implicit surface-to-gate policy, automatic approval, relay or remote execution. Minimum Go and Windows/Linux runtime evidence remain pending, and cross-platform `go vet` does not replace runtime testing.

Extraction and diff tests cover `TestSurfaceExtractionLifecycle`, `TestSurfaceCancellationAndRecovery`, `TestSurfaceCaptureLimit`, `TestSurfaceWorkdirRejectsSymlink`, `TestCandidateDiffLifecycle`, `TestCandidatePublicationFailure`, `TestBaselineCLI` and `TestSnapshotValidation`. Approval tests cover `TestApprovalLifecycle`, `TestApprovalPreviewChanges`, `TestApprovalPublicationFailure`, `TestApprovalMalformedRecords`, `TestApprovalRequiresTTY` and `TestApprovalReviewFlow`.

## Unresolved extractor cleanup

After a Unix extractor exits, a bounded read-only process-group check detects surviving members even when an exit error masks the output wait limit. Surviving members or inspection errors publish `recovery/owner_lost` and never produce a reusable candidate. Caller interruption still exits `130`, and further extraction is blocked until manual recovery. The runner avoids repeatedly signaling a numeric group ID after wait because the OS could reuse that ID for another group. Deliberately detached processes remain outside the process-group boundary.

## Required baselines in a mode

Opt in by adding `mode_surfaces: {code: [api]}` alongside `modes` check lists. Referenced modes and surfaces must exist, duplicates are rejected, and every mode still needs at least one check. Declaring a surface or enabling a pack does not make approval mandatory on its own.

`status`, Stop and pre-push require each selected surface to have both a fresh candidate and an approved, unchanged baseline. Missing, stale, busy, malformed and unapproved evidence cannot pass. These commands never extract candidates or approve changes. Run `naru baseline extract api`, inspect `naru baseline diff api`, and then explicitly review and approve the intended change.

Reports with required surfaces switch to schema 3 and add `surfaces` rows carrying state, input digest, candidate digest and baseline revision, while check-only reports stay on schema 2. JSON, text and Markdown outputs share one evaluation. Stop keeps its documented `NOT VERIFIED` escape and selected mode, and surface progress updates the Stop repetition fingerprint. Pre-push always evaluates `default_mode` and blocks on `NOT VERIFIED`. Locks protect individual resources without providing a global filesystem snapshot, and policy violation reduction remains a separate workflow.
