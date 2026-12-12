"""fwbuild HTTP API. Internal network only; every call needs the shared token.

Env: FWBUILD_TOKEN_FILE (the token), FWBUILD_VERSION (the base version, set in the image),
FWBUILD_HOST and FWBUILD_PORT (default 0.0.0.0:8080),
IOT_OTA_PUBKEY (read by firmware/scripts/embed_ota_key.py during each build),
FWBUILD_EXIT_ON_EOF (machiotd --desktop: exit when stdin closes, which it does when machiotd ends).
"""
import hmac
import json
import os
import pathlib
import queue
import sys
import threading
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import build
import recipe

PORT = int(os.environ.get("FWBUILD_PORT", "8080"))
HOST = os.environ.get("FWBUILD_HOST", "0.0.0.0")
MAX_BODY = 512 * 1024
KEEP = 16
MAX_QUEUED = 16
TIMEOUT = 30


class Builds:
    """FIFO queue with one worker.

    # ponytail: single worker; add workers when queue waits matter.
    """

    def __init__(self, run_build):
        self.run_build = run_build
        self.jobs, self.lock, self.q = {}, threading.Lock(), queue.Queue(MAX_QUEUED)
        threading.Thread(target=self._work, daemon=True).start()

    def submit(self, req):
        """Queue req and return its job id, or None when MAX_QUEUED builds are already pending."""
        jid = uuid.uuid4().hex
        with self.lock:
            if self.q.full():
                return None
            finished = [k for k, j in self.jobs.items() if j["state"] in ("done", "failed")]
            for k in finished[:-KEEP] if len(finished) > KEEP else []:
                del self.jobs[k]
            self.jobs[jid] = {"state": "queued", "log_tail": "", "image": None}
            self.q.put_nowait((jid, req))
        return jid

    def get(self, jid):
        with self.lock:
            j = self.jobs.get(jid)
            return dict(j) if j else None

    def _set(self, jid, **kw):
        with self.lock:
            self.jobs[jid].update(kw)

    def _work(self):
        while True:
            jid, req = self.q.get()
            self._set(jid, state="building")
            try:
                image, log = self.run_build(req)
                self._set(jid, state="done", image=image, log_tail=log)
            except build.BuildError as e:
                self._set(jid, state="failed", log_tail=str(e))
            except Exception as e:
                self._set(jid, state="failed", log_tail=f"internal error: {e!r}")
            finally:
                self.q.task_done()


def make_server(addr, token, base, ini_text, builds):
    want = f"Bearer {token}".encode()

    class Handler(BaseHTTPRequestHandler):
        timeout = TIMEOUT

        def _send(self, code, body, ctype="application/json"):
            if not isinstance(body, bytes):
                body = json.dumps(body).encode()
            self.send_response(code)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _authed(self):
            if hmac.compare_digest(self.headers.get("Authorization", "").encode(), want):
                return True
            self._send(401, {"error": "unauthorized"})
            return False

        def do_GET(self):
            if not self._authed():
                return
            parts = self.path.strip("/").split("/")
            if parts == ["version"]:
                return self._send(200, {"version": base})
            if len(parts) in (2, 3) and parts[0] == "builds":
                j = builds.get(parts[1])
                if j is None:
                    return self._send(404, {"error": "no such build"})
                if len(parts) == 2:
                    return self._send(200, {"state": j["state"], "log_tail": j["log_tail"]})
                if parts[2] == "image":
                    if j["state"] != "done":
                        return self._send(409, {"error": f"build is {j['state']}"})
                    return self._send(200, j["image"], "application/octet-stream")
            self._send(404, {"error": "not found"})

        def do_POST(self):
            if not self._authed():
                return
            if self.path != "/builds":
                return self._send(404, {"error": "not found"})
            try:
                n = int(self.headers.get("Content-Length") or 0)
            except ValueError:
                n = -1
            if n < 0 or n > MAX_BODY:
                self.close_connection = True
                return self._send(413, {"error": f"body must be at most {MAX_BODY} bytes"})
            raw = self.rfile.read(n)
            try:
                req = recipe.request(json.loads(raw or b"null"), ini_text, base)
            except (ValueError, TypeError, RecursionError) as e:
                return self._send(400, {"error": str(e)})
            jid = builds.submit(req)
            if jid is None:
                return self._send(429, {"error": f"build queue is full ({MAX_QUEUED} pending)"})
            self._send(202, {"id": jid})

        def log_message(self, fmt, *args):
            pass

    return ThreadingHTTPServer(addr, Handler)


def main():
    token = pathlib.Path(os.environ["FWBUILD_TOKEN_FILE"]).read_text(encoding="utf-8").strip()
    if not token:
        sys.exit("fwbuild: FWBUILD_TOKEN_FILE is empty")
    base = os.environ["FWBUILD_VERSION"]
    ini_text = (build.FIRMWARE / "platformio.ini").read_text(encoding="utf-8")
    srv = make_server((HOST, PORT), token, base, ini_text, Builds(build.build))
    print(f"fwbuild {base} listening on :{PORT}", flush=True)
    if os.environ.get("FWBUILD_EXIT_ON_EOF"):
        threading.Thread(target=lambda: (sys.stdin.read(), os._exit(0)), daemon=True).start()
    srv.serve_forever()


if __name__ == "__main__":
    main()
