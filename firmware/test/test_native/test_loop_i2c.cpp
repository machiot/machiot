#include <unity.h>

#include <iot_device.h>
#include <iot_loop_i2c.h>
#include <iot_profile.h>

#include "fake_hal.h"

namespace {

using iot::loop::Meta;
using iot::loop::Node;
using iot::loop::kUnused;

constexpr uint8_t kRd = 36;
constexpr uint8_t kWr = 38;

struct Rig {
    testsupport::FakePins pins;
    testsupport::FakeI2c i2c;
    iot::Device dev{*iot::findProfile("esp32-devkit"), pins.hal(), i2c.hal()};
};

// 0: I2C_RD 0x48 reg 0 s16be every 100 ms; 1: CONST; 2: I2C_WR 0x48 reg 1 u16be; 3: I2C_RD raw 0x20 u8 every 50 ms.
constexpr Node kMixed[] = {
    {kRd, 0x00, {kUnused, kUnused, kUnused}, {0x48 | (3 << 16), 100}},
    {1, 0x00, {kUnused, kUnused, kUnused}, {500, 0}},
    {kWr, 0x00, {1, kUnused, kUnused}, {0x48 | (1 << 8) | (2 << 16), 0}},
    {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x20, 50}},
};
constexpr Meta kMixedMeta = {0, 4, kMixed};

void testStartsTheBusAndReadsWhenDue() {
    static Rig r;
    r.i2c.chips[0x48] = {0xFF, 0x88};
    r.i2c.chips[0x20] = {0xA5};
    iot::LoopI2c li{r.dev, kMixedMeta};
    li.start();
    TEST_ASSERT_EQUAL_UINT32(1, r.i2c.begins);
    TEST_ASSERT_EQUAL_UINT8(21, r.i2c.lastSda);
    TEST_ASSERT_EQUAL_UINT8(22, r.i2c.lastScl);
    TEST_ASSERT_EQUAL_UINT32(100000, r.i2c.lastHz);

    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_EQUAL_STRING("w72:00 r72:2 r32:1 ", r.i2c.log.c_str());  // reg then repeated start; raw reads only
    TEST_ASSERT_EQUAL_INT32(-120, in.value[0]);
    TEST_ASSERT_TRUE(in.ok[0]);
    TEST_ASSERT_EQUAL_INT32(0xA5, in.value[3]);
    TEST_ASSERT_TRUE(in.ok[3]);

    in = {};  // the runtime's pin latch zeroes value[] every scan: service restores the held reads
    li.service(10, in);
    TEST_ASSERT_EQUAL_STRING("w72:00 r72:2 r32:1 ", r.i2c.log.c_str());  // nothing due
    TEST_ASSERT_EQUAL_INT32(-120, in.value[0]);
    TEST_ASSERT_TRUE(in.ok[0]);

    li.service(50, in);
    TEST_ASSERT_EQUAL_STRING("w72:00 r72:2 r32:1 r32:1 ", r.i2c.log.c_str());

    r.i2c.chips.erase(0x48);
    r.i2c.log.clear();
    li.service(100, in);  // both due; 0x48 nacks
    TEST_ASSERT_EQUAL_STRING("w72:00 r32:1 ", r.i2c.log.c_str());
    TEST_ASSERT_EQUAL_INT32(-120, in.value[0]);  // held
    TEST_ASSERT_FALSE(in.ok[0]);
    TEST_ASSERT_TRUE(in.ok[3]);
}

// 0: CONST; 1: I2C_WR 0x48 reg 1 u16be.
constexpr Node kWriter[] = {
    {1, 0x00, {kUnused, kUnused, kUnused}, {500, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x48 | (1 << 8) | (2 << 16), 0}},
};
constexpr Meta kWriterMeta = {0, 2, kWriter};

void testWritesRetryUntilAcked() {
    static Rig r;
    iot::LoopI2c li{r.dev, kWriterMeta};
    li.start();
    static iot::loop::ScanResult out{};
    out.i2c[0] = iot::loop::Emit{1, 500};
    out.i2cCount = 1;
    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_EQUAL_STRING("", r.i2c.log.c_str());  // nothing queued yet
    li.queue(out);
    li.service(1, in);  // no chip: nack, stays queued
    li.service(2, in);
    TEST_ASSERT_EQUAL_STRING("w72:0101F4+stop w72:0101F4+stop ", r.i2c.log.c_str());
    r.i2c.chips[0x48] = {};
    li.service(3, in);
    li.service(4, in);  // acked: not sent again
    TEST_ASSERT_EQUAL_STRING("w72:0101F4+stop w72:0101F4+stop w72:0101F4+stop ", r.i2c.log.c_str());
}

// Six raw u8 reads at 0x20..0x25, every 10 ms.
constexpr Node kSix[] = {
    {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x20, 10}}, {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x21, 10}},
    {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x22, 10}}, {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x23, 10}},
    {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x24, 10}}, {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x25, 10}},
};
constexpr Meta kSixMeta = {0, 6, kSix};

void testCapsTransactionsAndStopsOnBusError() {
    static Rig r;
    for (uint8_t a = 0x20; a <= 0x25; ++a) r.i2c.chips[a] = {a};
    iot::LoopI2c li{r.dev, kSixMeta};
    li.start();
    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_EQUAL_STRING("r32:1 r33:1 r34:1 r35:1 ", r.i2c.log.c_str());  // kLoopI2cPerScan
    TEST_ASSERT_FALSE(in.ok[4]);
    li.service(1, in);  // the two never read are due; the first four are not
    TEST_ASSERT_EQUAL_STRING("r32:1 r33:1 r34:1 r35:1 r36:1 r37:1 ", r.i2c.log.c_str());
    TEST_ASSERT_TRUE(in.ok[5]);

    r.i2c.log.clear();
    r.i2c.busErrorAt = r.i2c.calls;  // the next transaction fails
    li.service(20, in);
    TEST_ASSERT_EQUAL_STRING("r32:1 ", r.i2c.log.c_str());  // a BusError ends the scan's bus work
    TEST_ASSERT_FALSE(in.ok[0]);
    TEST_ASSERT_FALSE(in.ok[1]);  // not read this scan, and a BusError ended it: not current
}

void testStuckWriteBusErrorDoesNotFreezeReadsAsOk() {
    static Rig r;
    r.i2c.chips[0x48] = {0xFF, 0x88};
    r.i2c.chips[0x20] = {0xA5};
    iot::LoopI2c li{r.dev, kMixedMeta};
    li.start();
    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_TRUE(in.ok[0]);
    static iot::loop::ScanResult out{};
    out.i2c[0] = iot::loop::Emit{2, 500};
    out.i2cCount = 1;
    li.queue(out);
    for (uint32_t t = 10; t <= 30; t += 10) {
        r.i2c.busErrorAt = r.i2c.calls;  // the pending write fails first, every scan
        li.service(t, in);
        TEST_ASSERT_FALSE(in.ok[0]);
        TEST_ASSERT_FALSE(in.ok[3]);
        TEST_ASSERT_EQUAL_INT32(-120, in.value[0]);  // last good value kept
        TEST_ASSERT_EQUAL_INT32(0xA5, in.value[3]);
    }
}

// 0: CONST; 1..4: I2C_WR u8 to 0x50..0x53 (absent: they nack); 5: I2C_WR u8 to 0x48; 6: I2C_RD raw 0x20 every 10 ms.
constexpr Node kNackers[] = {
    {1, 0x00, {kUnused, kUnused, kUnused}, {1, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x50, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x51, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x52, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x53, 0}},
    {kWr, 0x00, {0, kUnused, kUnused}, {0x48, 0}},
    {kRd, 0x01, {kUnused, kUnused, kUnused}, {0x20, 10}},
};
constexpr Meta kNackersMeta = {0, 7, kNackers};

void testNackingWritesStarveNeitherReadsNorLaterWrites() {
    static Rig r;
    r.i2c.chips[0x48] = {};
    r.i2c.chips[0x20] = {0xA5};
    iot::LoopI2c li{r.dev, kNackersMeta};
    li.start();
    static iot::loop::ScanResult out{};
    for (uint8_t e = 0; e < 5; ++e) out.i2c[e] = iot::loop::Emit{static_cast<uint8_t>(1 + e), 1};
    out.i2cCount = 5;
    li.queue(out);
    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_EQUAL_STRING("w80:0001+stop w81:0001+stop w82:0001+stop r32:1 ", r.i2c.log.c_str());  // one left for reads
    TEST_ASSERT_TRUE(in.ok[6]);
    r.i2c.log.clear();
    li.service(10, in);  // writes take turns: 0x48 gets its go
    TEST_ASSERT_EQUAL_STRING("w83:0001+stop w72:0001+stop w80:0001+stop r32:1 ", r.i2c.log.c_str());
    TEST_ASSERT_TRUE(in.ok[6]);
}

void testNoBusMeansNotOk() {
    static testsupport::FakePins pins;
    static iot::Device noHal(*iot::findProfile("esp32-devkit"), pins.hal());  // setI2c fails: no I2cHal
    iot::LoopI2c li{noHal, kMixedMeta};
    li.start();
    static iot::loop::Inputs in{};
    in.ok[0] = true;
    li.service(0, in);
    TEST_ASSERT_FALSE(in.ok[0]);
    TEST_ASSERT_FALSE(in.ok[3]);
    TEST_ASSERT_EQUAL_INT32(0, in.value[0]);
}

constexpr Node kPlain[] = {{1, 0x00, {kUnused, kUnused, kUnused}, {1, 0}}};
constexpr Meta kPlainMeta = {0, 1, kPlain};

void testNoI2cNodesLeavesTheBusAlone() {
    static Rig r;
    iot::LoopI2c li{r.dev, kPlainMeta};
    li.start();
    static iot::loop::Inputs in{};
    li.service(0, in);
    TEST_ASSERT_EQUAL_UINT32(0, r.i2c.begins);
    TEST_ASSERT_EQUAL_STRING("", r.i2c.log.c_str());
}

}  // namespace

void runLoopI2cTests() {
    RUN_TEST(testStartsTheBusAndReadsWhenDue);
    RUN_TEST(testWritesRetryUntilAcked);
    RUN_TEST(testCapsTransactionsAndStopsOnBusError);
    RUN_TEST(testStuckWriteBusErrorDoesNotFreezeReadsAsOk);
    RUN_TEST(testNackingWritesStarveNeitherReadsNorLaterWrites);
    RUN_TEST(testNoBusMeansNotOk);
    RUN_TEST(testNoI2cNodesLeavesTheBusAlone);
}
