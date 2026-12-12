#include <unity.h>

#include <string.h>

#include <string>

#include <iot_provision.h>

#include "support.h"

namespace {

using iot::Result;

void testProvisionRequest() {
    char out[256];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeProvisionRequest("test-token_0001", "esp32-devkit", "1.0.0", out, sizeof out, n) ==
                     Result::Ok);
    const char want[] = R"({"token":"test-token_0001","board":"esp32-devkit","fw":"1.0.0"})";
    TEST_ASSERT_EQUAL_UINT32(strlen(want), n);
    TEST_ASSERT_EQUAL_STRING_LEN(want, out, n);
    TEST_ASSERT_TRUE(iot::encodeProvisionRequest("bad\"token", "esp32-devkit", "1.0.0", out, sizeof out, n) ==
                     Result::Invalid);
    TEST_ASSERT_TRUE(iot::encodeProvisionRequest("", "esp32-devkit", "1.0.0", out, sizeof out, n) == Result::Invalid);
    const std::string longFw(33, '1');
    TEST_ASSERT_TRUE(iot::encodeProvisionRequest("t", "esp32-devkit", longFw.c_str(), out, sizeof out, n) ==
                     Result::Invalid);
    TEST_ASSERT_TRUE(iot::encodeProvisionRequest("test-token_0001", "esp32-devkit", "1.0.0", out, 20, n) ==
                     Result::NoSpace);
    TEST_ASSERT_EQUAL_UINT32(0, n);
}

std::string response(const char* id, const char* secret, const char* endpoints) {
    return std::string(R"({"device_id":")") + id + R"(","secret":")" + secret + R"(","endpoints":)" + endpoints + "}";
}

void testProvisionResponse() {
    constexpr char kId[] = "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D";
    iot::Credentials c{};
    const std::string good =
        response(kId, "test-secret_0001",
                 R"({"mqtt":"mqtts://iot.example.com:8883","ws":"wss://iot.example.com/v1/device/ws"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(good.data(), good.size(), c) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING(kId, c.deviceId);
    TEST_ASSERT_EQUAL_STRING("test-secret_0001", c.secret);
    TEST_ASSERT_EQUAL_STRING("mqtts://iot.example.com:8883", c.url);
    TEST_ASSERT_TRUE(iot::checkCredentials(c) == Result::Ok);

    // The largest response the server sends (all three endpoints), padded to the cap: the provision pool must fit it.
    const std::string label(20, 'h');
    const std::string host = label + "." + label + "." + label;  // 62 chars: within kMaxHost and kMaxUrl
    std::string big = response(kId, std::string(64, 's').c_str(),
                               (R"({"http":"https://)" + host + R"(/v1/device","mqtt":"mqtts://)" + host +
                                R"(:8883","ws":"wss://)" + host + R"(/v1/device/ws"})")
                                   .c_str());
    TEST_ASSERT_TRUE(big.size() <= iot::kMaxProvisionResponse);
    big.insert(big.size() - 1, std::string(iot::kMaxProvisionResponse - big.size(), ' '));
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(big.data(), big.size(), c) == Result::Ok);

    const std::string bad[] = {
        response("nope", "s", R"({"mqtt":"mqtts://h"})"),
        response(kId, "has space", R"({"mqtt":"mqtts://h"})"),
        response(kId, "", R"({"mqtt":"mqtts://h"})"),
        response(kId, std::string(65, 's').c_str(), R"({"mqtt":"mqtts://h"})"),
        response(kId, "s", R"({"ws":"wss://h/v1/device/ws"})"),
        response(kId, "s", R"({"mqtt":"https://h"})"),
        response(kId, "s", R"({"mqtt":7})"),
        response(kId, "s", R"("mqtts://h")"),
        R"([1,2])",
        R"({"device_id":)",
        R"({"device_id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","secret":"s"})",
    };
    for (const std::string& b : bad) {
        TEST_ASSERT_TRUE_MESSAGE(iot::parseProvisionResponse(b.data(), b.size(), c) == Result::Invalid, b.c_str());
        TEST_ASSERT_EQUAL_STRING("", c.deviceId);
    }
    const std::string plain = response(kId, "s", R"({"mqtt":"mqtt://192.168.1.10:1883"})");
    const Result want = iot::kAllowPlaintext ? Result::Ok : Result::Invalid;
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(plain.data(), plain.size(), c) == want);
    const std::string huge = response(kId, "s", (R"({"mqtt":"mqtts://h","pad":")" + std::string(1100, 'x') + "\"}").c_str());
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(huge.data(), huge.size(), c) == Result::Invalid);
}

void testEndpointPerTransport() {
    using iot::Transport;
    constexpr char kId[] = "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D";
    TEST_ASSERT_TRUE(iot::kTransport == Transport::Mqtt);
    iot::Credentials c{};
    const std::string all = response(kId, "test-secret_0001",
                                     R"({"mqtt":"mqtts://iot.example.com:8883",)"
                                     R"("ws":"wss://iot.example.com/v1/device/ws",)"
                                     R"("http":"https://iot.example.com/v1/device"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(all.data(), all.size(), c, Transport::Ws) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("wss://iot.example.com/v1/device/ws", c.url);
    TEST_ASSERT_TRUE(iot::checkCredentials(c, Transport::Ws) == Result::Ok);
    TEST_ASSERT_TRUE(iot::checkCredentials(c, Transport::Mqtt) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::checkCredentials(c, Transport::Http) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(all.data(), all.size(), c, Transport::Http) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("https://iot.example.com/v1/device", c.url);
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(all.data(), all.size(), c) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("mqtts://iot.example.com:8883", c.url);

    const std::string wrongScheme = response(kId, "s", R"({"ws":"https://h/v1/device/ws"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(wrongScheme.data(), wrongScheme.size(), c, Transport::Ws) ==
                     Result::Invalid);
    const std::string noHttp = response(kId, "s", R"({"ws":"wss://h/v1/device/ws"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(noHttp.data(), noHttp.size(), c, Transport::Http) == Result::Invalid);
    TEST_ASSERT_EQUAL_STRING("", c.url);

    const Result want = iot::kAllowPlaintext ? Result::Ok : Result::Invalid;
    const std::string plainWs = response(kId, "s", R"({"ws":"ws://192.168.1.10:8080/v1/device/ws"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(plainWs.data(), plainWs.size(), c, Transport::Ws) == want);
    const std::string plainHttp = response(kId, "s", R"({"http":"http://192.168.1.10:8080/v1/device"})");
    TEST_ASSERT_TRUE(iot::parseProvisionResponse(plainHttp.data(), plainHttp.size(), c, Transport::Http) == want);
}

Result line(const char* raw, char (&out)[8]) { return iot::takeLine(raw, strlen(raw), out, sizeof out); }

void testTakeLine() {
    char out[8];
    TEST_ASSERT_TRUE(line("abc", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("abc", out);
    TEST_ASSERT_TRUE(line("abc\r", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("abc", out);
    TEST_ASSERT_TRUE(line("", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("", out);
    TEST_ASSERT_TRUE(line("1234567", out) == Result::Ok);
    TEST_ASSERT_TRUE(line("12345678", out) == Result::NoSpace);
    TEST_ASSERT_EQUAL_STRING("", out);
    TEST_ASSERT_TRUE(line("a\bc", out) == Result::Invalid);
    TEST_ASSERT_TRUE(line("a\tc", out) == Result::Invalid);
    TEST_ASSERT_TRUE(line("a\x7f", out) == Result::Invalid);
    TEST_ASSERT_TRUE(line("ab\r\r", out) == Result::Invalid);
    TEST_ASSERT_TRUE(line("caf\xc3\xa9", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("caf\xc3\xa9", out);
}

void testCaPemFromBase64() {
    char out[iot::kMaxCaPem];
    TEST_ASSERT_TRUE(iot::caPemFromBase64("QUJD", out, sizeof out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("-----BEGIN CERTIFICATE-----\nQUJD\n-----END CERTIFICATE-----\n", out);
    TEST_ASSERT_TRUE(iot::caPemFromBase64("QUI=", out, sizeof out) == Result::Ok);
    TEST_ASSERT_TRUE(iot::caPemFromBase64("QQ==", out, sizeof out) == Result::Ok);
    const std::string b64(68, 'A');
    TEST_ASSERT_TRUE(iot::caPemFromBase64(b64.c_str(), out, sizeof out) == Result::Ok);
    const std::string want = "-----BEGIN CERTIFICATE-----\n" + std::string(64, 'A') + "\nAAAA\n-----END CERTIFICATE-----\n";
    TEST_ASSERT_EQUAL_STRING(want.c_str(), out);
    const std::string max(iot::kMaxCaB64, 'A');
    TEST_ASSERT_TRUE(iot::caPemFromBase64(max.c_str(), out, sizeof out) == Result::Ok);
    TEST_ASSERT_EQUAL_UINT32(sizeof out - 1, strlen(out));
    const std::string over(iot::kMaxCaB64 + 4, 'A');
    TEST_ASSERT_TRUE(iot::caPemFromBase64(over.c_str(), out, sizeof out) == Result::Invalid);
    TEST_ASSERT_EQUAL_STRING("", out);
    const char* bad[] = {"", "QUJ", "QU=D", "Q===", "=QUJ", "QUJ\n", "QU-D", "QU_D", "QUJD QUJD"};
    for (const char* b : bad) {
        TEST_ASSERT_TRUE_MESSAGE(iot::caPemFromBase64(b, out, sizeof out) == Result::Invalid, b);
        TEST_ASSERT_EQUAL_STRING("", out);
    }
    TEST_ASSERT_TRUE(iot::caPemFromBase64("QUJD", out, 40) == Result::NoSpace);
    TEST_ASSERT_EQUAL_STRING("", out);
}

}

void runProvisionTests() {
    RUN_TEST(testProvisionRequest);
    RUN_TEST(testProvisionResponse);
    RUN_TEST(testEndpointPerTransport);
    RUN_TEST(testTakeLine);
    RUN_TEST(testCaPemFromBase64);
}
