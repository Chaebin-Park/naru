"""Trusted controller for the naru GitHub team CI example (Python 3.10+)."""

from dataclasses import asdict, dataclass
import hashlib
import re

WORKFLOW = ".github/workflows/naru-team.yml"
REQUIRED = ("format", "test")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def positive(value):
    return type(value) is int and value > 0


def revision(value):
    require(isinstance(value, str) and re.fullmatch("[0-9a-f]{40}", value)
            and value != "0" * 40, "invalid commit")
    return value


@dataclass(frozen=True)
class Target:
    repository: str
    repository_id: int
    number: int
    branch: str
    base: str
    head: str
    merge: str
    definition: str

    def job(self, check):
        return f"naru-{check} PR-{self.number} {self.base} {self.head} {self.merge}"


def target(repository, repository_id, number, branch, pr, commit, approved, base_file, merge_file):
    """Compare authoritative API records with the trusted controller's workflow."""
    require(positive(repository_id) and positive(number) and branch and
            re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository),
            "invalid repository or PR identity")
    require(pr["state"] == "open" and not pr["draft"] and pr["number"] == number
            and pr["base"]["ref"] == branch, "wrong PR or base branch")
    for side in ("head", "base"):
        repo = pr[side]["repo"]
        require(repo["full_name"] == repository and repo["id"] == repository_id,
                "only same-repository PRs are supported")
    base = revision(pr["base"]["sha"])
    head = revision(pr["head"]["sha"])
    merge = revision(pr["merge_commit_sha"])
    require(len({base, head, merge}) == 3 and commit["sha"] == merge
            and [parent["sha"] for parent in commit["parents"]] == [base, head],
            "merge candidate does not match base and head")
    require(isinstance(approved, bytes) and approved and approved == base_file == merge_file,
            "workflow differs from trusted definition")
    return Target(repository, repository_id, number, branch, base, head, merge,
                  hashlib.sha256(approved).hexdigest())
