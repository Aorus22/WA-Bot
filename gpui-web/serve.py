"""Local-only dev proxy serving the real GPUI WebAssembly app against a running backend."""
import argparse
import http.client
import json
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parent
ICONS_DIR = next(
    Path.home().glob(
        ".cargo/registry/src/*/gpui-kit-assets-1.1.0/assets/icons"
    ),
    None,
)
ASSETS = {
    "/": (ROOT / "index.html", "text/html; charset=utf-8"),
    "/wabot_web.js": (ROOT / "dist/wabot_web.js", "text/javascript"),
    "/wabot_web_bg.wasm": (ROOT / "dist/wabot_web_bg.wasm", "application/wasm"),
    "/Selawik-LICENSE.txt": (
        ROOT.parent / "desktop-gpui/crates/app/assets/fonts/Selawik-LICENSE.txt",
        "text/plain",
    ),
}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def _check_local(self):
        host = f"127.0.0.1:{self.server.server_port}"
        if self.headers.get("Host") != host:
            self.send_error(403)
            return False
        origin = self.headers.get("Origin")
        if origin is not None and origin != f"http://{host}":
            self.send_error(403)
            return False
        return True

    def _proxy(self, method):
        if not self._check_local():
            return
        if not self.path.startswith("/api/"):
            return self.send_error(404)
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length > 0 else None
        headers = {}
        if self.headers.get("Content-Type"):
            headers["Content-Type"] = self.headers["Content-Type"]
        conn = http.client.HTTPConnection("127.0.0.1", self.server.backend, timeout=45)
        try:
            conn.request(method, self.path, body=body, headers=headers)
            resp = conn.getresponse()
            data = resp.read()
            self.send_response(resp.status)
            ct = resp.getheader("Content-Type") or "application/octet-stream"
            self.send_header("Content-Type", ct)
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            self.send_header("X-Content-Type-Options", "nosniff")
            self.end_headers()
            self.wfile.write(data)
        except (OSError, http.client.HTTPException):
            self.send_error(502)
        finally:
            conn.close()

    def do_GET(self):
        if not self._check_local():
            return
        if self.path in ASSETS:
            path, mime = ASSETS[self.path]
            if not path.is_file():
                return self.send_error(404)
            return self._reply(path.read_bytes(), mime)
        if self.path.startswith("/assets/icons/") and ICONS_DIR is not None:
            name = self.path.removeprefix("/assets/icons/")
            if re.fullmatch(r"[A-Za-z0-9._-]+\.svg", name):
                icon_path = ICONS_DIR / name
                if icon_path.is_file():
                    return self._reply(icon_path.read_bytes(), "image/svg+xml")
            return self.send_error(404)
        if self.path.startswith("/api/"):
            return self._proxy("GET")
        self.send_error(404)

    def do_POST(self):
        self._proxy("POST")

    def do_PUT(self):
        self._proxy("PUT")

    def do_PATCH(self):
        self._proxy("PATCH")

    def do_DELETE(self):
        self._proxy("DELETE")

    def _reply(self, content, mime):
        self.send_response(200)
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(content)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Frame-Options", "DENY")
        self.send_header("Cross-Origin-Resource-Policy", "same-origin")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.end_headers()
        self.wfile.write(content)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--backend-port", type=int)
    parser.add_argument("--port", type=int, default=8787)
    args = parser.parse_args()
    with ThreadingHTTPServer(("127.0.0.1", args.port), Handler) as server:
        server.backend = args.backend_port or json.loads(
            (Path.home() / ".wa-bot/run/core.json").read_text()
        )["port"]
        print(f"http://127.0.0.1:{server.server_port} -> backend :{server.backend}", flush=True)
        server.serve_forever()
