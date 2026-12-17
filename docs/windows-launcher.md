# Native Windows launcher

NARU-067 (W1) introduced an internal Windows amd64 launcher with creation-time Job List ownership while leaving product callers unchanged. NARU-069 (W2) connected both checks and extractors on Windows amd64 to that launcher in v0.4.0. Historical W1 results certify only the unwired launcher snapshot, while product integration has its own acceptance record. Neither cross-platform `go vet` nor the earlier Job Object feasibility test counts as native acceptance.

## Summary

| Milestone | Verified source and run | Environment | Key boundary |
| --- | --- | --- | --- |
| W2 product integration (2026-12-07) | `834fddf` ([verified snapshot](windows-verification.md#verified-w2-snapshot--2026-12-07)), 182 product + 395 launcher executions | Windows amd64, Go 1.23.12 | POSIX `sh` required, 5s natural drain and 5s disposal ceilings, generated console events only (no physical keyboard Ctrl-C), not a hostile-process sandbox |
| W1 unwired launcher (2026-12-01) | `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` ([run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520)), 95 leaves / 395 executions / 444 pairs | Windows Server 2025 amd64, Go 1.23.12 | Unwired preparatory launcher, handles flat at 114 and goroutines at 2 across 32 warmed rounds |

## Product integration (W2)

The [verified 2026-12-07 snapshot](windows-verification.md#verified-w2-snapshot--2026-12-07) at `834fddf` passed all 182 product and 395 retained launcher executions on native Windows amd64 Go 1.23.12. That evidence binds strictly to that source, and later documentation or task-metadata commits do not change its identity.

Both check and extractor callers pass the captured environment, resolved shell path, working directory, arguments and finite stdin into the owned launcher, with no `exec.Cmd.Run` fallback on Windows amd64. Other platforms retain their existing execution and recovery behavior, and Windows still requires POSIX `sh`.

### Completion facts and recovery rules

- Completion separates actual exit status, native or transport errors, natural completion and cleanup certainty. Known unsigned DWORD exit codes are preserved (including `259`), while unknown exit status uses `-1`. Zero-valued facts never yield a pass, and genuine launch, wait, exit-read, copy or release errors block base success. An empty job with unfinished transport counts as an error without asserting lost ownership.
- Both natural drain and forced disposal keep five-second ceilings. Remaining job members at natural-drain expiry record `process_incomplete`, blocking verified success even after disposal succeeds. Checks then record unreadable inputs with no after digest, and extractors publish no ready snapshot.
- Confirmed cleanup paired with durable terminal state allows a fresh retry without moving current authority. Uncertain cleanup records `owner_lost`, which (along with abandoned `running` records) still requires inspected manual recovery. Historical records gain no retroactive ownership guarantee.
- Cleanup runs before after-input observation, and incomplete or uncertain execution skips that observation. Parent cancellation takes precedence over output limits, configured timeouts and other completion errors, while cleanup uncertainty remains an independent recovery condition.
- Configured timeout stops at launcher completion so filesystem observation never counts as command runtime. Both passing and failing observations sample parent cancellation immediately before publication, and post-publication cancellation cannot rewrite saved history. Failed checked output never passes, and failed log write/sync/close or terminal storage retains `running` authority without claiming durable cancellation. Joined errors preserve interruption, observation and publication causes.

Schema 2 allows `process_incomplete` under the supported before/after policies only with unreadable inputs and null after evidence. The immediate pre-W2 binary rejects `process_incomplete` as invalid evidence without falling back to legacy success, while unknown policies stay a separate unsupported-contract failure. See [execution records](execution-records.md) and the [W2 acceptance procedure](windows-verification.md#windows-product-acceptance-w2). Neither generated console events nor cross-platform `go vet` verify physical keyboard Ctrl-C, and arbitrarily slow writers can still delay joined return past bounded native cleanup because this launcher is not a hostile-process sandbox.

## Predecessor boundary

Implementation reconciled against closed NARU-066 commit `0dfce85387c4480f919931ba1ed7bfe0a0abf35c` (tree `0779ef468c6f94108bc45124167a0f7aac0d0376`, closed by `416472facfef3db996a678d011780245b141d599`). `observation.Context` holds the captured `Env`, process OS and architecture. Check and surface observers reuse that capture for before-run observation and capture fresh context for after and current observations, rejecting declared-name ambiguity before launch normalization. At the W1 predecessor boundary both product callers still used `exec.Cmd`, and their context acceptance stayed in the native workflow.

`shellLaunchSpec` accepts an explicit environment and finite stdin bytes without recapturing the child environment. Transport preparation follows Go 1.23's last-value Windows deduplication (`strings.ToLower`), keeps special drive entries and inserts explicit `SYSTEMROOT=` when absent (using `EqualFold` for `SYSTEMROOT` presence). Shell lookup uses controller `PATH`/`PATHEXT` with standard `ErrDot` rules, keeping executable path and `argv[0]` separate and passing the configured script as one `-c` argument. See Go 1.23.12's [environment implementation](https://github.com/golang/go/blob/go1.23.12/src/os/exec/exec.go) and [Windows path/argv implementation](https://github.com/golang/go/blob/go1.23.12/src/syscall/exec_windows.go).

## Ownership and completion

`runWindowsShell` creates one unnamed, noninheritable kill-on-close Job Object and assigns the shell at creation through a `STARTUPINFOEXW` Job List with an explicit Handle List and suspended initial thread. Membership and cancellation are checked before resume, with no post-spawn assignment, breakaway flag, hidden-console flag, job-handle duplication, helper executable role or uncontained fallback.

Only the required duplicated standard handles are inheritable, with inheritance cleared explicitly on Windows `os.Pipe` originals. Original child ends close after duplication, and duplicate controller ends close after process creation and attribute teardown. Combined output uses one pipe and copy path, while separate output uses two. The launcher closes finite request stdin to signal EOF and leaves caller writers caller-owned.

The returned struct tracks creation, native DWORD exit status, native operation errors, per-stream progress and errors, cleanup proof, drain decisions and release errors separately. A zero value, exit code, successful termination call or nil aggregate error never suffices as completion proof. Exit `259` is valid once the process handle has signaled, and high DWORD values preserve all 32 unsigned bits.

### Natural drain, forced disposal and I/O joining

- The first observation that the shell handle signaled starts a five-second natural drain requiring the exact job (including descendants and console hosts) to empty and transport to finish. If members remain at expiry, the launcher latches `ProcessIncomplete` so later emptiness can prove disposal without restoring natural completion. An empty job with unfinished output latches transport expiry without asserting surviving processes. Neither flag alters receipt schemas or reasons in W1.
- Forced disposal gets its own five-second deadline fixed before requesting job termination and independent of the execution context. Confirmed cleanup requires both a signaled shell and exact-job accounting with zero active members. Any failed wait, accounting query, termination or ownership check stays uncertain even if a later query succeeds. Exit-read failure keeps exit status unknown while still allowing confirmed cleanup, and handle-close errors remain visible. Closing the job after the observation budget acts as fallback cleanup rather than retrospective proof.
- Native monitoring relies on synchronous zero-duration waits and accounting queries so no native wait remains live when handles close, running independently of output copying. Copy loops avoid optimized paths that could hold pipe references across `Write`. All native cleanup completes before final copy joins, and every copy worker joins before returning. Because a stalled writer can delay return indefinitely, neither five-second window bounds total API return time. The launcher writes no diagnostics to shared writers.

## Native acceptance and finite budgets

The [independent manifest](../scripts/windows-launcher-w1-manifest.json) defines 9 families and 95 named leaves. The [validator/runner](../scripts/windows_launcher_manifest.py) verifies exact package-qualified run/pass counts and event ordering, rejecting missing families or leaves, duplicate or inconsistent sequences, extra cases, skips, failures, truncated JSON and nonzero exits. Every repeated invocation must execute each selected leaf once so duplicates cannot hide a missing run. Portable negative tests use synthetic validator inputs rather than native evidence.

| Batch | Mandatory leaves | Invocations per leaf | Package timeout |
| --- | ---: | ---: | ---: |
| Ordinary | 95 | 1 | 5,220 seconds |
| Foreground controls | 2 | 10 | 620 seconds |
| Startup/cancellation/deadline | 5 | 10 | 1,370 seconds |
| Controller death | 5 | 10 | 2,870 seconds |
| Setup/rollback | 18 | 10 | 4,620 seconds |

Alongside 9 top-level ordinary tests and 10 top-level runs per repeated batch, the suite requires 395 leaf executions and 444 run-pass pairs. Three nesting and host-denial leaves stay mandatory once and are excluded from rollback repetition. Churn runs 32 fixed warmup rounds followed by 32 measured rounds (each exercising success, duplicate-handle rollback, resume rollback and cancellation). All transport joins, warmed handles stay within a four-handle allowance for runtime console/poll bookkeeping, and copy workers allow zero growth. Warmup uses a separate 30-second execution deadline plus 10 seconds for cleanup and assertions without repeating for a favorable baseline. Raw output logs initial, baseline and final handles plus thread-creation counts (diagnostic only, never widening the handle allowance).

Manifest budgets allocate 10 seconds startup, 5 seconds natural drain, 5 seconds cleanup and 5 seconds joining/assertions per ordinary case, adding 20 seconds for handshakes and the fixed 10-second protected window on death cases. Churn reserves `32 * 4 * 20` seconds plus 40 seconds for warmup, each batch adds 120 seconds for compilation, and the runner adds a 30-second command margin. Total batch time is 14,850 seconds, giving a workflow timeout of `ceil(14850 / 60) + 15 = 263` minutes (retaining 15 minutes for existing acceptance) without changing any five-second assertion or protected window.

In the blocked-writer test, the fixture acknowledges entry into `Write`, cancels, confirms retained descendants exited and reads native cleanup facts before unblocking the writer, ensuring the later join never erases cancellation or transport expiry facts.

Every controller-death test runs this launcher with real `sh`, pausing the sole owner before ordinary job termination or close. The harness holds acknowledged live process handles for every exact job member (including console hosts) while holding no job handle, checks child and grandchild identities against that list, leaves at least 30 seconds of safety lifetime before intentional controller exit, and observes termination across one fixed 10-second window before any fallback disposal. Fixtures never watch parent death or exit on pipe closure, keeping output open without further writes, while controller exit and unrelated-process survival are verified independently.

Run the native W1 suite only with the approved Go 1.23.12 Windows amd64 toolchain.

```powershell
$env:GOTOOLCHAIN = 'local'
python -B -m unittest discover -s scripts -p test_windows_launcher_manifest.py
python -B scripts/windows_launcher_manifest.py run --output-dir "$env:TEMP/windows-launcher-w1"
```

The workflow archives source commit, tree and worktree state, native tool and shell details, expanded package-qualified obligations, raw JSON events, batch commands/counts and failure reports. Native CI and exact-source review are mandatory before W1 closes, while keyboard Ctrl-C and W2 publication lie outside this preparatory layer.

## Initial native regression

The first exact-source run at `e461b006f06a835c6bb15e0c42f8f050cbb05333` ([Windows run 46601727923](https://github.com/Chaebin-Park/naru/actions/runs/46601727923)) failed in the ordinary batch for two reasons. Fixture subprocess arguments omitted Go's `--` flag terminator so children exited before entering fixture roles, and the inheritance observer looked up `CompareObjectHandles` in `Kernel32` instead of its documented [KernelBase export](https://learn.microsoft.com/en-us/windows/win32/api/handleapi/nf-handleapi-compareobjecthandles). Both defects were fixed while keeping all ABI, context, I/O, lifetime and inheritance tests mandatory.

The follow-up run at `d3d43341c7c442fed7819a95feb77fb0f01bdbc3` ([Windows run 46603352540](https://github.com/Chaebin-Park/naru/actions/runs/46603352540)) passed 94 of 95 ordinary leaves, failing only on churn where handles rose from 102 to 108 after one warmup round while goroutines stayed at 2. That single failure could not distinguish runtime initialization from a handle leak, motivating the fixed full-workload warmup and thread diagnostics above without relaxing the four-handle allowance.

## Verified W1 snapshot — 2026-12-01

Implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` (tree `e4e759d686430ad6434f000ee735eb90d7c929db`) passed [native Windows run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520) on Windows Server 2025 with Go 1.23.12 (`windows/amd64`). Independent counting of all five raw event batches matched the frozen obligations with zero skips or failures, covering 95 ordinary leaves plus 30 selected leaves repeated 10 times for a total of 395 leaf executions and 444 top-level/leaf run-pass pairs.

After 32 fixed warmup rounds, 32 measured rounds held handles constant at 114 before and after with goroutines unchanged at 2 (initial handles were 87, thread-creation records were `6/9/9` before warmup, at baseline and after measurement, and the four-handle allowance stayed unchanged). This confirms the warmed workload stayed within budget without identifying the root cause of the earlier run's handle increase.

The same commit passed the local task gate, fresh analysis with zero findings, [Linux minimum/current Go](https://github.com/Chaebin-Park/naru/actions/runs/46604716540), [Web CI](https://github.com/Chaebin-Park/naru/actions/runs/46604716698) and independent source review with zero remaining findings (dedicated LSP/AST review tooling was unavailable). NARU-067 closed at `e85e435844332f406ad847ba1da5040f22c56c55`. Because this snapshot was unwired, its evidence does not certify W2 product activation, physical keyboard Ctrl-C or changes to published v0.3.0 support.
