"""Isolated routing test. Does not read/change/reload the host Nginx service."""
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import socket
import subprocess
import tempfile
import threading
import time
from urllib.error import HTTPError
from urllib.request import HTTPRedirectHandler, Request, build_opener

ROOT = Path(__file__).resolve().parent.parent


class Upstream(BaseHTTPRequestHandler):
    def do_GET(self):
        body = json.dumps({"path": self.path, "host": self.headers["Host"]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


server = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
thread = threading.Thread(target=server.serve_forever, daemon=True)
thread.start()
try:
    with tempfile.TemporaryDirectory(prefix="proof-nginx-", dir="/tmp/opencode") as directory:
        p = Path(directory)
        with socket.socket() as probe:
            probe.bind(("127.0.0.1", 0))
            port = probe.getsockname()[1]
        location = (ROOT / "deploy/proof.location.conf").read_text().replace(
            "127.0.0.1:8095", f"127.0.0.1:{server.server_port}")
        config = p / "nginx.conf"
        config.write_text(
            f"pid {p}/nginx.pid;\nerror_log {p}/error.log;\nevents {{}}\n"
            f"http {{ access_log off; client_body_temp_path {p}/body; proxy_temp_path {p}/proxy;"
            f"server {{ listen 127.0.0.1:{port}; server_name dapps.faravel.app;"
            + location + "\nlocation / { return 404; } } }\n")
        command = ["nginx", "-p", str(p) + "/", "-c", str(config)]
        check = subprocess.run(command + ["-t"], capture_output=True, text=True)
        if check.returncode:
            raise RuntimeError(check.stderr)
        nginx = subprocess.Popen(command + ["-g", "daemon off;"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            # Bounded readiness of this test's own isolated subprocess.
            deadline = time.monotonic() + 5
            while True:
                try:
                    with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                        break
                except OSError:
                    if time.monotonic() >= deadline or nginx.poll() is not None:
                        raise RuntimeError("isolated Nginx failed to start")
                    threading.Event().wait(0.05)
            opener = build_opener(NoRedirect())
            paths = ["/proof/", "/proof/app.js", "/proof/style.css",
                     "/proof/api/config", "/proof/api/proofs/0x" + "a" * 64,
                     "/proof/p/0x" + "a" * 64]
            for path in paths:
                request = Request(f"http://127.0.0.1:{port}{path}", headers={"Host": "dapps.faravel.app"})
                with opener.open(request, timeout=5) as response:
                    result = json.load(response)
                assert result == {"path": path, "host": "dapps.faravel.app"}, result
            for path, status in [("/proof", 308), ("/unrelated-app/", 404), ("/api/config", 404)]:
                try:
                    opener.open(f"http://127.0.0.1:{port}{path}", timeout=5)
                    raise AssertionError("expected non-200")
                except HTTPError as error:
                    assert error.code == status, (path, error.code)
                    if status == 308:
                        assert error.headers["Location"].endswith("/proof/")
            evidence = {"result": "PASS", "isolatedNginx": True, "preservedPaths": paths,
                        "host": "dapps.faravel.app", "unrelatedRoutesNotForwarded": True,
                        "liveNginxChanges": False, "tlsDeploymentTested": False}
            destination = ROOT / "artifacts/acceptance/nginx-routing.json"
            destination.parent.mkdir(parents=True, exist_ok=True)
            destination.write_text(json.dumps(evidence, indent=2) + "\n")
            print(json.dumps(evidence, indent=2))
        finally:
            nginx.terminate()
            nginx.wait(timeout=5)
finally:
    server.shutdown()
    server.server_close()
