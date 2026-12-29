"""A step in CI that fetches a file with curl or wget checks it straight away.

A script piped into a shell runs whatever its address serves that day, before
anyone could check it. So each fetch keeps a file from one fixed address, and
the next line stops the job unless the file has the checksum written there.
This reads only the commands in a workflow: not what an action from elsewhere
does, nor what pip installs.

    python3 -m unittest discover -s scripts/tests
"""
import glob
import os
import re
import unittest

import yaml

REPO = os.path.join(os.path.dirname(__file__), "..", "..")
FETCH = re.compile(r"(?:^|[^\w.-])(?:curl|wget)(?=\s)")
KEPT = re.compile(r'curl -sSfL -o (?P<file>"[^"]+"|\S+) https://[^\s$|;&]+')
# Its one curl sends a release to GitHub, and what comes back isn't run.
SENDS_ONLY = {"caddy-release.yml"}


def faults(script):
    """The lines of one step that fetch something without checking it."""
    lines = [line.strip() for line in script.replace("\\\n", " ").splitlines()]
    lines = [line for line in lines if line and not line.startswith("#")]
    found = [line for line in lines if re.match(r"set \+\w*e", line)] if FETCH.search(script) else []
    for line, following in zip(lines, lines[1:] + [""]):
        if not FETCH.search(line):
            continue
        kept = KEPT.fullmatch(line)
        if not kept or not re.fullmatch(
                r'echo "[0-9a-f]{64}  %s" \| sha256sum --check' % re.escape(kept["file"].strip('"')), following):
            found.append(line)
    return found


def steps():
    for path in sorted(glob.glob(os.path.join(REPO, ".*", "workflows", "*.yml"))):
        with open(path, encoding="utf-8") as fh:
            for job, work in yaml.safe_load(fh)["jobs"].items():
                for step in work.get("steps", []):
                    yield os.path.basename(path), job, step.get("run", "")


class DownloadTests(unittest.TestCase):
    def test_every_file_is_checked_before_it_runs(self):
        for name, job, script in steps():
            if name not in SENDS_ONLY:
                with self.subTest(workflow=name, job=job):
                    self.assertEqual(faults(script), [])

    def test_both_scanners_are_still_fetched(self):
        fetched = " ".join(script for _, _, script in steps() if FETCH.search(script))
        for tool in ("actionlint", "trivy"):
            with self.subTest(tool=tool):
                self.assertIn(f"/{tool}/releases/download/", fetched)

    def test_it_knows_a_bad_one(self):
        fetch, check = "curl -sSfL -o tool.tgz https://example.com/t", 'echo "%s  tool.tgz" | sha256sum --check' % ("a" * 64)
        self.assertEqual(faults(f"{fetch}\n{check}\ntar -xzf tool.tgz"), [])
        for bad in ("curl -s https://example.com/t | sh -s -- -b .", "bash <(curl -s https://example.com/t)",
                    "curl -s https://example.com/t \\\n  | sudo bash", 'eval "$(curl -s https://example.com/t)"',
                    "wget -q https://example.com/t", 'URL=https://example.com/t\ncurl -sSfL "$URL" | sh',
                    f"{fetch}$VERSION\n{check}", f"{fetch.replace('https', 'http')}\n{check}",
                    fetch, f"{fetch}\n./tool\n{check}", f"{fetch}\n# {check}", f"{fetch}\n{check} || true",
                    f"{fetch}; {fetch}\n{check}", f"set +e\n{fetch}\n{check}",
                    f"{fetch}\n{check.replace('a' * 64, 'abc')}", f"{fetch}\n{check.replace('tool', 'other')}"):
            with self.subTest(script=bad):
                self.assertNotEqual(faults(bad), [])


if __name__ == "__main__":
    unittest.main()
