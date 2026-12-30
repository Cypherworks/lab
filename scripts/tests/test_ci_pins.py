"""Every tool that CI installs with pip has one version written beside it.

Without one, each run takes whatever was published that day. A new release
could then fail a change that's fine, or run code that nobody has looked at.

    python3 -m unittest discover -s scripts/tests
"""
import re
import shlex
import unittest

from test_ci_downloads import steps

PINNED = re.compile(r"[\w-]+(\[[\w,-]+\])?==\d+(\.\d+)+")


def installs():
    for name, job, script in steps():
        for line in script.replace("\\\n", " ").splitlines():
            words = shlex.split(line, comments=True)
            if "pip" in words and "install" in words:
                yield name, job, words[words.index("install") + 1:]


class PinTests(unittest.TestCase):
    def test_every_tool_from_pip_has_a_version(self):
        found = list(installs())
        self.assertGreaterEqual(len(found), 6)
        for name, job, packages in found:
            for package in packages:
                with self.subTest(workflow=name, job=job, package=package):
                    self.assertRegex(package, rf"^{PINNED.pattern}$")

    def test_a_loose_version_is_not_a_pin(self):
        for loose in ("zizmor", "zizmor>=1.34.0", "zizmor==1.*", "zizmor~=1.34"):
            with self.subTest(package=loose):
                self.assertIsNone(PINNED.fullmatch(loose))


if __name__ == "__main__":
    unittest.main()
