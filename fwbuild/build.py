"""One firmware build: recipe flags -> pio run -> size gate -> image.

One build at a time (server.py has one worker), so writing loop_gen.cpp in place is safe.
"""
import os
import pathlib
import subprocess
import sys

FIRMWARE = pathlib.Path(__file__).resolve().parent.parent / "firmware"
sys.path.insert(0, str(FIRMWARE / "scripts"))
import size_gate  # noqa: E402

GEN = pathlib.Path("src/loop_gen/loop_gen.cpp")
TAIL = 4096
TIMEOUT = 1800  # seconds; a cold ESP32 build is about 5 minutes


class BuildError(Exception):
    """The build ran and failed; the message is the log tail."""


def conf(ini_text, section, flags):
    """platformio.ini plus one env for this build. One env name per board keeps the cache warm."""
    lines = [ini_text.rstrip("\n"), "", f"[env:fw-{section}]", f"extends = {section}", "build_flags =",
             f"    ${{{section}.build_flags}}"]
    lines += [f"    {f}" for f in flags]
    return "\n".join(lines) + "\n"


def build(req, root=FIRMWARE, run=subprocess.run):
    """Build req in root (a firmware/ tree). Returns (image, log tail); raises BuildError."""
    root = pathlib.Path(root)
    env = f"fw-{req.section}"
    cfg = root / ".pio" / "fwbuild.ini"
    cfg.parent.mkdir(parents=True, exist_ok=True)
    cfg.write_text(conf((root / "platformio.ini").read_text(encoding="utf-8"), req.section, req.flags),
                   encoding="utf-8")
    gen = root / GEN
    stub = gen.read_bytes()
    key = root / ".pio" / "build_key.pem"
    if req.build_key is not None:
        key.write_text(req.build_key, encoding="utf-8")
    # embed_ota_key.py: "" = no build key, so the image accepts the release key only.
    key_env = str(key) if req.build_key is not None else ""
    try:
        if req.loop_cpp is not None:
            gen.write_bytes(req.loop_cpp.encode("utf-8"))
        # The version goes in through the environment, quoted the way release.py does it.
        flags = "'-DIOT_FW_VERSION=\"%s\"'" % req.version
        if os.environ.get("FWBUILD_ALLOW_PLAINTEXT") == "1":  # dev stack only (docker-compose.dev.yml)
            flags += " -DIOT_ALLOW_PLAINTEXT=1"
        p = run(["pio", "run", "-d", str(root), "-c", str(cfg), "-e", env],
                env={**os.environ, "PLATFORMIO_BUILD_FLAGS": flags,
                     "IOT_OTA_BUILD_PUBKEY": key_env},
                capture_output=True, text=True, timeout=TIMEOUT)
    except subprocess.TimeoutExpired:
        raise BuildError(f"build timed out after {TIMEOUT} s") from None
    finally:
        gen.write_bytes(stub)
    log = (p.stdout or "") + (p.stderr or "")
    if p.returncode != 0:
        raise BuildError(log[-TAIL:])
    code, table = size_gate.check(size_gate.parse(log), {}, False,
                                  {env: size_gate.BUDGETS[f"{req.section}-standard"]})
    log += "\n" + table + "\n"
    if code != 0:
        raise BuildError(log[-TAIL:])
    out = root / ".pio" / "build" / env
    # ESP32: scripts/factory_image.py merges the bootloader and partitions in; an ESP8266 app is already for offset 0.
    factory = out / "factory.bin"
    image = (factory if req.factory and factory.exists() else out / "firmware.bin").read_bytes()
    if req.version.encode() + b"\0" not in image:
        raise BuildError((log + f"version {req.version} not found in the image\n")[-TAIL:])
    return image, log[-TAIL:]
