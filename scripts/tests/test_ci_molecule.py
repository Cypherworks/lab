"""CI tries every role that has a Molecule scenario, inside its time limit.

A role that CI forgets looks tested and isn't. The cypher role starts a
container for each of its parts, so with others in the same job it ran out of
time. Other repositories share the two Docker runners, so these jobs never hold
both of them or make a pull request wait.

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
WORKFLOW = os.path.join(REPO, ".forgejo", "workflows", "molecule.yml")


def read(path):
    with open(path, encoding="utf-8") as fh:
        return yaml.safe_load(fh)


def roles_by_job():
    """The roles whose scenario each job runs, in order."""
    found = collections.defaultdict(list)
    for path in glob.glob(os.path.join(REPO, ".forgejo", "workflows", "*.yml")):
        for name, job in read(path)["jobs"].items():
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

    def test_it_never_holds_more_than_one_docker_runner(self):
        self.assertEqual(set(roles_by_job()), set(read(WORKFLOW)["jobs"]))
        self.assertEqual(read(WORKFLOW)["concurrency"], {"group": "molecule", "cancel-in-progress": False})
        before = []
        for name, job in read(WORKFLOW)["jobs"].items():
            self.assertEqual(job.get("needs", []), before)
            self.assertEqual(job.get("if"), "${{ !cancelled() }}" if before else None)
            before = [name]

    def test_one_role_that_fails_leaves_none_untried(self):
        for name, job in read(WORKFLOW)["jobs"].items():
            tried = [step for step in job["steps"] if step.get("run") == "molecule test"]
            self.assertEqual({step.get("if") for step in tried[1:]}, {"${{ !cancelled() }}"} if tried[1:] else set(), name)

    def test_it_runs_each_night_and_holds_up_no_pull_request(self):
        # YAML reads the word "on" as true.
        when = read(WORKFLOW)[True]
        self.assertEqual(set(when), {"schedule", "workflow_dispatch"})
        self.assertRegex(when["schedule"][0]["cron"], r"^\d+ \d+ \* \* \*$")

    def test_it_starts_once_the_forge_is_back_from_its_backup(self):
        # The backup stops it before 04:00, and no job can report then.
        hour = int(read(WORKFLOW)[True]["schedule"][0]["cron"].split()[1])
        self.assertIn(hour, range(4, 7))


if __name__ == "__main__":
    unittest.main()
