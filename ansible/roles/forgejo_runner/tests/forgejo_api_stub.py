#!/usr/bin/env python3
"""Stands in for Forgejo's runner API in daemon_runner.yml.

Answers POST /api/v1/orgs/<org>/actions/runners, a repository's
/api/v1/repos/<owner>/<repo>/actions/runners and the instance's
/api/v1/admin/actions/runners, as Forgejo does (201 with
id, uuid and token) when the request carries the expected token, 403 when it
carries another, and 404 for anything else. Every request is appended to the
log as one JSON line (method, path, authorization header, body) so the test
can check what the role sent and how often. Writes its pid beside the log so
the test can stop it.

    forgejo_api_stub.py PORT TOKEN LOG
"""
import json
import os
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT, TOKEN, LOG = int(sys.argv[1]), sys.argv[2], sys.argv[3]


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0))).decode()
        with open(LOG, "a") as fh:
            fh.write(json.dumps({"method": "POST", "path": self.path,
                                 "authorization": self.headers.get("Authorization"),
                                 "body": json.loads(body) if body else None}) + "\n")
        scoped = self.path.startswith(("/api/v1/orgs/", "/api/v1/repos/")) and self.path.endswith("/actions/runners")
        if not (scoped or self.path == "/api/v1/admin/actions/runners"):
            self.answer(404, {"message": "not found"})
        elif self.headers.get("Authorization") != f"token {TOKEN}":
            self.answer(403, {"message": "token is required"})
        else:
            self.answer(201, {"id": 7, "uuid": "uuid-from-stub", "token": "runner-token-from-stub"})

    def answer(self, status, payload):
        out = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


with open(LOG + ".pid", "w") as fh:
    fh.write(str(os.getpid()))
HTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
