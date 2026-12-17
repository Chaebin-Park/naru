# Human-relayed checks

A relay lets a person run a configured check in an environment NARU cannot reach and submit the recorded result. NARU validates the request packet, current local inputs, reported execution details and artifact bytes, without connecting to the remote host or running any remote command.

Checks with [public context binding](context-binding.md), including platform-only bindings, cannot use relay. `relay_context_unsupported` returns exit `64` for new requests, exit `1` for submissions and incompatible status. Admission runs before context capture, packet export, authority replacement and pending or accepted evaluation. Submission repeats admission after copying artifacts so a newly added binding blocks acceptance and keeps pending authority intact. Unbound relay still ignores local execution prerequisites and attests no remote context.

A valid passing relay result can satisfy its check locally, including Stop and pre-push, while other required checks and `NOT VERIFIED` conditions remain enforced. CI must still run `naru check --evidence ci` and rely on its own execution result because `status` and pre-push do not replace CI.

## Request and submission

```sh
naru relay new --target 'test workstation' --artifact execution.log --json example-check > request.json
# A person transfers the matching inputs and executes the requested check.
# Record the result and required artifacts in submission.json.
naru relay submit --file submission.json --json PACKET_ID
naru status --json
```

Issuing a request **replaces the current evidence for that check with pending evidence**, so an earlier passing receipt cannot satisfy the pending request. A subsequent relay request or local check supersedes it. Requests expire after 24 hours by default, and `--expires-in` accepts positive durations up to 168 hours. Accepted evidence inherits that expiry to bound freshness without waiving checks.

`naru relay new --json` outputs the request packet, its hash and its local path. The packet captures the command, working directory, timeout, declared requirements, input selection, input digest and expected artifact names so the operator runs against those exact inputs. The submission identifies the packet and hash, reports start and finish timestamps, before and after input digests, result and exit code, submitter and tool versions, and attaches each named artifact file with its SHA-256 hash.

See the [submission example](../examples/relay/README.md) for wire fields. Its placeholders are illustrative and must be replaced with the real request identity, input observations, execution results and artifact hashes. NARU cannot verify remotely that the target actually used the claimed inputs.

Both reported input digests must match the request. Reported execution times must fall after issuance, finish no later than local acceptance and precede expiry. A `pass` result requires exit code `0`, while a valid non-passing result is recorded as a failure and consumes the request. Issue a new request if you need to submit an updated result rather than resubmitting under the same packet. A later local run always writes its own result and never falls back to a prior relay pass.

## Artifacts and failure handling

Provide every requested artifact once, with no missing or extra entries. Artifact paths must be relative to the submission JSON directory. Absolute paths, parent traversal, symlinks and special files are rejected.

| Limit | Maximum |
| --- | --- |
| Artifacts per request | 16 |
| Single artifact size | 16 MiB |
| Combined artifacts size | 64 MiB |
| Request or submission JSON | 1 MiB (rejects malformed, duplicate, unknown or missing fields) |

NARU reads and hashes the artifact bytes, copies them into private local storage, rechecks current inputs and the check definition, and then publishes accepted evidence. `status` rechecks stored artifact paths and hashes on every evaluation. Input edits, changed definitions, expired requests, missing or modified artifacts, and replayed or superseded submissions all fail satisfaction. Per-check locks serialize request publication, submission and local check runs.

A failure before authority publication leaves the pending request unsatisfied. If a storage error occurs after atomic publication, accepted evidence may already be stored, so run `naru status` before retrying. Unreferenced exports or partial artifact copies from interrupted attempts never count as evidence. NARU never overwrites accepted artifacts, though local edits by the filesystem owner will break stored hash checks.

## Trust, privacy and compatibility

Relay evidence carries provenance `human-relayed`. It records a human assertion backed by local consistency checks, without authenticating remote execution, proving remote file contents or verifying the submitter's identity. Reported tools, versions and remote timestamps are self-reported, and local clock tampering or hostile same-user filesystem races lie outside NARU's guarantee. Evaluation rejects local system times before acceptance or at or after expiry.

Packets and artifacts stay inside ignored `.naru/relay/` storage. NARU never collects environment variable values or prints artifact contents, though configured commands and supplied logs can themselves hold secrets. Inspect them before transferring or sharing files because NARU preserves exact command identity without silent redaction.

Relay evidence uses schema 3 under `human-relay-v1`, leaving schema 2 local runs and schema 1 compatibility intact. Never use older binaries that lack relay support to interpret relay records as passing. Relay and local runs share one current authority slot per check while archiving prior records separately in history.

This version covers configured checks only. Surface and baseline aggregation, remote execution, automatic transfer and CI setup are separate work. Submitting a relay does not clear `NOT VERIFIED`, so you must clear that marker through verified Stop recovery before pre-push can allow a push.

| Exit code | Meaning |
| --- | --- |
| `0` | Request created or passing submission accepted |
| `1` | Stale, expired, non-current or unusable evidence (including unreadable request packet or source artifact), or a recorded non-passing result |
| `64` | Invalid arguments, config or protocol, or an unreadable submission JSON file |
| `70` | Authority-storage, publication or internal error |
| `130` | Caller interruption |

## Verification scope

Automated acceptance tests cover request issuance, strict submission validation, replay, expiry and input changes, artifact corruption, concurrent submission, local and CI replacement, and Stop/pre-push decisions. Store fault injection covers archival followed by publication failure, retry and post-publication durability errors. These tests use synthetic local projects and do not prove execution on a remote machine.

The task gate records the implementation revision and full verification result in `docs/tasks/NARU-014.json`. Implementation used Go 1.27.3 on macOS. Minimum Go 1.23, Windows and Linux runtime behavior, and opt-in Git push tests were not executed, and cross-platform `go vet` is tracked as separate static evidence.
