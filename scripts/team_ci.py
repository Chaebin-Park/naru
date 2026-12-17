"""Trusted controller for the naru GitHub team CI example (Python 3.10+)."""

from dataclasses import asdict, dataclass
import hashlib
import json
import os
from pathlib import Path
import subprocess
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


def successful(item):
    return item["status"] == "completed" and item["conclusion"] == "success"


def decide(t, run_id, attempt, workflow_id, run, response):
    result = evidence(t, run_id, attempt, workflow_id, run, response)
    require(successful(run), "worker did not succeed")
    for job in response["jobs"]:
        require(successful(job), "required job did not succeed")
        steps = job["steps"]
        require(all(successful(step) for step in steps), "incomplete step")
        names = [step["name"] for step in steps]
        for name in ("Checkout candidate", "Prepare Go", "Verify candidate", "Run check"):
            require(names.count(name) == 1, "required step missing or duplicated")
    return result


def api(path, data=None):
    cmd = ["gh", "api", "--hostname", "github.com", path]
    if data is not None:
        cmd.extend(["--input", "-"])
    p = subprocess.run(cmd, input=json.dumps(data) if data is not None else "",
                       text=True, capture_output=True, timeout=30)
    require(p.returncode == 0, "GitHub API request failed")
    return json.loads(p.stdout)


def check_blob(tree, approved):
    # Contents endpoints can dereference symlinks. Require the actual regular blob.
    require(tree["truncated"] is False, "incomplete Git tree")
    matches = [entry for entry in tree["tree"] if entry["path"] == WORKFLOW]
    require(len(matches) == 1 and matches[0]["mode"] == "100644"
            and matches[0]["type"] == "blob", "missing or redirected workflow")
    header = f"blob {len(approved)}\0".encode()
    require(matches[0]["sha"] == hashlib.sha1(header + approved, usedforsecurity=False).hexdigest(),
            "workflow definition changed")
    return approved


def evaluate(get, repo, repo_id, run_id, head, approved):
    run = get(f"actions/runs/{run_id}")
    require(run["head_sha"] == head and run["path"] == WORKFLOW
            and run["event"] == "pull_request", "unexpected workflow")
    workflow = get("actions/workflows/naru-team.yml")
    require(workflow["path"] == WORKFLOW and workflow["state"] == "active"
            and workflow["id"] == run["workflow_id"], "inactive or wrong workflow")
    refs = run["pull_requests"]
    require(len(refs) == 1 and positive(refs[0]["number"]), "ambiguous PR")
    number = refs[0]["number"]
    pr = get(f"pulls/{number}")
    merge = revision(pr["merge_commit_sha"])
    base = revision(pr["base"]["sha"])
    t = target(repo, repo_id, number, "main", pr, get(f"git/commits/{merge}"), approved,
               check_blob(get(f"git/trees/{base}?recursive=1"), approved),
               check_blob(get(f"git/trees/{merge}?recursive=1"), approved))
    require(t.head == head and positive(run["run_attempt"]), "stale PR")
    attempt = run["run_attempt"]
    if run["status"] != "completed":
        return None
    jobs = get(f"actions/runs/{run_id}/attempts/{attempt}/jobs?per_page=100")
    result = decide(t, run_id, attempt, workflow["id"], run, jobs)
    latest = get(f"actions/workflows/naru-team.yml/runs?event=pull_request&head_sha={head}&per_page=1")
    rows = latest["workflow_runs"]
    require(len(rows) == 1 and rows[0]["id"] == run_id and rows[0]["run_attempt"] == attempt
            and successful(rows[0]), "run has been superseded")
    current = get(f"pulls/{number}")
    require(current["state"] == "open" and not current["draft"]
            and current["base"]["sha"] == base and current["base"]["ref"] == "main"
            and current["head"]["sha"] == head and current["merge_commit_sha"] == merge,
            "PR moved during verification")
    return result


def verify_merge(get, repository, repository_id, number, old, new, approved):
    """Revalidate a proposed merge at a separate trusted Git receive boundary."""
    require(positive(number), "invalid PR")
    pr = get(f"pulls/{number}")
    head = revision(pr["head"]["sha"])
    require(pr["base"]["sha"] == revision(old) and pr["merge_commit_sha"] == revision(new),
            "not the current merge candidate")
    status = get(f"commits/{head}/status?per_page=100")
    matches = [row for row in status["statuses"] if row["context"].lower() == "naru/team-ci"]
    require(status["sha"] == head and len(matches) == 1 and matches[0]["state"] == "success",
            "no successful team status for this head")
    match = re.fullmatch(re.escape(f"https://github.com/{repository}/actions/runs/") + r"([1-9][0-9]*)",
                         matches[0]["target_url"])
    require(match, "unrecognized run URL")
    result = evaluate(get, repository, repository_id, int(match[1]), head, approved)
    require(result and result["target"]["number"] == number and result["target"]["base"] == old
            and result["target"]["merge"] == new, "merge not approved")
    return result


def main():
    require(os.environ["GITHUB_EVENT_NAME"] == "workflow_run", "workflow_run required")
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    repo = os.environ["GITHUB_REPOSITORY"]
    repo_id = int(os.environ["GITHUB_REPOSITORY_ID"])
    require(event["repository"]["id"] == repo_id and event["repository"]["full_name"] == repo
            and event["repository"]["default_branch"] == "main", "unexpected repository")
    worker = event["workflow_run"]
    head = revision(worker["head_sha"])
    run_id = worker["id"]
    require(positive(run_id) and worker["path"] == WORKFLOW and worker["event"] == "pull_request"
            and worker["head_repository"]["id"] == repo_id, "unexpected worker")

    def publish(state, message):
        api(f"repos/{repo}/statuses/{head}", dict(state=state, context="naru/team-ci",
            description=message, target_url=f"https://github.com/{repo}/actions/runs/{run_id}"))

    def get(path):
        return api(f"repos/{repo}/{path}")

    publish("pending", "Checking the current merge candidate")
    try:
        result = evaluate(get, repo, repo_id, run_id, head, Path(WORKFLOW).read_bytes())
    except (ValueError, TypeError, KeyError, OSError, subprocess.TimeoutExpired):
        publish("failure", "Evidence rejected. Inspect the decision and re-run all jobs.")
        raise
    if result is not None:
        print(json.dumps(result, sort_keys=True))
        publish("success", "Verified format and tests for the current merge candidate")


if __name__ == "__main__":
    main()
