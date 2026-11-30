import http.client
import json
import pathlib
import sys
import threading
import time
import unittest
import urllib.error
import urllib.request

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import build  # noqa: E402
import server  # noqa: E402

INI = "[esp32]\ncustom_profile = esp32-devkit\n"
RECIPE = {"board": "esp32-devkit", "transport": "mqtt", "features": ["pins"], "log": 0}
BODY = {"recipe": RECIPE, "loop_cpp": None, "version": "1.2.0+0a1b2c3d"}


class ServerTest(unittest.TestCase):
    def setUp(self):
        self.gate = threading.Event()
        self.gate.set()

        def fake(req):
            self.gate.wait(5)
            if req.flags[0] == "-DIOT_TRANSPORT_WS=1":
                raise build.BuildError("error: compile failed")
            return b"IMG" + req.version.encode(), "linked"

        self.builds = server.Builds(fake)
        self.srv = server.make_server(("127.0.0.1", 0), "s3cret", "1.2.0", INI, self.builds)
        threading.Thread(target=self.srv.serve_forever, daemon=True).start()
        self.port = self.srv.server_address[1]

    def tearDown(self):
        self.gate.set()
        self.srv.shutdown()
        self.srv.server_close()

    def call(self, method, path, body=None, token="s3cret"):
        data = None if body is None else body if isinstance(body, bytes) else json.dumps(body).encode()
        req = urllib.request.Request(f"http://127.0.0.1:{self.port}{path}", data=data, method=method)
        if token:
            req.add_header("Authorization", "Bearer " + token)
        try:
            with urllib.request.urlopen(req, timeout=5) as r:
                return r.status, r.read()
        except urllib.error.HTTPError as e:
            return e.code, e.read()

    def finish(self, jid):
        for _ in range(100):
            st = json.loads(self.call("GET", f"/builds/{jid}")[1])
            if st["state"] in ("done", "failed"):
                return st
            time.sleep(0.05)
        self.fail("build did not finish")

    def test_token(self):
        self.assertEqual(self.call("GET", "/version", token=None)[0], 401)
        self.assertEqual(self.call("GET", "/version", token="wrong")[0], 401)
        self.assertEqual(self.call("GET", "/version"), (200, b'{"version": "1.2.0"}'))

    def test_build_and_image(self):
        code, b = self.call("POST", "/builds", BODY)
        self.assertEqual(code, 202)
        jid = json.loads(b)["id"]
        self.assertEqual(self.finish(jid), {"state": "done", "log_tail": "linked"})
        self.assertEqual(self.call("GET", f"/builds/{jid}/image"), (200, b"IMG1.2.0+0a1b2c3d"))

    def test_failed_build(self):
        jid = json.loads(self.call("POST", "/builds", {**BODY, "recipe": {**RECIPE, "transport": "ws"}})[1])["id"]
        self.assertEqual(self.finish(jid), {"state": "failed", "log_tail": "error: compile failed"})
        self.assertEqual(self.call("GET", f"/builds/{jid}/image")[0], 409)

    def test_image_before_done(self):
        self.gate.clear()
        jid = json.loads(self.call("POST", "/builds", BODY)[1])["id"]
        self.assertEqual(self.call("GET", f"/builds/{jid}/image")[0], 409)
        self.gate.set()
        self.finish(jid)

    def test_bad_requests(self):
        code, b = self.call("POST", "/builds", {**BODY, "recipe": {**RECIPE, "board": "rp2040"}})
        self.assertEqual(code, 400)
        self.assertIn("board must be one of", json.loads(b)["error"])
        self.assertEqual(self.call("POST", "/builds", {**BODY, "version": "9.9.9+0a1b2c3d"})[0], 400)
        self.assertEqual(self.call("GET", "/builds/nope")[0], 404)
        self.assertEqual(self.call("GET", "/nope")[0], 404)

    def test_malformed_recipe_is_400(self):
        bad = [
            {**BODY, "recipe": {**RECIPE, "board": ["x"]}},
            {**BODY, "recipe": {**RECIPE, "features": [{"a": 1}]}},
            {**BODY, "recipe": {**RECIPE, "features": [[1]]}},
            {**BODY, "version": "1.2.0+0a1b2c3d\n"},
            b"[" * 100000,  # RecursionError in json.loads, not a dropped connection
        ]
        for body in bad:
            with self.subTest(body=body if isinstance(body, bytes) else body["recipe"]["features"]):
                self.assertEqual(self.call("POST", "/builds", body)[0], 400)
        self.assertEqual(self.call("GET", "/version")[0], 200)  # the server still answers

    def test_queue_full_is_429(self):
        self.gate.clear()
        first = json.loads(self.call("POST", "/builds", BODY)[1])["id"]
        for _ in range(100):  # wait until the worker has taken the first job off the queue
            if self.builds.get(first)["state"] == "building":
                break
            time.sleep(0.05)
        for _ in range(server.MAX_QUEUED):
            self.assertEqual(self.call("POST", "/builds", BODY)[0], 202)
        code, b = self.call("POST", "/builds", BODY)
        self.assertEqual(code, 429)
        self.assertIn("queue is full", json.loads(b)["error"])
        self.gate.set()
        self.finish(first)

    def test_body_too_large(self):
        c = http.client.HTTPConnection("127.0.0.1", self.port, timeout=5)
        c.putrequest("POST", "/builds")
        c.putheader("Authorization", "Bearer s3cret")
        c.putheader("Content-Length", str(server.MAX_BODY + 1))
        c.endheaders()
        self.assertEqual(c.getresponse().status, 413)
        c.close()

    def test_keeps_the_last_finished(self):
        ids = []
        for _ in range(server.KEEP + 4):
            ids.append(self.builds.submit(None))
            self.builds.q.join()
        self.assertEqual(len(self.builds.jobs), server.KEEP + 1)
        self.assertIsNone(self.builds.get(ids[0]))
        self.assertIsNotNone(self.builds.get(ids[-1]))


if __name__ == "__main__":
    unittest.main()
