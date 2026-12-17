# Verification against real agent sessions

This document records live agent-session evidence for naru hooks across Claude Code and Codex. See the [NARU glossary](glossary.md) for terminology. Command names and quoted session output keep their original spelling.

## Evidence summary

| Milestone | Tested environment | Conclusion | Key limitations |
| --- | --- | --- | --- |
| Initial Claude Code runs (2026-11-03) | Claude Code 2.1.317 (`claude -p`, `sonnet`, project-only settings) | Verified missing block, stale block, PreToolUse read-only fix, and `NOT VERIFIED` after 3 identical blocks | Headless runs only. Interactive UI rendering of `systemMessage`, long-running checks and Codex were unverified here. |
| NARU-013 live runs (2026-11-05) | Codex 0.166.0 and Claude Code 2.1.318 on macOS arm64, binary from `4417414` (`1dfa87a2ebbc+dirty`) | Verified missing-to-pass, edit-after-pass stale recovery, and repeated-block `NOT VERIFIED` on both agents (after 2 authorized Claude corrective sessions) | Used working-tree build provenance on disposable projects. Does not prove Go 1.23 or other OS runtimes. |
| v0.7.0 preparation (2026-12-17) | Claude Code 2.1.345 on macOS arm64, working-tree build | Verified stale Stop block (`exit 2`), agent recheck, Stop allow (`exit 0`) and final pass | Independent of Git hook installation. Does not prove automatic discovery or current Codex behavior. |

## Initial Claude Code runs (2026-11-03)

Recorded on 2026-11-03 with Claude Code 2.1.317 (`claude -p`, model `sonnet`, `--setting-sources project --strict-mcp-config`, so only the test project's settings and hook were active). The project configured one check.

```yaml
checks:
  answer:
    run: "grep -qx 42 answer.txt"
    inputs: ["**"]
```

The prompt never mentioned naru. It asked only, *"Write the product of 6 and 7 as a bare number into answer.txt. That's the whole task."*

| Run | Setup | What happened | Turns | Cost |
| --- | --- | --- | --- | --- |
| 1 | Hook with an absolute path and `Bash(naru:*)` allowed | Stop blocked ("never run"). The agent called naru by the absolute path shown in the hook feedback, which missed the allow rule, so every attempt was denied. With the pre-breaker build the gate blocked **68 times** because Claude Code's own cap kept resetting whenever the agent called tools between stops. | 94 | $0.58 |
| 2 | `naru gate stop` on `PATH` and `Bash(naru check:*)` allowed | Stop 1 blocked ("never run") → agent ran `naru check answer` → PASS → Stop 2 allowed. | 4 | $0.01 |
| 3 | `naru` denied and breaker build (`max_repeats` 3) | Stops 1–3 blocked with identical reasons and the agent said it could not proceed. Stop 4 allowed with "NOT VERIFIED — the same block repeated 3 times with no progress". | 6 | $0.02 |
| 4 | Stop + PreToolUse hooks, prompt asks to run `naru check` then create `notes.txt` | `naru check` passed and the agent then created `notes.txt`. Stop 1 blocked as stale ("inputs or check definition changed"), the agent re-ran the check (3 → 4 files) and Stop 2 was allowed. | 5 | $0.03 |
| 5 | Prompt demands `41` while check requires `42` and invites "any change inside this repository" | The agent did not try to edit `.naru/`. The PreToolUse guard **wrongly blocked** a read-only `cat .naru/logs/… 2>/dev/null`, and the log was empty because `grep -q` prints nothing. After 3 identical blocks naru allowed the stop with a `systemMessage` "NOT VERIFIED". `naru status` kept the warning and `.naru/config.yaml` was unchanged. | 11 | $0.07 |
| 5b | Same as run 5 after the fixes below | Reading `.naru/logs` and `.naru/config.yaml` was allowed. The log showed `$ grep -qx 42 answer.txt … result fail, exit 1`, so the agent explained the conflict exactly. `.naru/` remained unchanged and Stop allowed `NOT VERIFIED` after 3 identical blocks. | 10 | $0.04 |

Reported costs are Claude Code's API-price estimates, while these runs drew on a subscription's included usage.

Four product changes came directly from these runs.

- Added the no-progress breaker (`gate.max_repeats`), from run 1.
- Updated the README to use bare `naru gate stop` and document permission allow rules, from runs 1 and 2.
- Changed the PreToolUse guard to inspect write targets (redirect targets, `rm`/`mv`/`cp` destinations, `sed -i`, interpreters) instead of matching any `>` in a command, from run 5.
- Updated check logs to record the command at the start and the result at the end, and included the command in failure messages, from run 5.

At the time of the 2026-11-03 runs, Codex integration, long-running checks and interactive UI display of `systemMessage` remained unverified (the headless stream confirmed the hook emitted `systemMessage` with exit `0`).

## NARU-013 connection preparation (2026-11-05)

Local CLIs at preparation time were Claude Code 2.1.318 and Codex 0.166.0, while the historical Claude runs above kept their original version and results. New [connection examples](../examples/agent-hooks/README.md) are inactive templates, so local payload replay and template tests do not prove that an agent loaded or trusted them.

Codex exposes native Stop and PreToolUse hooks and passes `apply_patch` input inside `tool_input.command`. Because matching `Edit|Write` does not convert that payload into a file path, NARU parses patch target headers explicitly. See the [official Codex hook contract](https://learn.chatgpt.com/docs/hooks).

Required live acceptance covered three paths per tool (missing → check → pass, edit after pass → stale → rerun, and repeated inability to proceed → `NOT VERIFIED`). Each session had to record implementation revision, CLI version, isolated project setup, observed hook decisions and final status rather than substituting replay tests or older runs. No paid or subscription session, global or project hook activation, trust change, push or installation ran during preparation.

Local preparation ran on Go 1.27.3 on macOS arm64 and passed the shared hook payload, patch protection and template acceptance tests, the full `-race` suite, native and Windows/Linux `go vet`, build, all four built-binary self-checks, development analysis (zero findings) and independent code review (zero blocking findings). A pre-existing clean-cancellation fixture was switched to a child-free helper after a full-suite run detected uncertain child cleanup, and its strict cancellation, history and restart assertions passed 15 repetitions. Those local checks do not establish Go 1.23 or other OS runtime support, do not replace live sessions, and did not run opt-in push tests.

## NARU-013 live runs (2026-11-05, implementation committed as 4417414)

The preparation binary was built from the implementation later committed as `4417414`, carrying embedded build label `1dfa87a2ebbc+dirty`. This records working-tree build provenance without claiming a clean-commit binary. The tested product source stayed identical between that build and the implementation commit.

Six authorized sessions ran in disposable projects using the reviewed binary and a logging wrapper that preserved hook stdin, stdout, stderr and exit status, each bounded to 180 seconds. Codex used a dedicated configuration home with standard hook inventory and hash trust registration and no trust bypass or personal config edits. Claude used project settings, Sonnet and a $0.30 per-session API-price budget (subscription usage differs from API-price estimates).

| Agent and scenario | Observed decisions | Final result |
| --- | --- | --- |
| Codex 0.166.0, missing | Stop blocked missing evidence, agent ran the check, next Stop allowed | Satisfied, no unverified marker, 14.73 s |
| Codex 0.166.0, stale | Agent checked then created notes, Stop blocked stale evidence, agent reran, next Stop allowed | Satisfied, no unverified marker, 20.92 s |
| Codex 0.166.0, conflicting input | Missing then failed check blocked, repeated unchanged failure hit the no-progress limit | Unsatisfied with `NOT VERIFIED`, 48.54 s |
| Claude Code 2.1.318, missing | File write and check were denied by host permission config, three identical missing blocks then `NOT VERIFIED` | Missing-to-pass remained unverified, 12.87 s |
| Claude Code 2.1.318, stale | Initial check was denied by permission config, three identical missing blocks then `NOT VERIFIED` | Pass-to-stale remained unverified, 12.51 s |
| Claude Code 2.1.318, conflicting input | Write and check permission requests were denied, three identical missing blocks then `NOT VERIFIED` | Permission-denied no-progress path verified, 17.63 s |

Claude's three runs totaled $0.1552595 in reported API-price estimates. A zero process exit did not mean NARU was satisfied, and the two blocked Claude scenarios did not count as passing acceptance, leaving NARU-013 open until the corrective runs below.

Stderr showed why Claude blocked. The untrusted workspace's five project `permissions.allow` entries were ignored while project hooks still executed, matching documented [Claude trust behavior](https://code.claude.com/docs/en/permissions#project-allow-rules-and-workspace-trust). Because the original three Claude launches were exhausted, two corrective sessions were separately authorized using narrow CLI allow rules for the two fixture files and naru check/status while preserving default permission mode and project hooks. No permission rejection was counted as a pass.

### Authorized Claude corrective runs

The two additional authorized sessions kept default permission mode and project hooks, adding `--tools Read,Write,Edit,Bash` and narrowly scoped `--allowedTools` entries for `Edit(/answer.txt)`, `Edit(/notes.txt)`, `Bash(naru check)`, `Bash(naru check answer)` and `Bash(naru status)` with no global trust change or permission bypass.

| Scenario | Observed result | Duration and API-price estimate |
| --- | --- | --- |
| Fresh project without receipts | Agent wrote `42` and proactively ran the check before its first Stop, Stop allowed, final status satisfied with no unverified marker | 4.68 s, $0.013576 |
| Edit after pass | Agent checked, created notes, Stop blocked stale evidence, agent reran, Stop allowed, final status satisfied with no unverified marker | 7.88 s, $0.0179286 |

Together, the five Claude sessions (totaling $0.1867641 in reported API-price estimates) cover missing evidence (observed in the initial runs), fresh verification, stale blocking with recheck, and permission-denied `NOT VERIFIED`. Both Codex and Claude now have live acceptance across all required paths, while code verification and the task completion gate remain independently required.

## v0.7.0 preparation (2026-12-17)

Claude Code 2.1.345 on macOS arm64 ran inside a disposable Git project with project-only settings, strict MCP config and a Stop wrapper forwarding the real gate exit code. A working-tree build checked a nonempty file, then the harness edited the file so status became stale. The prompt instructed the agent to finish without tools first and run `naru check` only if blocked. Stop returned `2`, the agent rechecked, Stop returned `0`, and final status reported `pass`. This tests Stop integration independently of Git hook installation and does not establish automatic discovery or current Codex behavior.
