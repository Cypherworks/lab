"""Takes the same options and files as the real service, and says nothing."""

import argparse
import http.server
import json
import os
import ssl
import sys
from pathlib import Path

import iniconfig

MOODS = ["usual", "warm", "witty", "sarcastic", "dark", "irritated", "angry", "serious"]

parser = argparse.ArgumentParser()
for name in ("voice", "token-file", "listen", "certificate", "key"):
    parser.add_argument(f"--{name}", required=True)
parser.add_argument("--owner", type=Path)
options = parser.parse_args()
if options.owner:
    options.owner.write_text("a voice\n")

for mood in MOODS:
    if Path(options.voice, f"{mood}.safetensors").read_text() != f"{mood}\n":
        sys.exit(f"{mood} isn't a voice")
weights = json.loads(Path("/models/english.yaml").read_text())["weights_path"]
if Path(weights).read_text() != "a model\n":
    sys.exit("that isn't the model")
if Path("/models/hearing/model.bin").read_text() != "ears\n":
    sys.exit("it can't hear")
if os.stat(options.token_file).st_mode & 0o077:
    sys.exit("other users can read the token")
token = Path(options.token_file).read_text().strip()
Path("/tmp/it-can-write-here").touch()


class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self) -> None:
        is_known = self.headers["Authorization"] == f"Bearer {token}"
        self.send_response(200 if is_known else 401)
        self.end_headers()
        self.wfile.write(iniconfig.__name__.encode() if is_known else b"")


host, _, port = options.listen.rpartition(":")
server = http.server.ThreadingHTTPServer((host, int(port)), Handler)
context = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
context.load_cert_chain(options.certificate, options.key)
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
