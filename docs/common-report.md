# Common completion report

`status`, Stop and pre-push evaluate the same selected requirements through `status.Evaluate`. Each evaluation captures a single UTC instant for relay validity, while `status.EvaluateAt` lets internal callers compare reports against current files at a supplied timestamp. This gives consistent timing within a report without acting as historical replay or an atomic filesystem snapshot.

## Selecting requirements

Existing `modes` continue to select checks, and every mode must include at least one check. Add `mode_surfaces` or `mode_policy` explicitly when you want surface baselines or policy checks included in a mode.

```yaml
modes:
  code: [test]
  docs: [fmt]
mode_surfaces:
  code: [api]
mode_policy:
  code: true
```

All referenced modes, checks and surfaces must exist, and duplicate surface names are rejected. Enabling a pack or declaring a surface does not require approval on its own. Policy findings and surface baselines remain separate authorities, so requiring `mode_policy` does not require equality approval for its findings surface.

## Shared decision

| Evidence | Satisfied condition | Blocking examples |
| --- | --- | --- |
| Local check | Current terminal passing evidence | Missing, failed, stale, `not-run`, invalid, active or interrupted |
| Human relay | Accepted passing evidence valid at evaluation time, matching current inputs, definition and artifacts | Pending, expired, replayed, changed or invalid evidence |
| Required surface | Current ready candidate matches an approved baseline | Missing candidate or baseline, unapproved legacy snapshot, changed, stale, busy or corrupt |
| Required policy | Compatible clean, known or resolved findings | Missing, `bootstrap-required`, new, stale, busy, corrupt or incomplete |

Known policy findings stay warnings. Resolved findings wait for explicit human approval before shrinking the stored baseline, and any removed finding that returns counts as new and blocks. Evaluation never runs extractors or approves changes.

## Adapter differences

| Adapter | Mode | Common evidence unsatisfied | Common evidence satisfied with `NOT VERIFIED` marker |
| --- | --- | --- | --- |
| `status` text, JSON or Markdown | Explicit flag, environment, stored mode, default | Exit `1` (inspection failures exit `70`) | Exit `0` with a separate warning or marker |
| Stop | Environment, stored mode, default | Blocks initially, with documented D13 repeat escape allowing `NOT VERIFIED` | Clears marker only after verified evaluation and successful state cleanup |
| Pre-push | Default mode only | Exit `1` with no D13 escape | Exit `1` until a verified Stop clears the marker |

`NARU_GATE=off` stays a Stop-only `NOT VERIFIED` escape, and choosing a narrower mode never weakens pre-push. All adapters evaluate the local working tree without guaranteeing the state of every Git ref or replacing clean-checkout CI. Actual push and live agent integration are verified separately.

## Output compatibility and privacy

Check-only reports stay on JSON schema 2. Reports with required surfaces or policy switch to schema 3, preserving check rows and adding `surfaces` and/or `policy`. Surface rows include state plus input, candidate and baseline identifiers. Policy rows expose counts and digests without finding messages or source locations. Relay rows preserve provenance without exposing submitted artifacts.

`status --markdown` renders the same report and exit decision as `--json`, and the two flags are mutually exclusive. Untrusted Markdown table cells are escaped. Surface and policy evidence enter the Stop repetition fingerprint. Locks guard individual resources rather than the whole workspace, so files can change between resources and A→B→A edits remain outside before/after detection.

## Verification map

| Tests | Coverage |
| --- | --- |
| `TestCommonReportIntegration` | Combined relay, baseline and policy requirements, fixed-instant report equality, D13 marker and strict pre-push |
| `TestSurfaceDecisionIntegration` | Missing, unapproved legacy, stale, changed, busy, approved and malformed surface evidence, plus narrowed mode versus pre-push |
| `TestPolicyDecisionIntegration` | Missing, bootstrap, known, stale, resolved, approved reduction, reintroduced and malformed policy evidence |
| `TestRelayWorkflow` | Confirms relay success cannot bypass other required checks or `NOT VERIFIED` |
| `TestReportEvaluationTime` | Acceptance and expiry boundaries |
| `TestStatusMarkdown`, `TestMarkdownReport` | Output decisions, cell escaping, privacy and writer errors |

These automated fixtures do not replace live agent-session or actual-push observations, and independent MVP review is tracked separately.
