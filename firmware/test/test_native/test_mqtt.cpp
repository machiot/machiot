#include <unity.h>

#include <string.h>

#include <string>

#include <iot_mqtt.h>

#include "support.h"

namespace {

using iot::Result;

constexpr char kId[] = "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D";

void testParseUrl() {
    iot::Url u{};
    TEST_ASSERT_TRUE(iot::parseUrl("mqtts://iot.example.com:8883", u) == Result::Ok);
    TEST_ASSERT_TRUE(u.scheme == iot::Scheme::Mqtts);
    TEST_ASSERT_TRUE(u.tls());
    TEST_ASSERT_EQUAL_STRING("iot.example.com", u.host);
    TEST_ASSERT_EQUAL_UINT16(8883, u.port);
    TEST_ASSERT_EQUAL_STRING("", u.path);
    TEST_ASSERT_TRUE(iot::parseUrl("mqtt://10.0.0.5", u) == Result::Ok);
    TEST_ASSERT_FALSE(u.tls());
    TEST_ASSERT_EQUAL_UINT16(1883, u.port);
    TEST_ASSERT_TRUE(iot::parseUrl("https://iot.example.com/base/", u) == Result::Ok);
    TEST_ASSERT_EQUAL_UINT16(443, u.port);
    TEST_ASSERT_EQUAL_STRING("/base/", u.path);
    TEST_ASSERT_TRUE(iot::parseUrl("http://localhost:8443", u) == Result::Ok);
    TEST_ASSERT_TRUE(u.scheme == iot::Scheme::Http);
    TEST_ASSERT_EQUAL_UINT16(8443, u.port);

    const char* bad[] = {"ftp://x",          "MQTTS://x",       "mqtts://",        "mqtts://:8883",
                         "mqtts://h:0",      "mqtts://h:65536", "mqtts://h:12x",   "mqtts://h:",
                         "mqtts://h_x",      "mqtts://[::1]",   "mqtts://u@h",     "mqtts://h:123456"};
    for (const char* b : bad) {
        TEST_ASSERT_TRUE_MESSAGE(iot::parseUrl(b, u) == Result::Invalid, b);
    }
    const std::string longHost = "mqtts://" + std::string(iot::kMaxHost + 1, 'a');
    TEST_ASSERT_TRUE(iot::parseUrl(longHost.c_str(), u) == Result::Invalid);
    const std::string maxHost = "mqtts://" + std::string(iot::kMaxHost, 'a');
    TEST_ASSERT_TRUE(iot::parseUrl(maxHost.c_str(), u) == Result::Ok);
}

void testLocalHost() {
    TEST_ASSERT_TRUE(iot::isLocalHost("box.local"));
    TEST_ASSERT_TRUE(iot::isLocalHost("Box.LOCAL"));
    TEST_ASSERT_FALSE(iot::isLocalHost(".local"));
    TEST_ASSERT_FALSE(iot::isLocalHost("local"));
    TEST_ASSERT_FALSE(iot::isLocalHost("iot.example.com"));
    TEST_ASSERT_FALSE(iot::isLocalHost("example.locale"));

    char out[64];
    TEST_ASSERT_TRUE(iot::withHost("http://box.local:8443/v1/x?wait=0", "192.0.2.10", out, sizeof out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("http://192.0.2.10:8443/v1/x?wait=0", out);
    TEST_ASSERT_TRUE(iot::withHost("mqtt://box.local", "10.0.0.5", out, sizeof out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("mqtt://10.0.0.5", out);
    TEST_ASSERT_TRUE(iot::withHost("ftp://box.local", "10.0.0.5", out, sizeof out) == Result::Invalid);
    char small[16];
    TEST_ASSERT_TRUE(iot::withHost("http://b.local:8443", "192.168.100.200", small, sizeof small) == Result::Invalid);
    TEST_ASSERT_EQUAL_STRING("", small);
}

void testWsUrls() {
    iot::Url u{};
    TEST_ASSERT_TRUE(iot::parseUrl("wss://iot.example.com/v1/device/ws", u) == Result::Ok);
    TEST_ASSERT_TRUE(u.scheme == iot::Scheme::Wss);
    TEST_ASSERT_TRUE(u.tls());
    TEST_ASSERT_EQUAL_UINT16(443, u.port);
    TEST_ASSERT_EQUAL_STRING("/v1/device/ws", u.path);
    TEST_ASSERT_TRUE(iot::parseUrl("ws://10.0.0.5:8080/v1/device/ws", u) == Result::Ok);
    TEST_ASSERT_TRUE(u.scheme == iot::Scheme::Ws);
    TEST_ASSERT_FALSE(u.tls());
    TEST_ASSERT_EQUAL_UINT16(8080, u.port);
    TEST_ASSERT_TRUE(iot::parseUrl("ws://h", u) == Result::Ok);
    TEST_ASSERT_EQUAL_UINT16(80, u.port);
    TEST_ASSERT_TRUE(iot::parseUrl("wsx://h", u) == Result::Invalid);
}

void testTopics() {
    char t[iot::kMaxTopic + 1];
    TEST_ASSERT_TRUE(iot::upTopic(kId, "state", t) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("d/01JC6Z7Q8M2W3X4Y5Z6A7B8C9D/up/state", t);
    TEST_ASSERT_TRUE(iot::upTopic(kId, "lwt", t) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("d/01JC6Z7Q8M2W3X4Y5Z6A7B8C9D/up/lwt", t);
    TEST_ASSERT_TRUE(iot::downTopic(kId, t) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("d/01JC6Z7Q8M2W3X4Y5Z6A7B8C9D/down", t);
    TEST_ASSERT_TRUE(iot::upTopic("not-an-id", "state", t) == Result::Invalid);
    TEST_ASSERT_EQUAL_STRING("", t);
    TEST_ASSERT_TRUE(iot::upTopic(kId, "", t) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::upTopic(kId, "a/b", t) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::upTopic(kId, "#", t) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::upTopic(kId, "toolongx", t) == Result::Invalid);
    TEST_ASSERT_TRUE(iot::downTopic("01jc6z7q8m2w3x4y5z6a7b8c9d", t) == Result::Invalid);
}

void testUplinkType() {
    char t[8];
    const char ack[] = R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"ack","ts":5,"seq":1,"b":{}})";
    TEST_ASSERT_TRUE(iot::uplinkType(ack, strlen(ack), t));
    TEST_ASSERT_EQUAL_STRING("ack", t);
    const char hello[] = R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"hello","ts":5,"seq":1,"b":{"t":"x"}})";
    TEST_ASSERT_TRUE(iot::uplinkType(hello, strlen(hello), t));
    TEST_ASSERT_EQUAL_STRING("hello", t);
    TEST_ASSERT_FALSE(iot::uplinkType(ack, 20, t));        // cut before "t"
    TEST_ASSERT_FALSE(iot::uplinkType(ack, 48, t));        // cut inside the type
    const char lwt[] = R"({"v":1,"t":"lwt"})";
    TEST_ASSERT_FALSE(iot::uplinkType(lwt, strlen(lwt), t));  // not a message type
    const char late[] = R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","pad":"xxxxxxxxxxxxxxxxxxxxxxxx","t":"ack"})";
    TEST_ASSERT_FALSE(iot::uplinkType(late, strlen(late), t));  // past the 64-byte window
}

void testBackoffAndInbox() {
    iot::Backoff b;
    TEST_ASSERT_EQUAL_UINT32(1000, b.next(0));
    TEST_ASSERT_EQUAL_UINT32(2000, b.next(0));
    TEST_ASSERT_EQUAL_UINT32(5000, b.next(255));  // 4000 + 25 %
    for (int i = 0; i < 10; ++i) {
        (void)b.next(0);
    }
    TEST_ASSERT_EQUAL_UINT32(60000, b.next(0));
    TEST_ASSERT_EQUAL_UINT32(75000, b.next(255));
    b.reset();
    TEST_ASSERT_EQUAL_UINT32(1000, b.next(0));

    static iot::Inbox in;  // kInboxSlots * 4 KB: keep it off the stack
    const char* d = nullptr;
    size_t n = 0;
    TEST_ASSERT_FALSE(in.peek(d, n));
    for (uint8_t i = 0; i < iot::kInboxSlots; ++i) {
        const char m[1] = {static_cast<char>('a' + i)};
        TEST_ASSERT_TRUE(in.push(m, 1));
    }
    TEST_ASSERT_FALSE(in.push("x", 1));
    TEST_ASSERT_EQUAL_UINT32(1, in.drops());
    TEST_ASSERT_TRUE(in.peek(d, n));
    TEST_ASSERT_EQUAL_UINT32(1, n);
    TEST_ASSERT_EQUAL_INT('a', d[0]);
    in.pop();
    TEST_ASSERT_TRUE(in.push("z", 1));  // reuses the freed slot
    for (uint8_t i = 1; i < iot::kInboxSlots; ++i) {
        TEST_ASSERT_TRUE(in.peek(d, n));
        TEST_ASSERT_EQUAL_INT('a' + i, d[0]);
        in.pop();
    }
    TEST_ASSERT_TRUE(in.peek(d, n));
    TEST_ASSERT_EQUAL_INT('z', d[0]);
    in.pop();
    TEST_ASSERT_FALSE(in.peek(d, n));
    const std::string big(iot::kMaxEnvelopeBytes + 1, 'x');
    TEST_ASSERT_FALSE(in.push(big.data(), big.size()));
    TEST_ASSERT_EQUAL_UINT32(2, in.drops());
    in.pop();  // pop on empty asserts and does nothing
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
}

}  // namespace

void runMqttTests() {
    RUN_TEST(testParseUrl);
    RUN_TEST(testLocalHost);
    RUN_TEST(testWsUrls);
    RUN_TEST(testTopics);
    RUN_TEST(testUplinkType);
    RUN_TEST(testBackoffAndInbox);
}
