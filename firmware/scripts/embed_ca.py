"""PlatformIO pre-script: certs/ca.pem -> $BUILD_DIR/generated/iot_ca.h (kCaPem, NUL-terminated).

The ESP8266 core has no embed_txtfiles. The array stays in RAM: BearSSL reads it bytewise.
"""
import os

Import("env")  # noqa: F821 (provided by PlatformIO)

src = os.path.join(env.subst("$PROJECT_DIR"), "certs", "ca.pem")
out_dir = os.path.join(env.subst("$BUILD_DIR"), "generated")
os.makedirs(out_dir, exist_ok=True)
with open(src, "rb") as f:
    pem = f.read()
if not pem.startswith(b"-----BEGIN CERTIFICATE-----"):
    raise SystemExit(f"embed_ca: {src} is not a PEM certificate")
body = ",".join(str(b) for b in pem)
text = (
    "#pragma once\n// Generated from certs/ca.pem by scripts/embed_ca.py. DO NOT EDIT.\n"
    f"static const char kCaPem[] = {{{body},0}};\n"
)
path = os.path.join(out_dir, "iot_ca.h")
if not os.path.exists(path) or open(path, encoding="ascii").read() != text:
    with open(path, "w", encoding="ascii", newline="\r\n") as f:
        f.write(text)
env.Append(CPPPATH=[out_dir])
