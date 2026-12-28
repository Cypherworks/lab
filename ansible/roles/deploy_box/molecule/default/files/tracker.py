"""Stands in for the incident tracker: two repairs, and what the box says."""
import json
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, HTTPServer

LOG = "/root/told"
fixes = {n: {"id": n, "action": "restart-example", "host": host, "status": "requested",
             "requested_at": datetime.now(timezone.utc).isoformat()}
         for n, host in ((1, "good"), (2, "bad"))}


class Tracker(BaseHTTPRequestHandler):
    def answer(self, status, body=b""):
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def allowed(self):
        if self.headers["Authorization"] == "Bearer not-a-real-token":
            return True
        self.answer(401)
        return False

    def do_GET(self):
        if self.allowed():
            now = datetime.now(timezone.utc).isoformat()
            waiting = [dict(f, requested_at=now) for f in fixes.values()]
            self.answer(200, json.dumps(waiting).encode())

    def do_POST(self):
        if not self.allowed():
            return
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        number, step = self.path.split("/")[-2:]
        with open(LOG, "a") as log:
            print(number, step, body, file=log)
        if step == "result":
            fixes.pop(int(number), None)
        else:
            fixes[int(number)]["status"] = "running"
        self.answer(204)


HTTPServer(("127.0.0.1", 8099), Tracker).serve_forever()
