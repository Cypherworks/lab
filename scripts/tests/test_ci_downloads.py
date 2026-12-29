"""CI runs a downloaded tool only if it has the checksum in the workflow.

A script piped into a shell runs whatever its address serves that day, before
anyone could check it. A release that somebody replaced fails here instead.

    python3 -m unittest discover -s scripts/tests
"""
import os
import re
import unittest

import yaml

WORKFLOWS = os.path.join(os.path.dirname(__file__), "..", "..", ".forgejo", "workflows")
FETCH = re.compile(r"\b(?:curl|wget)\b(?=.*https://)")
INTO_A_SHELL = re.compile(r"\|\s*(?:sudo\s+)?(?:ba|da|z)?sh\b|\b(?:ba|da|z)?sh\s+(?:-c\s+\S*)?<\(|\b(?:source|eval)\b.*\b(?:curl|wget)\b")
KEPT = re.compile(r"\s(?:-\w*o|--output)\s+(\S+)")


def faults(script):
    """What's wrong with how one step downloads, in words."""
    script = script.replace("\\\n", " ")
    found = ["runs a download as it arrives"] if FETCH.search(script) and INTO_A_SHELL.search(script) else []
    for line in script.splitlines():
        if not FETCH.search(line):
            continue
        kept = KEPT.search(line)
        if not kept or not re.search(
                r'echo "[0-9a-f]{64}  %s" \| sha256sum --check' % re.escape(kept[1].strip('"')), script):
            found.append("keeps no checksum for " + re.search(r"https://\S+", line)[0])
    return found


def steps():
    for name in sorted(os.listdir(WORKFLOWS)):
        with open(os.path.join(WORKFLOWS, name), encoding="utf-8") as fh:
            for job, work in yaml.safe_load(fh)["jobs"].items():
                for step in work.get("steps", []):
                    yield f"{name}, {job}", step.get("run", "")


class DownloadTests(unittest.TestCase):
    def test_every_download_is_checked_before_it_runs(self):
        for where, script in steps():
            with self.subTest(step=where):
                self.assertEqual(faults(script), [])

    def test_both_scanners_are_still_downloaded(self):
        fetched = " ".join(script for _, script in steps() if FETCH.search(script))
        for tool in ("actionlint", "trivy"):
            with self.subTest(tool=tool):
                self.assertIn(f"/{tool}/releases/download/", fetched)

    def test_it_knows_a_bad_one(self):
        good = 'curl -sSfL -o "tool.tgz" https://example.com/t\necho "%s  tool.tgz" | sha256sum --check' % ("a" * 64)
        self.assertEqual(faults(good), [])
        for bad in ("curl -s https://example.com/t | sh -s -- -b .", "bash <(curl -s https://example.com/t)",
                    "curl -s https://example.com/t \\\n  | sudo bash", 'eval "$(curl -s https://example.com/t)"',
                    "curl -s -o tool.tgz https://example.com/t", good.replace("a" * 64, "abc"),
                    good.replace("  tool.tgz", "  other.tgz")):
            with self.subTest(script=bad):
                self.assertNotEqual(faults(bad), [])


if __name__ == "__main__":
    unittest.main()
