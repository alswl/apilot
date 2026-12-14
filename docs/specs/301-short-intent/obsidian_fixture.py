"""Serve a synthetic Markdown task for a single local Apilot acceptance run."""

import hashlib
import hmac
import json
import os
from pathlib import Path
import re
import secrets
import ssl
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def serve_fixture(root):
    vault = root / "vault"
    vault.mkdir(mode=0o700)
    note = vault / "tasks.md"
    note.write_text("- [ ] Synthetic acceptance task 🆔 apilot-301-fixture\n", encoding="utf-8")
    (root / "openssl.cnf").write_text(
        "[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n"
        "[dn]\nCN=127.0.0.1\n[ext]\nsubjectAltName=IP:127.0.0.1\n",
        encoding="ascii",
    )
    subprocess.run(
        [
            "/usr/bin/openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
            "-days", "1", "-config", "openssl.cnf", "-keyout", "loopback.key",
            "-out", "loopback.pem",
        ],
        cwd=root, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    certificate = root / "loopback.pem"
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(certificate, root / "loopback.key")
    token = secrets.token_hex(16)
    lock = threading.Lock()

    class Bridge(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def source(self, allow_probe=False):
            if not hmac.compare_digest(self.headers.get("Authorization", "").encode(), ("Bearer " + token).encode()):
                self.send_error(401)
                return None
            if self.path == "/vault/tasks.md":
                return note
            if allow_probe and re.fullmatch(r"/vault/apilot-bridge-check-[a-f0-9]{24}\.md", self.path):
                return vault / self.path.rsplit("/", 1)[1]
            self.send_error(404)
            return None

        def do_GET(self):
            path = self.source(allow_probe=True)
            if path is None:
                return
            with lock:
                if not path.is_file():
                    self.send_error(404)
                    return
                data = path.read_bytes()
            self.send_response(200)
            self.send_header("X-Apilot-Conditional-Write", "vault-process-v1")
            self.send_header("ETag", etag(data))
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_PUT(self):
            path = self.source()
            if path is None:
                return
            size = self.headers.get("Content-Length", "")
            if not re.fullmatch(r"[0-9]{1,4}", size) or not 0 < int(size) <= 4096:
                self.send_error(400)
                return
            self.connection.settimeout(3)
            data = self.rfile.read(int(size))
            if len(data) != int(size):
                self.send_error(400)
                return
            with lock:
                if self.headers.get("If-Match") != etag(path.read_bytes()):
                    self.send_error(412)
                    return
                with tempfile.NamedTemporaryFile(dir=vault, delete=False) as tmp:
                    tmp.write(data)
                os.replace(tmp.name, path)
            self.send_response(204)
            self.end_headers()

    with ThreadingHTTPServer(("127.0.0.1", 0), Bridge) as server:
        server.socket = tls.wrap_socket(server.socket, server_side=True)
        config = root / "connection.json"
        config.write_text(json.dumps({
            "kind": "obsidian_tasks",
            "name": "Synthetic #301 acceptance",
            "vault": str(vault),
            "bridge_endpoint": f"https://127.0.0.1:{server.server_port}",
            "bridge_token": token,
            "bridge_certificate": certificate.read_text(encoding="ascii"),
            "write_enabled": True,
        }), encoding="utf-8")
        print(json.dumps({"connection_file": str(config), "note": str(note)}), flush=True)
        server.serve_forever()


def etag(data):
    return '"' + hashlib.sha256(data).hexdigest() + '"'


if __name__ == "__main__":
    os.umask(0o077)
    try:
        with tempfile.TemporaryDirectory(prefix="apilot-301-") as temp:
            serve_fixture(Path(temp).resolve())
    except KeyboardInterrupt:
        pass
