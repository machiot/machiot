#include <unity.h>

#include <string>

#include <iot_http.h>

#include "support.h"

namespace {

using iot::Result;

void testEndpointUrl() {
    char out[iot::kMaxUrl + 1];
    TEST_ASSERT_TRUE(iot::endpointUrl("https://iot.example.com/v1/device", "/messages", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("https://iot.example.com/v1/device/messages", out);
    TEST_ASSERT_TRUE(iot::endpointUrl("http://10.0.0.5:8080/v1/device/", "/commands?wait=0", out) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING("http://10.0.0.5:8080/v1/device/commands?wait=0", out);
    TEST_ASSERT_EQUAL_STRING("/commands?wait=0&max=" IOT_HTTP_STR(IOT_INBOX_SLOTS), iot::kCommandsPath);
    TEST_ASSERT_EQUAL_STRING("/messages?max=" IOT_HTTP_STR(IOT_INBOX_SLOTS), iot::kMessagesPath);

    const std::string fits = std::string(iot::kMaxUrl - 9, 'a');
    TEST_ASSERT_TRUE(iot::endpointUrl(fits.c_str(), "/messages", out) == Result::Ok);
    const std::string tooLong = fits + "b";
    TEST_ASSERT_TRUE(iot::endpointUrl(tooLong.c_str(), "/messages", out) == Result::Invalid);
    TEST_ASSERT_EQUAL_STRING("", out);
    TEST_ASSERT_TRUE(iot::endpointUrl(nullptr, "/messages", out) == Result::Invalid);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
}

void drain(iot::Inbox& inbox, std::string& got) {
    const char* data = nullptr;
    size_t len = 0;
    for (int i = 0; i < 8 && inbox.peek(data, len); ++i) {
        got += std::string(data, len) + "|";
        inbox.pop();
    }
}

void testArraySplitter() {
    iot::Inbox inbox;
    char splitBuf[iot::kMaxEnvelopeBytes];
    iot::ArraySplitter s(splitBuf, sizeof splitBuf);
    std::string got;
    const std::string body = R"( [ {"t":"ack","p":{"s":"}{[\"x"}} , {"t":"cmd","p":{"a":[1,{"b":2}]}} ] )";
    s.reset();
    for (char c : body) {
        s.feed(&c, 1, inbox);
    }
    drain(inbox, got);
    TEST_ASSERT_EQUAL_STRING(R"({"t":"ack","p":{"s":"}{[\"x"}}|{"t":"cmd","p":{"a":[1,{"b":2}]}}|)", got.c_str());

    got.clear();
    const std::string big = "[{\"x\":\"" + std::string(iot::kMaxEnvelopeBytes, 'a') + "\"},{\"t\":\"ok\"}]";
    s.reset();
    s.feed(big.data(), big.size(), inbox);
    drain(inbox, got);
    TEST_ASSERT_EQUAL_STRING(R"({"t":"ok"}|)", got.c_str());
    TEST_ASSERT_EQUAL_UINT32(1, s.dropped());

    got.clear();
    s.reset();
    s.feed("[{\"t\":", 6, inbox);
    s.reset();
    s.feed("[{\"t\":\"a\"}]", 11, inbox);
    drain(inbox, got);
    TEST_ASSERT_EQUAL_STRING(R"({"t":"a"}|)", got.c_str());
    TEST_ASSERT_EQUAL_UINT32(1, s.dropped());
}

}

void runHttpTests() {
    RUN_TEST(testEndpointUrl);
    RUN_TEST(testArraySplitter);
}
