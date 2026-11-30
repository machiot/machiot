import unittest

import size_gate

HEAD = """Processing esp32-standard (platform: espressif32@6.9.0; board: esp32dev; framework: arduino)
RAM:   [=         ]  14.0% (used 45875 bytes from 327680 bytes)
Flash: [====      ]  40.0% (used 786432 bytes from 1966080 bytes)
"""
ESP8266 = """Processing esp8266-standard (platform: espressif8266@4.2.1; board: nodemcuv2; framework: arduino)
RAM:   [======    ]  60.0% (used 49152 bytes from 81920 bytes)
Flash: [====      ]  40.0% (used 417786 bytes from 1044464 bytes)
"""
HEAD += ESP8266
VARIANTS = HEAD.replace("-standard (", "-standard-ws (") + HEAD.replace("-standard (", "-standard-http (")
HEAD += VARIANTS
MINIMAL = """Processing esp32-minimal (platform: espressif32@6.9.0; board: esp32dev; framework: arduino)
RAM:   [=         ]  10.0% (used 32768 bytes from 327680 bytes)
Flash: [=         ]  10.0% (used 196608 bytes from 1966080 bytes)
Processing esp8266-minimal (platform: espressif8266@4.2.1; board: nodemcuv2; framework: arduino)
RAM:   [=         ]  10.0% (used 8192 bytes from 81920 bytes)
Flash: [=         ]  10.0% (used 104446 bytes from 1044464 bytes)
"""
HEAD += MINIMAL
LOOP = MINIMAL.replace("-minimal (", "-loop (")
HEAD += LOOP


def log(ram, flash):
    return (
        "Processing esp32-standard (platform: espressif32)\n"
        f"RAM:   [=   ]  1.0% (used {ram} bytes from 327680 bytes)\n"
        f"Flash: [=   ]  1.0% (used {flash} bytes from 1966080 bytes)\n"
    ) + ESP8266 + VARIANTS + MINIMAL + LOOP


class SizeGateTest(unittest.TestCase):
    def test_parse(self):
        self.assertEqual(
            {k: v for k, v in size_gate.parse(HEAD).items() if k.endswith("-standard")},
            {
                "esp32-standard": {"ram": (45875, 327680), "flash": (786432, 1966080)},
                "esp8266-standard": {"ram": (49152, 81920), "flash": (417786, 1044464)},
            },
        )

    def test_pass_and_growth(self):
        head = size_gate.parse(HEAD)
        same = size_gate.parse(log(45875, 786432))
        self.assertEqual(size_gate.check(head, same, False)[0], 0)
        smaller = size_gate.parse(log(45875, 700000))
        self.assertEqual(size_gate.check(head, smaller, False)[0], 2)  # +12 % flash
        self.assertEqual(size_gate.check(head, smaller, True)[0], 0)
        self.assertEqual(size_gate.check(head, {}, False)[0], 0)  # no baseline

    def test_budget(self):
        big = size_gate.parse(log(45875, 1200000))  # 61 % of the slot, over the 58 % budget
        self.assertEqual(size_gate.check(big, {}, True)[0], 1)  # approval does not waive it
        self.assertEqual(size_gate.check({}, {}, False)[0], 1)  # budgeted env missing

    def test_table(self):
        code, table = size_gate.check(size_gate.parse(HEAD), {}, False)
        self.assertEqual(code, 0)
        self.assertIn("| esp32-standard | flash | 786432 | 40.0 | 58.0 | new | ok |", table)
        self.assertIn("| esp8266-standard | ram | 49152 | 60.0 | 86.5 | new | ok |", table)

    def test_transport_variants(self):
        self.assertEqual(
            set(size_gate.BUDGETS),
            {f"{b}-standard{t}" for b in ("esp32", "esp8266") for t in ("", "-ws", "-http")}
            | {"esp32-minimal", "esp8266-minimal"}
            | {"esp32-loop", "esp8266-loop"},
        )
        self.assertEqual(size_gate.BUDGETS["esp8266-standard-http"], size_gate.BUDGETS["esp8266-standard"])
        table = size_gate.check(size_gate.parse(HEAD), {}, True)[1]
        self.assertIn("| esp8266-standard-http | ram | 49152 | 60.0 | 86.5 | new | ok |", table)

    def test_minimal_budgets_fit_inside_standard(self):
        for env in ("esp32-minimal", "esp8266-minimal"):
            flash, ram = size_gate.BUDGETS[env]
            std_flash, std_ram = size_gate.BUDGETS[env.replace("minimal", "standard")]
            self.assertLessEqual(flash, std_flash)
            self.assertLessEqual(ram, std_ram)

    def test_loop_budgets_equal_standard(self):
        # A loop build swaps pins for the loop; it gets the same ceiling as the full direct build.
        for b in ("esp32", "esp8266"):
            self.assertEqual(size_gate.BUDGETS[f"{b}-loop"], size_gate.BUDGETS[f"{b}-standard"])

    def test_custom_budgets(self):
        head = size_gate.parse(HEAD.replace("Processing esp32-standard (", "Processing fw-esp32 ("))
        one = {"fw-esp32": head["fw-esp32"]}
        self.assertEqual(size_gate.check(one, {}, False, {"fw-esp32": (58.0, 50.0)})[0], 0)
        self.assertEqual(size_gate.check(one, {}, False, {"fw-esp32": (39.0, 50.0)})[0], 1)  # flash is 40 %

    def test_esp8266_ram_budget(self):
        over = size_gate.parse(HEAD.replace("used 49152 bytes from 81920", "used 70900 bytes from 81920"))
        self.assertEqual(size_gate.check(over, {}, True)[0], 1)  # 86.56 % > 86.5 %


if __name__ == "__main__":
    unittest.main()
