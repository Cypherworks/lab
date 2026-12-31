"""No workflow makes Forgejo refuse its own jobs.

The lab counts every 401 and 403, so one that CI causes hides one that matters.
Checkov takes Forgejo for GitHub and asks for settings that a job's token can't
read. And when a merge cancels the run of the merge before it, the jobs of that
run go on for a moment with a token that has just stopped working.

    python3 -m unittest discover -s scripts/tests
"""
import glob
import os
import re
import unittest

import yaml

REPO = os.path.join(os.path.dirname(__file__), "..", "..")
GROUP = "${{ github.workflow }}-${{ github.event_name == 'push' && github.sha || github.ref }}"


def workflows():
    for path in sorted(glob.glob(os.path.join(REPO, ".forgejo", "workflows", "*.yml"))):
        with open(path, encoding="utf-8") as fh:
            yield os.path.basename(path), yaml.safe_load(fh)


def runs_on_main(workflow):
    # YAML 1.1 reads the key "on" as true. A push of tags alone isn't main.
    on = workflow[True]
    if not isinstance(on, dict):
        return "push" in on
    return "push" in on and "tags" not in (on["push"] or {})


class RefusalTests(unittest.TestCase):
    def test_checkov_asks_forgejo_for_nothing(self):
        scans = [(name, step) for name, workflow in workflows() for job in workflow["jobs"].values()
                 for step in job.get("steps", []) if re.search(r"(?m)^\s*checkov ", step.get("run", ""))]
        self.assertTrue(scans)
        for name, step in scans:
            with self.subTest(workflow=name):
                self.assertEqual(step.get("env", {}).get("CKV_GITHUB_CONFIG_FETCH_DATA"), "False")

    def test_a_merge_leaves_the_run_of_the_one_before_it_alone(self):
        found = [(name, workflow) for name, workflow in workflows() if runs_on_main(workflow)]
        self.assertTrue(found)
        for name, workflow in found:
            with self.subTest(workflow=name):
                self.assertEqual(workflow.get("concurrency"), {
                    "group": GROUP,
                    "cancel-in-progress": "${{ github.event_name == 'pull_request' }}",
                })


if __name__ == "__main__":
    unittest.main()
