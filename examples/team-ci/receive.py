"""Use only in a disposable bare mirror with a dedicated main ref."""

import json
from pathlib import Path
import sys

# Run a reviewed copy outside the received tree, next to the controller and policy.
ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT))
import team_ci as ci


def main():
    repo, repo_id, number = sys.argv[1:]
    lines = sys.stdin.read().splitlines()
    ci.require(len(lines) == 1, "only one update permitted")
    old, new, ref = lines[0].split()
    ci.require(ref == "refs/heads/main", "unexpected ref")
    result = ci.verify_merge(lambda path: ci.api(f"repos/{repo}/{path}"), repo, int(repo_id),
                             int(number), old, new, (ROOT / "naru-team.yml").read_bytes())
    print(json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    main()
