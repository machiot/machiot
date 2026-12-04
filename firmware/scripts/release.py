"""Firmware release helper. Standard library only. Run it from firmware/:

  python scripts/release.py check                  every env names a profile; ENVS lists every env
  python scripts/release.py build <tag> <out>      release images, to-sign.txt and notes.md
  python scripts/release.py stage <tag> <out>      IotCore copies for PlatformIO and Arduino

The board list is never written here: it is every [env:*] in platformio.ini except platform = native.
"""
import configparser
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys

FW = pathlib.Path(__file__).resolve().parent.parent
ROOT = FW.parent
INI = FW / "platformio.ini"
PROFILES = ROOT / "profiles"
WORKFLOW = ROOT / ".github" / "workflows" / "firmware.yml"
CONFIG_H = FW / "lib" / "IotCore" / "include" / "iot_config.h"
TAG_PREFIX = "firmware/v"
MAX_VER = 31  # kMaxVer in iot_config.h
SEMVER = re.compile(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?")


def version_from_tag(tag):
    """firmware/v1.2.3 -> 1.2.3. Exits on anything else, so a bad tag never builds."""
    v = tag[len(TAG_PREFIX):] if tag.startswith(TAG_PREFIX) else ""
    if not SEMVER.fullmatch(v) or len(v) > MAX_VER:
        raise SystemExit("release: %r is not firmware/vX.Y.Z[-pre] with a version of at most %d characters"
                         % (tag, MAX_VER))
    return v


def _option(ini, section, key):
    """A PlatformIO option, looked up through extends and then [env]. Values are raw: no ${} interpolation."""
    # ponytail: follows one extends name per section; PlatformIO allows a comma list. Split it if a board needs that.
    seen = set()
    while section and section not in seen:
        seen.add(section)
        if ini.has_option(section, key):
            return ini.get(section, key).strip()
        section = ini.get(section, "extends", fallback="").strip()
    return ini.get("env", key, fallback="").strip()


def envs(ini_path):
    """[(env, custom_profile)] for every [env:*] that is not platform = native, in file order."""
    ini = configparser.ConfigParser(interpolation=None, inline_comment_prefixes=(";",))
    ini.read(ini_path, encoding="utf-8")
    return [(s[len("env:"):], _option(ini, s, "custom_profile")) for s in ini.sections()
            if s.startswith("env:") and _option(ini, s, "platform") != "native"]


def matrix(ini_path=INI, profiles=PROFILES):
    """([{env, profile, ota}], [error]). ota is true when the profile has the "ota" cap."""
    rows, errors = [], []
    for env, profile in envs(ini_path):
        path = pathlib.Path(profiles) / (profile + ".json")
        data = json.loads(path.read_text(encoding="utf-8")) if profile and path.is_file() else {}
        if not profile or data.get("id") != profile:
            errors.append("env:%s: set custom_profile in its board section to a profile id from profiles/ (got %r)"
                          % (env, profile))
            continue
        rows.append({"env": env, "profile": profile, "ota": "ota" in data.get("caps", [])})
    return rows, errors


def ci_envs(workflow=WORKFLOW):
    m = re.search(r"^\s*ENVS:\s*(.*?)\s*$", pathlib.Path(workflow).read_text(encoding="utf-8"), re.M)
    return m.group(1).split() if m else []


def check(ini_path=INI, profiles=PROFILES, workflow=WORKFLOW):
    _, errors = matrix(ini_path, profiles)
    names, ci = {e for e, _ in envs(ini_path)}, set(ci_envs(workflow))
    if names != ci:
        errors.append("ENVS in firmware.yml must list every board env: missing %s, unknown %s"
                      % (sorted(names - ci), sorted(ci - names)))
    return errors


def asset(version, env):
    return "iot-firmware-%s-%s.bin" % (version, env)


def factory_asset(version, env):
    """The image a blank board is flashed with at offset 0 (the dashboard's USB flasher downloads it)."""
    return "iot-firmware-%s-%s.factory.bin" % (version, env)


def constants(config_h=CONFIG_H):
    """(protocol version, OTA rollback window in ms) as iot_config.h defines them."""
    text = pathlib.Path(config_h).read_text(encoding="utf-8")
    proto = re.search(r"kProtoVersion\s*=\s*(\d+)", text)
    window = re.search(r"#define\s+IOT_OTA_WINDOW_MS\s+(\d+)", text)
    if not proto or not window:
        raise SystemExit("release: kProtoVersion or IOT_OTA_WINDOW_MS not found in %s" % config_h)
    return int(proto.group(1)), int(window.group(1))


def build(version, out, rows, fw=FW, run=subprocess.run):
    """Builds every env with the version stamped in, copies the images to out/ and lists the OTA ones."""
    out = pathlib.Path(out)
    out.mkdir(parents=True, exist_ok=True)
    # The whole flag is single-quoted so PlatformIO keeps the inner quotes: kFw becomes the string "<version>".
    # IOT_OTA_BUILD_PUBKEY="" keeps the build key out: a release image carries the release key alone,
    # even when this maintainer has certs/ota.build.pub.pem locally.
    env = dict(os.environ, PLATFORMIO_BUILD_FLAGS="'-DIOT_FW_VERSION=\"%s\"'" % version, IOT_OTA_BUILD_PUBKEY="")
    to_sign = []
    for r in rows:
        run(["pio", "run", "-e", r["env"]], cwd=fw, env=env, check=True)
        image = pathlib.Path(fw) / ".pio" / "build" / r["env"] / "firmware.bin"
        if version.encode() + b"\0" not in image.read_bytes():
            raise SystemExit("release: %s does not contain the version %r; kFw was not stamped" % (image, version))
        shutil.copyfile(image, out / asset(version, r["env"]))
        # ESP32 builds write factory.bin (scripts/factory_image.py); elsewhere the app image starts at 0.
        factory = image.with_name("factory.bin")
        shutil.copyfile(factory if factory.is_file() else image, out / factory_asset(version, r["env"]))
        if r["ota"]:
            to_sign.append(asset(version, r["env"]) + "\n")
    (out / "to-sign.txt").write_text("".join(to_sign), encoding="utf-8")


def notes(version, rows, proto, window_ms):
    """The GitHub release notes. The workflow appends the changelog."""
    s = window_ms // 1000
    lines = [
        "Firmware %s. It speaks device protocol v%d." % (version, proto),
        "",
        "- Images marked `signed` have a `.sig` made with the production OTA key. Upload each one with its"
        " signature under version `%s` exactly, with `board=` from the table (docs/firmware/ota.md)." % version,
        "- The device rollback window is %d s: keep the server's `ota.rollback_window` at `%ds`." % (s, s),
        "- Images trust ISRG Root X1 and the production OTA public key. For another CA or key, build from source.",
        "- `.factory.bin` images are for a blank board: flash at offset 0 (the dashboard's USB flasher does).",
        "- `checksums.txt` has the SHA-256 of every file.",
        "",
        "| Env | Board | OTA | Image |",
        "|---|---|---|---|",
    ]
    lines += ["| %s | %s | %s | `%s` |" % (r["env"], r["profile"], "signed" if r["ota"] else "no",
                                          asset(version, r["env"])) for r in rows]
    return "\n".join(lines) + "\n"


def cmd_build(args):
    version, out = version_from_tag(args[0]), pathlib.Path(args[1])
    rows, errors = matrix()
    if errors:
        raise SystemExit("\n".join("release: " + e for e in errors))
    build(version, out, rows)
    proto, window_ms = constants()
    (out / "notes.md").write_text(notes(version, rows, proto, window_ms), encoding="utf-8")
    print("built %d images, %d to sign" % (len(rows), sum(r["ota"] for r in rows)))
    return 0


def properties(manifest, proto):
    """library.properties for the Arduino Library Manager, made from library.json."""
    author = manifest["authors"][0]["name"]
    deps = ", ".join("%s (=%s)" % (name.split("/")[-1], ver) for name, ver in manifest.get("dependencies", {}).items())
    fields = [
        ("name", manifest["name"]), ("version", manifest["version"]), ("author", author), ("maintainer", author),
        ("sentence", manifest["description"]),
        ("paragraph", "Speaks device protocol v%d. Bring your own board HAL (docs/firmware/porting-a-board.md)."
                      " Needs a core that compiles C++17." % proto),
        ("category", "Communication"), ("url", manifest["repository"]["url"].removesuffix(".git")),
        ("architectures", "*"), ("depends", deps),
    ]
    return "".join("%s=%s\n" % kv for kv in fields if kv[1])


def stage(version, out, lib=FW / "lib" / "IotCore", license_file=FW / "LICENSE", proto=1):
    """out/platformio/<name>/ for `pio pkg publish`; out/arduino/<name>/ for the Library Manager mirror."""
    lib, out = pathlib.Path(lib), pathlib.Path(out)
    manifest = json.loads((lib / "library.json").read_text(encoding="utf-8"))
    manifest["version"] = version
    ard = out / "arduino" / manifest["name"]
    (ard / "src").mkdir(parents=True)
    # Arduino builds put only src/ on the include path, so include/ and src/ are flattened into it.
    for f in sorted((lib / "include").iterdir()) + sorted((lib / "src").iterdir()):
        dest = ard / "src" / f.name
        if not f.is_file() or dest.exists():
            raise SystemExit("release: cannot flatten %s into the Arduino src/ (subfolder or name clash)" % f)
        shutil.copyfile(f, dest)
    shutil.copyfile(license_file, ard / "LICENSE")
    (ard / "library.properties").write_text(properties(manifest, proto), encoding="utf-8")
    pio = out / "platformio" / manifest["name"]
    shutil.copytree(lib, pio)
    shutil.copyfile(license_file, pio / "LICENSE")
    manifest["description"] += " Speaks device protocol v%d." % proto
    (pio / "library.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")


def cmd_stage(args):
    version = version_from_tag(args[0])
    stage(version, args[1], proto=constants()[0])
    print("staged IotCore %s in %s" % (version, args[1]))
    return 0


def cmd_check(_args):
    errors = check()
    for e in errors:
        print("release: " + e)
    print("release check failed" if errors else "ok")
    return 1 if errors else 0


COMMANDS = {"check": (0, cmd_check), "build": (2, cmd_build), "stage": (2, cmd_stage)}


def main(argv):
    name = argv[1] if len(argv) > 1 else ""
    if name not in COMMANDS or len(argv) - 2 != COMMANDS[name][0]:
        print(__doc__)
        return 2
    return COMMANDS[name][1](argv[2:])


if __name__ == "__main__":
    sys.exit(main(sys.argv))
