import json
import pathlib
import re
import shutil
import tempfile
import unittest

import release

INI = """[env]
build_flags = -std=gnu++17

[env:native]
platform = native

; A board with OTA.
[esp32]
platform = espressif32@6.9.0
custom_profile = esp32-devkit  ; inline comments are allowed

[env:esp32-standard]
extends = esp32
build_flags =
    ${esp32.build_flags}
    -DIOT_TRANSPORT_MQTT=1

[uno]
platform = atmelavr
custom_profile = uno

[env:uno-standard]
extends = uno

[env:lost-standard]
platform = espressif32
"""


class Fixture(unittest.TestCase):
    def setUp(self):
        self.tmp = pathlib.Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.ini = self.tmp / "platformio.ini"
        self.ini.write_text(INI, encoding="utf-8")
        self.profiles = self.tmp / "profiles"
        self.profiles.mkdir()
        (self.profiles / "esp32-devkit.json").write_text('{"id": "esp32-devkit", "caps": ["gpio", "ota"]}')
        (self.profiles / "uno.json").write_text('{"id": "uno", "caps": ["gpio"]}')
        self.workflow = self.tmp / "firmware.yml"
        self.ci("esp32-standard uno-standard lost-standard")

    def ci(self, envs):
        self.workflow.write_text("jobs:\n  boards:\n    env:\n      ENVS: %s\n" % envs, encoding="utf-8")


class MatrixTest(Fixture):
    def test_version_from_tag(self):
        self.assertEqual(release.version_from_tag("firmware/v1.2.3"), "1.2.3")
        self.assertEqual(release.version_from_tag("firmware/v1.2.3-rc.1"), "1.2.3-rc.1")
        for bad in ("v1.2.3", "firmware/v1.2", "firmware/v01.2.3", "firmware/v1.2.3+b1",
                    "firmware/v1.2.3-" + "x" * 30):
            with self.assertRaises(SystemExit, msg=bad):
                release.version_from_tag(bad)

    def test_envs_skip_native_and_follow_extends(self):
        self.assertEqual(release.envs(self.ini),
                         [("esp32-standard", "esp32-devkit"), ("uno-standard", "uno"), ("lost-standard", "")])

    def test_matrix_reads_the_ota_cap(self):
        rows, errors = release.matrix(self.ini, self.profiles)
        self.assertEqual(rows, [{"env": "esp32-standard", "profile": "esp32-devkit", "ota": True},
                                {"env": "uno-standard", "profile": "uno", "ota": False}])
        self.assertEqual(len(errors), 1)
        self.assertIn("env:lost-standard", errors[0])

    def test_matrix_wants_the_profile_id_to_match(self):
        (self.profiles / "uno.json").write_text('{"id": "uno-r3", "caps": []}')
        _, errors = release.matrix(self.ini, self.profiles)
        self.assertTrue(any("env:uno-standard" in e for e in errors))

    def test_check_wants_ci_to_build_every_env(self):
        self.assertEqual(len(release.check(self.ini, self.profiles, self.workflow)), 1)  # only lost-standard
        self.ci("esp32-standard lost-standard old-standard")
        errors = release.check(self.ini, self.profiles, self.workflow)
        self.assertIn("missing ['uno-standard']", errors[-1])
        self.assertIn("unknown ['old-standard']", errors[-1])


ROWS = [{"env": "esp32-standard", "profile": "esp32-devkit", "ota": True},
        {"env": "uno-standard", "profile": "uno", "ota": False}]


class BuildTest(Fixture):
    def fake_pio(self, body):
        """A stand-in for subprocess.run that writes firmware.bin like `pio run -e <env>` does."""
        flags = []
        self.build_keys = []

        def run(cmd, cwd, env, check):
            self.assertEqual(cmd[:3], ["pio", "run", "-e"])
            self.assertTrue(check)
            flags.append(env["PLATFORMIO_BUILD_FLAGS"])
            self.build_keys.append(env.get("IOT_OTA_BUILD_PUBKEY"))
            d = pathlib.Path(cwd) / ".pio" / "build" / cmd[3]
            d.mkdir(parents=True, exist_ok=True)
            (d / "firmware.bin").write_bytes(body)
            if cmd[3].startswith("esp32"):
                (d / "factory.bin").write_bytes(b"factory" + body)
        return run, flags

    def test_build_stamps_copies_and_lists_ota_images(self):
        run, flags = self.fake_pio(b"\x00hello\x001.2.3\x00rest")
        out = self.tmp / "dist"
        release.build("1.2.3", out, ROWS, fw=self.tmp, run=run)
        self.assertEqual(flags, ["'-DIOT_FW_VERSION=\"1.2.3\"'"] * 2)
        self.assertEqual(self.build_keys, ["", ""])  # a release build never embeds the build key
        self.assertTrue((out / "iot-firmware-1.2.3-esp32-standard.bin").is_file())
        self.assertTrue((out / "iot-firmware-1.2.3-uno-standard.bin").is_file())
        self.assertTrue((out / "iot-firmware-1.2.3-esp32-standard.factory.bin").read_bytes().startswith(b"factory"))
        self.assertEqual((out / "iot-firmware-1.2.3-uno-standard.factory.bin").read_bytes(),
                         (out / "iot-firmware-1.2.3-uno-standard.bin").read_bytes())
        self.assertEqual((out / "to-sign.txt").read_text(), "iot-firmware-1.2.3-esp32-standard.bin\n")

    def test_build_refuses_an_unstamped_image(self):
        run, _ = self.fake_pio(b"\x000.0.0-dev\x00")
        with self.assertRaises(SystemExit):
            release.build("1.2.3", self.tmp / "dist", ROWS, fw=self.tmp, run=run)

    def test_constants_and_notes(self):
        h = self.tmp / "iot_config.h"
        h.write_text("#ifndef IOT_OTA_WINDOW_MS\n#define IOT_OTA_WINDOW_MS 120000\n#endif\n"
                     "constexpr int32_t kProtoVersion = 1;  // protocol\n", encoding="utf-8")
        self.assertEqual(release.constants(h), (1, 120000))
        text = release.notes("1.2.3", ROWS, 1, 120000)
        self.assertIn("device protocol v1", text)
        self.assertIn("`ota.rollback_window` at `120s`", text)
        self.assertIn("| esp32-standard | esp32-devkit | signed | `iot-firmware-1.2.3-esp32-standard.bin` |", text)
        self.assertIn("| uno-standard | uno | no |", text)


MANIFEST = """{
  "name": "IotCore",
  "version": "0.1.0",
  "description": "Envelope codec, dispatcher and device runtime for Machiot.",
  "keywords": ["iot", "mqtt"],
  "authors": [{ "name": "Machiot contributors" }],
  "repository": { "type": "git", "url": "https://github.com/machiot/machiot.git" },
  "license": "Apache-2.0",
  "frameworks": "*",
  "platforms": "*",
  "dependencies": { "bblanchon/ArduinoJson": "7.2.1" }
}
"""


class StageTest(Fixture):
    def lib(self):
        lib = self.tmp / "IotCore"
        (lib / "include").mkdir(parents=True)
        (lib / "src").mkdir()
        (lib / "library.json").write_text(MANIFEST, encoding="utf-8")
        (lib / "include" / "iot_a.h").write_text("#pragma once\n")
        (lib / "src" / "iot_a.cpp").write_text('#include "iot_a.h"\n')
        (self.tmp / "LICENSE").write_text("Apache-2.0\n")
        return lib

    def test_stage_writes_both_registry_layouts(self):
        out = self.tmp / "out"
        release.stage("1.2.3", out, self.lib(), self.tmp / "LICENSE", 1)
        pio = out / "platformio" / "IotCore"
        m = json.loads((pio / "library.json").read_text())
        self.assertEqual(m["version"], "1.2.3")
        self.assertTrue(m["description"].endswith("Speaks device protocol v1."))
        self.assertTrue((pio / "include" / "iot_a.h").is_file() and (pio / "LICENSE").is_file())
        ard = out / "arduino" / "IotCore"
        self.assertTrue((ard / "src" / "iot_a.h").is_file() and (ard / "src" / "iot_a.cpp").is_file())
        self.assertTrue((ard / "LICENSE").is_file())
        props = (ard / "library.properties").read_text()
        for line in ("name=IotCore", "version=1.2.3", "author=Machiot contributors",
                     "sentence=Envelope codec, dispatcher and device runtime for Machiot.",
                     "category=Communication", "url=https://github.com/machiot/machiot",
                     "architectures=*", "depends=ArduinoJson (=7.2.1)"):
            self.assertIn(line + "\n", props)

    def test_stage_refuses_a_name_clash(self):
        lib = self.lib()
        (lib / "src" / "iot_a.h").write_text("#pragma once\n")
        with self.assertRaises(SystemExit):
            release.stage("1.2.3", self.tmp / "out", lib, self.tmp / "LICENSE", 1)


class ReleaseWorkflowTest(unittest.TestCase):
    def jobs(self):
        text = (release.ROOT / ".github" / "workflows" / "release.yml").read_text(encoding="utf-8")
        parts = re.split(r"^  ([\w-]+):\n", text.split("\njobs:\n", 1)[1], flags=re.M)
        return text, dict(zip(parts[1::2], parts[2::2]))

    def test_trigger_and_jobs(self):
        text, jobs = self.jobs()
        self.assertIn('tags: ["v*", "firmware/v*"]', text)
        for name in ("firmware-build", "firmware-sign", "firmware-publish"):
            self.assertIn("if: startsWith(github.ref_name, 'firmware/v')", jobs[name])
        self.assertIn("--latest=false", jobs["firmware-sign"])

    def test_secrets_stay_out_of_the_build_job(self):
        _, jobs = self.jobs()
        self.assertNotIn("secrets.", jobs["firmware-build"])
        self.assertNotIn("environment:", jobs["firmware-build"])
        for job, secret in (("firmware-sign", "OTA_SIGNING_KEY"), ("firmware-publish", "PLATFORMIO_AUTH_TOKEN"),
                            ("firmware-publish", "ARDUINO_MIRROR_TOKEN")):
            self.assertEqual(sum(j.count("secrets." + secret) for j in jobs.values()), 1, secret)
            self.assertIn("secrets." + secret, jobs[job])
            self.assertIn("environment: firmware-release", jobs[job])


if __name__ == "__main__":
    unittest.main()
