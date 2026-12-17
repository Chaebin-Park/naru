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


def evidence(t, run_id, attempt, workflow_id, run, response):
    """Accept only the complete service response for this specific attempt."""
    require(all(positive(x) for x in (run_id, attempt, workflow_id)), "invalid execution IDs")
    require(run["id"] == run_id and run["run_attempt"] == attempt
            and run["workflow_id"] == workflow_id and run["path"] == WORKFLOW
            and run["event"] == "pull_request" and run["head_sha"] == t.head
            and run["repository"]["id"] == t.repository_id
            and run["head_repository"]["id"] == t.repository_id, "wrong workflow run")
    refs = run["pull_requests"]
    require(len(refs) == 1 and refs[0]["number"] == t.number
            and refs[0]["base"]["sha"] == t.base and refs[0]["head"]["sha"] == t.head,
            "run does not identify this PR")
    jobs = response["jobs"]
    require(response["total_count"] == len(jobs) == len(REQUIRED), "unexpected job count")
    names = {t.job(key): key for key in REQUIRED}
    ids = {}
    for job in jobs:
        key = names.get(job["name"])
        require(key and key not in ids and positive(job["id"]) and job["id"] not in ids.values(),
                "missing, duplicate or unexpected job")
        require(job["run_id"] == run_id and job["run_attempt"] == attempt
                and job["head_sha"] == t.head, "mixed execution evidence")
        ids[key] = job["id"]
    return dict(target=asdict(t), workflow_id=workflow_id, run_id=run_id, attempt=attempt, jobs=ids)
