#include <unity.h>

#include <string.h>

#include <string>
#include <vector>

#include <ArduinoJson.h>
#include <iot_device.h>
#include <iot_messages.h>
#include <iot_profile.h>
#include <iot_scheduler.h>

#include "fake_hal.h"
#include "support.h"

namespace {

using iot::Result;

const iot::BoardProfile& esp32() { return *iot::findProfile("esp32-devkit"); }
const iot::OutHeader kHeader{"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", 1731052800, 7};

void checkText(const char* want, const char* out, size_t n) {
    TEST_ASSERT_TRUE_MESSAGE(n == strlen(want), want);
    TEST_ASSERT_EQUAL_STRING_LEN(want, out, n);
}

void testEncodeHello() {
    char out[512];
    size_t n = 0;
    const iot::HelloInfo info{"1.0.0", iot::ResetReason::PowerOn};
    TEST_ASSERT_TRUE(iot::encodeHello(kHeader, esp32(), info, 42U, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"hello","ts":1731052800,"seq":7,"b":{"fw":"1.0.0",)"
              R"("proto":1,"board":"esp32-devkit","caps":["gpio","adc","pwm","ota","taskman","i2c","loop"],)"
              R"("metrics":["task","loop","mem","net","health"],"max":4096,"reset":"power_on","up":42}})",
              out, n);
    TEST_ASSERT_TRUE(iot::encodeHello(kHeader, esp32(), info, 42U, out, 40, n) == Result::NoSpace);
    const iot::HelloInfo bad{"1.0\"", iot::ResetReason::Watchdog};
    TEST_ASSERT_TRUE(iot::encodeHello(kHeader, esp32(), bad, 42U, out, sizeof out, n) == Result::Invalid);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
    TEST_ASSERT_EQUAL_STRING("watchdog", iot::toString(iot::ResetReason::Watchdog));
}

void noop(void*, uint32_t) {}

void testEncodeState() {
    testsupport::FakePins hw;
    iot::Device dev(esp32(), hw.hal());
    TEST_ASSERT_TRUE(dev.scheduler().addTask("sample_inputs", 10, 500, noop, nullptr) == Result::Ok);
    TEST_ASSERT_TRUE(dev.setPin(34, iot::PinState{true, iot::PinMode::Adc, 2048, false, 0}) == Result::Ok);
    TEST_ASSERT_TRUE(dev.setPin(4, iot::PinState{true, iot::PinMode::Output, 1, true, 0}) == Result::Ok);
    JsonDocument v;
    TEST_ASSERT_TRUE(deserializeJson(v, R"({"t":100,"g":["mem","task"]})") == DeserializationError::Ok);
    TEST_ASSERT_TRUE(dev.setConfig(JsonString("adc.threshold.34"), v["t"]).status == iot::AckStatus::Ok);
    TEST_ASSERT_TRUE(dev.setConfig(JsonString("taskman.groups"), v["g"]).status == iot::AckStatus::Ok);

    char out[1024];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"state","ts":1731052800,"seq":7,"b":{)"
              R"("pins":[{"p":4,"m":"output","v":1,"fs":0},{"p":34,"m":"adc","v":2048}],)"
              R"("config":{"task.sample_inputs.period":10,"inputs.debounce":20,"events.max_rate":10,)"
              R"("adc.threshold.34":100,"taskman.enabled":true,"taskman.groups":["task","mem"],)"
              R"("taskman.overrun_alert":5}}})",
              out, n);
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, 100, n) == Result::NoSpace);
}

// out[0..n) ends with tail.
void checkTail(const char* tail, const char* out, size_t n) {
    const size_t t = strlen(tail);
    TEST_ASSERT_TRUE_MESSAGE(n >= t, tail);
    TEST_ASSERT_EQUAL_STRING_LEN(tail, out + n - t, t);
}

void testEncodeStateI2c() {
    JsonDocument want;
    TEST_ASSERT_TRUE(deserializeJson(want, R"({"ok":{"sda":21,"scl":22,"hz":400000},)"
                                           R"("fast":{"sda":21,"scl":22,"hz":1000000}})") ==
                     DeserializationError::Ok);
    char out[1024];
    size_t n = 0;

    testsupport::FakePins hw;
    testsupport::FakeI2c bus;
    iot::Device dev(esp32(), hw.hal(), bus.hal());
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, sizeof out, n) == Result::Ok);
    TEST_ASSERT_TRUE(std::string(out, n).find("\"i2c\"") == std::string::npos);  // bus off: no entry
    checkTail(R"("taskman.overrun_alert":5}}})", out, n);

    TEST_ASSERT_TRUE(dev.applyDesiredI2c(want["ok"]) == iot::AckReason::None);
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, sizeof out, n) == Result::Ok);
    checkTail(R"("taskman.overrun_alert":5},"i2c":{"sda":21,"scl":22,"hz":400000}}})", out, n);

    TEST_ASSERT_TRUE(dev.applyDesiredI2c(want["fast"]) == iot::AckReason::Invalid);
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, sizeof out, n) == Result::Ok);
    checkTail(R"(},"i2c":{"sda":21,"scl":22,"hz":1000000,"err":"invalid"}}})", out, n);

    testsupport::FakePins hw2;
    iot::Device noBus(esp32(), hw2.hal());  // no I2cHal
    TEST_ASSERT_TRUE(noBus.applyDesiredI2c(want["ok"]) == iot::AckReason::Unsupported);
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, noBus, out, sizeof out, n) == Result::Ok);
    checkTail(R"(},"i2c":{"sda":21,"scl":22,"hz":400000,"err":"unsupported"}}})", out, n);
}

void testEncodeStateJobsErr() {
    JsonDocument want;
    TEST_ASSERT_TRUE(deserializeJson(want, R"({"sda":21,"scl":22,"hz":400000,)"
                                           R"("jobs":[{"j":1,"a":72,"every":99,"ops":[{"r":1}]}]})") ==
                     DeserializationError::Ok);
    char out[1024];
    size_t n = 0;
    testsupport::FakePins hw;
    testsupport::FakeI2c bus;
    iot::Device dev(esp32(), hw.hal(), bus.hal());
    TEST_ASSERT_TRUE(dev.applyDesiredI2c(want.as<JsonVariantConst>()) == iot::AckReason::None);
    TEST_ASSERT_TRUE(iot::encodeState(kHeader, dev, out, sizeof out, n) == Result::Ok);
    checkTail(R"(},"i2c":{"sda":21,"scl":22,"hz":400000,"jobs_err":"bad_period"}}})", out, n);
}

void testEncodeStats() {
    iot::Scheduler s(esp32());
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, noop, nullptr) == Result::Ok);
    s.freeze();
    s.tick(0);  // no clock: one run, every time 0
    iot::StatsInfo st{};
    st.loop = iot::LoopReport{80, 950, 4200, 23};
    st.mem = iot::MemReport{31840, 28012, 20480, 1460};
    st.clatMs = 12;
    st.reconnects = 1;
    st.rssi = -61;
    st.upSec = 3600;
    st.reset = iot::ResetReason::PowerOn;
    char out[1024];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeStats(kHeader, s, st, 0x1F, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"stats","ts":1731052800,"seq":7,"b":{)"
              R"("tasks":[{"n":"sample_inputs","c":1,"avg":0,"max":0,"ovr":0,"jit":0,"per":10}],)"
              R"("loop":{"min":80,"avg":950,"max":4200,"cpu":23},)"
              R"("mem":{"free":31840,"min":28012,"blk":20480,"stack":1460},)"
              R"("net":{"rtt":0,"clat":12,"q":0,"rc":1,"rssi":-61},)"
              R"("health":{"up":3600,"reset":"power_on","wdn":0,"asr":0}}})",
              out, n);

    st.rssi = 0;  // not on Wi-Fi: left out
    TEST_ASSERT_TRUE(iot::encodeStats(kHeader, s, st, 1U << 3, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"stats","ts":1731052800,"seq":7,"b":{)"
              R"("net":{"rtt":0,"clat":12,"q":0,"rc":1}}})",
              out, n);

    st.mem.stack = 0;  // not measured (ESP8266): left out
    TEST_ASSERT_TRUE(iot::encodeStats(kHeader, s, st, 1U << 2, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"stats","ts":1731052800,"seq":7,"b":{)"
              R"("mem":{"free":31840,"min":28012,"blk":20480}}})",
              out, n);
    TEST_ASSERT_TRUE(iot::encodeStats(kHeader, s, st, 0, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"stats","ts":1731052800,"seq":7,"b":{}})", out, n);
    TEST_ASSERT_TRUE(iot::encodeStats(kHeader, s, st, 0x1F, out, 64, n) == Result::NoSpace);
}

void testEncodeEvent() {
    char out[256];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeEvent(kHeader, iot::InputEvent{13, 1, iot::EventKind::Change}, out, sizeof out, n) ==
                     Result::Ok);
    TEST_ASSERT_EQUAL_STRING_LEN(
        R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"event","ts":1731052800,"seq":7,"b":{"p":13,"v":1,"k":"change"}})",
        out, n);
    TEST_ASSERT_TRUE(
        iot::encodeEvent(kHeader, iot::InputEvent{34, 2100, iot::EventKind::Threshold}, out, sizeof out, n) ==
        Result::Ok);
    TEST_ASSERT_EQUAL_STRING_LEN(
        R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"event","ts":1731052800,"seq":7,"b":{"p":34,"v":2100,"k":"threshold"}})",
        out, n);
    TEST_ASSERT_TRUE(iot::encodeEvent(kHeader, iot::InputEvent{13, 1, iot::EventKind::Change}, out, 40, n) ==
                     Result::NoSpace);
}

void testEncodeTelem() {
    char out[256];
    size_t n = 0;
    const iot::TelemReading r[] = {{34, 2048}, {35, 0}};
    TEST_ASSERT_TRUE(iot::encodeTelem(kHeader, r, 2, out, sizeof out, n) == Result::Ok);
    TEST_ASSERT_EQUAL_STRING_LEN(
        R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"telem","ts":1731052800,"seq":7,"b":{"r":[{"k":"adc.34","v":2048},{"k":"adc.35","v":0}]}})",
        out, n);
    TEST_ASSERT_TRUE(iot::encodeTelem(kHeader, r, 1, out, 60, n) == Result::NoSpace);
}

// {"j":72,"t":T,"r":["7FF0"]}: 39 bytes for a 13-digit t, 30 for a 4-digit one.
iot::I2cSample reading(int64_t t) {
    iot::I2cSample s{};
    s.j = 72;
    s.t = t;
    s.n = 2;
    s.ends = 0x2;
    s.data[0] = 0x7F;
    s.data[1] = 0xF0;
    return s;
}

void testEncodeI2c() {
    iot::I2cSample s[3] = {reading(1795430400000), {}, {}};
    s[0].n = 3;
    s[0].ends = 0x6;  // two read ops: 2 bytes, then 1
    s[0].data[2] = 0x12;
    s[1].j = 73;
    s[1].t = 1795430400500;
    s[1].e = iot::AckReason::Nack;
    s[2].j = 5;
    s[2].t = 1795430401000;  // a job with no read ops
    char out[512];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeI2c(kHeader, s, 3, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"i2c","ts":1731052800,"seq":7,"b":{"s":[)"
              R"({"j":72,"t":1795430400000,"r":["7FF0","12"]},{"j":73,"t":1795430400500,"e":"nack"},)"
              R"({"j":5,"t":1795430401000}]}})",
              out, n);
    TEST_ASSERT_EQUAL_size_t(strlen(R"({"j":72,"t":1795430400000,"r":["7FF0","12"]})"), iot::i2cSampleBytes(s[0]));
    TEST_ASSERT_EQUAL_size_t(strlen(R"({"j":73,"t":1795430400500,"e":"nack"})"), iot::i2cSampleBytes(s[1]));
    TEST_ASSERT_EQUAL_size_t(strlen(R"({"j":5,"t":1795430401000})"), iot::i2cSampleBytes(s[2]));
    TEST_ASSERT_EQUAL_size_t(39, iot::i2cSampleBytes(reading(1795430400000)));
    TEST_ASSERT_TRUE(iot::encodeI2c(kHeader, s, 3, out, 60, n) == Result::NoSpace);
}

struct Flushes {
    bool ok = true;  // what the flush returns: false keeps the samples
    std::vector<uint8_t> sizes;
    std::vector<int64_t> firstT;
};
bool record(void* ctx, const iot::I2cSample* s, uint8_t n) {
    Flushes& f = *static_cast<Flushes*>(ctx);
    f.sizes.push_back(n);
    f.firstT.push_back(s[0].t);
    return f.ok;
}

void testI2cBatch() {
    Flushes f;
    iot::I2cBatch b(4096);
    b.add(reading(1000), record, &f);
    b.flushIfOld(1999, record, &f);
    TEST_ASSERT_EQUAL_size_t(0, f.sizes.size());
    b.flushIfOld(2000, record, &f);  // the oldest is 1 s old
    TEST_ASSERT_EQUAL_size_t(1, f.sizes.size());
    TEST_ASSERT_EQUAL_UINT8(0, b.size());
    for (int64_t t = 0; t < 16; ++t) b.add(reading(3000 + t), record, &f);
    TEST_ASSERT_EQUAL_size_t(2, f.sizes.size());  // sent at the 16th
    TEST_ASSERT_EQUAL_UINT8(16, f.sizes[1]);
    TEST_ASSERT_EQUAL_UINT8(0, b.size());

    // 30-byte samples: a body of 3 is 8 + 90 + 2 = 100 bytes, which with the 128 overhead fits 228 exactly.
    iot::I2cBatch small(228);
    for (int64_t t = 1000; t < 1004; ++t) small.add(reading(t), record, &f);
    TEST_ASSERT_EQUAL_size_t(3, f.sizes.size());  // the 4th would not fit: the first 3 went before it
    TEST_ASSERT_EQUAL_UINT8(3, f.sizes[2]);
    TEST_ASSERT_EQUAL_UINT8(1, small.size());

    f.ok = false;  // the link refuses: the samples stay, and the oldest goes when the buffer is full
    iot::I2cBatch keep(4096);
    for (int64_t t = 0; t < 17; ++t) keep.add(reading(t), record, &f);
    TEST_ASSERT_EQUAL_UINT8(16, keep.size());
    f.ok = true;
    keep.flushIfOld(5000, record, &f);
    TEST_ASSERT_EQUAL_UINT8(0, keep.size());
    TEST_ASSERT_EQUAL_UINT8(16, f.sizes.back());
    TEST_ASSERT_TRUE(f.firstT.back() == 1);  // sample 0 was dropped
    keep.add(reading(1), record, &f);
    keep.clear();
    TEST_ASSERT_EQUAL_UINT8(0, keep.size());
}

}  // namespace

void testEncodeLoopMessages() {
    char out[256];
    size_t n = 0;
    TEST_ASSERT_TRUE(iot::encodeLoopEvent(kHeader, iot::LoopEvent{iot::LoopEventKind::Emit, 3, -7, nullptr, nullptr}, out,
                                          sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"event","ts":1731052800,"seq":7,)"
              R"("b":{"k":"loop","n":3,"v":-7}})", out, n);
    TEST_ASSERT_TRUE(iot::encodeLoopEvent(kHeader, iot::LoopEvent{iot::LoopEventKind::Emit, 3, 1, nullptr, "door_open"},
                                          out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"event","ts":1731052800,"seq":7,)"
              R"("b":{"k":"loop","n":3,"name":"door_open","v":1}})", out, n);
    TEST_ASSERT_TRUE(iot::encodeLoopEvent(kHeader, iot::LoopEvent{iot::LoopEventKind::Fault, 0, 0, "budget", nullptr}, out,
                                          sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"event","ts":1731052800,"seq":7,)"
              R"("b":{"k":"loop_fault","r":"budget"}})", out, n);
    const iot::LoopReading r[] = {{2, 40, nullptr}, {11, -1, "tank_level"}};
    TEST_ASSERT_TRUE(iot::encodeTelem(kHeader, r, 2, out, sizeof out, n) == Result::Ok);
    checkText(R"({"v":1,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D","t":"telem","ts":1731052800,"seq":7,)"
              R"("b":{"r":[{"k":"loop.2","v":40},{"k":"tank_level","v":-1}]}})", out, n);
    TEST_ASSERT_TRUE(iot::encodeTelem(kHeader, r, 2, out, 40, n) == Result::NoSpace);
}

void testEncodeHelloLoop() {
    char out[512];
    size_t n = 0;
    const iot::HelloInfo info{"1.0.0", iot::ResetReason::PowerOn};
    const iot::LoopHello running{"5c32407c", "run", nullptr};
    TEST_ASSERT_TRUE(iot::encodeHello(kHeader, esp32(), info, 42U, out, sizeof out, n, &running) == Result::Ok);
    TEST_ASSERT_NOT_NULL(strstr(out, R"("loop":{"id":"5c32407c","state":"run"})"));
    const iot::LoopHello faulted{"5c32407c", "fault", "budget"};
    TEST_ASSERT_TRUE(iot::encodeHello(kHeader, esp32(), info, 42U, out, sizeof out, n, &faulted) == Result::Ok);
    TEST_ASSERT_NOT_NULL(strstr(out, R"("loop":{"id":"5c32407c","state":"fault","r":"budget"})"));
}

void runMessageTests() {
    RUN_TEST(testEncodeHello);
    RUN_TEST(testEncodeState);
    RUN_TEST(testEncodeStateI2c);
    RUN_TEST(testEncodeStateJobsErr);
    RUN_TEST(testEncodeStats);
    RUN_TEST(testEncodeEvent);
    RUN_TEST(testEncodeTelem);
    RUN_TEST(testEncodeLoopMessages);
    RUN_TEST(testEncodeHelloLoop);
    RUN_TEST(testEncodeI2c);
    RUN_TEST(testI2cBatch);
}
