# Native Windows launcher

NARU-067 (W1) introduced this launcher without connecting it to product callers.
NARU-069 (W2) connects both checks and extractors on Windows amd64 in the
development version. The historical W1 results below certify the named launcher
snapshot; product integration has separate acceptance requirements. Cross-vet
and the earlier Job Object experiment do not constitute native acceptance.

## Product integration (W2)

The [verified 2026-12-07 snapshot](windows-verification.md#verified-w2-snapshot--2026-12-07)
at `834fddf` passed all 182 product and 395 retained launcher executions on
native Windows amd64 Go 1.23.12. This evidence belongs to that source;
later documentation or task-metadata commits do not change its identity.

Both callers provide the captured environment, resolved shell path, workdir,
arguments and finite stdin to the owned launcher. There is no `exec.Cmd.Run`
fallback on Windows amd64. Other platforms retain their existing process
execution and conservative recovery rules. Windows still requires POSIX `sh`.

Completion separates actual exit status, native/transport errors, natural
completion and cleanup certainty. A known unsigned DWORD is retained, including
259; unknown exit status is -1. Zero-valued facts cannot produce a pass. Genuine
launch, wait, exit-read, copy or release errors prevent base success. An empty
job with unfinished transport is an error, without asserting lost ownership.

The natural drain and forced-disposal windows each remain five seconds. If job
members remain at natural-drain expiry, `process_incomplete` prevents verified
success even after disposal is confirmed. Checks store unreadable inputs with
no after digest; extractors cannot publish a ready snapshot. Confirmed cleanup
and durable terminal state permit a fresh run without moving current authority.
Uncertain cleanup uses `owner_lost`; it and abandoned `running` records still
require inspected manual recovery. Historical records receive no new ownership
guarantee.

Cleanup precedes after-input observation. Incomplete or uncertain execution
skips that observation. Parent cancellation takes precedence over output limits,
configured timeout and other completion errors; cleanup uncertainty remains an
independent recovery condition. The configured timeout is fixed at launcher
completion, so filesystem observation time does not become command runtime.
Both successful and failed observation reach a final parent-cancellation sample
immediately before publication. Later cancellation cannot rewrite a published
record. Failed checked output cannot become pass; failed log write/sync/close or
terminal storage retains running authority and cannot claim durable cancellation.
Joined errors preserve interruption, observation and publication causes.

Schema 2 accepts `process_incomplete` under both supported before/after policies
only with unreadable inputs and null after evidence. The immediate predecessor
rejects that reason as invalid evidence; it must not fall back to legacy success.
Unknown policies remain a separate unsupported-contract case. See
[execution records](execution-records.md) and the
[W2 acceptance procedure](windows-verification.md#windows-product-acceptance-w2).
Neither generated console events nor cross-platform vet establish actual
keyboard Ctrl-C behavior. Arbitrarily delayed writers can still delay joined
return after the bounded native cleanup; this is not a hostile-process sandbox.

## Predecessor boundary

The implementation was reconciled against closed NARU-066 implementation
`0dfce85387c4480f919931ba1ed7bfe0a0abf35c`, tree
`0779ef468c6f94108bc45124167a0f7aac0d0376`, closed by
`416472facfef3db996a678d011780245b141d599`. `observation.Context` retains the
captured `Env`, process OS and architecture. The check and surface observation
functions receive that capture for the before observation and capture fresh
context for after/current observations. Declared-name ambiguity is rejected
before launch normalization. At the W1 predecessor boundary the two product
callers used `exec.Cmd`; their context acceptance remains in the native workflow.

The new `shellLaunchSpec` takes an explicit environment and finite stdin bytes.
It never recaptures the child environment. Transport preparation supplies
Go 1.23's last-value Windows deduplication, special drive entries and an explicit
empty `SYSTEMROOT` when absent. Its key comparison uses `strings.ToLower`;
`SYSTEMROOT` presence uses the separate `EqualFold` rule. Shell lookup uses
controller `PATH`/`PATHEXT` and standard `ErrDot` controls. Executable path and
`argv[0]` remain separate; the configured script remains one `-c` argument.
See the pinned [environment implementation](https://github.com/golang/go/blob/go1.23.12/src/os/exec/exec.go)
and [Windows path/argv implementation](https://github.com/golang/go/blob/go1.23.12/src/syscall/exec_windows.go).

## Ownership and completion

`runWindowsShell` creates one unnamed, noninheritable kill-on-close job. A
`STARTUPINFOEXW` Job List assigns the shell at creation, with an explicit Handle
List and suspended initial thread. Membership and cancellation are checked
before resume. There is no postspawn assignment, breakaway flag, hidden-console
flag, job-handle duplication, helper executable role or uncontained fallback.

Only the required standard-handle duplicates are inheritable. Windows
`os.Pipe` originals have inheritance explicitly cleared. Original child ends
close after duplication; duplicate controller ends close after creation and
attribute destruction. Combined output has one pipe and copy path; separate
output has two. The launcher closes finite request stdin to deliver EOF.
The caller's writers remain caller-owned.

The result keeps creation, native DWORD exit status, native operation errors,
per-stream progress/errors, cleanup proof, drain decisions and release errors
separate. A default value, exit code, successful termination request or nil
aggregate error is not completion evidence. Exit `259` is valid after the
process handle signals. A high DWORD retains all 32 unsigned bits.

The first successful shell-signaled observation starts a five-second natural
drain. The exact job must become empty, including descendants and console hosts,
and transport must complete. If an empty job has not been observed before expiry, latch the internal
`ProcessIncomplete` fact. Late emptiness can prove disposal but cannot restore
natural completion. An empty job with unfinished output latches transport
expiry without asserting surviving processes. Neither fact changes any receipt
schema or reason in W1.

Forced disposal has its own five-second deadline, fixed before requesting job
termination and independent of the execution context. Cleanup confirmation
requires both a signaled shell and successful exact-job accounting with zero
active members. Failed waits, accounting, termination or ownership checks remain
uncertain even if later observations succeed. Exit-read failure separately
retains unknown status while allowing confirmed cleanup. Handle-close errors
remain visible. Closing the job after the observation budget is a fallback,
never retrospective proof.

Native monitoring uses synchronous zero-duration waits and accounting queries,
so no outstanding native wait exists when handles close. It proceeds independently
of output copying. Copy loops avoid optimized methods that might retain pipe
references across an application's `Write`. All native cleanup precedes the
final copying join; every copy worker joins before return. An arbitrary writer
can still delay total return indefinitely. Neither five-second interval is a
total API-return bound. The launcher emits no diagnostics through shared writers.

## Native acceptance and finite budgets

The [independent manifest](../scripts/windows-launcher-w1-manifest.json) contains
nine families and 95 named leaves. The [validator/runner](../scripts/windows_launcher_manifest.py)
requires exact package-qualified run/pass counts and valid event ordering. It
rejects missing families/leaves, duplicate or inconsistent sequences, extra
cases, skips, failures, truncated JSON and nonzero test exits. Each repeated
family invocation must contain every selected leaf exactly once; aggregate
counts cannot hide a missing invocation behind a duplicate. Its portable
negative tests use synthetic validator input, not claimed native evidence.

| Batch | Mandatory leaves | Invocations per leaf | Package timeout |
| --- | ---: | ---: | ---: |
| Ordinary | 95 | 1 | 5,220 seconds |
| Foreground controls | 2 | 10 | 620 seconds |
| Startup/cancellation/deadline | 5 | 10 | 1,370 seconds |
| Controller death | 5 | 10 | 2,870 seconds |
| Setup/rollback | 18 | 10 | 4,620 seconds |

The ordinary batch also requires nine top-level tests; each repeated batch
requires ten runs/passes of its corresponding top-level test. This totals 395
mandatory leaf executions and 444 test run/pass pairs. The three nesting and
host-denial leaves remain mandatory once and are excluded from rollback
repetition. Churn has 32 fixed warmup rounds followed by 32 measured rounds, each including success,
duplicate-handle rollback, resume rollback and cancellation. All transport must
join; the warmed handle allowance remains four for runtime console/poll
bookkeeping, with no allowed growth in copy workers. Warmup has a separate
30-second execution deadline and reserves another ten seconds for cleanup and
assertions. It never repeats until a favorable baseline is obtained. The raw
output records initial/baseline/final handles and thread-creation records;
thread growth is diagnostic only and cannot increase the handle allowance.

Budgets are explicit in the manifest. Each ordinary case has ten seconds of
startup allowance, five seconds each for natural drain and cleanup, and five
seconds for joining/assertions. Death cases additionally reserve twenty seconds
for handshakes and the fixed ten-second protected observation. Churn reserves
32 × 4 × 20 seconds plus forty seconds for warmup. Each batch reserves 120 seconds for compilation and the
runner adds a 30-second command margin. Together the batches allow 14,850
seconds; the workflow timeout is `ceil(14850 / 60) + 15 = 263` minutes, retaining
the prior fifteen minutes for existing acceptance. These conservative outer
ceilings do not change the five-second assertions or protected windows.

The blocked-writer case acknowledges entry into `Write`, cancels, observes
retained descendants terminate and receives the launcher's native cleanup facts
before releasing the writer. The later join cannot erase the cancellation or
transport expiry facts.

Every controller-death case uses this launcher and the real shell. The sole
owner pauses before every ordinary job termination and job close. The harness
retains and acknowledges live process witnesses for every exact job member,
including console hosts, but never a job handle. It checks the known child and
grandchild identities against that list. At least thirty seconds of fixture
safety lifetime remain when intentional controller termination begins. One
fixed ten-second window observes termination before any release or fallback
disposal. Fixtures neither monitor parent death nor exit on pipe closure; open
output is retained without later writes. The controller's intentional exit and
unrelated-process survival are checked independently.

Run the native suite only with the existing approved Go 1.23.12 Windows amd64
toolchain:

```powershell
$env:GOTOOLCHAIN = 'local'
python -B -m unittest discover -s scripts -p test_windows_launcher_manifest.py
python -B scripts/windows_launcher_manifest.py run --output-dir "$env:TEMP/windows-launcher-w1"
```

The workflow retains source commit/tree and worktree status, native tool and shell details, expanded
package-qualified obligations, raw JSON events, batch commands/counts and any
failure report. Native CI execution and exact-source review are required before
W1 can close. Actual keyboard Ctrl-C evidence and W2 publication behavior are
outside this preparatory change.

## Initial native regression

The first exact-source run at `e461b006f06a835c6bb15e0c42f8f050cbb05333`
([Windows run 46601727923](https://github.com/Chaebin-Park/naru/actions/runs/46601727923))
failed in the ordinary batch. The fixture's private arguments lacked Go's `--`
flag terminator, so subprocesses exited before entering their fixture roles.
The inheritance observer also looked up `CompareObjectHandles` in Kernel32;
the documented [export is KernelBase](https://learn.microsoft.com/en-us/windows/win32/api/handleapi/nf-handleapi-compareobjecthandles).
The fixture now terminates flag parsing and resolves that procedure before
importing any observation handle. Existing native ABI, context, I/O, lifetime
and inheritance cases remain mandatory regression checks; no failed or missing
case was accepted as evidence. The final exact-source result is recorded below.

The follow-up at `d3d43341c7c442fed7819a95feb77fb0f01bdbc3`
([Windows run 46603352540](https://github.com/Chaebin-Park/naru/actions/runs/46603352540))
passed 94 of the 95 ordinary leaves. Churn alone failed: handles increased from
102 to 108 after one warmup round, with goroutines unchanged at two. This does
not establish whether the extra handles are runtime initialization or an owned
resource leak. The fixed full-workload warmup and thread diagnostics above make
that boundary observable without relaxing the allowance.

## Verified W1 snapshot — 2026-12-01

Implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce`, tree
`e4e759d686430ad6434f000ee735eb90d7c929db`, passed
[native Windows run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520)
on Windows Server 2025 with Go 1.23.12 windows/amd64. All five raw event batches
were independently counted against the frozen pre-implementation obligations:
95 ordinary leaves plus 30 selected leaves repeated ten times, totaling 395
leaf executions and 444 top-level/leaf run-pass pairs, with zero skips or
failures. The workflow artifact records the exact clean source and tools.

After 32 fixed warmup rounds, 32 measured success/failure/cancellation rounds
retained 114 handles before and after, with goroutines unchanged at two. Initial
handles were 87; thread-creation records were 6/9/9 before warmup, at baseline
and after measurement. The four-handle allowance was unchanged. This proves
the measured warmed workload stayed within its resource budget; it does not
identify the cause of the earlier source's handle increase.

The same implementation passed the full local task gate, fresh analysis with
zero findings, [Linux minimum/current Go](https://github.com/Chaebin-Park/naru/actions/runs/46604716540)
and [Web CI](https://github.com/Chaebin-Park/naru/actions/runs/46604716698).
Independent source review reported zero remaining findings; dedicated LSP/AST
review tooling was unavailable. NARU-067 closed at
`e85e435844332f406ad847ba1da5040f22c56c55`. Later documentation and task metadata
commits do not change which implementation these native results certify.

This verified W1 snapshot was unwired. Its results do not certify W2 product
activation or actual keyboard Ctrl-C; v0.3.0 behavior and support claims are
unchanged.
