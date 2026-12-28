"""Tests scripts/already-passed.py against a stand-in for Forgejo's API.

Run: python3 -m unittest scripts.tests.test_already_passed
"""
import datetime
import http.server
import json
import os
import pathlib
import subprocess
import threading
import unittest

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/already-passed.py"
COMMIT = "0123456789abcdef0123456789abcdef01234567"
TOKEN = "not-a-real-token"
RUNS = "/api/v1/repos/acme/lab/actions/runs"


def ago(**time):
    return (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(**time)).isoformat()


def passed(**changes):
    """Forgejo's record of a pull request that passed on this commit."""
    return {"id": 7, "commit_sha": COMMIT, "event": "pull_request", "trigger_event": "pull_request", "status": "success",
            "workflow_id": "pr.yml", "is_fork_pull_request": False, "need_approval": False, "created": ago(hours=1),
            "stopped": ago(minutes=1),
            **changes}


MERGED = passed(id=8, event="push", trigger_event="push", status="running")


def listed(*runs):
    return {"workflow_runs": list(runs), "total_count": len(runs)}


def jobs(**others):
    names = {"already-passed": "skipped", "molecule": "success", "terraform (incus)": "success", **others}
    return [{"name": name, "status": status} for name, status in names.items()]


class Forgejo(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.server.asked.append((self.headers.get("Authorization"), self.path))
        answer = self.server.jobs if self.path == f"{RUNS}/7/jobs" else self.server.runs
        code, headers = 200, {}
        if isinstance(answer, tuple):
            code, headers, answer = answer
        body = answer if isinstance(answer, bytes) else json.dumps(answer).encode()
        self.send_response(code)
        for name, value in {"Content-Length": str(len(body)), **headers}.items():
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


class AlreadyPassed(unittest.TestCase):
    def ask(self, runs, found, **settings):
        """Return the answer, the reason, and what Forgejo was asked."""
        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Forgejo) as server:
            server.runs, server.jobs, server.asked = runs, found, []
            threading.Thread(target=server.serve_forever, daemon=True).start()
            env = {"GITHUB_API_URL": f"http://127.0.0.1:{server.server_port}/api/v1", "GITHUB_REPOSITORY": "acme/lab",
                   "GITHUB_SHA": COMMIT, "GITHUB_RUN_ATTEMPT": "1", "FORGE_TOKEN": TOKEN, **settings}
            done = subprocess.run([SCRIPT, "pr.yml"], env={**os.environ, **env}, capture_output=True, text=True,
                                  timeout=30, check=True)
            server.shutdown()
        self.assertNotIn(TOKEN, done.stderr)
        self.assertEqual(done.stderr.count("\n"), 1, done.stderr)
        return done.stdout, done.stderr, server.asked

    def test_a_commit_that_passed_needs_no_second_run(self):
        answer, why, asked = self.ask(listed(MERGED, passed()), jobs())
        self.assertEqual(answer, "answer=yes\n", why)
        # Forgejo's filter on the event misses a pull request that was updated.
        self.assertEqual(asked, [(f"token {TOKEN}", f"{RUNS}?head_sha={COMMIT}&workflow_id=pr.yml&limit=50"),
                                 (f"token {TOKEN}", f"{RUNS}/7/jobs")])

    def test_any_doubt_runs_everything(self):
        def one(**changes):
            return listed(MERGED, passed(**changes))
        good, fine = jobs(), one()
        for name, (runs, found, reason) in {
            "no run": (listed(MERGED), good, "no pull request"),
            "no list": ({"workflow_runs": None, "total_count": 0}, good, "no list of runs"),
            "no count": ({"workflow_runs": [passed()]}, good, "more runs"),
            "runs it left out": ({"workflow_runs": [passed()], "total_count": 2}, good, "more runs"),
            "another commit": (one(commit_sha="f" * 40), good, "didn't pass"),
            "it failed": (one(status="failure"), good, "didn't pass"),
            "it's still running": (one(status="running", stopped=None), good, "didn't pass"),
            "it failed since": (listed(MERGED, passed(id=9, status="failure"), passed()), good, "didn't pass"),
            "it failed before": (listed(MERGED, passed(), passed(id=6, status="failure")), good, "didn't pass"),
            "started by hand": (one(event="workflow_dispatch", trigger_event="workflow_dispatch"), good, "didn't pass"),
            "of no kind": (one(event="", trigger_event=""), good, "didn't pass"),
            "another workflow": (one(workflow_id="security.yml"), good, "didn't pass"),
            "another branch's rules": (one(trigger_event="pull_request_target"), good, "didn't pass"),
            "from a fork": (one(is_fork_pull_request=True), good, "didn't pass"),
            "it isn't said": (one(is_fork_pull_request=None), good, "didn't pass"),
            "not approved to run": (one(need_approval=True), good, "didn't pass"),
            "a number that's a path": (one(id="7/../7"), good, "didn't pass"),
            "it passed days ago": (one(created=ago(hours=25)), good, "a day ago"),
            "it passes tomorrow": (one(created=ago(hours=-1)), good, "a day ago"),
            "no time": (one(created=None), good, "when it passed"),
            "a time with no zone": (one(created="2026-12-28T10:00:00"), good, "when it passed"),
            "a job was skipped": (fine, jobs(molecule="skipped"), "molecule didn't pass"),
            "a job failed": (fine, jobs(molecule="failure"), "molecule didn't pass"),
            "one of a set failed": (fine, jobs(**{"terraform (unifi)": "failure"}), "terraform (unifi) didn't pass"),
            "a job with no name": (fine, [{"status": "success"}], "didn't name"),
            "only this job": (fine, good[:1], "no jobs"),
            "no jobs": (fine, None, "no list of jobs"),
            "jobs that aren't": (fine, ["yes"], "no list of jobs"),
            "refused": ((403, {}, b"no"), good, "403"),
            "the jobs are refused": (fine, (500, {}, b""), "500"),
            "sent to another address": ((302, {"Location": "/api/v1/elsewhere"}, b""), good, "302"),
            "not JSON": (b"<html>", good, "Expecting value"),
            "not an object": ([], good, "no runs"),
            "far too long": (json.dumps(fine).encode() + b" " * (9 << 20), good, "too long"),
        }.items():
            with self.subTest(name):
                answer, why, asked = self.ask(runs, found)
                self.assertEqual(answer, "answer=no\n", why)
                self.assertIn(reason, why)
                self.assertFalse([path for _, path in asked if "elsewhere" in path])

    def test_without_its_settings_everything_runs(self):
        for setting, value, reason in (
                ("GITHUB_API_URL", "", "GITHUB_API_URL isn't"), ("GITHUB_API_URL", "file:///etc", "GITHUB_API_URL isn't"),
                ("GITHUB_API_URL", "http://127.0.0.1:1", "refused"), ("GITHUB_REPOSITORY", "../users", "GITHUB_REPOSITORY isn't"),
                ("GITHUB_SHA", "main", "GITHUB_SHA isn't"), ("FORGE_TOKEN", "", "FORGE_TOKEN isn't"),
                ("GITHUB_RUN_ATTEMPT", "", "GITHUB_RUN_ATTEMPT isn't"), ("GITHUB_RUN_ATTEMPT", "2", "asked for it again")):
            with self.subTest(setting=setting, value=value):
                answer, why, _ = self.ask(listed(passed()), jobs(), **{setting: value})
                self.assertEqual(answer, "answer=no\n")
                self.assertIn(reason, why)

    def test_it_explains_itself(self):
        done = subprocess.run([SCRIPT, "--help"], capture_output=True, text=True, timeout=30, check=False)
        self.assertEqual(done.returncode, 0)
        self.assertIn("Usage: scripts/already-passed.py", done.stdout)
        for wrong in ([], ["pr"], ["../pr.yml"], ["pr.yml", "security.yml"]):
            with self.subTest(wrong):
                done = subprocess.run([SCRIPT, *wrong], capture_output=True, text=True, timeout=30, check=False)
                self.assertEqual((done.returncode, done.stdout), (2, ""))
                self.assertIn("WORKFLOW", done.stderr)


class Workflows(unittest.TestCase):
    def test_every_job_waits_for_the_answer(self):
        """A job that's left out here would run twice for each merge."""
        for name in ("pr.yml", "security.yml"):
            text = (ROOT / ".forgejo/workflows" / name).read_text(encoding="utf-8")
            workflow = yaml.safe_load(text)
            first = workflow["jobs"].pop("already-passed", {})
            with self.subTest(name):
                # Without this, a pull request could skip its own jobs.
                self.assertEqual(first.get("if"), "github.event_name == 'push'")
                self.assertIn(f'scripts/already-passed.py {name} >>"$GITHUB_OUTPUT"', [step.get("run") for step in first["steps"]])
                self.assertEqual(first["outputs"], {"answer": "${{ steps.look.outputs.answer }}"})
                self.assertNotIn("continue-on-error", text)
                self.assertGreaterEqual(len(workflow["jobs"]), 4)
            for job, body in workflow["jobs"].items():
                with self.subTest(f"{name}: {job}"):
                    self.assertEqual(body.get("needs"), "already-passed")
                    self.assertEqual(body.get("if"), "${{ !cancelled() && needs.already-passed.outputs.answer != 'yes' }}")


if __name__ == "__main__":
    unittest.main()
