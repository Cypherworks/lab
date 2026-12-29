"""CI tries every role that has a Molecule scenario, inside its time limit.

A role that CI forgets looks tested and isn't. The cypher role starts a
container for each of its parts, so with others in the same job it ran out of
time.

    python3 -m unittest discover -s scripts/tests
"""
import collections
import glob
import os
import unittest

import yaml

REPO = os.path.join(os.path.dirname(__file__), "..", "..")
# Fails today: the Docker inside its containers isn't up when the role asks.
LEFT_OUT = {"github_runner"}


def roles_by_job():
    """The roles whose scenario each job runs, in order."""
    found = collections.defaultdict(list)
    for path in glob.glob(os.path.join(REPO, ".forgejo", "workflows", "*.yml")):
        with open(path, encoding="utf-8") as fh:
            jobs = yaml.safe_load(fh)["jobs"]
        for name, job in jobs.items():
            for step in job.get("steps", []):
                if step.get("run", "").strip() == "molecule test":
                    found[name].append(os.path.basename(step["working-directory"]))
    return found


class MoleculeTests(unittest.TestCase):
    def test_every_role_with_a_scenario_is_tried_once(self):
        there = {path.split(os.sep)[-3] for path in glob.glob(os.path.join(REPO, "ansible/roles/*/molecule/default"))}
        self.assertLess(LEFT_OUT, there)
        self.assertEqual(sorted(role for roles in roles_by_job().values() for role in roles), sorted(there - LEFT_OUT))

    def test_the_cypher_role_has_a_job_to_itself(self):
        self.assertIn(["cypher"], roles_by_job().values())


if __name__ == "__main__":
    unittest.main()
