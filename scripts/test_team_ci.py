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


if __name__ == "__main__":
    unittest.main()
