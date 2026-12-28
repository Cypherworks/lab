"""CI installs Ansible collections from fixed GitHub commits.

Ansible Galaxy's outages failed every pull request, and an unpinned install
also let an unseen release in. --no-deps keeps the installer off Galaxy, so
the list has to name what the collections themselves need.

    python3 -m unittest discover -s scripts/tests
"""
import os
import re
import unittest

import yaml

REPO = os.path.join(os.path.dirname(__file__), "..", "..")
WORKFLOWS = os.path.join(REPO, ".forgejo", "workflows")
LIST = ".forgejo/collections.yml"
NAMESPACES = r"ansible\.posix|vmware\.vmware|cloud\.terraform|community\.[a-z_]+"
NEEDED_BY_OTHERS = {"community.library_inventory_filtering", "vmware.vmware"}


def text(path):
    with open(path, encoding="utf-8") as fh:
        return fh.read()


def collections():
    return yaml.safe_load(text(os.path.join(REPO, LIST)))["collections"]


def names():
    return {re.search(r"/([^/]+)\.git$", c["name"]).group(1) for c in collections()}


def modules_used():
    """The collections that a task in the roles names a module from."""
    found = set()
    for folder, _, files in os.walk(os.path.join(REPO, "ansible")):
        for name in files:
            if name.endswith((".yml", ".yaml")):
                found |= set(re.findall(rf"^\s*(?:- )?({NAMESPACES})\.\w+:\s*$",
                                        text(os.path.join(folder, name)), re.M))
    return found


class CollectionTests(unittest.TestCase):
    def test_every_install_uses_the_list_and_asks_galaxy_for_nothing(self):
        installs = []
        for name in sorted(os.listdir(WORKFLOWS)):
            installs += re.findall(r"ansible-galaxy .*", text(os.path.join(WORKFLOWS, name)))
        self.assertTrue(installs)
        for command in installs:
            with self.subTest(command=command):
                self.assertEqual(command, f"ansible-galaxy collection install --no-deps -r {LIST}")

    def test_each_collection_is_a_commit_on_github(self):
        for collection in collections():
            with self.subTest(collection=collection["name"]):
                self.assertRegex(collection["name"], r"^https://github\.com/ansible-collections/[a-z_.]+\.git$")
                self.assertEqual(collection["type"], "git")
                self.assertRegex(collection["version"], r"^[0-9a-f]{40}$")

    def test_the_list_has_every_collection_the_roles_use(self):
        self.assertTrue(modules_used())
        self.assertLessEqual(modules_used() | NEEDED_BY_OTHERS, names())


if __name__ == "__main__":
    unittest.main()
