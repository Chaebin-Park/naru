# Policy index and known violations

Policy links existing project tool rules to their configuration, rationale and executable fixtures without defining a new lint language. A project adapter returns complete findings through one configured surface. Known violations warn, new violations block, and resolved violations stay in the approved baseline until a person explicitly approves reducing it.

Contract baselines and policy baselines have separate authority. `baseline approve` approves an external contract and can never approve new policy violations. Policy commands do not implicitly alter Stop or pre-push requirements. Add `mode_policy` when you want policy evidence included in the common gate report.

## Index

Create `.naru/policy.yml` referencing an existing surface declared in `.naru/config.yaml`.

```yaml
version: 1
surface: policy-findings
definition_files: [tools/policy-adapter.py]
sources:
  DEC-001: docs/decisions/no-debug-api.md
rules:
  no-debug-api:
    tool: api-check
    tool_config: tools/api-rules.json
    source: DEC-001
    fixtures:
      - project: testdata/policy/no-debug-api/pass
        expect: pass
      - project: testdata/policy/no-debug-api/fail
        expect: violation
```

The adapter, tool configuration, rationale file and fixture projects must all exist, and every rule requires both `pass` and `violation` fixtures. Paths must stay relative to the repository without symlinks or traversal outside the root. Unknown fields, duplicate keys, null values, invalid rule or source references and missing files are rejected. List adapter code and other behavior-defining files under `definition_files` because NARU does not authenticate undeclared external tool behavior.

Version 1 supports one index and one findings surface per repository within these size limits.

| Limit | Maximum |
| --- | --- |
| Policy index file | 1 MiB |
| Rules | 128 |
| Referenced definition and source files | 256 files, 1 MiB each, 16 MiB combined |
| Fixtures | 256 fixtures, 1,024 regular files and 16 MiB per copied fixture |
| Surface extractor stdout | 1 MiB |

## Adapter output

Adapters emit the standard `{schema: 1, items: [...]}` surface format. Every registered rule must emit exactly one coverage item, even when it finds zero violations.

```json
{"id":"coverage:no-debug-api","value":{"kind":"coverage","rule_id":"no-debug-api","complete":true}}
```

Each finding value contains `kind: "finding"`, `rule_id`, `stable_location`, `fingerprint`, `file`, `line` and `message`. Its outer item ID is `finding:` followed by the lowercase SHA-256 of the JSON array `[rule_id, stable_location, fingerprint]`, encoded to match Go's JSON array output. The `fingerprint` is an adapter-supplied 64-character lowercase hex digest, and `stable_location` identifies the affected construct so display line numbers and messages stay outside finding identity.

Missing or false coverage, unknown rules, duplicate identities, malformed values and extraction errors invalidate the entire run. Zero violations must be reported as complete coverage items with no findings rather than omitted output. Completeness is a trusted local adapter assertion and cannot prove that a dishonest adapter ran every rule.

## Commands and review

```sh
naru policy list --json
naru policy test
naru policy check --json
naru policy bootstrap
# After fixing existing violations:
naru policy check
naru policy approve
```

- `naru policy list` validates the index and referenced files without running a scan.
- `naru policy test [rule-id]` runs fixture copies in temporary directories while matching the parent project's surface definition, exclusions, adapter and tool configuration. Errors or missing environments fail the fixture, and source fixtures and policy baselines remain untouched.
- `naru policy check` refreshes the candidate and reports sorted `known`, `new` and `resolved` findings. Without a baseline it reports `bootstrap-required` and blocks. Known findings warn, new findings block, and resolved findings leave the stored baseline unchanged.
- `naru policy bootstrap` records the initial known set only when no policy baseline exists.
- `naru policy approve` accepts reductions only and can neither add new findings nor migrate changed policy definitions.

Both `bootstrap` and `approve` require terminal stdin and stderr, a self-reported reviewer, a reason and confirmation of the exact candidate digest (with an explicit empty confirmation when clearing all findings). Interactive review does not authenticate the reviewer's identity.

Before publishing, both the policy and surface locks guard revalidation of the candidate, current source surface state, current inputs, definition and prior baseline. Any preview mismatch, failed intervening extraction, new finding or cancelled review leaves the existing baseline untouched. If an output or cancellation error occurs after atomic publication, the new approved file may already be on disk, so inspect it before retrying.

## Storage, freshness and limits

| Path | Role |
| --- | --- |
| `.naru/state/policy/candidate.json` | Current `running`, `failed` or `ready` candidate |
| `.naru/policy-baseline.json` | Approved known findings and review metadata in one file |
| `.naru/state/locks/policy/state.lock` | Dedicated policy lock, independent of user check names |
| Existing surface state | Extraction authority only, never policy approval |

Definition digests cover the index, selected surface definition and exclusions, declared adapter and tool configs, and rationale files. Changing rule scope or definitions marks an existing baseline incompatible so scope changes cannot look like resolved violations. Version 1 provides no automatic migration, reset or growth-approval command.

With [public context binding](context-binding.md), canonical declarations enter pure policy definitions while ambient values stay excluded. Source validation and approval reobserve bound context, so rejected context blocks approval and cannot reuse an earlier passing source. Changing a binding declaration can make the baseline incompatible and requires review through supported workflows with no automatic migration.

Source content and declared public context use a separate input digest so ordinary code fixes stay comparable against the baseline. Candidates and review previews must match current inputs, whereas older baseline source hashes do not have to match current code. Once a reduction is approved, any removed finding that returns is treated as new.

Because local files remain writable by the filesystem owner, deleting `.naru/policy-baseline.json` acts as a manual policy reset and is not an automated command. Detached or malicious adapters and same-user concurrent file edits fall outside NARU's process and lock boundary. NARU installs no tools and starts no remote processes.

| Exit code | Meaning |
| --- | --- |
| `0` | Successful `list`, `test`, review or compatible `check` with no new findings |
| `1` | New findings, missing baseline, unavailable or stale candidate, incompatible definitions or failed fixtures |
| `64` | Usage or index error |
| `70` | Storage or internal error |
| `130` | Caller interruption |

Runtime platform support follows the existing surface extractor and terminal-review boundaries.

## Verification evidence

NARU-012 acceptance tests cover strict index references, complete findings, a 10-to-7 reduction with reintroduction, stale review rejection, failed and cancelled publication, actual adapter fixtures and CLI exit codes. A lock collision with an ordinary check named `policy` was reproduced before introducing the separate policy lock namespace.

On 2026-11-05, Go 1.27.3 on macOS arm64 passed formatting, native `go vet`, the full `-race` suite, Windows and Linux cross-vet, build and the built binary's four self-checks, with zero development-analysis findings. Six real terminal-review scenarios covered rejection, interruption, exact bootstrap, input edits during review, empty reduction and reintroduced findings. Those tests exercise the terminal CLI and do not establish live AI-agent integration. Go 1.23, other OS runtimes and opt-in push integration were not run.

The first isolated verification caught an unrelated lifecycle fixture race where a shell polling loop could leave a child during cancellation, correctly producing `owner_lost` instead of clean cancellation. The fixture was updated to use a single `exec`'d helper that signals readiness after `exec`. Assertions for cancellation, history preservation, gate rejection and clean restart remain in place alongside separate uncertain-cleanup coverage.

## Required policy evidence

Opt in per mode with `mode_policy: {code: true}`. Common status reports, Stop and pre-push inspect current policy evidence without running adapters or approving changes. Missing, stale, busy, invalid, `bootstrap-required` or new findings block. Compatible clean, known and resolved states follow `policy check` semantics, where known findings warn and resolved findings still wait for explicit approval to shrink the baseline. Reintroduced findings after an approved reduction count as new and block.

Extended reports switch to schema 3 and include only policy state, finding counts and evidence digests, omitting finding messages and source locations. Check-only reports remain on schema 2. Stop retains its selected-mode and `NOT VERIFIED` rules, while pre-push enforces `default_mode` and rejects `NOT VERIFIED` markers. Locks guard individual resources without creating a global filesystem snapshot. Requiring policy evidence does not automatically require surface baseline approval for the findings surface, so configure those two requirements independently when both are intended.
