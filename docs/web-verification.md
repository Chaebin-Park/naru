# Web pack verification

NARU-017 verifies the public `examples/web` Node HTTP app and local workspace dependency through `packs/web`. Its static route registry and fixed local dependency graph do not establish support for arbitrary Web frameworks.

## Summary

| Aspect | Detail |
| --- | --- |
| Conclusion | Offline npm v3 lock generation, loopback HTTP tests, fresh exports and all 55 disposable CLI smoke commands/approvals passed while keeping sentinel values out of outputs and diagnostics. |
| Tested environment | Node 22.22.2, npm 10.9.7, Python 3 and Go 1.27.3 on macOS with isolated `HOME`, npm config and cache. |
| Limitations | Pinned Node/npm versions, static route grammar and local workspace lock graph only. Linux/Windows runtimes, Go 1.23, external registries or git deps, deployments, dynamic routers, other frameworks and opt-in Git push tests were not run. |

## Environment and provenance

Implementation ran with existing local tools (Node 22.22.2, npm 10.9.7, Python 3 and Go 1.27.3 on macOS) and no system installs, global config edits, registry lookups or deployments. Every sample subprocess, including version probes, ran with isolated `HOME`, npm configuration and cache, stripping inherited `NODE_OPTIONS`, npm config, tokens and proxy variables.

Initial runs verified real npm v3 lock generation, offline workspace install, loopback HTTP tests and fresh export. The runtime imported the workspace package, verified its expected response and served the shared route registry. Invalid nonces, duplicate routes, symlink destinations and nonempty output directories were rejected without overwriting existing files.

These tests used a temporary copy of the worktree based on `08bd05e` before the implementation commit. Local records preserve exact commands and source hashes, while the task ledger binds the final implementation revision and isolated repository verification. Source and runtime agreement must be confirmed separately from passing fixtures.

## Actual CLI smoke

The disposable smoke completed 55 recorded commands and approvals using the existing Android-task NARU binary because NARU-017 changed no Go production behavior. All runtime source hashes matched the worktree after restoration aside from pack README activation notes.

| Scenario | Observed result |
| --- | --- |
| Offline `npm ci`, real HTTP tests and Node export | Exit `0` with fresh isolated config and cache |
| Initial routes, dependencies and env candidates | Extract `0`, missing-baseline diff `1`, explicit terminal approval `0` |
| Repeat all three surfaces | Unchanged diffs, exit `0` |
| Remove `GET /message` | Real loopback request returned `404`, route removal diff `1`, restored diff `0` |
| Workspace version edited with stale lock | Extract `1` and failed candidate with no reuse of prior pass |
| Regenerate lock with offline npm 10.9.7 | Workspace version `1.0.1` produced diff `1`, restored manifest/lock produced diff `0` |
| Rename `APP_LABEL` to `APP_TITLE` and add `SMOKE_FLAG` | Expected `env:KEY` additions and removal, diff `1`, restored diff `0` |
| Change only a dummy environment value | Prior candidate rejected as stale, fresh extraction kept identical key digest and unchanged diff `0` |
| Malformed env containing a sentinel | Extract `1`, sentinel absent from output and runner diagnostics |
| Broken build containing a sentinel with a valid prior export on disk | Extract `1`, failed candidate, no export reuse and no sentinel disclosure |
| Final restoration | Three unchanged diffs and `web.contracts` check `0` |

Approved baseline bytes remained unchanged across mutations, failures and restoration. Local logs retain exact commands, source hashes, raw synthetic exports, a sentinel scan and the final summary without committing private paths, raw logs or environment values.

## Automated and review boundaries

Default tests use bounded Python fixtures and Node loopback tests with local workspace links and never fetch npm packages. Real offline npm preparation and CLI baseline mutation evidence stay separate completion requirements.

Repository static analysis covers Go code and Go vulnerabilities only. Python syntax checks, Node syntax/runtime tests and adversarial parser fixtures provide separate checks without claiming Go scanners analyze Python or JavaScript vulnerabilities.

Environment inventory reads only `.env.example` and discards its dummy values so neither private `.env` files nor process environment variables enter surfaces or error messages. Build and package commands are trusted example code rather than a sandbox for untrusted programs.

## Limits

Testing covered only the pinned Node and npm versions, static route grammar and root-to-local workspace lock graph. Linux and Windows runtimes, minimum Go 1.23, external registry or Git dependencies, deployments, dynamic routers, other frameworks and opt-in Git push tests were not executed, and cross-platform `go vet` does not provide runtime validation.

The build check does not enforce approved baseline equality, and smoke approvals applied only to disposable synthetic projects. Route surfaces record method and path without response schemas, and environment surfaces record key names without values. See the [pack contract](../packs/web/README.md).
