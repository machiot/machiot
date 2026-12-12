#include <unity.h>

#include <stdint.h>
#include <string.h>

#include <string>

#include <iot_codec.h>

using iot::DecodeStatus;

static iot::Codec codec;

static DecodeStatus decode(const std::string& s, iot::Envelope& env) {
    return codec.decode(s.data(), s.size(), env);
}

static const char kCmd[] =
    R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"cmd","ts":1731052800,"seq":1,)"
    R"("exp":1731052830,"b":{"n":"pin.write","a":{"p":2,"v":1}}})";

static void testDecodesCmd() {
    iot::Envelope env{};
    TEST_ASSERT_EQUAL_STRING("ok", iot::toString(decode(kCmd, env)));
    TEST_ASSERT_EQUAL_STRING("01JC6Z7Q8M2W3X4Y5Z6A7B8C01", env.id);
    TEST_ASSERT_TRUE(env.type == iot::MsgType::Cmd && env.version == 1 && env.seq == 1);
    TEST_ASSERT_TRUE(env.ts == 1731052800 && env.hasExp && env.exp == 1731052830);
    TEST_ASSERT_EQUAL_STRING("pin.write", env.body["n"].as<const char*>());
}

static void testRejectsBadEnvelopes() {
    struct Case {
        const char* json;
        const char* want;
    };
    const Case cases[] = {
        {R"({"V":1,"ID":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","T":"telem","TS":1,"SEQ":1,"B":{}})", "malformed"},
        {R"({"v":"1","id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":1,"b":{}})", "malformed"},
        {R"({"v":0,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":1,"b":{}})", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":0,"b":{}})", "malformed"},
        {R"({"v":1,"t":"telem","ts":1,"seq":1,"b":{}})", "malformed"},
        {R"({"v":1,"id":"not-a-ulid","t":"telem","ts":1,"seq":1,"b":{}})", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"cmd","ts":1,"seq":1,"b":{"n":"ping"}})", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":1,"b":[1,2,3]})", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"nope","ts":1,"seq":1,"b":{}})", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":1,"exp":"x","b":{}})", "malformed"},
        {R"([1,2])", "malformed"},
        {R"({"v":1,)", "malformed"},
        {"", "malformed"},
        {R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1,"seq":1,"b":{},"future":{"x":1}})", "ok"},
    };
    for (const Case& c : cases) {
        iot::Envelope env{};
        TEST_ASSERT_EQUAL_STRING_MESSAGE(c.want, iot::toString(decode(c.json, env)), c.json);
    }
}

static void testSizeLimits() {
    const std::string head =
        R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","t":"telem","ts":1731052800,"seq":1,"b":{},"_pad":")";
    const std::string tail = R"("})";
    const std::string atLimit = head + std::string(iot::kMaxEnvelopeBytes - head.size() - tail.size(), 'x') + tail;
    iot::Envelope env{};
    TEST_ASSERT_EQUAL_UINT32(4096, atLimit.size());
    TEST_ASSERT_EQUAL_STRING("ok", iot::toString(decode(atLimit, env)));
    const std::string over = head + std::string(atLimit.size() - head.size() - tail.size() + 1, 'x') + tail;
    TEST_ASSERT_EQUAL_STRING("too_large", iot::toString(decode(over, env)));
    TEST_ASSERT_EQUAL_UINT32(0, codec.poolFailures());
}

static void testRepeatedDecodeDoesNotGrow() {
    for (int i = 0; i < 500; ++i) {
        iot::Envelope env{};
        TEST_ASSERT_TRUE(decode(kCmd, env) == DecodeStatus::Ok);
    }
    TEST_ASSERT_EQUAL_UINT32(0, codec.poolFailures());
}

static void testEncodeAckDetail() {
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8C02", 1731052801, 7};
    const char* ref = "01JC6Z7Q8M2W3X4Y5Z6A7B8C01";
    static iot::AckDetail detail{};
    strcpy(detail.text, R"({"op":3})");
    detail.gen = 1;
    const iot::Ack nack = iot::Ack::error(iot::AckReason::Nack, detail);
    char buf[512];
    size_t n = 0;
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, nack, buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_STRING(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C02","t":"ack","ts":1731052801,"seq":7,)"
                             R"("b":{"ref":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","s":"error","r":"nack","d":{"op":3}}})", buf);
    ++detail.gen;
    TEST_ASSERT_TRUE(nack.detailText() == nullptr);
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, nack, buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_STRING(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C02","t":"ack","ts":1731052801,"seq":7,)"
                             R"("b":{"ref":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","s":"error","r":"nack"}})", buf);
    strcpy(detail.text, R"({"r":[]})");
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, iot::Ack::okDetail(detail), buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_STRING(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C02","t":"ack","ts":1731052801,"seq":7,)"
                             R"("b":{"ref":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","s":"ok","d":{"r":[]}}})", buf);
}

// kAckOverheadBytes bounds an ack without its detail, so a full detail fits the envelope.
static void testAckOverheadBound() {
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8C02", INT64_MIN, UINT32_MAX};
    static iot::AckDetail detail{};
    memset(detail.text, '1', sizeof detail.text - 1U);
    detail.text[sizeof detail.text - 1U] = '\0';
    detail.gen = 1;
    static char buf[iot::kMaxEnvelopeBytes + 1U];
    size_t n = 0;
    const iot::Ack a = iot::Ack::error(iot::AckReason::UnsupportedVersion, detail);
    TEST_ASSERT_TRUE(codec.encodeAck(h, "01JC6Z7Q8M2W3X4Y5Z6A7B8C01", a, buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_LESS_OR_EQUAL_size_t(iot::kAckOverheadBytes, n - strlen(detail.text));
}

static void testEncodeAck() {
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8C02", 1731052801, 7};
    const char* ref = "01JC6Z7Q8M2W3X4Y5Z6A7B8C01";
    char buf[512];
    size_t n = 0;
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, iot::Ack::okValue(1), buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_STRING(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C02","t":"ack","ts":1731052801,"seq":7,)"
                             R"("b":{"ref":"01JC6Z7Q8M2W3X4Y5Z6A7B8C01","s":"ok","d":{"v":1}}})", buf);
    const iot::Ack rejected = iot::Ack::rejected(iot::AckReason::ReservedPin);
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, rejected, buf, sizeof buf, n) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_UINT32(strlen(buf), n);
    iot::Envelope env{};
    TEST_ASSERT_TRUE(codec.decode(buf, n, env) == DecodeStatus::Ok && env.type == iot::MsgType::Ack);
    TEST_ASSERT_EQUAL_STRING("reserved_pin", env.body["r"].as<const char*>());
    TEST_ASSERT_TRUE(codec.encodeAck(h, ref, rejected, buf, 16, n) == iot::Result::NoSpace);
    TEST_ASSERT_EQUAL_UINT32(0, n);
}

void testEncodeAckKinds() {
    static iot::Codec enc;
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8C02", 1731052801, 1};
    const int32_t memTaskHealth = iot::packGroup(iot::packGroup(iot::packGroup(0, 0, 2), 1, 0), 2, 4);
    struct Case {
        iot::Ack ack;
        const char* tail;
    };
    const Case cases[] = {
        {iot::Ack::okValue(-5), R"("d":{"v":-5}}})"},
        {iot::Ack::okBool(false), R"("d":{"v":false}}})"},
        {iot::Ack::okBool(true), R"("d":{"v":true}}})"},
        {iot::Ack::okGroups(0), R"("d":{"v":[]}}})"},
        {iot::Ack::okGroups(memTaskHealth), R"("d":{"v":["mem","task","health"]}}})"},
    };
    char buf[256];
    size_t n = 0;
    for (const Case& c : cases) {
        TEST_ASSERT_TRUE(enc.encodeAck(h, "01JC6Z7Q8M2W3X4Y5Z6A7B8C01", c.ack, buf, sizeof buf, n) == iot::Result::Ok);
        const std::string out(buf, n);
        const size_t len = strlen(c.tail);
        TEST_ASSERT_TRUE_MESSAGE(out.size() > len && out.compare(out.size() - len, len, c.tail) == 0, out.c_str());
    }
    TEST_ASSERT_FALSE(iot::Ack::okBool(true) == iot::Ack::okValue(1));
    TEST_ASSERT_FALSE(iot::Ack::okGroups(1) == iot::Ack::okValue(1));
}

void runCodecTests() {
    RUN_TEST(testDecodesCmd);
    RUN_TEST(testRejectsBadEnvelopes);
    RUN_TEST(testSizeLimits);
    RUN_TEST(testRepeatedDecodeDoesNotGrow);
    RUN_TEST(testEncodeAck);
    RUN_TEST(testEncodeAckDetail);
    RUN_TEST(testAckOverheadBound);
    RUN_TEST(testEncodeAckKinds);
}
