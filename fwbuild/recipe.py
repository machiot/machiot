"""Recipe -> PlatformIO build flags. Pure: no I/O.

A recipe is {board, transport, features, log, accept_build_key?}. The flag rules match platformio.ini:
features default on (IOT_FEATURE_<X>=0 turns one off), IOT_LOG_LEVEL defaults to 1,
and a build without a loop sets IOT_FEATURE_LOOP=0.
"""
import collections
import configparser
import re

TRANSPORTS = ("mqtt", "ws", "http")
FEATURES = ("pins", "telem", "taskman", "i2c")
KEYS = {"board", "transport", "features", "log", "accept_build_key"}
PEM_RE = re.compile(r"^-----BEGIN PUBLIC KEY-----\n[A-Za-z0-9+/=\n]+-----END PUBLIC KEY-----\n?$")
MAX_VER = 31  # kMaxVer in firmware/lib/IotCore/include/iot_config.h
VERSION_RE = re.compile(r"([0-9A-Za-z.-]+)\+[0-9a-f]{8}")  # used with fullmatch: "$" accepts a trailing newline
# loopfmt/codegen.go emits one call of this form per EMIT_TELEM node.
TELEM_EMIT = "op::telem("

# factory: the image is the full flash for offset 0 (the USB flasher), not the OTA app.
Request = collections.namedtuple("Request", "section flags version loop_cpp build_key factory", defaults=(None, False))


class RecipeError(ValueError):
    """The request is wrong; the API answers 400 with this message."""


def boards(ini_text):
    """{profile: section} for every board section, i.e. every non-env section with custom_profile."""
    cp = configparser.ConfigParser(interpolation=None, strict=False)
    cp.read_string(ini_text)
    return {
        cp[s]["custom_profile"]: s
        for s in cp.sections()
        if s != "env" and not s.startswith("env:") and "custom_profile" in cp[s]
    }


def validate(r, ini_text, loop):
    """Check a recipe; return its board section (esp32, esp8266)."""
    if not isinstance(r, dict):
        raise RecipeError("recipe must be an object")
    extra = set(r) - KEYS
    if extra:
        raise RecipeError(f"unknown keys: {', '.join(sorted(extra))}")
    known = boards(ini_text)
    if not isinstance(r.get("board"), str) or r.get("board") not in known:
        raise RecipeError(f"board must be one of {', '.join(sorted(known))}")
    if r.get("transport") not in TRANSPORTS:
        raise RecipeError(f"transport must be one of {', '.join(TRANSPORTS)}")
    f = r.get("features")
    if not isinstance(f, list) or any(not isinstance(x, str) or x not in FEATURES for x in f) or len(set(f)) != len(f):
        raise RecipeError(f"features must be a list of distinct names from {', '.join(FEATURES)}")
    if type(r.get("log")) is not int or r["log"] not in (0, 1):
        raise RecipeError("log must be 0 or 1")
    if type(r.get("accept_build_key", False)) is not bool:
        raise RecipeError("accept_build_key must be true or false")
    if loop and "pins" in f:
        raise RecipeError("pins and a loop cannot share a build: the loop owns the pins")
    return known[r["board"]]


def flags(r, loop):
    """The -D flags for a validated recipe, in a fixed order."""
    out = [f"-DIOT_TRANSPORT_{r['transport'].upper()}=1"]
    out += [f"-DIOT_FEATURE_{x.upper()}=0" for x in FEATURES if x not in r["features"]]
    if not loop:
        out.append("-DIOT_FEATURE_LOOP=0")
    if r["log"] != 1:
        out.append(f"-DIOT_LOG_LEVEL={r['log']}")
    return out


def request(body, ini_text, base):
    """Validate a POST /builds body against this fwbuild's base version."""
    if not isinstance(body, dict):
        raise RecipeError("body must be an object")
    loop_cpp = body.get("loop_cpp")
    if loop_cpp is not None and (not isinstance(loop_cpp, str) or not loop_cpp):
        raise RecipeError("loop_cpp must be C++ source or null")
    section = validate(body.get("recipe"), ini_text, loop_cpp is not None)
    # With telem off the device drops EMIT_TELEM nodes silently; refuse the build instead.
    if loop_cpp is not None and "telem" not in body["recipe"]["features"] and TELEM_EMIT in loop_cpp:
        raise RecipeError("the loop has telemetry emits (EMIT_TELEM): telem must be in features")
    v = body.get("version")
    m = VERSION_RE.fullmatch(v) if isinstance(v, str) else None
    if m is None or m.group(1) != base or len(v) > MAX_VER:
        raise RecipeError(f"version must be {base}+<8 lowercase hex>, at most {MAX_VER} characters")
    bk = body.get("build_key")
    if body["recipe"].get("accept_build_key", False):
        if not isinstance(bk, str) or not PEM_RE.match(bk):
            raise RecipeError("build_key must be the PEM public key when accept_build_key is true")
    elif bk is not None:
        raise RecipeError("build_key must be null when accept_build_key is false")
    factory = body.get("factory", False)
    if not isinstance(factory, bool):
        raise RecipeError("factory must be true or false")
    return Request(section, flags(body["recipe"], loop_cpp is not None), v, loop_cpp, bk, factory)
