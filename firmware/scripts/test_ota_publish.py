import datetime
import pathlib
import tempfile
import unittest

import ota_publish


class OtaPublishTest(unittest.TestCase):
    def test_default_version_is_valid_and_timestamped(self):
        now = datetime.datetime(2026, 11, 22, 12, 34, 56, tzinfo=datetime.timezone.utc)
        v = ota_publish.default_version(now)
        self.assertEqual(v, "0.0.0-dev.20261122123456")
        self.assertEqual(ota_publish.check_version(v), v)

    def test_bad_version_exits(self):
        for v in ["1.2", "1.2.3\"", "1.2.3-" + "x" * 40]:
            with self.assertRaises(SystemExit):
                ota_publish.check_version(v)

    def test_build_flags(self):
        self.assertEqual(ota_publish.build_flags("1.2.3", "https://iot.example.com"),
                         "'-DIOT_FW_VERSION=\"1.2.3\"'")
        self.assertEqual(ota_publish.build_flags("1.2.3", "http://192.0.2.10:8443", " -DFOO=1 "),
                         "-DFOO=1 '-DIOT_FW_VERSION=\"1.2.3\"' -DIOT_ALLOW_PLAINTEXT=1")

    def test_env_file_and_precedence(self):
        with tempfile.TemporaryDirectory() as d:
            p = pathlib.Path(d) / ".env"
            p.write_text("# dev\nMACHIOT_PUBLIC_URL=http://192.0.2.10:8443\nexport MACHIOT_TOKEN=\"abc=1\"\n\n"
                         "IOT_OTA_KEY='~/machiot-ota.pem'\n", encoding="utf-8")
            dotenv = ota_publish.load_env(p)
        self.assertEqual(ota_publish.settings(dotenv, {}),
                         ("abc=1", "http://192.0.2.10:8443", "~/machiot-ota.pem"))
        self.assertEqual(ota_publish.settings(dotenv, {"MACHIOT_TOKEN": "x", "MACHIOT_SERVER": "http://h"})[:2],
                         ("x", "http://h"))
        self.assertEqual(ota_publish.load_env(pathlib.Path(d) / "missing"), {})

    def test_profile_of(self):
        self.assertEqual(ota_publish.profile_of("esp32-standard"), "esp32-devkit")
        with self.assertRaises(SystemExit):
            ota_publish.profile_of("nope")


if __name__ == "__main__":
    unittest.main()
