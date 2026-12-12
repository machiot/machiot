import os
import pathlib
import tempfile
import unittest

import setup_device


class FakeBoard:
    """Plays the firmware's serial setup (esp32_provision.cpp): prints, then waits for a line."""

    def __init__(self, refuse=None):
        self.script = [
            ("setup: send s within 5 s for serial setup; otherwise the Wi-Fi portal starts\r\n", "s"),
            ("Wi-Fi name: ", "home"),
            ("Wi-Fi password (empty for open): ", "pass1234"),
            ("Server URL: ", "http://192.168.1.10:8443"),
            ("Token: ", "tok"),
            ("CA certificate (base64, empty for built-in): ", "MIIBca=="),
        ]
        self.refuse = refuse
        self.out = b""
        self.sent = []
        self._next()

    def _next(self):
        if self.script:
            self.out += self.script[0][0].encode()
        else:
            self.out += b"Wi-Fi connected\r\nprovisioned as 01JDEVICE, restarting\r\n"

    @property
    def in_waiting(self):
        return len(self.out)

    def read(self, n):
        data, self.out = self.out[:n], self.out[n:]
        return data

    def write(self, data):
        line = data.decode()
        assert line.endswith("\n") and "\r" not in line
        prompt, want = self.script.pop(0)
        assert line[:-1] == want, (prompt, line)
        self.sent.append(line[:-1])
        if prompt.startswith("setup"):
            self._next()
            return
        if prompt.startswith(self.refuse or "\0"):
            self.out += b"invalid, try again\r\n"
            return
        self.out += b"ok\r\n"
        self._next()


class SetupTest(unittest.TestCase):
    def test_answers_every_prompt_and_returns_the_device_id(self):
        board = FakeBoard()
        got = setup_device.setup(setup_device.Console(board), "home", "pass1234", "http://192.168.1.10:8443", "tok", "MIIBca==")
        self.assertEqual(got, "01JDEVICE")
        self.assertEqual(board.sent, ["s", "home", "pass1234", "http://192.168.1.10:8443", "tok", "MIIBca=="])

    def test_stops_when_the_board_refuses_an_answer(self):
        board = FakeBoard(refuse="Server URL")
        with self.assertRaises(SystemExit) as e:
            setup_device.setup(setup_device.Console(board), "home", "pass1234", "http://192.168.1.10:8443", "tok", "")
        self.assertIn("Server URL", str(e.exception.code))


class EnvFileTest(unittest.TestCase):
    def test_reads_values_and_the_environment_wins(self):
        with tempfile.TemporaryDirectory() as d:
            f = pathlib.Path(d, "device.env")
            f.write_text("# c\n\nT_SSID = home net\nT_PASS=\nT_KEPT=file\nT_URL=http://a:1/?x=y\n")
            os.environ["T_KEPT"] = "env"
            try:
                setup_device.load_env_file(f)
                self.assertEqual(os.environ["T_SSID"], "home net")
                self.assertNotIn("T_PASS", os.environ)
                self.assertEqual(os.environ["T_KEPT"], "env")
                self.assertEqual(os.environ["T_URL"], "http://a:1/?x=y")
            finally:
                for k in ("T_SSID", "T_KEPT", "T_URL"):
                    os.environ.pop(k, None)


if __name__ == "__main__":
    unittest.main()
