#include <unity.h>

#include <stdint.h>

#include <iot_loop_lib.h>

namespace {

using iot::loop::Ctx;
using iot::loop::Meta;
using iot::loop::Node;
using iot::loop::Op;
using iot::loop::kUnused;
namespace op = iot::loop::op;

constexpr int32_t pack(int16_t lo, int16_t hi) {
    return static_cast<int32_t>(static_cast<uint32_t>(static_cast<uint16_t>(lo)) |
                                (static_cast<uint32_t>(static_cast<uint16_t>(hi)) << 16U));
}

void testMathSaturates() {
    TEST_ASSERT_EQUAL_INT32(INT32_MAX, op::add(INT32_MAX, 1));
    TEST_ASSERT_EQUAL_INT32(INT32_MIN, op::sub(INT32_MIN, 1));
    TEST_ASSERT_EQUAL_INT32(INT32_MAX, op::mul(65536, 65536));
    TEST_ASSERT_EQUAL_INT32(0, op::div(7, 0));
    TEST_ASSERT_EQUAL_INT32(INT32_MAX, op::div(INT32_MIN, -1));
    TEST_ASSERT_EQUAL_INT32(50, op::map(500, pack(0, 1000), pack(0, 100)));
    TEST_ASSERT_EQUAL_INT32(7, op::map(3, pack(5, 5), pack(7, 9)));  // a == b gives c
    TEST_ASSERT_EQUAL_INT32(1, op::land(1, 2));
    TEST_ASSERT_EQUAL_INT32(0, op::land(1, 2, 0));
    TEST_ASSERT_EQUAL_INT32(0, op::lxor(1, 1));
    TEST_ASSERT_EQUAL_INT32(1, op::lxor(1, 1, 1));
}

void testTonAcrossRollover() {
    op::Timer s{};
    TEST_ASSERT_EQUAL_INT32(0, op::ton(s, 1, 100, 0xFFFFFFF0U));
    TEST_ASSERT_EQUAL_INT32(0, op::ton(s, 1, 100, 0x53U));  // 99 ms later
    TEST_ASSERT_EQUAL_INT32(1, op::ton(s, 1, 100, 0x54U));  // 100 ms later
    TEST_ASSERT_EQUAL_INT32(0, op::ton(s, 0, 100, 0x55U));
}

void testOutputsWriteOnChange() {
    static Ctx c{};
    c = Ctx{};
    op::Out s{};
    TEST_ASSERT_EQUAL_INT32(0, op::dout(s, c, 3, 2, 0));  // the first scan always writes
    TEST_ASSERT_EQUAL_UINT8(1, c.out.writeCount);
    TEST_ASSERT_EQUAL_UINT8(2, c.out.writes[0].pin);
    c.out.writeCount = 0;
    TEST_ASSERT_EQUAL_INT32(0, op::dout(s, c, 3, 2, 0));
    TEST_ASSERT_EQUAL_UINT8(0, c.out.writeCount);
    TEST_ASSERT_EQUAL_INT32(1000, op::pwm(s, c, 3, 2, 5000));
    TEST_ASSERT_EQUAL_UINT8(1, c.out.writeCount);
    TEST_ASSERT_EQUAL_INT32(4, op::emit(s, c, 3, 4));
    TEST_ASSERT_EQUAL_UINT8(1, c.out.eventCount);
}

void testParamsAndRemotes() {
    static const Node nodes[] = {
        {static_cast<uint8_t>(Op::Param), 0, {kUnused, kUnused, kUnused}, {5, pack(0, 10)}},
        {static_cast<uint8_t>(Op::Remote), 0, {kUnused, kUnused, kUnused}, {9, 0}},
    };
    static const char* const names[] = {nullptr, "far"};
    const Meta m{0x1234U, 2, nodes, names, nullptr};
    TEST_ASSERT_NULL(iot::loop::nameOf(m, 0));
    TEST_ASSERT_EQUAL_STRING("far", iot::loop::nameOf(m, 1));
    TEST_ASSERT_NULL(iot::loop::nameOf(m, 2));  // past count
    TEST_ASSERT_NULL(iot::loop::nameOf(Meta{0, 2, nodes, nullptr, nullptr}, 1));
    static Ctx c{};
    iot::loop::start(c, m);
    TEST_ASSERT_EQUAL_INT32(5, c.params[0]);
    TEST_ASSERT_EQUAL_INT32(9, c.remotes[0].v);
    TEST_ASSERT_FALSE(c.remotes[0].ok);
    TEST_ASSERT_TRUE(iot::loop::setParam(c, m, 0, 11) == iot::loop::Reason::OutOfRange);
    TEST_ASSERT_TRUE(iot::loop::setParam(c, m, 1, 0) == iot::loop::Reason::OutOfRange);
    TEST_ASSERT_TRUE(iot::loop::setParam(c, m, 0, 7) == iot::loop::Reason::Ok);
    TEST_ASSERT_EQUAL_INT32(7, c.params[0]);
    TEST_ASSERT_TRUE(iot::loop::setRemote(c, m, 0, 3, true) == iot::loop::Reason::Ok);
    TEST_ASSERT_EQUAL_INT32(3, op::remote(c.remotes[0], -1));
    iot::loop::unlink(c);
    TEST_ASSERT_EQUAL_INT32(-1, op::remote(c.remotes[0], -1));
    TEST_ASSERT_EQUAL_INT32(3, c.remotes[0].v);  // hold: the last value stays
    TEST_ASSERT_TRUE(iot::loop::setRemote(c, m, 1, 0, true) == iot::loop::Reason::OutOfRange);
}

void testTickWaitsForBoot() {
    static Ctx c{};
    c = Ctx{};
    op::Tick s{};
    TEST_ASSERT_EQUAL_INT32(1, op::boot(c));
    TEST_ASSERT_EQUAL_INT32(0, op::tick(s, c, 10, 100));  // the first scan starts the period
    c.booted = true;
    TEST_ASSERT_EQUAL_INT32(0, op::boot(c));
    TEST_ASSERT_EQUAL_INT32(0, op::tick(s, c, 109, 100));
    TEST_ASSERT_EQUAL_INT32(1, op::tick(s, c, 110, 100));
}

void testTelemStores() {
    static Ctx c{};
    c = Ctx{};
    TEST_ASSERT_EQUAL_INT32(42, op::telem(c, 0, 42));
    TEST_ASSERT_EQUAL_INT32(-7, op::telem(c, 1, -7));
    TEST_ASSERT_EQUAL_INT32(42, c.telem[0]);
    TEST_ASSERT_EQUAL_INT32(-7, c.telem[1]);
    TEST_ASSERT_EQUAL_INT32(0, c.telem[2]);
}

void testI2cWriteOnChange() {
    static Ctx c{};
    op::Out s{};
    TEST_ASSERT_EQUAL_INT32(65535, op::i2cw(s, c, 3, 70000, 65535));
    TEST_ASSERT_EQUAL_INT32(255, op::i2cw(s, c, 3, 255, 255));
    TEST_ASSERT_EQUAL_UINT8(2, c.out.i2cCount);
    TEST_ASSERT_EQUAL_UINT8(3, c.out.i2c[0].node);
    TEST_ASSERT_EQUAL_INT32(65535, c.out.i2c[0].v);
    TEST_ASSERT_EQUAL_INT32(0, op::i2cw(s, c, 3, -5, 255));  // clamped to 0
    TEST_ASSERT_EQUAL_INT32(0, op::i2cw(s, c, 3, 0, 255));   // unchanged: no entry
    TEST_ASSERT_EQUAL_UINT8(3, c.out.i2cCount);
}

void testI2cCodec() {
    const Node rd{static_cast<uint8_t>(Op::I2cRd), 0x00, {kUnused, kUnused, kUnused}, {0x48 | (1 << 8) | (3 << 16), 100}};
    TEST_ASSERT_EQUAL_UINT8(0x48, iot::loop::i2cAddr(rd));
    TEST_ASSERT_EQUAL_UINT8(1, iot::loop::i2cReg(rd));
    TEST_ASSERT_EQUAL_UINT8(3, iot::loop::i2cFmt(rd));
    TEST_ASSERT_EQUAL_UINT8(1, iot::loop::i2cWidth(1));
    TEST_ASSERT_EQUAL_UINT8(2, iot::loop::i2cWidth(2));
    const uint8_t be[2] = {0xFF, 0x88};
    TEST_ASSERT_EQUAL_INT32(0xFF, iot::loop::i2cDecode(0, be));
    TEST_ASSERT_EQUAL_INT32(-1, iot::loop::i2cDecode(1, be));
    TEST_ASSERT_EQUAL_INT32(0xFF88, iot::loop::i2cDecode(2, be));
    TEST_ASSERT_EQUAL_INT32(-120, iot::loop::i2cDecode(3, be));
    TEST_ASSERT_EQUAL_INT32(0x88FF, iot::loop::i2cDecode(4, be));
    TEST_ASSERT_EQUAL_INT32(-30465, iot::loop::i2cDecode(5, be));  // 0x88FF as int16

    uint8_t out[3] = {};
    const Node wbe{static_cast<uint8_t>(Op::I2cWr), 0x00, {0, kUnused, kUnused}, {0x48 | (1 << 8) | (2 << 16), 0}};
    TEST_ASSERT_EQUAL_UINT8(3, iot::loop::i2cEncode(wbe, 0x8583, out));
    TEST_ASSERT_EQUAL_HEX8(0x01, out[0]);
    TEST_ASSERT_EQUAL_HEX8(0x85, out[1]);
    TEST_ASSERT_EQUAL_HEX8(0x83, out[2]);
    const Node wle{static_cast<uint8_t>(Op::I2cWr), 0x00, {0, kUnused, kUnused}, {0x48 | (4 << 16), 0}};
    TEST_ASSERT_EQUAL_UINT8(3, iot::loop::i2cEncode(wle, 0x1234, out));
    TEST_ASSERT_EQUAL_HEX8(0x00, out[0]);
    TEST_ASSERT_EQUAL_HEX8(0x34, out[1]);
    TEST_ASSERT_EQUAL_HEX8(0x12, out[2]);
    const Node raw{static_cast<uint8_t>(Op::I2cWr), iot::loop::kFlagRaw, {0, kUnused, kUnused}, {0x20, 0}};
    TEST_ASSERT_EQUAL_UINT8(1, iot::loop::i2cEncode(raw, 0xA5, out));
    TEST_ASSERT_EQUAL_HEX8(0xA5, out[0]);
}

}  // namespace

void runLoopLibTests() {
    RUN_TEST(testMathSaturates);
    RUN_TEST(testTelemStores);
    RUN_TEST(testTonAcrossRollover);
    RUN_TEST(testOutputsWriteOnChange);
    RUN_TEST(testParamsAndRemotes);
    RUN_TEST(testTickWaitsForBoot);
    RUN_TEST(testI2cWriteOnChange);
    RUN_TEST(testI2cCodec);
}
