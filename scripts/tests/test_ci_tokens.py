"""Trivy never gets the token that Forgejo gives each job.

The runner puts it in GITHUB_TOKEN. Trivy offers whatever is there to GitHub
when it fetches its database, so the token leaves the network, and GitHub
turns the download away because it isn't one of its own.

    python3 -m unittest discover -s scripts/tests
"""
import unittest

from test_ci_downloads import steps


class TokenTests(unittest.TestCase):
    def test_trivy_runs_without_the_jobs_token(self):
        runs = [line.strip() for _, _, script in steps() for line in script.splitlines()
                if "/trivy\" " in line and "--" in line and "tar" not in line.split()[0]]
        self.assertTrue(runs)
        for line in runs:
            with self.subTest(line=line):
                self.assertTrue(line.startswith("env -u GITHUB_TOKEN "))


if __name__ == "__main__":
    unittest.main()
