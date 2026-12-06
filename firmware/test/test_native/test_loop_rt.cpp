#include <string.h>
#include <unity.h>

#include <ArduinoJson.h>
#include <string>
#include <vector>

#include "fake_hal.h"
#include "iot_board_profiles.h"
#include "iot_dispatch.h"
#include "iot_loop_rt.h"
#include "support.h"

using ArduinoJson::JsonDocument;
using ArduinoJson::JsonObjectConst;
using iot::AckReason;
using iot::AckStatus;

namespace {

struct Rig {
    testsupport::FakePins hw;
    testsupport::FakeLoopStore store;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
    iot::Sampler sampler{dev};
    iot::LoopRuntime rt{dev, sampler, store.hal()};
    JsonDocument doc;

    JsonObjectConst args(const std::string& json) {
        doc.clear();
        TEST_ASSERT_TRUE(deserializeJson(doc, json) == ArduinoJson::DeserializationError::Ok);
        return doc.as<JsonObjectConst>();
    }
};

void checkAck(const iot::Ack& a, AckStatus s, AckReason r) {
    TEST_ASSERT_TRUE(a.status == s);
    TEST_ASSERT_TRUE(a.reason == r);
}

// sample_inputs every 10 ms, the loop task every 50 ms, as the scheduler runs them.
void runFor(Rig& r, uint32_t& now, uint32_t ms) {
    for (uint32_t end = now + ms; now < end; now += 10U) {
        r.sampler.scan(now);
        if (now % 50U == 0U) {
            iot::LoopRuntime::task(&r.rt, now);
        }
    }
}

bool pinUsed(Rig& r, uint8_t p, iot::PinState& s) { return r.dev.pin(p, s) && s.used; }

void testBootRunsUnlessStopped() {
    Rig r;
    r.rt.boot();
    TEST_ASSERT_TRUE(r.rt.running());
    TEST_ASSERT_EQUAL_STRING("run", r.rt.state());
    TEST_ASSERT_NULL(r.rt.reason());
    iot::PinState s{};
    TEST_ASSERT_TRUE(pinUsed(r, 2, s) && s.mode == iot::PinMode::Output && s.fs == 1);
    TEST_ASSERT_TRUE(pinUsed(r, 4, s) && s.mode == iot::PinMode::Input);
    TEST_ASSERT_EQUAL_UINT32(0, r.store.saves);  // boot reads, never writes
    Rig stopped;
    stopped.store.data = {'L', 'S', 1};
    stopped.rt.boot();
    TEST_ASSERT_FALSE(stopped.rt.running());
    TEST_ASSERT_EQUAL_STRING("stop", stopped.rt.state());
    TEST_ASSERT_FALSE(pinUsed(stopped, 2, s));
}

void testStopAndRun() {
    Rig r;
    r.rt.boot();
    uint32_t now = 0;
    r.hw.level[4] = 1;
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);
    r.hw.level[4] = 0;
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_TRUE(r.store.data == std::vector<uint8_t>({'L', 'S', 1}));
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // fail-safe
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // no scans while stopped
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_EQUAL_UINT32(1, r.store.saves);  // already stopped: nothing written
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_TRUE(r.store.data == std::vector<uint8_t>({'L', 'S', 0}));
    TEST_ASSERT_TRUE(r.rt.running());
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);
}

void testStorageFailureChangesNothing() {
    Rig r;
    r.rt.boot();
    r.store.fail = true;
    checkAck(r.rt.stop(), AckStatus::Error, AckReason::Storage);
    TEST_ASSERT_TRUE(r.rt.running());
    r.store.fail = false;
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    r.store.fail = true;
    checkAck(r.rt.run(), AckStatus::Error, AckReason::Storage);
    TEST_ASSERT_FALSE(r.rt.running());
}

void testDesiredRunKeepsARunningLoop() {
    Rig r;
    r.rt.boot();
    TEST_ASSERT_TRUE(r.rt.setParam(0, 55) == iot::loop::Reason::Ok);
    TEST_ASSERT_TRUE(r.rt.setDesired(true));  // already running: no restart, so 55 stays
    uint32_t now = 0;
    runFor(r, now, 100);
    iot::LoopReading rd[4] = {};
    TEST_ASSERT_EQUAL_UINT8(1, r.rt.telemetry(rd, 4));
    TEST_ASSERT_TRUE(rd[0].node == 5 && rd[0].v == 55);
    TEST_ASSERT_TRUE(r.rt.setDesired(false));
    TEST_ASSERT_FALSE(r.rt.running());
    TEST_ASSERT_EQUAL_UINT8(0, r.rt.telemetry(rd, 4));
    TEST_ASSERT_TRUE(r.rt.setDesired(true));  // from stop: restarts at the defaults
    runFor(r, now, 100);
    TEST_ASSERT_EQUAL_UINT8(1, r.rt.telemetry(rd, 4));
    TEST_ASSERT_EQUAL_INT32(40, rd[0].v);
    r.store.fail = true;
    TEST_ASSERT_FALSE(r.rt.setDesired(false));
}

// loop.run on a running loop acks ok and writes nothing; it still restarts the loop.
void testRepeatRunSkipsTheFlashWrite() {
    Rig r;
    r.rt.boot();
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_TRUE(r.rt.running());
    TEST_ASSERT_EQUAL_UINT32(0, r.store.saves);
    r.store.fail = true;  // a write would fail; the ack must not depend on one
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_EQUAL_UINT32(0, r.store.saves);
    r.store.fail = false;
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_EQUAL_UINT32(1, r.store.saves);
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_EQUAL_UINT32(2, r.store.saves);  // from stop: the flag is written once
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);
    TEST_ASSERT_EQUAL_UINT32(2, r.store.saves);
}

void testParamAndIn() {
    Rig r;
    r.rt.boot();
    checkAck(r.rt.param(r.args(R"({"i":0,"v":101})")), AckStatus::Rejected, AckReason::OutOfRange);
    checkAck(r.rt.param(r.args(R"({"i":0,"v":7})")), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.param(r.args(R"({"i":1,"v":7})")), AckStatus::Rejected, AckReason::OutOfRange);  // one PARAM
    checkAck(r.rt.param(r.args(R"({"i":"x","v":7})")), AckStatus::Rejected, AckReason::Invalid);
    checkAck(r.rt.in(r.args(R"({"i":0,"v":3,"ok":1})")), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.in(r.args(R"({"i":1,"v":3,"ok":1})")), AckStatus::Rejected, AckReason::OutOfRange);
    checkAck(r.rt.in(r.args(R"({"i":0,"v":3,"ok":2})")), AckStatus::Rejected, AckReason::Invalid);
}

// gen.cpp's PARAM is node 2, 40 in 0..100 (p1 6553600). Its tune is global: the test puts it back.
void testTune() {
    Rig r;
    r.rt.boot();
    checkAck(r.rt.param(r.args(R"({"i":0,"v":70})")), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.tune(r.args(R"({"id":"00000000","t":[[2,20,3276800]]})")), AckStatus::Rejected, AckReason::Invalid);
    checkAck(r.rt.tune(r.args(R"({"id":"13697789","t":[[2,20,3276800],[1,3,1]]})")), AckStatus::Rejected,
             AckReason::OutOfRange);  // a DOUT's pin needs a build; nothing applied
    checkAck(r.rt.param(r.args(R"({"i":0,"v":90})")), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.tune(r.args(R"({"id":"13697789","t":[[2,99,3276800]]})")), AckStatus::Rejected,
             AckReason::OutOfRange);  // default outside 0..50
    checkAck(r.rt.tune(r.args(R"({"id":"13697789","t":[[2,20,3276800]]})")), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.param(r.args(R"({"i":0,"v":60})")), AckStatus::Rejected, AckReason::OutOfRange);  // now 0..50
    uint32_t now = 0;
    runFor(r, now, 100);
    iot::LoopReading out[1];
    TEST_ASSERT_EQUAL_UINT8(1, r.rt.telemetry(out, 1));
    TEST_ASSERT_EQUAL_INT32(20, out[0].v);  // 90 fell outside the new range: the new default
    checkAck(r.rt.tune(r.args(R"({"id":"13697789","t":[[2,40,6553600]]})")), AckStatus::Ok, AckReason::None);
}

void testForcePressesALoopInput() {
    Rig r;
    r.rt.boot();
    uint32_t now = 0;
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);
    checkAck(r.rt.force(r.args(R"({"p":4,"v":1})")), AckStatus::Ok, AckReason::None);
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // as if the button on pin 4 were pressed
    checkAck(r.rt.force(r.args(R"({"p":4})")), AckStatus::Ok, AckReason::None);
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);  // released: the pin reads the hardware again
    checkAck(r.rt.force(r.args(R"({"p":4,"v":2})")), AckStatus::Rejected, AckReason::OutOfRange);
    checkAck(r.rt.force(r.args(R"({"p":2,"v":1})")), AckStatus::Rejected, AckReason::OutOfRange);  // an output
    checkAck(r.rt.force(r.args(R"({"p":4,"v":1})")), AckStatus::Ok, AckReason::None);
    r.rt.unlink();  // link loss lets go
    runFor(r, now, 200);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    checkAck(r.rt.force(r.args(R"({"p":4,"v":1})")), AckStatus::Rejected, AckReason::Invalid);
}

void testEmits() {
    Rig r;
    r.rt.boot();
    uint32_t now = 0;
    runFor(r, now, 100);
    iot::LoopEvent e{};
    TEST_ASSERT_TRUE(r.rt.pop(e));  // the first scan emits the initial value
    TEST_ASSERT_TRUE(e.kind == iot::LoopEventKind::Emit && e.node == 4 && e.v == 0);
    TEST_ASSERT_FALSE(r.rt.pop(e));
    r.hw.level[4] = 1;
    runFor(r, now, 200);
    TEST_ASSERT_TRUE(r.rt.pop(e) && e.node == 4 && e.v == 1);
    r.rt.clearQueue();
    TEST_ASSERT_FALSE(r.rt.pop(e));
}

void testCommandsNeedTheCap() {
    Rig r;
    iot::Dispatcher d;
    TEST_ASSERT_TRUE(r.rt.registerCommands(d) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_UINT8(6, d.size());
    iot::BoardProfile noLoop = *iot::findProfile("esp32-devkit");
    noLoop.caps = static_cast<uint8_t>(noLoop.caps & ~iot::kCapLoop);
    iot::Device bare{noLoop, r.hw.hal()};
    iot::Sampler s{bare};
    iot::LoopRuntime none{bare, s, r.store.hal()};
    iot::Dispatcher empty;
    TEST_ASSERT_TRUE(none.registerCommands(empty) == iot::Result::Ok);
    TEST_ASSERT_EQUAL_UINT8(0, empty.size());
}

void testBudgetFault() {
    Rig r;
    testsupport::FakeSys sys;
    iot::Scheduler& s = r.dev.scheduler();
    s.setClock(sys.hal().micros, &sys, 0);
    TEST_ASSERT_TRUE(s.addTask("loop", 50, 5000, iot::LoopRuntime::task, &r.rt) == iot::Result::Ok);
    r.rt.setTaskIndex(s, static_cast<uint8_t>(s.size() - 1U));
    s.freeze();
    r.rt.boot();
    s.tick(50);         // runs in 0 us
    sys.usStep = 6000;  // every micros() call moves 6 ms: the next run overruns
    s.tick(100);
    sys.usStep = 0;
    s.tick(150);  // the task sees the overrun count move
    TEST_ASSERT_EQUAL_STRING("fault", r.rt.state());
    TEST_ASSERT_EQUAL_STRING("budget", r.rt.reason());
    iot::LoopEvent e{};
    while (r.rt.pop(e) && e.kind != iot::LoopEventKind::Fault) {
    }
    TEST_ASSERT_TRUE(e.kind == iot::LoopEventKind::Fault);
    TEST_ASSERT_EQUAL_STRING("budget", e.r);
    iot::PinState p{};
    TEST_ASSERT_TRUE(r.dev.pin(2, p) && p.value == 1);  // fail-safe
    TEST_ASSERT_TRUE(r.rt.setDesired(true));            // desired run does not clear a fault
    TEST_ASSERT_EQUAL_STRING("fault", r.rt.state());
    checkAck(r.rt.run(), AckStatus::Ok, AckReason::None);  // loop.run does
    TEST_ASSERT_TRUE(r.rt.running());
}

using iot::loop::Node;
using iot::loop::Op;
using iot::loop::kUnused;

Node n(Op op, uint8_t flags = 0, int32_t p0 = 0, int32_t p1 = 0) {
    return Node{static_cast<uint8_t>(op), flags, {kUnused, kUnused, kUnused}, {p0, p1}};
}

void testReasonNames() {
    TEST_ASSERT_EQUAL_STRING("reserved_pin", iot::loop::toString(iot::loop::Reason::ReservedPin));
    TEST_ASSERT_EQUAL_STRING("out_of_range", iot::loop::toString(iot::loop::Reason::OutOfRange));
}

void testPinModeOf() {
    iot::PinMode m{};
    TEST_ASSERT_TRUE(iot::loop::pinModeOf(n(Op::Din, 0, 4), m) && m == iot::PinMode::Input);
    TEST_ASSERT_TRUE(iot::loop::pinModeOf(n(Op::Din, iot::loop::kFlagPullUp, 4), m) && m == iot::PinMode::InputPullup);
    TEST_ASSERT_TRUE(
        iot::loop::pinModeOf(n(Op::TEdge, iot::loop::kFlagPullDown | iot::loop::kFlagUp, 4), m) &&
        m == iot::PinMode::InputPulldown);
    TEST_ASSERT_TRUE(iot::loop::pinModeOf(n(Op::TThresh, iot::loop::kFlagUp, 34, 1), m) && m == iot::PinMode::Adc);
    TEST_ASSERT_TRUE(iot::loop::pinModeOf(n(Op::Dout, 0, 2), m) && m == iot::PinMode::Output);
    TEST_ASSERT_TRUE(iot::loop::pinModeOf(n(Op::Pwm, 0, 2), m) && m == iot::PinMode::Pwm);
    TEST_ASSERT_FALSE(iot::loop::pinModeOf(n(Op::Const, 0, 2), m));
    TEST_ASSERT_FALSE(iot::loop::pinModeOf(Node{200, 0, {kUnused, kUnused, kUnused}, {2, 0}}, m));
}

// While the loop runs it owns the pins: pin.write, pin.mode and pwm.set ack busy. Stopped, they work again.
void testPinWritesWaitWhileLoopRuns() {
    Rig r;
    r.rt.boot();
    TEST_ASSERT_TRUE(r.rt.running());
    checkAck(r.dev.pinWrite(r.args(R"({"p":2,"v":0})")), AckStatus::Rejected, AckReason::Busy);
    checkAck(r.dev.pinMode(r.args(R"({"p":2,"m":"input"})")), AckStatus::Rejected, AckReason::Busy);
    checkAck(r.dev.pwmSet(r.args(R"({"p":2,"duty":10})")), AckStatus::Rejected, AckReason::Busy);
    iot::PinState s{};
    TEST_ASSERT_TRUE(pinUsed(r, 2, s) && s.mode == iot::PinMode::Output);  // the loop's pin, untouched
    checkAck(r.rt.stop(), AckStatus::Ok, AckReason::None);
    checkAck(r.dev.pinWrite(r.args(R"({"p":2,"v":0})")), AckStatus::Ok, AckReason::None);
}

void testLoopWithoutI2cLeavesTheBusAlone() {
    static testsupport::FakePins hw;
    static testsupport::FakeI2c i2c;
    static testsupport::FakeLoopStore store;
    static iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal(), i2c.hal()};
    static iot::Sampler sampler{dev};
    static iot::LoopRuntime rt{dev, sampler, store.hal()};
    rt.boot();
    TEST_ASSERT_TRUE(rt.running());
    iot::LoopRuntime::task(&rt, 0);
    iot::LoopRuntime::task(&rt, 50);
    TEST_ASSERT_EQUAL_UINT32(0, i2c.begins);
    TEST_ASSERT_EQUAL_STRING("", i2c.log.c_str());
}

}  // namespace

void runLoopRtTests() {
    RUN_TEST(testBootRunsUnlessStopped);
    RUN_TEST(testStopAndRun);
    RUN_TEST(testStorageFailureChangesNothing);
    RUN_TEST(testRepeatRunSkipsTheFlashWrite);
    RUN_TEST(testDesiredRunKeepsARunningLoop);
    RUN_TEST(testParamAndIn);
    RUN_TEST(testTune);
    RUN_TEST(testForcePressesALoopInput);
    RUN_TEST(testEmits);
    RUN_TEST(testCommandsNeedTheCap);
    RUN_TEST(testBudgetFault);
    RUN_TEST(testReasonNames);
    RUN_TEST(testPinModeOf);
    RUN_TEST(testPinWritesWaitWhileLoopRuns);
    RUN_TEST(testLoopWithoutI2cLeavesTheBusAlone);
}
