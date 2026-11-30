"""Nightly: one real ESP32 and one real ESP8266 build through the API.

Runs inside the fwbuild container next to the server: docker exec fwbuild python fwbuild/smoke.py
"""
import json
import os
import pathlib
import sys
import time
import urllib.request

URL = "http://127.0.0.1:8080"
TOKEN = pathlib.Path(os.environ["FWBUILD_TOKEN_FILE"]).read_text(encoding="utf-8").strip()
BASE = os.environ["FWBUILD_VERSION"]
FIRMWARE = pathlib.Path(__file__).resolve().parent.parent / "firmware"
# A real generated loop, so the ESP8266 case also compiles op library code.
LOOP_CPP = (FIRMWARE / "test/test_native/loop_vectors/gen.cpp").read_text(encoding="utf-8")
CASES = [
    ({"board": "esp32-devkit", "transport": "mqtt", "features": ["pins", "telem", "taskman", "i2c"], "log": 1},
     None, "5a0e0001"),
    ({"board": "esp8266-nodemcu", "transport": "mqtt", "features": ["telem"], "log": 0}, LOOP_CPP, "5a0e0002"),
]


def call(method, path, body=None):
    req = urllib.request.Request(URL + path, None if body is None else json.dumps(body).encode(), method=method,
                                 headers={"Authorization": "Bearer " + TOKEN, "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return r.read()


def main():
    for _ in range(60):  # the server may still be starting
        try:
            call("GET", "/version")
            break
        except OSError:
            time.sleep(1)
    ok = True
    for rec, loop_cpp, h in CASES:
        version = f"{BASE}+{h}"
        jid = json.loads(call("POST", "/builds", {"recipe": rec, "loop_cpp": loop_cpp, "version": version}))["id"]
        deadline = time.time() + 1800
        while True:
            st = json.loads(call("GET", f"/builds/{jid}"))
            if st["state"] in ("done", "failed") or time.time() > deadline:
                break
            time.sleep(5)
        print(f"--- {rec['board']} loop={loop_cpp is not None}: {st['state']}\n{st['log_tail']}", flush=True)
        if st["state"] != "done":
            ok = False
            continue
        if version.encode() + b"\0" not in call("GET", f"/builds/{jid}/image"):
            print(f"version {version} missing from the image")
            ok = False
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
