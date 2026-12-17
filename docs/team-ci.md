# Team CI for GitHub

The reference contract supports open, non-draft pull requests within one repository. A trusted controller reads the repository name and numeric ID, PR number, target branch and two parent commits from GitHub. The candidate must be the merge commit with the base first and PR head second.

The controller compares the exact bytes of `.github/workflows/naru-team.yml` at the base and merge candidate with an independently reviewed copy. Its SHA-256 identifies the definition. Changing or removing either required job (`format` or `test`) in a PR cannot authorize that change. Review workflow changes separately.

The job identity includes the PR number, base, head and merge commit. This contract alone does not configure a required status or prevent a merge.
