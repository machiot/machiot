import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import build  # noqa: E402
import recipe  # noqa: E402

INI = "[esp32]\ncustom_profile = esp32-devkit\nbuild_flags = -DBOARD_ESP32\n"
STUB = b"// stub\r\n"
VERSION = "1.2.0+0a1b2c3d"
REQ = recipe.Request("esp32", ["-DIOT_TRANSPORT_MQTT=1", "-DIOT_FEATURE_PINS=0"], VERSION, "// generated\n")


def size_log(flash_pct):
    used = int(1966080 * flash_pct / 100)
    return (
        "Processing fw-esp32 (platform: espressif32@6.9.0; board: esp32dev; framework: arduino)\n"
        "RAM:   [=         ]  10.0% (used 32768 bytes from 327680 bytes)\n"
        f"Flash: [====      ]  {flash_pct:.1f}% (used {used} bytes from 1966080 bytes)\n"
    )


class FakePio:
    """Stands in for subprocess.run: records the call and leaves an image where pio would."""

    def __init__(self, root, code=0, flash_pct=40.0, image=b"\0" * 64 + VERSION.encode() + b"\0"):
        self.root, self.code, self.flash_pct, self.image = root, code, flash_pct, image

    def __call__(self, cmd, env=None, **kw):
        self.cmd, self.env = cmd, env
        self.gen = (self.root / build.GEN).read_bytes()  # what the compiler would see
        out = self.root / ".pio" / "build" / "fw-esp32"
        out.mkdir(parents=True, exist_ok=True)
        (out / "firmware.bin").write_bytes(self.image)
        return subprocess.CompletedProcess(cmd, self.code, size_log(self.flash_pct), "")


class BuildTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = pathlib.Path(self.tmp.name)
        (self.root / "platformio.ini").write_text(INI, encoding="utf-8")
        (self.root / build.GEN).parent.mkdir(parents=True)
        (self.root / build.GEN).write_bytes(STUB)

    def tearDown(self):
        self.tmp.cleanup()

    def test_factory(self):
        pio = FakePio(self.root)
        orig = pio.__call__
        def run(cmd, env=None, **kw):
            r = orig(cmd, env, **kw)
            (self.root / ".pio" / "build" / "fw-esp32" / "factory.bin").write_bytes(b"boot" + pio.image)
            return r
        image, _ = build.build(REQ._replace(factory=True), self.root, run)
        self.assertEqual(image, b"boot" + pio.image)

    def test_builds(self):
        pio = FakePio(self.root)
        image, log = build.build(REQ, self.root, pio)
        self.assertEqual(image, pio.image)
        self.assertEqual(pio.cmd[:2], ["pio", "run"])
        self.assertEqual(pio.cmd[-2:], ["-e", "fw-esp32"])
        self.assertEqual(pio.env["PLATFORMIO_BUILD_FLAGS"], "'-DIOT_FW_VERSION=\"1.2.0+0a1b2c3d\"'")
        self.assertEqual(pio.env["IOT_OTA_BUILD_PUBKEY"], "")  # REQ has no build key
        cfg = (self.root / ".pio" / "fwbuild.ini").read_text(encoding="utf-8")
        self.assertTrue(cfg.startswith(INI))
        self.assertIn(
            "[env:fw-esp32]\nextends = esp32\nbuild_flags =\n    ${esp32.build_flags}\n"
            "    -DIOT_TRANSPORT_MQTT=1\n    -DIOT_FEATURE_PINS=0\n",
            cfg,
        )
        self.assertEqual(pio.gen, b"// generated\n")
        self.assertEqual((self.root / build.GEN).read_bytes(), STUB)  # stub back for the next build
        self.assertIn("| fw-esp32 | flash |", log)

    def test_dev_plaintext(self):
        pio = FakePio(self.root)
        with mock.patch.dict(os.environ, {"FWBUILD_ALLOW_PLAINTEXT": "1"}):
            build.build(REQ, self.root, pio)
        self.assertEqual(pio.env["PLATFORMIO_BUILD_FLAGS"],
                         "'-DIOT_FW_VERSION=\"1.2.0+0a1b2c3d\"' -DIOT_ALLOW_PLAINTEXT=1")

    def test_build_key_is_written(self):
        pem = "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"
        pio = FakePio(self.root)
        build.build(REQ._replace(build_key=pem), self.root, pio)
        path = pathlib.Path(pio.env["IOT_OTA_BUILD_PUBKEY"])
        self.assertEqual(path, self.root / ".pio" / "build_key.pem")
        self.assertEqual(path.read_text(encoding="utf-8"), pem)

    def test_direct_build_keeps_the_stub(self):
        pio = FakePio(self.root)
        build.build(REQ._replace(loop_cpp=None), self.root, pio)
        self.assertEqual(pio.gen, STUB)

    def test_compile_error(self):
        with self.assertRaisesRegex(build.BuildError, "Processing fw-esp32"):
            build.build(REQ, self.root, FakePio(self.root, code=1))
        self.assertEqual((self.root / build.GEN).read_bytes(), STUB)

    def test_over_budget(self):
        with self.assertRaisesRegex(build.BuildError, "over budget"):  # esp32-standard flash budget is 58 %
            build.build(REQ, self.root, FakePio(self.root, flash_pct=59.0))

    def test_version_not_in_image(self):
        with self.assertRaisesRegex(build.BuildError, "not found in the image"):
            build.build(REQ, self.root, FakePio(self.root, image=b"other"))

    def test_timeout(self):
        def slow(cmd, **kw):
            raise subprocess.TimeoutExpired(cmd, build.TIMEOUT)

        with self.assertRaisesRegex(build.BuildError, "timed out"):
            build.build(REQ, self.root, slow)
        self.assertEqual((self.root / build.GEN).read_bytes(), STUB)


if __name__ == "__main__":
    unittest.main()
