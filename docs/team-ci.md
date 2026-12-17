# Team CI for GitHub

[한국어](team-ci.ko.md)

The reference contract supports open, non-draft pull requests within one repository. A trusted controller reads the repository name and numeric ID, PR number, target branch and two parent commits from GitHub. The candidate must be the merge commit with the base first and PR head second.

The controller compares the exact bytes of `.github/workflows/naru-team.yml` at the base and merge candidate with an independently reviewed copy. Its SHA-256 identifies the definition. Changing or removing either required job (`format` or `test`) in a PR cannot authorize that change. Review workflow changes separately.

The job identity includes the PR number, base, head and merge commit. This contract alone does not configure a required status or prevent a merge.

## Install in a test repository

Use a Go module with `main` as the default branch. Draft PRs, forks and merge queues are outside the sample. Copy these files from a reviewed source checkout. The binary archives do not include them.

| Source | Destination |
| --- | --- |
| [Worker](../examples/team-ci/naru-team.yml) | `.github/workflows/naru-team.yml` |
| [Decision](../examples/team-ci/naru-decision.yml) | `.github/workflows/naru-decision.yml` |
| [Controller](../scripts/team_ci.py) | `scripts/team_ci.py` |

1. Review all three files and land them together on the trusted default branch. Grant status write access only to the decision job.
2. Open a test PR. Confirm that both checks pass and the head receives the `naru/team-ci` status.
3. Require this status and an up-to-date branch in your repository rules. Try a failing PR and verify that merging is blocked before relying on the integration.

If the status is missing, check paths, permissions, branch and draft state. For a stuck pending status, inspect both workflows for API errors or interruptions. After fixing a failure, re-run **all** worker jobs and wait for a fresh decision.

## Approve a policy change

Changes under `.naru/`, to `scripts/team_ci.py` or to `.github/workflows/naru-decision.yml` require a separate review. This includes deletion, renaming and mode changes. The worker definition must still match exactly.

1. Before installation, set `REVIEWERS` in the trusted controller to a tuple of numeric GitHub user IDs, for example `(12345,)`. Replace the example ID. Apply the same list to the trusted mirror copy. The empty default blocks policy changes. A PR cannot grant itself permission.
2. A listed human other than the PR author checks the diff and chooses **Approve**. Enter exactly `naru approve BASE_SHA` as the review body. Replace `BASE_SHA` with the full 40-character base revision shown in the failure status. The review must target the current head.
3. Re-run **all jobs** of the worker. Check the status for the reviewer ID. The decision log includes the review ID, PR revisions and each affected Git path with its old and new mode and object ID.

The latest non-comment review by an eligible reviewer controls the decision. A dismissal or request for changes invalidates the previous approval. At 100 reviews or more, open a fresh PR because the controller reads one page. Keep reviewer accounts and workflow permissions under administrator control.

Reviews and dismissals do not trigger this workflow. Re-run after either event. A published success can outlive a dismissal. The mirror checks reviews again at receive time. GitHub users must enforce review requirements separately.

## Worker evidence

The [worker template](../examples/team-ci/naru-team.yml) targets Go modules on GitHub-hosted Ubuntu. Two jobs start independently, check the clean merge checkout and run `gofmt -l .` or `go test -count=1 ./...`. Neither job needs repository secrets, persistent credentials, a writable token or a shared cache. Do not run untrusted code on a self-hosted runner.

The controller uses the Actions jobs endpoint for one run attempt. Job names include the three revisions. The report records the numeric workflow, run, attempt and job IDs. Use **Re-run all jobs** after a failure. A partial retry cannot supply a complete new set of results.

## Trusted decision

The [decision workflow](../examples/team-ci/naru-decision.yml) runs on the default branch after the worker starts and completes. It checks out only that trusted revision. It never runs PR code or consumes worker files. The controller reads Actions metadata, compares workflow blobs in Git trees, checks the two jobs and all their steps, and checks the latest attempt and PR again before reporting success.

The commit status is `naru/team-ci`. Missing evidence, API errors, stale runs and partial retries cannot produce a new passing decision. Require this status on an up-to-date branch. Restrict who can write statuses and change workflows. A commit status is scoped to a SHA, not an atomic merge transaction. Avoid reusing one head across PRs and wait for the current decision after retries. This sample does not defend against administrators or writers who can forge a status, change trusted workflows or bypass repository rules.

## Verify enforcement on a test mirror

The [receive hook example](../examples/team-ci/receive.py) is for a disposable bare Git repository. It does not install a GitHub branch rule. The mirror starts with the exact PR base on `main`. Use a fresh mirror for each independent acceptance test.

1. Keep reviewed copies of `receive.py`, `scripts/team_ci.py` and `naru-team.yml` together outside the writable repository. Use a trusted Python 3.10+ interpreter and GitHub CLI with read access to the test repository.
2. Have the mirror's executable `hooks/pre-receive` run `python3 -I -B /trusted/receive.py OWNER/REPO REPOSITORY_ID PR_NUMBER` with those three arguments fixed by the administrator. Preserve Git's standard input and propagate the exit code.
3. Fetch the test PR's `refs/pull/NUMBER/merge` commit. Push that exact commit to the mirror's `main`, never to the upstream branch. Only a single update to this ref is accepted.
4. Compare the ref before and after. A stale candidate, changed workflow, missing status or cancelled check must leave it unchanged. Re-run all jobs and verify that the successful attempt advances it to the tested merge commit.

The hook rechecks the current PR, status and underlying GitHub evidence before accepting an update. It is a test fixture for this one branch and PR. GitHub-hosted merges require their own enforcement.

### Acceptance results on 2026-12-17

A synthetic same-repository GitHub PR produced a passing decision. Removing the test job left a green format job but failed the decision. Cancelling both restored jobs failed the decision again. A full second attempt succeeded. The test PR merged with its expected head and the resulting tree matched the tested candidate.

A disposable Git mirror separately rejected the old merge after a new push, the reduced workflow and the cancelled attempt. Its main ref advanced only after the full retry. The private test repository lacked access to GitHub branch protection. These results establish status publication and mirror enforcement, not GitHub-hosted merge blocking.
