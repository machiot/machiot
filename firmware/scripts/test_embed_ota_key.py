import base64
import unittest
import embed_ota_key as k
POINT = b"\x04" + bytes(range(64))
def pem(der):
    b = base64.b64encode(der).decode()
    return "-----BEGIN PUBLIC KEY-----\n%s\n%s\n-----END PUBLIC KEY-----\n" % (b[:64], b[64:])
class EmbedOtaKeyTest(unittest.TestCase):
    def test_ec_point(self):
        self.assertEqual(k.ec_point(pem(k.SPKI_P256 + POINT)), POINT)
    def test_rejects_other_keys(self):
        other = bytearray(k.SPKI_P256 + POINT)
        other[20] ^= 1  # another curve OID
        for bad in (pem(bytes(other)), pem(k.SPKI_P256 + POINT[:-1]), "not a key"):
            with self.assertRaises(ValueError):
                k.ec_point(bad)
    def test_header(self):
        h = k.header(pem(k.SPKI_P256 + POINT))
        self.assertIn("static const char kOtaKeyPem[] =", h)
        self.assertIn('"-----BEGIN PUBLIC KEY-----\\n"', h)
        self.assertIn("static const uint8_t kOtaKeyQ[65] = {0x04, 0x00, 0x01,", h)
        self.assertIn("0x3f};", h)

    def test_header_without_build_key(self):
        h = k.header(pem(k.SPKI_P256 + POINT))
        self.assertIn("static const char* const kOtaBuildKeyPem = nullptr;", h)
        self.assertIn("static const size_t kOtaBuildKeyLen = 0;", h)
        self.assertIn("static const uint8_t* const kOtaBuildKeyQ = nullptr;", h)

    def test_header_with_build_key(self):
        other = b"\x04" + bytes(range(64, 128))
        h = k.header(pem(k.SPKI_P256 + POINT), pem(k.SPKI_P256 + other))
        self.assertIn("static const char kOtaBuildKeyPemData[] =", h)
        self.assertIn("static const char* const kOtaBuildKeyPem = kOtaBuildKeyPemData;", h)
        self.assertIn("static const size_t kOtaBuildKeyLen = sizeof kOtaBuildKeyPemData;", h)
        self.assertIn("static const uint8_t kOtaBuildKeyQData[65] = {0x04, 0x40, 0x41,", h)
        self.assertIn("static const uint8_t* const kOtaBuildKeyQ = kOtaBuildKeyQData;", h)

    def test_build_key_path(self):
        import os, tempfile
        with tempfile.TemporaryDirectory() as d:
            self.assertIsNone(k.build_key_path(d, {}))  # no certs/ota.build.pub.pem
            os.makedirs(os.path.join(d, "certs"))
            f = os.path.join(d, "certs", "ota.build.pub.pem")
            open(f, "w").close()
            self.assertEqual(k.build_key_path(d, {}), f)
            self.assertIsNone(k.build_key_path(d, {"IOT_OTA_BUILD_PUBKEY": ""}))  # explicitly none
            self.assertEqual(k.build_key_path(d, {"IOT_OTA_BUILD_PUBKEY": "/x.pem"}), "/x.pem")
