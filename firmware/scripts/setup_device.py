"""Flash a board and set it up over USB: one command from a blank board to a device in the fleet.

Run from firmware/:

    python scripts/setup_device.py --ssid MyWiFi --name kitchen
    python scripts/setup_device.py --env esp8266-standard --port COM5 --erase --ssid MyWiFi

Steps: build and upload with PlatformIO, reset the board, answer its serial setup (Wi-Fi name and
password, server URL, a fresh one-time token from the API), then wait until it shows online.

Each setting can live in firmware/device.env (copy device.env.example) or the environment: IOT_WIFI_SSID, IOT_WIFI_PASS, MACHIOT_PUBLIC_URL (the
server URL the board uses), IOT_OTA_PUBKEY and MACHIOT_API_TOKEN (Admin, devices:write and devices:read; else --email and a
password prompt). Secrets never go on the command line: a missing one is prompted for.
"""
import argparse
import getpass
import os
import pathlib
import socket
import subprocess
import sys
import time

import requests
import serial
import serial.tools.list_ports

FIRMWARE = pathlib.Path(__file__).resolve().parent.parent
BOARDS = {"esp32": "esp32-devkit", "esp8266": "esp8266-nodemcu"}
USB_VIDS = {0x10C4, 0x1A86, 0x0403, 0x303A}


def load_env_file(path):
    """KEY=VALUE lines into os.environ; comments and empty values skipped, the environment wins."""
    if not path.exists():
        return
    for raw in path.read_text(encoding="utf-8-sig").splitlines():
        key, sep, value = raw.strip().partition("=")
        if sep and not key.startswith("#") and value.strip():
            os.environ.setdefault(key.strip(), value.strip())


def lan_url():
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(("192.0.2.1", 80))
        return "http://%s:8443" % s.getsockname()[0]
    finally:
        s.close()


def find_port():
    ports = [p.device for p in serial.tools.list_ports.comports() if p.vid in USB_VIDS]
    if len(ports) != 1:
        sys.exit("found %d USB serial boards %s: pick one with --port" % (len(ports), ports))
    return ports[0]


class Api:
    def __init__(self, base, email):
        self.base = base.rstrip("/")
        self.http = requests.Session()
        token = os.environ.get("MACHIOT_API_TOKEN")
        if token:
            self.http.headers["Authorization"] = "Bearer " + token
            return
        if not email:
            sys.exit("set MACHIOT_API_TOKEN or pass --email")
        body = {"email": email, "password": getpass.getpass("dashboard password: ")}
        r = self.http.post(self.base + "/api/v1/auth/login", json=body)
        if r.status_code == 401 and r.json().get("code") == "totp_required":
            body["totp"] = input("2FA code: ").strip()
            r = self.http.post(self.base + "/api/v1/auth/login", json=body)
        check(r, "sign-in")
        self.http.headers["X-CSRF-Token"] = r.json()["csrf_token"]
        if self.base.startswith(("http://localhost", "http://127.")):
            # The session cookie is Secure; browsers send it to http://localhost (machiotd --desktop's
            # dashboard port), requests does not, so every later call would be signed out.
            for c in self.http.cookies:
                c.secure = False

    def provisioning_token(self, board, name):
        r = self.http.post(self.base + "/api/v1/provisioning-tokens", json={"board": board, "name": name})
        check(r, "provisioning token")
        return r.json()["token"]

    def device_ca(self):
        """The CA the board must trust: base64 DER, or empty for the firmware's built-in one."""
        r = self.http.get(self.base + "/api/v1/device-setup")
        check(r, "device setup (the token needs devices:write)")
        return r.json().get("ca") or ""

    def online(self, device_id):
        r = self.http.get("%s/api/v1/devices/%s" % (self.base, device_id))
        check(r, "device status (the token needs devices:read)")
        return r.json().get("online") is True


def check(r, what):
    if not r.ok:
        sys.exit("%s failed: HTTP %d %s" % (what, r.status_code, r.text[:200]))


def flash(env, port, erase, plaintext):
    if not os.environ.get("IOT_OTA_PUBKEY") and not (FIRMWARE / "certs" / "ota.pub.pem").exists():
        sys.exit("no OTA public key: set IOT_OTA_PUBKEY or --pubkey (make one: "
                 "go run ./server/cmd/machiotsign keygen -out <dir>/ota-signing)")
    run_env = dict(os.environ)
    if plaintext:
        run_env["PLATFORMIO_BUILD_FLAGS"] = (run_env.get("PLATFORMIO_BUILD_FLAGS", "") + " -DIOT_ALLOW_PLAINTEXT=1").strip()
    pio = [sys.executable, "-m", "platformio", "run", "-e", env, "--upload-port", port]
    for target in (["erase"] if erase else []) + ["upload"]:
        if subprocess.run(pio + ["-t", target], cwd=FIRMWARE, env=run_env).returncode != 0:
            sys.exit("\n%s failed (see above). 'Wrong boot mode' or 'Failed to connect': hold the BOOT button "
                     "while it prints Connecting...., or press EN once with BOOT held; then rerun." % target)


class Console:
    """The board's serial line. Device log goes to stdout; what we send is never printed."""

    def __init__(self, port):
        self.port = port
        self.seen = ""
        self.taken = ""

    def expect(self, *texts, timeout=30.0):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            chunk = self.port.read(self.port.in_waiting or 1).decode("utf-8", "replace")
            if chunk:
                sys.stdout.write(chunk)
                sys.stdout.flush()
                self.seen += chunk
            for t in texts:
                i = self.seen.find(t)
                if i >= 0:
                    self.taken, self.seen = self.seen[:i], self.seen[i + len(t):]
                    return t
        return None

    def line(self, text):
        self.port.write(text.encode() + b"\n")

    def answer(self, prompt, value):
        if self.expect(prompt + ": ") is None:
            sys.exit("\nboard never asked for the %s" % prompt)
        self.line(value)
        if self.expect("ok", "invalid, try again", "too long") != "ok":
            sys.exit("\nboard refused the %s" % prompt)


def main():
    load_env_file(FIRMWARE / "device.env")
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--env", default="esp32-standard", help="PlatformIO env (default esp32-standard)")
    ap.add_argument("--port", help="serial port, such as COM5 (default: the one USB board found)")
    ap.add_argument("--ssid", default=os.environ.get("IOT_WIFI_SSID"), help="Wi-Fi name (default IOT_WIFI_SSID, else ask)")
    ap.add_argument("--name", default="", help="device name in the dashboard")
    ap.add_argument("--server", default=os.environ.get("MACHIOT_PUBLIC_URL") or lan_url(),
                    help="server URL the BOARD uses (default MACHIOT_PUBLIC_URL or http://<this PC's LAN IP>:8443)")
    ap.add_argument("--api", default="http://localhost:8443", help="server URL this PC uses for the API")
    ap.add_argument("--email", help="dashboard sign-in, when MACHIOT_API_TOKEN is not set")
    ap.add_argument("--pubkey", help="OTA public key PEM to compile in (default IOT_OTA_PUBKEY)")
    ap.add_argument("--erase", action="store_true", help="erase the flash first (forgets old Wi-Fi and credentials)")
    ap.add_argument("--no-flash", action="store_true", help="skip the build and upload; only set up")
    a = ap.parse_args()

    board = BOARDS.get(a.env.split("-")[0])
    if board is None:
        sys.exit("unknown env %s: expected esp32-* or esp8266-*" % a.env)
    if a.pubkey:
        os.environ["IOT_OTA_PUBKEY"] = str(pathlib.Path(a.pubkey).resolve())
    if a.server.startswith(("http://localhost", "http://127.")):
        sys.exit("--server %s is this PC, which the board cannot reach: use the LAN IP" % a.server)
    port = a.port or find_port()
    ssid = a.ssid or input("Wi-Fi name: ").strip()
    password = os.environ.get("IOT_WIFI_PASS")
    if password is None:
        password = getpass.getpass("Wi-Fi password (empty for open): ")
    api = Api(a.api, a.email)

    if not a.no_flash:
        flash(a.env, port, a.erase, a.server.startswith("http://"))
    token = api.provisioning_token(board, a.name or board)
    ca = api.device_ca()

    with serial.Serial() as s:
        s.port, s.baudrate, s.timeout = port, 115200, 0.2
        s.dtr = s.rts = False
        s.open()
        s.rts = True
        time.sleep(0.1)
        s.rts = False
        device_id = setup(Console(s), ssid, password, a.server, token, ca)

    print("\nprovisioned as %s; waiting for it to come online" % device_id)
    for _ in range(30):
        if api.online(device_id):
            print("online: open the dashboard and find %s" % (a.name or device_id))
            return
        time.sleep(2)
    sys.exit("not online after 60 s: check that the board reaches %s (firewall, MACHIOT_MQTT_BIND)" % a.server)


def setup(console, ssid, password, server, token, ca):
    """Answers the board's serial setup; returns the device ID it was provisioned as."""
    if console.expect("setup: send s", timeout=20) is None:
        sys.exit("\nno setup prompt: the board is probably already provisioned, rerun with --erase")
    console.line("s")
    console.answer("Wi-Fi name", ssid)
    console.answer("Wi-Fi password (empty for open)", password)
    console.answer("Server URL", server)
    console.answer("Token", token)
    console.answer("CA certificate (base64, empty for built-in)", ca)
    if console.expect("provisioned as ", "failed", timeout=60) != "provisioned as ":
        sys.exit("\nsetup failed on the board (see its log above)")
    console.expect(", restarting", timeout=5)
    return console.taken.strip()


if __name__ == "__main__":
    main()
