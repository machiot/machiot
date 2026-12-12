"""PlatformIO pre-script: certs/ca.pem -> $BUILD_DIR/generated/iot_ca.h (kCaDer, the certificate as DER in PROGMEM).

The ESP8266 core has no embed_txtfiles. DER, not PEM: BearSSL's X509List copies DER with memcpy_P, so the array can
stay in flash, while PEM is decoded bytewise and would have to sit in DRAM (1.9 KB).
"""
import base64
import os

Import("env")  # noqa: F821 (provided by PlatformIO)

src = os.path.join(env.subst("$PROJECT_DIR"), "certs", "ca.pem")
out_dir = os.path.join(env.subst("$BUILD_DIR"), "generated")
os.makedirs(out_dir, exist_ok=True)
with open(src, "rb") as f:
    lines = [line.strip() for line in f.read().decode("ascii").strip().splitlines()]
if lines[0] != "-----BEGIN CERTIFICATE-----" or lines.count("-----BEGIN CERTIFICATE-----") != 1 or lines[-1] != "-----END CERTIFICATE-----":
    raise SystemExit(f"embed_ca: {src} must hold exactly one PEM certificate")
der = base64.b64decode("".join(lines[1:-1]), validate=True)
body = ",".join(str(b) for b in der)
text = (
    "#pragma once\n// Generated from certs/ca.pem by scripts/embed_ca.py. DO NOT EDIT.\n#include <pgmspace.h>\n"
    f"static const uint8_t kCaDer[] PROGMEM = {{{body}}};\n"
)
path = os.path.join(out_dir, "iot_ca.h")
if not os.path.exists(path) or open(path, encoding="ascii").read() != text:
    with open(path, "w", encoding="ascii", newline="\r\n") as f:
        f.write(text)
env.Append(CPPPATH=[out_dir])
