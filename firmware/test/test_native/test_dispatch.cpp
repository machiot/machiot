#include <unity.h>

#include <stdint.h>

#include <string>

#include <iot_codec.h>
#include <iot_dispatch.h>

#include "support.h"

namespace {

iot::Codec codec;
iot::Envelope env;

constexpr int64_t kExp = 1731052830;

// Decodes a cmd whose id ends in the two-digit idSuffix, with body JSON, into env.
const iot::Envelope& cmd(const char* idSuffix, const char* body) {
    const std::string s = std::string(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C)") + idSuffix +
                          R"(","t":"cmd","ts":1731052800,"seq":1,"exp":1731052830,"b":)" + body + "}";
    env = iot::Envelope{};
    TEST_ASSERT_TRUE_MESSAGE(codec.decode(s.data(), s.size(), env) == iot::DecodeStatus::Ok, s.c_str());
    return env;
}

// Counts calls in *ctx and acks with the "p" argument as the value.
iot::Ack echo(ArduinoJson::JsonObjectConst args, void* ctx) {
    ++*static_cast<int*>(ctx);
    return iot::Ack::okValue(args["p"] | -1);
}

iot::Ack refuse(ArduinoJson::JsonObjectConst, void* ctx) {
    ++*static_cast<int*>(ctx);
    return iot::Ack::rejected(iot::AckReason::OutOfRange);
}

void testAddRules() {
    iot::Dispatcher d;
    int calls = 0;
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Ok);
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Invalid);  // duplicate
    TEST_ASSERT_TRUE(d.add("", echo, &calls) == iot::Result::Invalid);
    TEST_ASSERT_TRUE(d.add("abcdefghijklmnopqrstuvwx", echo, &calls) == iot::Result::Invalid);  // 24 chars
    TEST_ASSERT_TRUE(d.add("abcdefghijklmnopqrstuvw", echo, &calls) == iot::Result::Ok);       // 23 chars
    char name[3] = "c0";
    for (uint8_t i = 2; i < iot::kMaxCommands; ++i) {
        name[1] = static_cast<char>('a' + i);
        TEST_ASSERT_TRUE(d.add(name, echo, &calls) == iot::Result::Ok);
    }
    TEST_ASSERT_TRUE(d.add("one.more", echo, &calls) == iot::Result::NoSpace);
    d.freeze();
    TEST_ASSERT_TRUE(d.frozen());
    TEST_ASSERT_TRUE(d.add("late", echo, &calls) == iot::Result::Frozen);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());  // add after freeze is a programming error
    TEST_ASSERT_EQUAL_INT(0, calls);
}

void testRunsHandlerWithArgsAndCtx() {
    iot::Dispatcher d;
    int calls = 0;
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Ok);
    d.freeze();
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":4}})"), kExp) == iot::Ack::okValue(4));
    TEST_ASSERT_TRUE(d.dispatch(cmd("02", R"({"n":"echo"})"), kExp) == iot::Ack::okValue(-1));  // no "a"
    TEST_ASSERT_EQUAL_INT(2, calls);
}

void testDuplicateReturnsOriginalAck() {
    iot::Dispatcher d;
    int calls = 0;
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Ok);
    TEST_ASSERT_TRUE(d.add("refuse", refuse, &calls) == iot::Result::Ok);
    d.freeze();
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":1}})"), kExp) == iot::Ack::okValue(1));
    TEST_ASSERT_TRUE(d.dispatch(cmd("02", R"({"n":"echo","a":{"p":0}})"), kExp) == iot::Ack::okValue(0));
    // Same id as the first, different arguments: the original ack, no re-run (vector cmd-duplicate-id).
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":9}})"), kExp) == iot::Ack::okValue(1));
    const iot::Ack rejected = iot::Ack::rejected(iot::AckReason::OutOfRange);
    TEST_ASSERT_TRUE(d.dispatch(cmd("03", R"({"n":"refuse"})"), kExp) == rejected);
    TEST_ASSERT_TRUE(d.dispatch(cmd("03", R"({"n":"refuse"})"), kExp) == rejected);  // remembered too
    TEST_ASSERT_EQUAL_INT(3, calls);
}

void testExpiry() {
    iot::Dispatcher d;
    int calls = 0;
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Ok);
    d.freeze();
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":1}})"), kExp + 1) == iot::Ack::expired());
    TEST_ASSERT_EQUAL_INT(0, calls);
    // Expired acks are not remembered, and now == exp still runs (vector cmd-at-expiry).
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":1}})"), kExp) == iot::Ack::okValue(1));
    TEST_ASSERT_EQUAL_INT(1, calls);
    // A late retry of an executed command still gets its original ack.
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":1}})"), kExp + 60) == iot::Ack::okValue(1));
}

void testInvalidAndUnknown() {
    iot::Dispatcher d;
    int calls = 0;
    TEST_ASSERT_TRUE(d.add("echo", echo, &calls) == iot::Result::Ok);
    d.freeze();
    const iot::Ack invalid = iot::Ack::rejected(iot::AckReason::Invalid);
    const iot::Ack unsupported = iot::Ack::rejected(iot::AckReason::Unsupported);
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"a":{}})"), kExp) == invalid);
    TEST_ASSERT_TRUE(d.dispatch(cmd("02", R"({"n":5})"), kExp) == invalid);
    TEST_ASSERT_TRUE(d.dispatch(cmd("03", R"({"n":"echo","a":[1]})"), kExp) == invalid);
    TEST_ASSERT_TRUE(d.dispatch(cmd("04", R"({"n":"nope"})"), kExp) == unsupported);
    TEST_ASSERT_TRUE(d.dispatch(cmd("05", R"({"n":"echo-but-much-longer-than-23"})"), kExp) == unsupported);
    TEST_ASSERT_TRUE(d.dispatch(cmd("06", R"({"n":"Echo"})"), kExp) == unsupported);  // case-sensitive
    TEST_ASSERT_EQUAL_INT(0, calls);
    // Not remembered: a fixed body under the same id runs.
    TEST_ASSERT_TRUE(d.dispatch(cmd("01", R"({"n":"echo","a":{"p":2}})"), kExp) == iot::Ack::okValue(2));
    // Dispatch before freeze is a programming error.
    iot::Dispatcher unfrozen;
    TEST_ASSERT_TRUE(unfrozen.dispatch(cmd("07", R"({"n":"echo"})"), kExp) == unsupported);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
}

}  // namespace

void runDispatchTests() {
    RUN_TEST(testAddRules);
    RUN_TEST(testRunsHandlerWithArgsAndCtx);
    RUN_TEST(testDuplicateReturnsOriginalAck);
    RUN_TEST(testExpiry);
    RUN_TEST(testInvalidAndUnknown);
}
