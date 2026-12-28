#!/usr/bin/env python3
"""Say if this commit already passed a whole workflow in a pull request.

Usage: scripts/already-passed.py WORKFLOW

Pull requests are merged by fast-forward, so main gets the commit that CI has
just tested. The first job of pr.yml and of security.yml runs this on main, as
in "scripts/already-passed.py pr.yml", and the others run unless it prints
"answer=yes".

It asks Forgejo for its own record of the run, which nobody can write, unlike
a commit's status. Any doubt or fault prints "answer=no", with the reason on
stderr, so everything runs. So does running the whole workflow again by hand,
and a pass over a day old, as the list of known vulnerabilities moves on.

It reads GITHUB_API_URL, GITHUB_REPOSITORY, GITHUB_SHA and GITHUB_RUN_ATTEMPT,
which every job has, and the job's token in FORGE_TOKEN.
"""
import datetime
import http.client
import json
import os
import re
import sys
import urllib.parse
import urllib.request

# The job that runs this, which a pull request leaves out.
ASKING = "already-passed"
LONGEST = 8 << 20
FRESH = datetime.timedelta(days=1)


class Doubt(Exception):
    """Why this commit needs the full run."""


class StayHere(urllib.request.HTTPRedirectHandler):
    """Refuses to take the token to another address."""

    def redirect_request(self, *_):
        return None


def setting(name, pattern):
    value = os.environ.get(name, "")
    if not re.fullmatch(pattern, value):
        raise Doubt(f"{name} isn't set, or isn't right")
    return value


def get(path, token):
    request = urllib.request.Request(path, headers={"Authorization": f"token {token}"})
    with urllib.request.build_opener(StayHere).open(request, timeout=10) as answer:
        raw = answer.read(LONGEST + 1)
    if len(raw) > LONGEST:
        raise Doubt("the answer is too long")
    return json.loads(raw)


def records(value, what):
    if not isinstance(value, list) or not all(isinstance(one, dict) for one in value):
        raise Doubt(f"Forgejo gave no list of {what}")
    return value


def is_push(run):
    return run.get("event") == run.get("trigger_event") == "push"


def is_pass(run, sha, workflow):
    """Say if it passed by this commit's own rules.

    Forgejo calls a pull_request_target run a pull_request too, but it follows
    the workflow of another branch. Only trigger_event tells them apart.
    """
    return (run.get("commit_sha") == sha and run.get("workflow_id") == workflow
            and run.get("event") == run.get("trigger_event") == "pull_request"
            and run.get("status") == "success" and run.get("is_fork_pull_request") is False
            and run.get("need_approval") is False and isinstance(run.get("id"), int))


def check_age(run):
    """Go by when it was made: one job run again gives it a new end."""
    try:
        age = datetime.datetime.now(datetime.timezone.utc) - datetime.datetime.fromisoformat(run["created"])
    except (KeyError, TypeError, ValueError):
        raise Doubt("Forgejo doesn't say when it passed") from None
    if not datetime.timedelta(0) <= age <= FRESH:
        raise Doubt("it passed over a day ago")


def check_jobs(jobs):
    """A run counts as passed even if some of its jobs were skipped."""
    tested = [job for job in jobs if job.get("name") != ASKING]
    if not tested:
        raise Doubt("that run had no jobs")
    for job in tested:
        name = job.get("name")
        if not isinstance(name, str):
            raise Doubt("Forgejo didn't name a job")
        if job.get("status") != "success":
            raise Doubt(f"{name} didn't pass in the pull request")


def check(workflow):
    api = setting("GITHUB_API_URL", r"https?://[^\s?#]+")
    repository = setting("GITHUB_REPOSITORY", r"\w[\w.-]*/\w[\w.-]*")
    sha = setting("GITHUB_SHA", r"[0-9a-f]{40}|[0-9a-f]{64}")
    token = setting("FORGE_TOKEN", r"\S+")
    if setting("GITHUB_RUN_ATTEMPT", r"[0-9]+") != "1":
        raise Doubt("somebody asked for it again")
    runs = f"{api}/repos/{repository}/actions/runs"
    query = urllib.parse.urlencode({"head_sha": sha, "workflow_id": workflow, "limit": 50})
    found = get(f"{runs}?{query}", token)
    if not isinstance(found, dict):
        raise Doubt("Forgejo gave no runs")
    listed = records(found.get("workflow_runs"), "runs")
    if found.get("total_count") != len(listed):
        raise Doubt("there are more runs than Forgejo listed")
    tried = [run for run in listed if not is_push(run)]
    if not tried:
        raise Doubt("no pull request has tested this commit")
    for run in tried:
        if not is_pass(run, sha, workflow):
            raise Doubt("a pull request's run on this commit didn't pass, or can't be relied on")
        check_age(run)
        check_jobs(records(get(f"{runs}/{run['id']}/jobs", token), "jobs"))


def main():
    if sys.argv[1:] in (["-h"], ["--help"]):
        print(__doc__)
        return 0
    if len(sys.argv) != 2 or not re.fullmatch(r"[\w-]+\.yml", sys.argv[1]):
        print("already-passed: name one WORKFLOW, such as pr.yml", file=sys.stderr)
        return 2
    try:
        check(sys.argv[1])
    except (Doubt, OSError, ValueError, http.client.HTTPException) as why:
        reason = " ".join(str(why).split())
        print(f"already-passed: everything runs, because {reason}", file=sys.stderr)
        print("answer=no")
    else:
        print("already-passed: every job passed in a pull request on this commit", file=sys.stderr)
        print("answer=yes")
    return 0


if __name__ == "__main__":
    sys.exit(main())
