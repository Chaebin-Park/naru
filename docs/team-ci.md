# Team CI for GitHub

The reference contract supports open, non-draft pull requests within one repository. A trusted controller reads the repository name and numeric ID, PR number, target branch and two parent commits from GitHub. The candidate must be the merge commit with the base first and PR head second.

The controller compares the exact bytes of `.github/workflows/naru-team.yml` at the base and merge candidate with an independently reviewed copy. Its SHA-256 identifies the definition. Changing or removing either required job (`format` or `test`) in a PR cannot authorize that change. Review workflow changes separately.

The job identity includes the PR number, base, head and merge commit. This contract alone does not configure a required status or prevent a merge.

## Worker evidence

The [worker template](../examples/team-ci/naru-team.yml) targets Go modules on GitHub-hosted Ubuntu. Two jobs start independently, check the clean merge checkout and run `gofmt -l .` or `go test -count=1 ./...`. Neither job needs repository secrets, persistent credentials, a writable token or a shared cache. Do not run untrusted code on a self-hosted runner.

The controller uses the Actions jobs endpoint for one run attempt. Job names include the three revisions. The report records the numeric workflow, run, attempt and job IDs. Use **Re-run all jobs** after a failure. A partial retry cannot supply a complete new set of results.

## Trusted decision

The [decision workflow](../examples/team-ci/naru-decision.yml) runs on the default branch after the worker starts and completes. It checks out only that trusted revision. It never runs PR code or consumes worker files. The controller reads Actions metadata, compares workflow blobs in Git trees, checks the two jobs and all their steps, and checks the latest attempt and PR again before reporting success.

The commit status is `naru/team-ci`. Missing evidence, API errors, stale runs and partial retries cannot produce a new passing decision. Require this status on an up-to-date branch. Restrict who can write statuses and change workflows. A commit status is scoped to a SHA, not an atomic merge transaction. Avoid reusing one head across PRs and wait for the current decision after retries. This sample does not defend against administrators or writers who can forge a status, change trusted workflows or bypass repository rules.
