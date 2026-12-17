# Cancellation recovery verification (NARU-033)

This record preserves NARU-033's Unix process-group investigation and verification evidence. The Windows amd64 integration introduced in NARU-069 separates confirmed owned-job cleanup from uncertain ownership, covered in the [current completion contract](windows-launcher.md#product-integration-w2) and [execution records](execution-records.md#incomplete-windows-process-completion). Existing `owner_lost` and abandoned `running` records still require manual recovery, and the older Unix evidence below does not certify Windows integration.

## Summary

| Aspect | Detail |
| --- | --- |
| Conclusion | After command wait, Unix runners now probe the shell's process group with signal `0` for up to 100ms and require manual recovery whenever absence (`ESRCH`) cannot be established. All six new acceptance tests and a 100-run CPU-load stress test passed after the fix. |
| Tested environment | Go 1.27.3 on macOS arm64. |
| Limitations | Minimum Go 1.23 and Linux/Windows runtimes were not executed here, cross-platform `go vet` is static analysis only, processes escaping the process group stay outside this check, and reused group IDs or slow zombie reaping can conservatively trigger manual recovery. |

## Problem and decision

A shell can exit while a child in its process group still holds inherited output open. Go's command wait can then return an exit error instead of `exec.ErrWaitDelay`, hiding the output wait limit. Previously, the runner treated that failed or cancelled execution as finished and permitted a new run while the child was still alive.

A deterministic regression reproduced that defect on the old code. A shell spawned a child and exited nonzero, yet the saved record retained matched input evidence with no `owner_lost` reason. That reproduction confirms the classification bug without proving the exact process state of the earlier intermittent failure.

After command wait, Unix runners now inspect the original process group with signal `0` for at most 100ms, where only `ESRCH` establishes absence. Surviving members, permission errors or any other uncertainty block restart and require manual recovery. Repeated terminating signals after wait were rejected because the OS can reuse a numeric group ID. This design prevents overlapping runs without promising automatic cleanup of every orphan.

## Acceptance evidence

| Test | Contract |
| --- | --- |
| `TestSurfaceCancellationRecovery` | Cancellation, timeout and nonzero exit with an unaccounted child store recovery, and cancellation preserves interruption |
| `TestCheckCancellationRecovery` | Execution result stays cancelled, timeout or fail while input evidence becomes unreadable with `owner_lost` |
| `TestProcessCleanupUncertainty` | Covers absence, settling, persistent groups and probe errors with no terminating probe signals or invalid group targets |
| `TestCancellationRecoveryAcrossProcess` | A fresh process refuses restart and preserves prior passing history |
| `TestSurfaceCancellationAndRecovery` | Marker-before-fork race ends in recorded cancellation or recovery with no silent restart |
| `TestTimeoutKillsProcessGroup`, `TestCancelKillsCheckAndRecordsCancellation` | Verifies actual child absence or recovery instead of checking a marker scheduled 30 seconds later |

Initial verification ran on Go 1.27.3 on macOS arm64. The old-code nonzero-exit regression failed before the fix, all new acceptance tests passed afterward, and the runner suite passed with `-race`. A 100-run surface cancellation stress test running two owned CPU-load processes also passed, with the harness terminating and waiting on both load processes. Stress runs provide empirical confidence without proving the fork race is impossible.

Independent read-only review found no production blockers and prompted two test fixes before final validation. The child helper now records its own PID so cleanup works even if its parent dies, and timeout drains use dedicated bounds. Static analysis also flagged test-fixture paths and an unchecked drain error, which were resolved with local path rationale and drain-error logging. Follow-up analysis completed with zero findings.

## Completion evidence and limits

Public acceptance tests are frozen in [the task record](tasks/NARU-033.json). Completion authority rests on the committed implementation and task-gate verification and closure rather than this narrative. Detailed commands, raw logs, analysis findings and commit references live in local task evidence and the project Wiki. The task gate reruns formatting, native `go vet`, `-race` tests, Windows and Linux cross-vet, build and self-checks (including fresh static and vulnerability analysis) on an isolated committed snapshot.

Minimum Go 1.23 and Linux or Windows runtimes were not tested in NARU-033, and cross-platform `go vet` provides static evidence only. Processes that escape their process group fall outside this guarantee. Reused group IDs or delayed zombie reaping can conservatively trigger manual recovery because inspection never signals a potentially reused group to exit. Actual push integration tests, installation, releases and repository-setting changes were outside this task.
