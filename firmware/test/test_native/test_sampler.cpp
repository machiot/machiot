#include <unity.h>

#include <ArduinoJson.h>
#include <iot_device.h>
#include <iot_sampler.h>

#include "fake_hal.h"
#include "support.h"

namespace {

using iot::EventKind;
using iot::InputEvent;
using iot::PinMode;
using iot::PinState;
using iot::Result;

struct Fixture {
    testsupport::FakePins hw;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
    iot::Sampler s{dev};
    void input(uint8_t p, PinMode m) { TEST_ASSERT_TRUE(dev.setPin(p, PinState{true, m, 0, false, 0}) == Result::Ok); }
    void cfg(const char* k, int32_t v) {
        JsonDocument d;
        d.set(v);
        TEST_ASSERT_TRUE(dev.setConfig(JsonString(k), d.as<JsonVariantConst>()).status == iot::AckStatus::Ok);
    }
    // Scans every step ms from `from` up to and including `to`.
    void run(uint32_t from, uint32_t to, uint32_t step = 10) {
        for (uint32_t t = from; t <= to; t += step) {
            s.scan(t);
        }
    }
    uint8_t drain(InputEvent* out, uint8_t cap) {
        uint8_t n = 0;
        InputEvent e{};
        while (n < cap && s.pop(e)) {
            out[n++] = e;
        }
        return n;
    }
};

void testArmSendsNothing() {
    Fixture f;
    f.input(4, PinMode::Input);
    f.hw.level[4] = 1;
    f.s.scan(0);
    InputEvent e{};
    TEST_ASSERT_FALSE(f.s.pop(e));
    PinState st{};
    TEST_ASSERT_TRUE(f.dev.pin(4, st));
    TEST_ASSERT_EQUAL_INT32(1, st.value);  // armed level is stored
}

void testDebounce() {
    Fixture f;
    f.input(4, PinMode::Input);
    f.s.scan(0);
    f.hw.level[4] = 1;
    f.run(10, 20);  // held 10 ms of the 20 ms debounce
    InputEvent e{};
    TEST_ASSERT_FALSE(f.s.pop(e));
    f.hw.level[4] = 0;  // a bounce resets the candidate
    f.s.scan(30);
    f.hw.level[4] = 1;
    f.run(40, 50);
    TEST_ASSERT_FALSE(f.s.pop(e));
    f.s.scan(60);  // held 20 ms since 40
    TEST_ASSERT_TRUE(f.s.pop(e));
    TEST_ASSERT_EQUAL_UINT8(4, e.p);
    TEST_ASSERT_EQUAL_INT32(1, e.v);
    TEST_ASSERT_TRUE(e.k == EventKind::Change);
    TEST_ASSERT_FALSE(f.s.pop(e));
}

void testThresholdCrossing() {
    Fixture f;
    f.input(34, PinMode::Adc);
    f.cfg("adc.threshold.34", 1000);
    f.hw.level[34] = 500;
    f.s.scan(0);
    f.hw.level[34] = 1500;
    f.run(10, 40);
    InputEvent e{};
    TEST_ASSERT_TRUE(f.s.pop(e));
    TEST_ASSERT_EQUAL_UINT8(34, e.p);
    TEST_ASSERT_EQUAL_INT32(1500, e.v);
    TEST_ASSERT_TRUE(e.k == EventKind::Threshold);
    TEST_ASSERT_FALSE(f.s.pop(e));
    f.hw.level[34] = 1600;  // same side: no event, reading still stored
    f.run(50, 90);
    TEST_ASSERT_FALSE(f.s.pop(e));
    PinState st{};
    TEST_ASSERT_TRUE(f.dev.pin(34, st));
    TEST_ASSERT_EQUAL_INT32(1600, st.value);
}

void testRateLimitSendsFinalLevel() {
    Fixture f;
    f.input(4, PinMode::Input);
    f.cfg("inputs.debounce", 0);
    f.cfg("events.max_rate", 2);
    f.s.scan(0);
    for (uint32_t t = 10; t <= 60; t += 10) {  // six toggles inside one window
        f.hw.level[4] = f.hw.level[4] == 0 ? 1 : 0;
        f.s.scan(t);
    }
    InputEvent ev[8];
    TEST_ASSERT_EQUAL_UINT8(2, f.drain(ev, 8));  // max_rate 2
    f.hw.level[4] = 1;
    f.s.scan(1010);  // window reopened: level 1 differs from the last sent (0)
    TEST_ASSERT_EQUAL_UINT8(1, f.drain(ev, 8));
    TEST_ASSERT_EQUAL_INT32(1, ev[0].v);
}

void testQueueOverflowCounts() {
    Fixture f;
    f.cfg("inputs.debounce", 0);
    const uint8_t pins[] = {4, 5, 12, 13, 14, 15, 16, 17, 18, 19};
    for (uint8_t p : pins) {
        f.input(p, PinMode::Input);
    }
    f.s.scan(0);
    for (uint8_t p : pins) {
        f.hw.level[p] = 1;
    }
    f.s.scan(10);
    InputEvent ev[16];
    TEST_ASSERT_EQUAL_UINT8(iot::kEventQueue, f.drain(ev, 16));
    TEST_ASSERT_EQUAL_UINT32(2, f.s.dropped());
}

void testQueueFullHoldsChange() {
    Fixture f;
    f.cfg("inputs.debounce", 0);
    const uint8_t pins[] = {4, 5, 12, 13, 14, 15, 16, 17, 18, 19};
    for (uint8_t p : pins) {
        f.input(p, PinMode::Input);
    }
    f.s.scan(0);
    for (uint8_t p : pins) {
        f.hw.level[p] = 1;
    }
    f.s.scan(10);  // two changes do not fit: held back, not lost
    InputEvent ev[16];
    TEST_ASSERT_EQUAL_UINT8(iot::kEventQueue, f.drain(ev, 16));
    TEST_ASSERT_EQUAL_UINT32(2, f.s.dropped());
    f.s.scan(1010);  // window reopened, queue empty: the held changes go out
    TEST_ASSERT_EQUAL_UINT8(2, f.drain(ev, 16));
    TEST_ASSERT_EQUAL_INT32(1, ev[0].v);
    TEST_ASSERT_EQUAL_INT32(1, ev[1].v);
    TEST_ASSERT_TRUE(ev[0].p != ev[1].p);
}

void testWatcherPastPinCount() {
    Fixture f;
    const uint8_t n = f.dev.profile().pinCount;  // the devkit has 32 pins; the sampler table holds 48
    TEST_ASSERT_TRUE(n < iot::kSamplerPins);
    TEST_ASSERT_EQUAL_INT8(-1, f.s.watchEdge(n));
    TEST_ASSERT_EQUAL_INT8(-1, f.s.watchLevel(n, 1));
    int32_t v = 0;
    TEST_ASSERT_FALSE(f.s.level(n, v));
}

void testModeChangeRearms() {
    Fixture f;
    f.input(4, PinMode::Input);
    f.s.scan(0);
    f.input(4, PinMode::InputPullup);
    f.hw.level[4] = 1;
    f.run(10, 100);  // the first sample in the mode only arms
    InputEvent e{};
    TEST_ASSERT_FALSE(f.s.pop(e));
}

void testEdgeWatcher() {
    Fixture f;
    f.input(4, PinMode::Input);
    const uint8_t i = static_cast<uint8_t>(f.dev.profile().pinIndex(4));
    const int8_t w = f.s.watchEdge(i);
    TEST_ASSERT_TRUE(w >= 0);
    f.s.scan(0);
    TEST_ASSERT_EQUAL_UINT8(0, f.s.take(w));  // arming is not an edge
    f.hw.level[4] = 1;
    f.run(10, 30);
    TEST_ASSERT_EQUAL_UINT8(iot::kFiredUp, f.s.take(w));
    TEST_ASSERT_EQUAL_UINT8(0, f.s.take(w));  // read clears
    f.hw.level[4] = 0;
    f.run(40, 60);
    TEST_ASSERT_EQUAL_UINT8(iot::kFiredDown, f.s.take(w));
    int32_t v = -1;
    TEST_ASSERT_TRUE(f.s.level(i, v));
    TEST_ASSERT_EQUAL_INT32(0, v);
}

void testLevelWatcher() {
    Fixture f;
    f.input(34, PinMode::Adc);
    const uint8_t i = static_cast<uint8_t>(f.dev.profile().pinIndex(34));
    const int8_t w = f.s.watchLevel(i, 2000);
    f.hw.level[34] = 2500;
    f.s.scan(0);   // arms the pin
    f.s.scan(10);  // arms the watcher above the level: no fire
    TEST_ASSERT_EQUAL_UINT8(0, f.s.take(w));
    f.hw.level[34] = 1000;
    f.s.scan(20);
    f.hw.level[34] = 2000;
    f.s.scan(30);
    TEST_ASSERT_EQUAL_UINT8(iot::kFiredUp | iot::kFiredDown, f.s.take(w));
    InputEvent e{};
    TEST_ASSERT_FALSE(f.s.pop(e));  // watchers send no events (no adc.threshold set)
}

void testWatcherTableFull() {
    Fixture f;
    for (uint8_t k = 0; k < iot::kMaxWatchers; ++k) {
        TEST_ASSERT_EQUAL_INT8(static_cast<int8_t>(k), f.s.watchEdge(0));
    }
    TEST_ASSERT_EQUAL_INT8(-1, f.s.watchEdge(0));
    f.s.clearWatchers();
    TEST_ASSERT_EQUAL_INT8(0, f.s.watchLevel(0, 1));
    TEST_ASSERT_EQUAL_UINT8(0, f.s.take(-1));  // out of range reads nothing
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());  // take(-1) trips the range assertion on purpose
}

}  // namespace

void runSamplerTests() {
    RUN_TEST(testArmSendsNothing);
    RUN_TEST(testDebounce);
    RUN_TEST(testThresholdCrossing);
    RUN_TEST(testRateLimitSendsFinalLevel);
    RUN_TEST(testQueueOverflowCounts);
    RUN_TEST(testQueueFullHoldsChange);
    RUN_TEST(testWatcherPastPinCount);
    RUN_TEST(testModeChangeRearms);
    RUN_TEST(testEdgeWatcher);
    RUN_TEST(testLevelWatcher);
    RUN_TEST(testWatcherTableFull);
}
