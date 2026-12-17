# Clean-checkout Web CI smoke

This record covers NARU-020 remote CI failure and recovery acceptance on 2026-11-06 after maintainer push approval.

## Summary

| Aspect | Detail |
| --- | --- |
| Conclusion | Both remote GitHub Actions runs on branch `ci/naru-020-20261106` behaved as expected. The intentional duplicate-key sample failed `web.contracts` with exit `1`, and the restored sample passed with exit `0` across nine input files in about 860 ms. |
| Tested environment | Clean Ubuntu 24.04 GitHub Actions runners with Go 1.23.12 (`linux/amd64`), Node 22.22.2, npm 10.9.7 and Python 3.12.3. |
| Limitations | Proves the bounded public Web smoke and minimum-Go build/runtime path only. Does not establish the full Go test suite on Go 1.23, Windows runtime support, deployment or a release. |

## Workflow configuration

`.github/workflows/ci-smoke.yml` builds NARU and exercises the public Web pack on Ubuntu 24.04 using Go 1.23.x and Node 22.22.2 (with npm 10.9.7 required by the pack). The workflow uses read-only repository permissions, disables persisted checkout credentials and dependency caches, pins action commits and logs exact Git revisions and tool versions. It triggers on pushes to `main` and `ci/naru-020-*` as well as manual dispatch.

Action inputs match official [checkout](https://github.com/actions/checkout), [setup-go](https://github.com/actions/setup-go) and [setup-node](https://github.com/actions/setup-node) documentation, with commits pinned to the v7 tags inspected on 2026-11-06. Disposable remote runners may download declared toolchains, while no local tool installation occurs.

## Source and evidence boundary

`scripts/ci-web-smoke.py` resolves the target commit, archives only `packs/web` and `examples/web`, rejects unsafe archive entries and prepares a fresh temporary sample directory. Local `.naru` receipts, logs, relay submissions and ignored build outputs are never copied. Its generated config enables `web.contracts`.

The workflow runs `naru check --mode ci --evidence ci`. `naru status` serves as diagnostic output only and cannot substitute for the check exit code. The Web adapter runs isolated offline workspace setup, HTTP tests and deterministic exports without external registries, deployments or persistent services.

## Local reproduction

With the approved tool versions installed locally, run these commands.

```sh
go build -o /tmp/naru-ci ./cmd/naru
python3 scripts/ci-web-smoke.py /tmp/naru-ci --revision HEAD
```

On 2026-11-06, this sequence passed on the committed public sample, while a disposable clone with an added duplicate `APP_LABEL` key in `examples/web/.env.example` exited `1` without mutating the working copy. `TestCIExecutionFreshness` confirms matching local passes cannot mask a failing CI execution when an external condition changes, and `TestRelayWorkflow` covers independent CI execution after relay. Local runs supplement without replacing the remote acceptance evidence below.

## Remote acceptance procedure

1. Push an isolated `ci/naru-020-*` branch with the reviewed workflow and an intentional duplicate-key sample revision.
2. Record the workflow URL, exact commit SHA, tool versions and failing Web-check step and exit code. A setup or build failure cannot prove sample rejection.
3. Fast-forward the same branch to restore the original sample and record its passing workflow URL and commit SHA.
4. Confirm no local receipts or relay artifacts were uploaded and preserve command exit codes.
5. Record the evidence here, rerun the task verification gate and close NARU-020 only after remote acceptance passes.

Branch publication and Actions runs stay separate from release publication, repository settings and actual Git pre-push acceptance.

## Observed remote acceptance (2026-11-06)

Approved branch `ci/naru-020-20261106` ran two sequential revisions.

| Revision | Run | Observed result |
| --- | --- | --- |
| `ee647ce80ad51f4d7398e5d76096f55c603b441a` | [Failure run](https://github.com/Chaebin-Park/naru/actions/runs/42181560038) | Setup and build passed. Duplicate `APP_LABEL` sample failed `web.contracts` with exit `1`, `satisfied: false` and provenance `ci`. |
| `93ddafb0d16bcd4a01d45b88962e3b2afb5dd4c5` | [Recovery run](https://github.com/Chaebin-Park/naru/actions/runs/42181653446) | Restored sample passed `web.contracts` with exit `0`, `satisfied: true` and provenance `ci`. |

Both Ubuntu 24.04 runners built with Go 1.23.12 (`linux/amd64`) alongside Node 22.22.2, npm 10.9.7 and Python 3.12.3, executing `python3 scripts/ci-web-smoke.py "$RUNNER_TEMP/naru" --revision "$GITHUB_SHA"`. Neither run uploaded artifacts, and local receipts and relay submissions stayed absent from archived inputs. The passing check evaluated nine input files in roughly 860 ms. The intentional failure and recovery commits remain on the test branch while `main`'s sample stayed untouched.
