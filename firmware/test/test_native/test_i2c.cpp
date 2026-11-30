#include <unity.h>

#include <string.h>
#include <string>

#include <ArduinoJson.h>
#include <iot_device.h>
#include <iot_profile.h>

#include "fake_hal.h"

namespace {

using iot::Ack;
using iot::AckReason;
using iot::Result;

JsonDocument parse(const char* json) {
    JsonDocument doc;
    TEST_ASSERT_TRUE(deserializeJson(doc, json) == DeserializationError::Ok);
    return doc;
}
#define A(json) parse(json).as<JsonObjectConst>()  // test code only
#define V(json) parse(json).as<JsonVariantConst>()

constexpr const char* kBus = R"({"sda":21,"scl":22,"hz":400000})";

struct Bus {
    testsupport::FakePins pins;
    testsupport::FakeI2c i2c;
    iot::Device dev{*iot::findProfile("esp32-devkit"), pins.hal(), i2c.hal()};
};

// "ok {...}", "error nack {...}" or "rejected invalid": the status, the reason and the detail text.
std::string show(const Ack& a) {
    std::string s = iot::toString(a.status);
    if (a.reason != AckReason::None) s += std::string(" ") + iot::toString(a.reason);
    if (a.detailText() != nullptr) s += std::string(" ") + a.detailText();
    return s;
}
void start(Bus& b) { TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::None); }

void testBusFromDesired() {
    Bus b;
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::None);
    TEST_ASSERT_TRUE(b.dev.i2cBus().running());
    TEST_ASSERT_TRUE(b.i2c.begins == 1U && b.i2c.lastSda == 21 && b.i2c.lastScl == 22 && b.i2c.lastHz == 400000U);

    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(R"({"sda":21,"scl":22,"hz":1000000})")) == AckReason::Invalid);
    TEST_ASSERT_EQUAL_UINT32(1, b.i2c.ends);  // the running bus stopped first
    TEST_ASSERT_TRUE(b.dev.i2cBus().set && !b.dev.i2cBus().running() && b.dev.i2cBus().hz == 1000000);
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(R"({"sda":"21","scl":22,"hz":400000})")) == AckReason::Invalid);
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V("[1]")) == AckReason::Invalid);
    TEST_ASSERT_FALSE(b.dev.i2cBus().set);  // not an object: nothing to report

    b.i2c.beginOk = false;
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::BusError);
    TEST_ASSERT_TRUE(b.dev.i2cBus().set && b.dev.i2cBus().err == AckReason::BusError);
    b.i2c.beginOk = true;
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::None);
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V("null")) == AckReason::None);  // absent means off
    TEST_ASSERT_FALSE(b.dev.i2cBus().set);
    TEST_ASSERT_EQUAL_UINT32(2, b.i2c.ends);

    testsupport::FakePins pins;
    iot::Device noHal(*iot::findProfile("esp32-devkit"), pins.hal());  // the boards' main.cpp until 16c
    TEST_ASSERT_TRUE(noHal.applyDesiredI2c(V(kBus)) == AckReason::Unsupported);
    TEST_ASSERT_TRUE(noHal.i2cBus().set && noHal.i2cBus().sda == 21);
    TEST_ASSERT_TRUE(noHal.setI2c(21, 22, 400000) == Result::Invalid);
    iot::BoardProfile bare = *iot::findProfile("esp32-devkit");
    bare.caps = iot::kCapGpio;
    testsupport::FakeI2c i2c;
    iot::Device noCap(bare, pins.hal(), i2c.hal());
    TEST_ASSERT_TRUE(noCap.applyDesiredI2c(V(kBus)) == AckReason::Unsupported);
    TEST_ASSERT_EQUAL_UINT32(0, i2c.begins);
}

void testBusReservesPins() {
    Bus b;
    TEST_ASSERT_TRUE(b.dev.pinMode(A(R"({"p":21,"m":"output"})")) == Ack::ok());
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::None);
    iot::PinState s{};
    TEST_ASSERT_FALSE(b.dev.pin(21, s));  // the bus dropped the pin's state
    const Ack reserved = Ack::rejected(AckReason::ReservedPin);
    TEST_ASSERT_TRUE(b.dev.pinWrite(A(R"({"p":21,"v":1})")) == reserved);
    TEST_ASSERT_TRUE(b.dev.pinRead(A(R"({"p":22})")) == reserved);
    TEST_ASSERT_TRUE(b.dev.pinMode(A(R"({"p":22,"m":"input"})")) == reserved);
    TEST_ASSERT_TRUE(b.dev.pwmSet(A(R"({"p":21,"duty":10})")) == reserved);
    TEST_ASSERT_TRUE(b.dev.setPin(21, iot::PinState{true, iot::PinMode::Output, 0, false, 0}) == Result::Invalid);
    TEST_ASSERT_TRUE(b.dev.pinMode(A(R"({"p":4,"m":"output"})")) == Ack::ok());  // other pins are free

    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V("null")) == AckReason::None);
    TEST_ASSERT_TRUE(b.dev.pinMode(A(R"({"p":21,"m":"output"})")) == Ack::ok());

    Bus direct;  // given.i2c in the vectors: no profile check
    TEST_ASSERT_TRUE(direct.dev.setI2c(4, 5, 100000) == Result::Ok);
    TEST_ASSERT_TRUE(direct.dev.i2cBus().running());
    TEST_ASSERT_TRUE(direct.dev.pinRead(A(R"({"p":5})")) == reserved);
}

void testScan() {
    Bus b;
    TEST_ASSERT_EQUAL_STRING("rejected unsupported", show(b.dev.i2cScan(A("{}"))).c_str());  // bus off
    start(b);
    TEST_ASSERT_EQUAL_STRING(R"(ok {"found":[]})", show(b.dev.i2cScan(A("{}"))).c_str());
    b.i2c.chips[0x76] = {};
    b.i2c.chips[0x3C] = {};
    b.i2c.chips[0x07] = {};  // below 0x08: never probed
    b.i2c.calls = 0;
    TEST_ASSERT_EQUAL_STRING(R"(ok {"found":[60,118]})", show(b.dev.i2cScan(A("{}"))).c_str());
    TEST_ASSERT_EQUAL_INT32(112, b.i2c.calls);
}

void testXferRules() {
    Bus b;
    TEST_ASSERT_EQUAL_STRING("rejected unsupported", show(b.dev.i2cXfer(A(R"({"a":7})"))).c_str());  // before the args
    start(b);
    b.i2c.chips[0x3C] = {};
    std::string ops17 = R"({"a":60,"ops":[)";
    for (int i = 0; i < 17; ++i) ops17 += R"({"r":1},)";
    ops17.back() = ']';
    ops17 += "}";
    const std::string w129 = R"({"a":60,"ops":[{"w":")" + std::string(258, '0') + R"("}]})";
    const std::string invalid[] = {
        R"({"ops":[{"w":"00"}]})",
        R"({"a":7,"ops":[{"w":"00"}]})",
        R"({"a":120,"ops":[{"w":"00"}]})",
        R"({"a":"60","ops":[{"w":"00"}]})",
        R"({"a":60})",
        R"({"a":60,"ops":[]})",
        ops17,
        R"({"a":60,"ops":[{"w":"00","r":1}]})",
        R"({"a":60,"ops":[{}]})",
        R"({"a":60,"ops":[{"w":null,"r":null}]})",
        R"({"a":60,"ops":[7]})",
        R"({"a":60,"ops":[{"w":""}]})",
        R"({"a":60,"ops":[{"w":"0AE"}]})",
        R"({"a":60,"ops":[{"w":"0G"}]})",
        R"({"a":60,"ops":[{"w":"0 "}]})",
        R"({"a":60,"ops":[{"w":1}]})",
        w129,
        R"({"a":60,"ops":[{"r":0}]})",
        R"({"a":60,"ops":[{"r":129}]})",
        R"({"a":60,"ops":[{"r":"1"}]})",
        R"({"a":60,"ops":[{"r":128},{"r":128},{"r":128},{"r":128},{"r":1}]})",
    };
    for (const std::string& json : invalid) {
        TEST_ASSERT_EQUAL_STRING_MESSAGE("rejected invalid", show(b.dev.i2cXfer(A(json.c_str()))).c_str(), json.c_str());
    }
    TEST_ASSERT_EQUAL_STRING("", b.i2c.log.c_str());  // a rejection touches no hardware
}

void testXferRuns() {
    Bus b;
    start(b);
    b.i2c.chips[0x76] = {0x60, 0x01};
    TEST_ASSERT_EQUAL_STRING(R"(ok {"r":["600100"]})",
                             show(b.dev.i2cXfer(A(R"({"a":118,"ops":[{"w":"d0"},{"r":3}]})"))).c_str());
    TEST_ASSERT_EQUAL_STRING("w118:D0 r118:3 ", b.i2c.log.c_str());  // no stop: a repeated start before the read
    b.i2c.log.clear();
    TEST_ASSERT_EQUAL_STRING(R"(ok {"r":[]})",
                             show(b.dev.i2cXfer(A(R"({"a":118,"ops":[{"w":"00aE"},{"w":"01"}],"x":1})"))).c_str());
    TEST_ASSERT_EQUAL_STRING("w118:00AE+stop w118:01+stop ", b.i2c.log.c_str());
    b.i2c.log.clear();
    TEST_ASSERT_EQUAL_STRING(R"(ok {"r":["60","6001"]})",
                             show(b.dev.i2cXfer(A(R"({"a":118,"ops":[{"r":1},{"w":null,"r":2}]})"))).c_str());
    TEST_ASSERT_EQUAL_STRING("r118:1 r118:2 ", b.i2c.log.c_str());
    const Ack most = b.dev.i2cXfer(A(R"({"a":118,"ops":[{"r":128},{"r":128},{"r":128},{"r":128}]})"));
    TEST_ASSERT_TRUE(most.status == iot::AckStatus::Ok && most.detailText() != nullptr);
    TEST_ASSERT_EQUAL_size_t(6 + 4 * 258 + 3 + 2, strlen(most.detailText()));  // 512 bytes read fit the detail
}

void testBusErrors() {
    Bus b;
    start(b);
    b.i2c.chips[0x3C] = {};
    TEST_ASSERT_EQUAL_STRING(R"(error nack {"op":0})", show(b.dev.i2cXfer(A(R"({"a":61,"ops":[{"w":"00"}]})"))).c_str());
    TEST_ASSERT_EQUAL_STRING(R"(error nack {"op":0})", show(b.dev.i2cXfer(A(R"({"a":61,"ops":[{"r":1}]})"))).c_str());
    b.i2c.log.clear();
    b.i2c.calls = 0;
    b.i2c.busErrorAt = 1;
    TEST_ASSERT_EQUAL_STRING(R"(error bus_error {"op":1})",
                             show(b.dev.i2cXfer(A(R"({"a":60,"ops":[{"w":"00"},{"w":"AE"},{"w":"AF"}]})"))).c_str());
    TEST_ASSERT_EQUAL_STRING("w60:00+stop w60:AE+stop ", b.i2c.log.c_str());  // stops at the failing op
    b.i2c.calls = 0;
    b.i2c.busErrorAt = 5;
    TEST_ASSERT_EQUAL_STRING(R"(error bus_error {"op":0})", show(b.dev.i2cScan(A("{}"))).c_str());
    TEST_ASSERT_EQUAL_INT32(6, b.i2c.calls);  // the scan stopped at the first bus error
    const Ack old = b.dev.i2cXfer(A(R"({"a":61,"ops":[{"w":"00"}]})"));
    TEST_ASSERT_TRUE(b.dev.i2cScan(A("{}")).status == iot::AckStatus::Ok);
    TEST_ASSERT_EQUAL_STRING("error nack", show(old).c_str());  // a resent duplicate has lost its d
}

// endTransmission 2 is an address NACK, any other non-zero code a bus failure.
// requestFrom 0 means no chip answered; a short non-zero count is a bus failure.
void testWireResultMapping() {
    using iot::I2cResult;
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(0) == I2cResult::Ok);
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(1) == I2cResult::BusError);  // data too long
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(2) == I2cResult::Nack);      // address NACK
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(3) == I2cResult::BusError);  // data NACK
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(4) == I2cResult::BusError);
    TEST_ASSERT_TRUE(iot::i2cFromEndTransmission(5) == I2cResult::BusError);  // ESP32 timeout
    TEST_ASSERT_TRUE(iot::i2cFromRequestFrom(3, 3) == I2cResult::Ok);
    TEST_ASSERT_TRUE(iot::i2cFromRequestFrom(0, 3) == I2cResult::Nack);
    TEST_ASSERT_TRUE(iot::i2cFromRequestFrom(2, 3) == I2cResult::BusError);
    TEST_ASSERT_TRUE(iot::i2cFromRequestFrom(4, 3) == I2cResult::BusError);   // more than asked: never trust it
}

// Applies a running bus with this jobs value (JSON text) and returns jobs_err; count gets the job count.
AckReason jobsErr(const std::string& jobs, uint8_t& count) {
    Bus b;
    const std::string want = std::string(R"({"sda":21,"scl":22,"hz":400000,"jobs":)") + jobs + "}";
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(want.c_str())) == AckReason::None);
    TEST_ASSERT_TRUE(b.dev.i2cBus().running());  // a refused list leaves the bus on
    count = b.dev.jobCount();
    return b.dev.i2cBus().jobsErr;
}
std::string repeat(const std::string& item, int n) {
    std::string s;
    for (int i = 0; i < n; ++i) s += (i == 0 ? "" : ",") + item;
    return s;
}
// A list of one job (j 72, a 72) with these ops.
std::string oneJob(const std::string& ops, int every = 1000) {
    return R"([{"j":72,"a":72,"every":)" + std::to_string(every) + R"(,"ops":[)" + ops + "]}]";
}

void testJobChecks() {
    struct Case {
        std::string jobs;
        AckReason want;
        uint8_t count;
    };
    const std::string r1 = R"({"j":1,"a":72,"every":1000,"ops":[{"r":1}]})";
    const Case cases[] = {
        {"[]", AckReason::None, 0},
        {"null", AckReason::None, 0},
        {"5", AckReason::BadOp, 0},
        {"[1]", AckReason::BadOp, 0},
        {"[" + repeat(r1, 5) + "]", AckReason::TooManyJobs, 0},
        {R"([{"j":256,"a":72,"every":99,"ops":[{"r":1}]}])", AckReason::BadOp, 0},  // j before every
        {R"([{"j":-1,"a":72,"every":1000,"ops":[{"r":1}]}])", AckReason::BadOp, 0},
        {R"([{"a":72,"every":1000,"ops":[{"r":1}]}])", AckReason::BadOp, 0},
        {R"([{"j":1,"a":7,"every":1000,"ops":[{"r":1}]}])", AckReason::BadOp, 0},
        {R"([{"j":1,"a":120,"every":1000,"ops":[{"r":1}]}])", AckReason::BadOp, 0},
        {R"([{"j":1,"a":72,"every":99,"ops":[{"r":1}]}])", AckReason::BadPeriod, 0},
        {R"([{"j":1,"a":72,"every":60001,"ops":[{"r":1}]}])", AckReason::BadPeriod, 0},
        {R"([{"j":1,"a":72,"every":"1000","ops":[{"r":1}]}])", AckReason::BadPeriod, 0},
        {R"([{"j":1,"a":72,"every":1000,"ops":[]}])", AckReason::BadOp, 0},
        {R"([{"j":1,"a":72,"every":1000}])", AckReason::BadOp, 0},
        {oneJob(repeat(R"({"r":1})", 17)), AckReason::TooManyOps, 0},
        {oneJob(R"({"w":"00","d":2})"), AckReason::BadOp, 0},
        {oneJob("{}"), AckReason::BadOp, 0},
        {oneJob("1"), AckReason::BadOp, 0},
        {oneJob(R"({"w":"0"})"), AckReason::BadOp, 0},
        {oneJob(R"({"w":"ZZ"})"), AckReason::BadOp, 0},
        {oneJob(R"({"w":""})"), AckReason::BadOp, 0},
        {oneJob(R"({"r":0})"), AckReason::BadOp, 0},
        {oneJob(R"({"r":17})"), AckReason::ReadTooBig, 0},
        {oneJob(R"({"r":9},{"r":8})"), AckReason::ReadTooBig, 0},
        {oneJob(R"({"d":0})"), AckReason::BadOp, 0},
        {oneJob(R"({"d":51})"), AckReason::WaitTooLong, 0},
        {oneJob(R"({"d":30},{"d":21})"), AckReason::WaitTooLong, 0},
        {oneJob(R"({"d":51},{"r":17})"), AckReason::WaitTooLong, 0},                 // ops fail in order
        {oneJob(R"({"r":9},{"r":9},{"d":30},{"d":30})"), AckReason::WaitTooLong, 0},  // waits before reads
        {"[" + repeat(R"({"j":1,"a":72,"every":399,"ops":[{"r":1}]})", 4) + "]", AckReason::RateTooHigh, 0},
        {"[" + repeat(R"({"j":1,"a":72,"every":400,"ops":[{"r":1}]})", 4) + "]", AckReason::None, 4},
        {oneJob(R"({"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2})", 500), AckReason::None, 1},
        {oneJob(R"({"w":"01","r":null})"), AckReason::None, 1},  // null counts as absent
    };
    for (const Case& c : cases) {
        uint8_t count = 99;
        const AckReason got = jobsErr(c.jobs, count);
        TEST_ASSERT_EQUAL_STRING_MESSAGE(iot::toString(c.want), iot::toString(got), c.jobs.c_str());
        TEST_ASSERT_EQUAL_UINT8_MESSAGE(c.count, count, c.jobs.c_str());
    }
}

void testJobWritePool() {
    const std::string w8 = R"({"w":"0102030405060708"})";
    const std::string job = R"({"j":1,"a":72,"every":1000,"ops":[)" + repeat(w8, 8) + "]}";  // 64 bytes
    uint8_t count = 0;
    TEST_ASSERT_TRUE(jobsErr("[" + job + "," + job + "]", count) == AckReason::None);  // 128 in all: fits
    TEST_ASSERT_EQUAL_UINT8(2, count);
    const std::string more = R"({"j":2,"a":72,"every":1000,"ops":[{"w":"09"}]})";
    TEST_ASSERT_TRUE(jobsErr("[" + job + "," + job + "," + more + "]", count) == AckReason::BadOp);
    TEST_ASSERT_EQUAL_UINT8(0, count);
}

void testJobsFollowTheBus() {
    Bus b;
    const char* withJobs = R"({"sda":21,"scl":22,"hz":400000,"jobs":[{"j":1,"a":72,"every":1000,"ops":[{"r":1}]}]})";
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(withJobs)) == AckReason::None);
    TEST_ASSERT_EQUAL_UINT8(1, b.dev.jobCount());
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V("null")) == AckReason::None);  // bus off clears the jobs
    TEST_ASSERT_EQUAL_UINT8(0, b.dev.jobCount());
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(
                         R"({"sda":21,"scl":22,"hz":1000000,"jobs":[{"j":1,"a":72,"every":99,"ops":[]}]})")) ==
                     AckReason::Invalid);
    TEST_ASSERT_EQUAL_UINT8(0, b.dev.jobCount());
    TEST_ASSERT_TRUE(b.dev.i2cBus().jobsErr == AckReason::None);  // a refused bus does not check jobs
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(withJobs)) == AckReason::None);
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(kBus)) == AckReason::None);
    TEST_ASSERT_EQUAL_UINT8(0, b.dev.jobCount());  // no jobs key: no jobs
}

void testJobRuns() {
    Bus b;
    testsupport::FakeSys sys;
    sys.usStep = 250;  // each micros() call moves on 250 us, so a d op ends
    const iot::SysHal h = sys.hal();
    b.i2c.chips[72] = {0x7F, 0xF0};
    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(
                         R"({"sda":21,"scl":22,"hz":400000,"jobs":[)"
                         R"({"j":1,"a":72,"every":500,"ops":[{"w":"01C3E3"},{"d":2},{"w":"00"},{"r":2},{"r":1}]},)"
                         R"({"j":2,"a":72,"every":1000,"ops":[{"w":"AA"}]}]})")) == AckReason::None);
    const uint32_t t0 = 0xFFFFFF00U;  // 256 ms before millis() wraps
    iot::I2cSample s{};
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0, 5000, h.micros, h.ctx, s));  // due on the first call after the apply
    TEST_ASSERT_EQUAL_UINT8(1, s.j);
    TEST_ASSERT_TRUE(s.t == 5000 && s.e == AckReason::None);
    TEST_ASSERT_EQUAL_UINT8(3, s.n);
    TEST_ASSERT_EQUAL_HEX8(0x7F, s.data[0]);
    TEST_ASSERT_EQUAL_HEX8(0xF0, s.data[1]);
    TEST_ASSERT_EQUAL_HEX8(0x7F, s.data[2]);  // every read starts at the chip's first byte
    TEST_ASSERT_EQUAL_HEX16(0x0006, s.ends);   // the reads end after bytes 1 and 2
    TEST_ASSERT_TRUE(sys.us >= 2000U);         // the d op waited 2 ms
    // A write before a d or at the end stops; a write before a read is a repeated start.
    TEST_ASSERT_EQUAL_STRING("w72:01C3E3+stop w72:00 r72:2 r72:1 ", b.i2c.log.c_str());

    TEST_ASSERT_TRUE(b.dev.runDueJob(t0, 5000, h.micros, h.ctx, s));  // one job per call: job 2 next
    TEST_ASSERT_EQUAL_UINT8(2, s.j);
    TEST_ASSERT_EQUAL_UINT8(0, s.n);  // no read ops: no r
    TEST_ASSERT_FALSE(b.dev.runDueJob(t0, 5000, h.micros, h.ctx, s));
    TEST_ASSERT_FALSE(b.dev.runDueJob(t0 + 499U, 5499, h.micros, h.ctx, s));
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0 + 500U, 5500, h.micros, h.ctx, s));  // across the wrap
    TEST_ASSERT_EQUAL_UINT8(1, s.j);
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0 + 1000U, 6000, h.micros, h.ctx, s));
    TEST_ASSERT_EQUAL_UINT8(1, s.j);
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0 + 1000U, 6000, h.micros, h.ctx, s));
    TEST_ASSERT_EQUAL_UINT8(2, s.j);
    TEST_ASSERT_FALSE(b.dev.runDueJob(t0 + 1000U, 6000, h.micros, h.ctx, s));

    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(
                         R"({"sda":21,"scl":22,"hz":400000,"jobs":[{"j":3,"a":73,"every":100,"ops":[{"r":2}]}]})")) ==
                     AckReason::None);
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0 + 1000U, 6000, h.micros, h.ctx, s));  // a new apply: due at once
    TEST_ASSERT_EQUAL_UINT8(3, s.j);
    TEST_ASSERT_TRUE(s.e == AckReason::Nack && s.n == 0U);  // no chip at 73

    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V(
                         R"({"sda":21,"scl":22,"hz":400000,"jobs":[{"j":4,"a":72,"every":100,"ops":[{"r":2},{"r":1}]}]})")) ==
                     AckReason::None);
    b.i2c.busErrorAt = b.i2c.calls + 1;  // the second read fails
    TEST_ASSERT_TRUE(b.dev.runDueJob(t0, 7000, h.micros, h.ctx, s));
    TEST_ASSERT_TRUE(s.e == AckReason::BusError && s.n == 0U && s.ends == 0U);  // a failed run carries no r

    TEST_ASSERT_TRUE(b.dev.applyDesiredI2c(V("null")) == AckReason::None);
    TEST_ASSERT_FALSE(b.dev.runDueJob(t0, 7000, h.micros, h.ctx, s));  // bus off: no jobs
}

}  // namespace

void runI2cTests() {
    RUN_TEST(testBusFromDesired);
    RUN_TEST(testBusReservesPins);
    RUN_TEST(testScan);
    RUN_TEST(testXferRules);
    RUN_TEST(testXferRuns);
    RUN_TEST(testBusErrors);
    RUN_TEST(testWireResultMapping);
    RUN_TEST(testJobChecks);
    RUN_TEST(testJobWritePool);
    RUN_TEST(testJobsFollowTheBus);
    RUN_TEST(testJobRuns);
}
