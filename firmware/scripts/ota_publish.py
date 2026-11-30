"""Build a firmware image, sign it and upload it to the server for OTA. Standard library only. Run from firmware/:

  python scripts/ota_publish.py -e esp32-standard --server https://machiot.example.com:8443 --key ~/machiot-ota.pem
  python scripts/ota_publish.py -e esp32-standard ... --rollout            also roll it out to every device of the board
  python scripts/ota_publish.py -e esp32-standard ... --rollout -d <id>    only to these devices

Settings come from the repo-root .env (the one docker compose reads); an exported variable wins over it:
  MACHIOT_TOKEN        API token with the ota:write scope, made by an admin on the dashboard's API tokens page
  MACHIOT_PUBLIC_URL   default --server (MACHIOT_SERVER overrides it)
  IOT_OTA_KEY       default --key, the machiotsign private key ota-signing.pem
Signing uses machiotsign, so Go must be installed.
An http:// server builds with -DIOT_ALLOW_PLAINTEXT=1. The version defaults to 0.0.0-dev.<UTC time>, unique per run.
"""
import argparse
import datetime
import json
import os
import pathlib
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request

import release

FW = release.FW
ROOT = release.ROOT


def load_env(path):
    """KEY=VALUE lines of a .env file; blank lines, # comments and an optional `export ` are skipped."""
    out = {}
    if not path.is_file():
        return out
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.removeprefix("export ").split("=", 1)
        v = v.strip()
        if len(v) >= 2 and v[0] == v[-1] and v[0] in "\"'":
            v = v[1:-1]
        out[k.strip()] = v
    return out


def settings(dotenv, environ):
    """(token, server, key) with the environment taking precedence over .env."""
    cfg = dict(dotenv, **{k: v for k, v in environ.items() if v})  # an empty export does not hide .env
    return (cfg.get("MACHIOT_TOKEN", ""), cfg.get("MACHIOT_SERVER") or cfg.get("MACHIOT_PUBLIC_URL", ""),
            cfg.get("IOT_OTA_KEY", ""))


def default_version(now=None):
    """0.0.0-dev.20261122123456: sorts by build time and never repeats a version the server already has."""
    now = now or datetime.datetime.now(datetime.timezone.utc)
    return "0.0.0-dev." + now.strftime("%Y%m%d%H%M%S")


def check_version(v):
    if not release.SEMVER.fullmatch(v) or len(v) > release.MAX_VER:
        raise SystemExit("ota_publish: %r is not X.Y.Z[-pre] of at most %d characters" % (v, release.MAX_VER))
    return v


def build_flags(version, server, existing=""):
    """PLATFORMIO_BUILD_FLAGS for this build. The version passed SEMVER, so it holds no quotes."""
    flags = [existing.strip()] if existing.strip() else []
    flags.append("'-DIOT_FW_VERSION=\"%s\"'" % version)
    if server.startswith("http://"):
        flags.append("-DIOT_ALLOW_PLAINTEXT=1")
    return " ".join(flags)


def profile_of(env_name):
    for env, profile in release.envs(release.INI):
        if env == env_name:
            if not profile:
                raise SystemExit("ota_publish: env %s has no custom_profile" % env_name)
            return profile
    raise SystemExit("ota_publish: no [env:%s] in platformio.ini" % env_name)


def request(method, url, token, body, headers):
    req = urllib.request.Request(url, data=body, method=method, headers=dict(headers, Authorization="Bearer " + token))
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        raise SystemExit("ota_publish: %s %s -> %d %s" % (method, url, e.code, e.read().decode(errors="replace")))


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("-e", "--env", required=True, help="PlatformIO env, for example esp32-standard")
    token, server_default, key_default = settings(load_env(ROOT / ".env"), os.environ)
    p.add_argument("--server", default=server_default, help="server URL (MACHIOT_SERVER or MACHIOT_PUBLIC_URL)")
    p.add_argument("--key", default=key_default, help="ota-signing.pem (IOT_OTA_KEY)")
    p.add_argument("--version", default="", help="firmware version (default 0.0.0-dev.<UTC time>)")
    p.add_argument("--rollout", action="store_true", help="start a rollout of the uploaded image")
    p.add_argument("-d", "--device", action="append", default=[], help="rollout target (repeat); default all")
    p.add_argument("--no-build", action="store_true", help="upload the existing .pio image (must carry --version)")
    a = p.parse_args(argv)

    if not token:
        raise SystemExit("ota_publish: add MACHIOT_TOKEN=<API token with ota:write> to %s" % (ROOT / ".env"))
    if not a.server:
        raise SystemExit("ota_publish: pass --server or set MACHIOT_PUBLIC_URL in .env")
    key = pathlib.Path(a.key) if a.key else None
    if key is None or not key.is_file():
        raise SystemExit("ota_publish: pass --key or set IOT_OTA_KEY in .env to the machiotsign private key (ota-signing.pem)")
    if a.no_build and not a.version:
        raise SystemExit("ota_publish: --no-build needs the --version the image was built with")
    server = a.server.rstrip("/")
    version = check_version(a.version or default_version())
    board = profile_of(a.env)
    image = FW / ".pio" / "build" / a.env / "firmware.bin"

    if not a.no_build:
        env = dict(os.environ, PLATFORMIO_BUILD_FLAGS=build_flags(version, server,
                                                                  os.environ.get("PLATFORMIO_BUILD_FLAGS", "")))
        # The build embeds the matching public key; machiotsign keygen writes it beside the private key.
        pub = key.with_name(key.name.replace(".pem", ".pub.pem"))
        if "IOT_OTA_PUBKEY" not in env and not (FW / "certs" / "ota.pub.pem").is_file() and pub.is_file():
            env["IOT_OTA_PUBKEY"] = str(pub)
        print("build %s %s for board %s" % (a.env, version, board), flush=True)
        subprocess.run([sys.executable, "-m", "platformio", "run", "-e", a.env], cwd=FW, env=env, check=True)

    subprocess.run(["go", "run", "./cmd/machiotsign", "sign", "-key", str(key.resolve()), str(image)],
                   cwd=ROOT / "server", check=True)
    sig = pathlib.Path(str(image) + ".sig").read_text().strip()

    url = "%s/api/v1/firmware?%s" % (server, urllib.parse.urlencode({"board": board, "version": version}))
    fw = request("POST", url, token, image.read_bytes(),
                 {"X-Signature": sig, "Content-Type": "application/octet-stream"})
    print("uploaded firmware %s (%s %s)" % (fw.get("id"), board, version))

    if a.rollout:
        body = json.dumps({"firmware_id": fw["id"], "devices": a.device}).encode()
        ro = request("POST", server + "/api/v1/rollouts", token, body, {"Content-Type": "application/json"})
        print("started rollout %s" % ro.get("id"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
