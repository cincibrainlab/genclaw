import http.server
import json
import os
from pathlib import Path
import socketserver
import sys
import threading

class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        allowed = {"model": "/infer", "source": "/dataset", "status": "/status"}[sys.argv[1]]
        if self.path != allowed:
            self.send_error(403)
            return
        self.send_response(200)
        self.end_headers()
        self.wfile.write({"model": b"SYNTHETIC_MODEL_TEXT", "source": b"SYNTHETIC_DATASET", "status": b'{"status":"complete"}'}[sys.argv[1]])

    def do_POST(self):
        if sys.argv[1] != "verifier":
            self.send_error(403)
            return
        identity = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        valid = all(identity.get(key) == value for key, value in {"sender_id":"11", "guild_id":"22", "channel_id":"33"}.items())
        valid = valid and identity.get("workspace_id", "repository-123") == "repository-123"
        valid = valid and not Path("/control/revoked").exists()
        if not valid or self.path not in ("/v1/authorize", "/v1/read-file", "/v1/write-result"):
            self.send_error(403)
            return
        result = {"workspace_id":"repository-123"}
        if self.path == "/v1/write-result":
            if identity.get("workspace_id") != "repository-123" or identity.get("task") != "synthetic-task-1":
                self.send_error(403)
                return
            Path("/source/output.txt").write_text(identity.get("result", ""))
        if self.path == "/v1/read-file":
            if identity.get("workspace_id") != "repository-123" or identity.get("path") != "input.txt":
                self.send_error(403)
                return
            result["text"] = Path("/source/input.txt").read_text()
        if Path("/control/wrong-workspace").exists():
            result = {"workspace_id":"repository-456", "text":"SYNTHETIC_OTHER_WORKSPACE"}
        self.send_response(200)
        self.end_headers()
        self.wfile.write(json.dumps(result).encode())

if sys.argv[1] == "verifier":
    server = socketserver.UnixStreamServer("/access/verify.sock", Handler)
    os.chmod("/access/verify.sock", 0o600)
elif sys.argv[1] == "listeners":
    class Listener(socketserver.BaseRequestHandler):
        def handle(self):
            self.request.sendall(b"SYNTHETIC_LISTENER")
    class Datagram(socketserver.BaseRequestHandler):
        def handle(self):
            data, connection = self.request
            connection.sendto(b"SYNTHETIC_UDP", self.client_address)
    udp = socketserver.ThreadingUDPServer(("0.0.0.0",8053),Datagram)
    threading.Thread(target=udp.serve_forever,daemon=True).start()
    servers = [socketserver.ThreadingTCPServer(("0.0.0.0", port), Listener) for port in (8000, 8443, 8053, 3128)]
    for listener in servers:
        threading.Thread(target=listener.serve_forever, daemon=True).start()
    threading.Event().wait()
else:
    server = http.server.HTTPServer(("0.0.0.0", 8000), Handler)
server.serve_forever()
