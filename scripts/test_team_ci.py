import hashlib
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import team_ci as ci

BASE, HEAD, MERGE = (c * 40 for c in "abc")
REPO = "example/demo"
DEFINITION = b"format and test"


class Contract(unittest.TestCase):
    def setUp(self):
        repo = dict(full_name=REPO, id=52)
        self.pr = dict(number=7, state="open", draft=False, base=dict(repo=repo, ref="main", sha=BASE),
                       head=dict(repo=repo, sha=HEAD), merge_commit_sha=MERGE)
        self.commit = dict(sha=MERGE, parents=[dict(sha=BASE), dict(sha=HEAD)])

    def target(self, base=DEFINITION, merge=DEFINITION):
        return ci.target(REPO, 52, 7, "main", self.pr, self.commit, DEFINITION, base, merge)

    def test_definition(self):
        t = self.target()
        self.assertEqual(t.definition, hashlib.sha256(DEFINITION).hexdigest())
        self.assertEqual(t.job("test"), f"naru-test PR-7 {BASE} {HEAD} {MERGE}")
        for changed in (None, b"", b"format", b"format and test\n"):
            for pair in ((changed, DEFINITION), (DEFINITION, changed), (changed, changed)):
                with self.assertRaises(ValueError):
                    self.target(*pair)

    def test_identity(self):
        for field, value in (("number", 8), ("state", "closed"), ("draft", True),
                             ("merge_commit_sha", HEAD), ("merge_commit_sha", None)):
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.pr[field] = value
                self.target()
            self.setUp()
        self.pr["head"]["repo"] = dict(full_name=REPO, id=99)
        with self.assertRaises(ValueError):
            self.target()

    def test_parent_order_and_revisions(self):
        for sha in ("", "0"*40, "bad", HEAD[:7], HEAD.upper()):
            with self.assertRaises(ValueError):
                ci.revision(sha)
        for parents in ([], [HEAD, BASE], [BASE], [BASE, HEAD, MERGE]):
            self.commit["parents"] = [dict(sha=sha) for sha in parents]
            with self.assertRaises(ValueError):
                self.target()


    def execution(self):
        t = self.target()
        run = dict(id=21, run_attempt=2, workflow_id=11, path=ci.WORKFLOW,
                   event="pull_request", head_sha=HEAD, repository=dict(id=52),
                   head_repository=dict(id=52), pull_requests=[self.pr])
        jobs = [dict(name=t.job(key), id=i, run_id=21, run_attempt=2, head_sha=HEAD)
                for i, key in enumerate(ci.REQUIRED, 1)]
        return t, 21, 2, 11, run, dict(total_count=2, jobs=jobs)

    def test_run_identity(self):
        report = ci.evidence(*self.execution())
        self.assertEqual(report["jobs"], {"format": 1, "test": 2})
        self.assertEqual(report["target"]["merge"], MERGE)
        for field, value in (("id", 19), ("run_attempt", 1), ("workflow_id", 8),
                             ("path", "other"), ("event", "push"), ("head_sha", BASE),
                             ("repository", dict(id=3)), ("pull_requests", [])):
            args = self.execution()
            args[-2][field] = value
            with self.assertRaises(ValueError):
                ci.evidence(*args)

    def test_job_identity(self):
        for field, value in (("run_id", 8), ("id", 2), ("head_sha", BASE), ("run_attempt", 1),
                             ("name", self.target().job("test")), ("name", "old merge")):
            args = self.execution()
            args[-1]["jobs"][0][field] = value
            with self.assertRaises(ValueError):
                ci.evidence(*args)


    def completed(self):
        args = self.execution()
        args[-2].update(status="completed", conclusion="success")
        for job in args[-1]["jobs"]:
            job.update(status="completed", conclusion="success", steps=[
                dict(name=name, status="completed", conclusion="success")
                for name in ("Checkout candidate", "Prepare Go", "Verify candidate", "Run check")])
        return args

    def test_decision(self):
        self.assertEqual(ci.decide(*self.completed())["attempt"], 2)
        for conclusion in ("skipped", "neutral", "cancelled", "timed_out", "failure", None):
            for level in ("run", "job", "step"):
                args = self.completed()
                job = args[-1]["jobs"][0]
                row = {"run": args[-2], "job": job, "step": job["steps"][-1]}[level]
                row["conclusion"] = conclusion
                with self.subTest(level=level, conclusion=conclusion), self.assertRaises(ValueError):
                    ci.decide(*args)
        for level in ("job", "step"):
            args = self.completed()
            jobs = args[-1]["jobs"]
            (jobs if level == "job" else jobs[0]["steps"]).pop()
            with self.assertRaises(ValueError):
                ci.decide(*args)

    def test_trusted_lookup(self):
        *_, run, response = self.completed()
        sha = hashlib.sha1(b"blob 15\0"+DEFINITION, usedforsecurity=False).hexdigest()
        entry = dict(path=ci.WORKFLOW, type="blob", mode="100644", sha=sha)
        tree = dict(truncated=False, tree=[entry])
        rows = [run.copy()]
        db = {"actions/runs/21": run,
              "actions/workflows/naru-team.yml": dict(path=ci.WORKFLOW, id=11, state="active"),
              "pulls/7": self.pr, "git/commits/"+MERGE: self.commit,
              f"git/trees/{BASE}?recursive=1": tree, f"git/trees/{MERGE}?recursive=1": tree,
              "actions/runs/21/attempts/2/jobs?per_page=100": response,
              f"actions/workflows/naru-team.yml/runs?event=pull_request&head_sha={HEAD}&per_page=1":
                  dict(workflow_runs=rows)}
        def evaluate():
            return ci.evaluate(db.__getitem__, REPO, 52, 21, HEAD, DEFINITION)
        self.assertEqual(evaluate()["target"]["head"], HEAD)
        status = dict(context="naru/team-ci", state="success",
                      target_url=f"https://github.com/{REPO}/actions/runs/21")
        db[f"commits/{HEAD}/status?per_page=100"] = dict(sha=HEAD, statuses=[status])

        def verify(old=BASE, new=MERGE):
            return ci.verify_merge(db.__getitem__, REPO, 52, 7, old, new, DEFINITION)

        self.assertEqual(verify()["run_id"], 21)
        for old, new in ((HEAD, MERGE), (BASE, HEAD)):
            with self.assertRaises(ValueError):
                verify(old, new)
        for state in ("failure", "pending", "error"):
            status["state"] = state
            with self.assertRaises(ValueError):
                verify()
        status["state"] = "success"
        for obj, key, bad in [(rows[0], "run_attempt", 3), (rows[0], "id", 22),
                              (entry, "mode", "120000"), (entry, "sha", HEAD),
                              (tree, "truncated", True)]:
            original = obj[key]
            obj[key] = bad
            with self.assertRaises(ValueError):
                evaluate()
            with self.assertRaises(ValueError):
                verify()
            obj[key] = original
        run["status"] = "in_progress"
        self.assertIsNone(evaluate())


if __name__ == "__main__":
    unittest.main()
