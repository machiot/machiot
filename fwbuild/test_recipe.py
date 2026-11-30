import configparser
import pathlib
import sys
import unittest

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import recipe  # noqa: E402

INI = (HERE.parent / "firmware" / "platformio.ini").read_text(encoding="utf-8")

MINIMAL = {"board": "esp32-devkit", "transport": "mqtt", "features": ["pins"], "log": 0}
STANDARD = {"board": "esp32-devkit", "transport": "mqtt", "features": ["pins", "telem", "taskman", "i2c"], "log": 1}
LOOP = {"board": "esp8266-nodemcu", "transport": "mqtt", "features": ["telem", "taskman", "i2c"], "log": 1}


def preset(name):
    cp = configparser.ConfigParser(interpolation=None, strict=False)
    cp.read_string(INI)
    return set(cp[f"preset_{name}"]["build_flags"].split())


class RecipeTest(unittest.TestCase):
    def test_boards(self):
        self.assertEqual(recipe.boards(INI), {"esp32-devkit": "esp32", "esp8266-nodemcu": "esp8266"})

    def test_presets_match_the_ini(self):
        # Drift guard: a recipe and its preset in platformio.ini build the same firmware.
        # IOT_MDNS is a dev-only switch (.local URLs) that recipes don't expose; fwbuild keeps the default.
        self.assertEqual(set(recipe.flags(MINIMAL, loop=False)), preset("minimal") - {"-DIOT_MDNS=0"})
        self.assertEqual(set(recipe.flags(STANDARD, loop=False)), preset("standard"))
        self.assertEqual(set(recipe.flags(LOOP, loop=True)), preset("loop"))

    def test_flags_are_ordered(self):
        r = {**STANDARD, "transport": "ws", "features": ["i2c", "pins"], "log": 0}
        self.assertEqual(recipe.flags(r, loop=False), [
            "-DIOT_TRANSPORT_WS=1", "-DIOT_FEATURE_TELEM=0", "-DIOT_FEATURE_TASKMAN=0",
            "-DIOT_FEATURE_LOOP=0", "-DIOT_LOG_LEVEL=0",
        ])

    def test_rejects(self):
        cases = [
            ("unknown keys: colour", {**MINIMAL, "colour": "red"}),
            ("board must be one of", {**MINIMAL, "board": "rp2040"}),
            ("transport must be one of", {**MINIMAL, "transport": "lora"}),
            ("features must be", {**MINIMAL, "features": ["pins", "pins"]}),
            ("features must be", {**MINIMAL, "features": ["wifi"]}),
            ("features must be", {**MINIMAL, "features": "pins"}),
            ("log must be 0 or 1", {**MINIMAL, "log": 2}),
            ("log must be 0 or 1", {**MINIMAL, "log": True}),
            ("accept_build_key must be true or false", {**MINIMAL, "accept_build_key": 1}),
            ("recipe must be an object", ["esp32-devkit"]),
        ]
        for want, r in cases:
            with self.subTest(want=want, r=r), self.assertRaisesRegex(recipe.RecipeError, want):
                recipe.validate(r, INI, loop=False)

    def test_pins_and_loop_do_not_share_a_build(self):
        with self.assertRaisesRegex(recipe.RecipeError, "pins"):
            recipe.validate(STANDARD, INI, loop=True)
        self.assertEqual(recipe.validate(LOOP, INI, loop=True), "esp8266")

    def test_request(self):
        body = {"recipe": LOOP, "loop_cpp": "// gen\n", "version": "1.2.0+0a1b2c3d"}
        self.assertEqual(recipe.request(body, INI, "1.2.0"),
                         recipe.Request("esp8266", recipe.flags(LOOP, True), "1.2.0+0a1b2c3d", "// gen\n", None))
        direct = recipe.request({"recipe": MINIMAL, "loop_cpp": None, "version": "1.2.0+0a1b2c3d"}, INI, "1.2.0")
        self.assertIsNone(direct.loop_cpp)

    def test_build_key(self):
        pem = "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"
        r = {**MINIMAL, "accept_build_key": True}
        got = recipe.request({"recipe": r, "loop_cpp": None, "version": "1.2.0+0a1b2c3d", "build_key": pem}, INI, "1.2.0")
        self.assertEqual(got.build_key, pem)
        self.assertEqual(recipe.flags(r, loop=False), recipe.flags(MINIMAL, loop=False))  # not a -D flag
        cases = [
            ({"recipe": r, "version": "1.2.0+0a1b2c3d"}, "build_key"),  # accepted but missing
            ({"recipe": r, "version": "1.2.0+0a1b2c3d", "build_key": "x"}, "build_key"),
            ({"recipe": MINIMAL, "version": "1.2.0+0a1b2c3d", "build_key": pem}, "build_key"),  # not accepted
        ]
        for body, want in cases:
            with self.subTest(body=body), self.assertRaisesRegex(recipe.RecipeError, want):
                recipe.request(body, INI, "1.2.0")

    def test_telem_emit_needs_telem(self):
        # EMIT_TELEM nodes compile to op::telem(...); with telem off the device would drop them.
        no_telem = {**LOOP, "features": ["taskman", "i2c"]}
        body = {"recipe": no_telem, "loop_cpp": "op::telem(c, 0, x);\n", "version": "1.2.0+0a1b2c3d"}
        with self.assertRaisesRegex(recipe.RecipeError, "EMIT_TELEM"):
            recipe.request(body, INI, "1.2.0")
        body["loop_cpp"] = "// no emits\n"
        self.assertEqual(recipe.request(body, INI, "1.2.0").section, "esp8266")

    def test_request_rejects(self):
        long_base = "1.2.0-rc." + "a" * 20  # 29 chars: +9 for the hash is over kMaxVer (31)
        cases = [
            ("version", {"recipe": MINIMAL, "version": "1.2.0"}, "1.2.0"),
            ("version", {"recipe": MINIMAL, "version": "1.1.0+0a1b2c3d"}, "1.2.0"),
            ("version", {"recipe": MINIMAL, "version": "1.2.0+0A1B2C3D"}, "1.2.0"),
            ("version", {"recipe": MINIMAL, "version": "1.2.0+0a1b2c3d9"}, "1.2.0"),
            ("version", {"recipe": MINIMAL, "version": long_base + "+0a1b2c3d"}, long_base),
            ("loop_cpp", {"recipe": LOOP, "loop_cpp": "", "version": "1.2.0+0a1b2c3d"}, "1.2.0"),
            ("loop_cpp", {"recipe": LOOP, "loop_cpp": 5, "version": "1.2.0+0a1b2c3d"}, "1.2.0"),
            ("version", {"recipe": MINIMAL, "version": "1.2.0+0a1b2c3d\n"}, "1.2.0"),
            ("board must be one of", {"recipe": {**MINIMAL, "board": ["x"]}, "version": "1.2.0+0a1b2c3d"}, "1.2.0"),
            ("features must be", {"recipe": {**MINIMAL, "features": [{"a": 1}]}, "version": "1.2.0+0a1b2c3d"}, "1.2.0"),
            ("features must be", {"recipe": {**MINIMAL, "features": [[1]]}, "version": "1.2.0+0a1b2c3d"}, "1.2.0"),
            ("body must be an object", [], "1.2.0"),
        ]
        for want, body, base in cases:
            with self.subTest(body=body), self.assertRaisesRegex(recipe.RecipeError, want):
                recipe.request(body, INI, base)


if __name__ == "__main__":
    unittest.main()
