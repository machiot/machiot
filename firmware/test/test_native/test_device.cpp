#include <unity.h>

#include <ArduinoJson.h>
#include <iot_device.h>
#include <iot_scheduler.h>

#include "fake_hal.h"

namespace {

using iot::Ack;
using iot::AckReason;

JsonDocument args(const char* json) {
    JsonDocument doc;
    TEST_ASSERT_TRUE(deserializeJson(doc, json) == DeserializationError::Ok);
    return doc;
}
#define A(json) args(json).as<JsonObjectConst>()  // test code only

struct Fixture {
    testsupport::FakePins hw;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
};

void testPinModeRules() {
    Fixture f;
    const char* const invalid[] = {R"({})", R"({"p":20,"m":"input"})", R"({"p":"2","m":"input"})",
                                   R"({"p":2,"m":"x"})", R"({"p":2})", R"({"p":4,"m":"input","fs":0})",
                                   R"({"p":2,"m":"output","fs":2})", R"({"p":2,"m":"output","fs":"1"})"};
    for (const char* json : invalid) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.pinMode(A(json)) == Ack::rejected(AckReason::Invalid), json);
    }
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":6,"m":"input"})")) == Ack::rejected(AckReason::ReservedPin));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"output"})")) == Ack::rejected(AckReason::InputOnly));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"pwm"})")) == Ack::rejected(AckReason::InputOnly));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"input_pullup"})")) == Ack::rejected(AckReason::Unsupported));
    TEST_ASSERT_EQUAL_UINT32(0, f.hw.calls);  // rejections touch nothing
    iot::PinState s{};
    TEST_ASSERT_FALSE(f.dev.pin(2, s));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"output","fs":1})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pin(2, s));
    TEST_ASSERT_TRUE(s.mode == iot::PinMode::Output && s.value == 1 && s.hasFs && s.fs == 1);
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[2]);
    f.hw.level[2] = 0;  // the pin is low once it is an input
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"input"})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pin(2, s) && !s.hasFs && s.value == 0);
}

void testPinWrite() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":2,"v":1})")) == Ack::rejected(AckReason::Invalid));  // not configured
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":34,"v":1})")) == Ack::rejected(AckReason::InputOnly));
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":1,"v":1})")) == Ack::rejected(AckReason::ReservedPin));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":4,"m":"input"})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":4,"v":1})")) == Ack::rejected(AckReason::Invalid));  // not output
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"output"})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":2,"v":2})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":2,"v":true})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":2,"v":1})")) == Ack::okValue(1));
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[2]);
}

void testOutputLevelSetBeforeMode() {
    // The esp32 HAL drives a new output to its last written level, so the wanted level must be
    // written first or a stale level glitches an active-low relay.
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"output","fs":1})")) == Ack::ok());
    TEST_ASSERT_EQUAL_INT32(1, f.hw.levelAtMode[2]);
}

void testPinRead() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.pinRead(A(R"({"p":34})")) == Ack::rejected(AckReason::Invalid));  // not configured
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"adc"})")) == Ack::ok());
    f.hw.level[34] = 2048;
    TEST_ASSERT_TRUE(f.dev.pinRead(A(R"({"p":34})")) == Ack::okValue(2048));
}

void testPwmSet() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":500})")) == Ack::rejected(AckReason::Invalid));  // not pwm
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"pwm"})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":1001})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":-1})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":5,"freq":0})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":5,"freq":40001})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":2,"duty":500,"freq":1000})")) == Ack::okValue(500));
    TEST_ASSERT_EQUAL_INT32(500, f.hw.level[2]);
    TEST_ASSERT_EQUAL_UINT32(1000, f.hw.freq[2]);
}

// esp32-devkit with only the gpio capability: no taskman, no ota.
iot::BoardProfile gpioOnly() {
    iot::BoardProfile p = *iot::findProfile("esp32-devkit");
    p.caps = iot::kCapGpio;
    return p;
}

void noopTask(void*, uint32_t) {}

void testConfigSetIntKeys() {
    Fixture f;
    const char* const invalid[] = {R"({})",
                                   R"({"k":"inputs.debounce"})",
                                   R"({"k":"inputs.debounce","v":null})",
                                   R"({"k":5,"v":1})",
                                   R"({"k":"inputs.debounce","v":"20"})",
                                   R"({"k":"inputs.debounce","v":2.5})",
                                   R"({"k":"inputs.debounce","v":true})"};
    for (const char* json : invalid) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.configSet(A(json)) == Ack::rejected(AckReason::Invalid), json);
    }
    const char* const outOfRange[] = {R"({"k":"inputs.debounce","v":501})", R"({"k":"inputs.debounce","v":-1})",
                                      R"({"k":"events.max_rate","v":0})", R"({"k":"taskman.overrun_alert","v":1001})"};
    for (const char* json : outOfRange) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.configSet(A(json)) == Ack::rejected(AckReason::OutOfRange), json);
    }
    TEST_ASSERT_EQUAL_INT32(20, f.dev.config().debounceMs);  // rejections change nothing
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"inputs.debounce","v":0})")) == Ack::okValue(0));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"events.max_rate","v":50})")) == Ack::okValue(50));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"taskman.overrun_alert","v":1})")) == Ack::okValue(1));
    TEST_ASSERT_EQUAL_INT32(0, f.dev.config().debounceMs);
    TEST_ASSERT_EQUAL_INT32(50, f.dev.config().maxRate);
    TEST_ASSERT_EQUAL_INT32(1, f.dev.config().overrunAlert);
    const char* const unsupported[] = {R"({"k":"debounce","v":20})", R"({"k":"","v":20})",
                                       R"({"k":"Inputs.debounce","v":20})", R"({"k":"inputs.debounce\u0000x","v":20})"};
    for (const char* json : unsupported) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.configSet(A(json)) == Ack::rejected(AckReason::Unsupported), json);
    }
}

void testConfigSetTaskmanKeys() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"taskman.enabled","v":1})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"taskman.enabled","v":false})")) == Ack::okBool(false));
    TEST_ASSERT_FALSE(f.dev.config().taskmanEnabled);
    const char* const invalid[] = {
        R"({"k":"taskman.groups","v":"task"})",
        R"({"k":"taskman.groups","v":["task","disk"]})",
        R"({"k":"taskman.groups","v":["task",1]})",
        R"({"k":"taskman.groups","v":[null]})",
        R"({"k":"taskman.groups","v":["task","mem","task"]})",
        R"({"k":"taskman.groups","v":["task","task","task","task","task","task","task","task","task","task","task"]})",
    };
    for (const char* json : invalid) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.configSet(A(json)) == Ack::rejected(AckReason::Invalid), json);
    }
    TEST_ASSERT_EQUAL_UINT8(0x1F, f.dev.config().groups);
    const int32_t memTask = iot::packGroup(iot::packGroup(0, 0, 2), 1, 0);
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"taskman.groups","v":["mem","task"]})")) == Ack::okGroups(memTask));
    TEST_ASSERT_EQUAL_UINT8(0x05, f.dev.config().groups);
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"taskman.groups","v":[]})")) == Ack::okGroups(0));
    TEST_ASSERT_EQUAL_UINT8(0, f.dev.config().groups);

    const iot::BoardProfile bare = gpioOnly();
    testsupport::FakePins pins;
    iot::Device plain(bare, pins.hal());
    TEST_ASSERT_TRUE(plain.configSet(A(R"({"k":"taskman.enabled","v":"x"})")) == Ack::rejected(AckReason::Unsupported));
    TEST_ASSERT_TRUE(plain.configSet(A(R"({"k":"taskman.nope","v":1})")) == Ack::rejected(AckReason::Unsupported));
    TEST_ASSERT_TRUE(plain.configSet(A(R"({"k":"inputs.debounce","v":5})")) == Ack::okValue(5));
}

void testConfigSetPinAndTaskKeys() {
    Fixture f;
    const iot::BoardProfile& prof = f.dev.profile();
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.34","v":4095})")) == Ack::okValue(4095));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.034","v":7})")) == Ack::okValue(7));  // like Atoi
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.+34","v":8})")) == Ack::okValue(8));
    TEST_ASSERT_EQUAL_INT32(8, f.dev.config().adcThreshold[prof.pinIndex(34)]);
    TEST_ASSERT_EQUAL_INT32(-1, f.dev.config().adcThreshold[prof.pinIndex(32)]);  // unset
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.34","v":4096})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.34","v":-1})")) == Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"adc.threshold.34","v":"7"})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"task.sample_inputs.period","v":4})")) ==
                     Ack::rejected(AckReason::OutOfRange));
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"task.sample_inputs.period","v":"50"})")) ==
                     Ack::rejected(AckReason::Invalid));
    const char* const unsupported[] = {
        R"({"k":"adc.threshold.26","v":1})",  // no adc mode
        R"({"k":"adc.threshold.6","v":1})",   // reserved
        R"({"k":"adc.threshold.x","v":1})",
        R"({"k":"adc.threshold.","v":1})",
        R"({"k":"adc.threshold.-34","v":1})",
        R"({"k":"adc.threshold.99999999999999999999","v":1})",
        R"({"k":"task.nope.period","v":50})",
        R"({"k":"task.period","v":50})",
        R"({"k":"task..period","v":50})",
        R"({"k":"task.sample_inputs","v":50})",
    };
    for (const char* json : unsupported) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.configSet(A(json)) == Ack::rejected(AckReason::Unsupported), json);
    }
    TEST_ASSERT_TRUE(f.dev.scheduler().addTask("sample_inputs", 10, 500, noopTask, nullptr) == iot::Result::Ok);
    f.dev.scheduler().freeze();
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"task.sample_inputs.period","v":50})")) == Ack::okValue(50));
    uint32_t per = 0;
    TEST_ASSERT_TRUE(f.dev.scheduler().period("sample_inputs", per));
    TEST_ASSERT_EQUAL_UINT32(50, per);
    // A profile task that was never registered: acked like commands.go, nothing to keep.
    TEST_ASSERT_TRUE(f.dev.configSet(A(R"({"k":"task.telemetry.period","v":60000})")) == Ack::okValue(60000));
}

const char* const kOta = R"({"url":"https://example.com/fw.bin","ver":"1.1.0","size":123456,)"
                         R"("sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","sig":"MEUCIQ"})";

// kOta with one field set to a raw JSON value, or removed when raw is null.
JsonDocument otaWith(const char* field, const char* raw) {
    JsonDocument doc = args(kOta);
    doc.remove(field);
    if (raw != nullptr) {
        JsonDocument v;
        TEST_ASSERT_TRUE(deserializeJson(v, raw) == DeserializationError::Ok);
        doc[field].set(v.as<JsonVariantConst>());
    }
    return doc;
}

void testOtaStart() {
    Fixture f;
    struct Case {
        const char* field;
        const char* raw;
    };
    const Case invalid[] = {
        {"url", R"("")"},
        {"url", "5"},
        {"ver", nullptr},
        {"size", "0"},
        {"size", "-1"},
        {"size", R"("1")"},
        {"size", "1.5"},
        {"sha256", R"("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde")"},   // 63
        {"sha256", R"("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdeg")"},  // not hex
        {"sig", "null"},
    };
    for (const Case& c : invalid) {
        TEST_ASSERT_TRUE_MESSAGE(f.dev.otaStart(otaWith(c.field, c.raw).as<JsonObjectConst>()) ==
                                     Ack::rejected(AckReason::Invalid),
                                 c.field);
    }
    TEST_ASSERT_TRUE(f.dev.otaStart(A(R"({})")) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_FALSE(f.dev.otaActive());
    TEST_ASSERT_TRUE(f.dev.otaStart(A(kOta)) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.otaActive());
    TEST_ASSERT_TRUE(f.dev.otaStart(A(kOta)) == Ack::rejected(AckReason::Busy));
    TEST_ASSERT_TRUE(f.dev.otaStart(A(R"({})")) == Ack::rejected(AckReason::Invalid));  // invalid before busy
    f.dev.setOtaActive(false);
    const char* upper = R"("0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF")";
    TEST_ASSERT_TRUE(f.dev.otaStart(otaWith("sha256", upper).as<JsonObjectConst>()) == Ack::ok());
    f.dev.setOtaActive(false);
    TEST_ASSERT_TRUE(f.dev.otaStart(otaWith("extra", "1").as<JsonObjectConst>()) == Ack::ok());  // ignored

    const iot::BoardProfile bare = gpioOnly();
    testsupport::FakePins pins;
    iot::Device plain(bare, pins.hal());
    TEST_ASSERT_TRUE(plain.otaStart(A(R"({})")) == Ack::rejected(AckReason::Unsupported));  // before the arguments
}

void testRebootRequest() {
    Fixture f;
    TEST_ASSERT_FALSE(f.dev.rebootRequested());
    TEST_ASSERT_TRUE(f.dev.reboot(A(R"({"delay":5})")) == Ack::ok());  // arguments are ignored
    TEST_ASSERT_TRUE(f.dev.rebootRequested());
}

void testFailSafe() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":2,"m":"output","fs":1})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pinWrite(A(R"({"p":2,"v":0})")) == Ack::okValue(0));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":4,"m":"pwm"})")) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.pwmSet(A(R"({"p":4,"duty":700})")) == Ack::okValue(700));
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":5,"m":"input"})")) == Ack::ok());
    f.hw.level[5] = 1;
    f.dev.failSafe();
    iot::PinState s{};
    TEST_ASSERT_TRUE(f.dev.pin(2, s) && s.value == 1);
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[2]);
    TEST_ASSERT_TRUE(f.dev.pin(4, s) && s.value == 0);
    TEST_ASSERT_EQUAL_INT32(0, f.hw.level[4]);
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[5]);  // inputs untouched
    TEST_ASSERT_TRUE(f.dev.setPin(99, s) == iot::Result::Invalid);

    // setPin rejections: unknown pin, reserved pin, unused state, mode the pin lacks.
    // None may call the HAL.
    const uint32_t before = f.hw.calls;
    const iot::PinState out{true, iot::PinMode::Output, 0, false, 0};
    iot::PinState unused = out;
    unused.used = false;
    TEST_ASSERT_TRUE(f.dev.setPin(1, out) == iot::Result::Invalid);      // reserved
    TEST_ASSERT_TRUE(f.dev.setPin(2, unused) == iot::Result::Invalid);  // !used
    TEST_ASSERT_TRUE(f.dev.setPin(34, out) == iot::Result::Invalid);    // input-only pin lacks output
    TEST_ASSERT_EQUAL_UINT32(before, f.hw.calls);
    TEST_ASSERT_TRUE(f.dev.setPin(2, out) == iot::Result::Ok);
}

void testDesiredEntryPoints() {
    Fixture f;
    JsonDocument d;
    TEST_ASSERT_TRUE(deserializeJson(d, R"([{"p":4,"m":"output","v":1,"fs":0},{"p":2,"m":"pwm","v":250},
        {"p":34,"m":"adc","v":7},{"p":6,"m":"output","v":1},{"p":5,"m":"output","v":2}])") == DeserializationError::Ok);
    const JsonArrayConst list = d.as<JsonArrayConst>();
    auto e = [&](size_t i) { return list[i].as<JsonObjectConst>(); };
    TEST_ASSERT_TRUE(f.dev.applyDesiredPin(e(0)) == Ack::okValue(1));
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[4]);
    TEST_ASSERT_TRUE(f.dev.applyDesiredPin(e(1)) == Ack::okValue(250));
    TEST_ASSERT_EQUAL_INT32(250, f.hw.level[2]);
    TEST_ASSERT_TRUE(f.dev.applyDesiredPin(e(2)) == Ack::ok());
    TEST_ASSERT_TRUE(f.dev.applyDesiredPin(e(3)) == Ack::rejected(AckReason::ReservedPin));
    TEST_ASSERT_TRUE(f.dev.applyDesiredPin(e(4)) == Ack::rejected(AckReason::Invalid));  // v must be 0 or 1
    iot::PinState s{};
    TEST_ASSERT_TRUE(f.dev.pin(5, s));  // the mode step stands, at its fail-safe level
    TEST_ASSERT_TRUE(s.mode == iot::PinMode::Output);
    TEST_ASSERT_EQUAL_INT32(0, s.value);
    TEST_ASSERT_FALSE(f.dev.pin(6, s));

    JsonDocument v;
    TEST_ASSERT_TRUE(deserializeJson(v, R"({"n":30,"z":null})") == DeserializationError::Ok);
    TEST_ASSERT_TRUE(f.dev.setConfig(JsonString("inputs.debounce"), v["n"]) == Ack::okValue(30));
    TEST_ASSERT_EQUAL_INT32(30, f.dev.config().debounceMs);
    TEST_ASSERT_TRUE(f.dev.setConfig(JsonString("inputs.debounce"), v["z"]) == Ack::rejected(AckReason::Invalid));
    TEST_ASSERT_TRUE(f.dev.setConfig(JsonString("nope"), v["n"]) == Ack::rejected(AckReason::Unsupported));
}

}  // namespace

void testSamplerEntryPoints() {
    Fixture f;
    const iot::BoardProfile& p = f.dev.profile();
    const int16_t in = p.pinIndex(4);
    const int16_t adc = p.pinIndex(34);
    const int16_t out = p.pinIndex(5);
    TEST_ASSERT_TRUE(f.dev.setPin(4, iot::PinState{true, iot::PinMode::InputPullup, 0, false, 0}) == iot::Result::Ok);
    TEST_ASSERT_TRUE(f.dev.setPin(34, iot::PinState{true, iot::PinMode::Adc, 0, false, 0}) == iot::Result::Ok);
    TEST_ASSERT_TRUE(f.dev.setPin(5, iot::PinState{true, iot::PinMode::Output, 0, true, 0}) == iot::Result::Ok);
    f.hw.level[4] = 1;
    f.hw.level[34] = 2100;
    int32_t raw = 0;
    iot::PinMode m = iot::PinMode::Input;
    TEST_ASSERT_TRUE(f.dev.sampleInput(static_cast<uint8_t>(in), raw, m));
    TEST_ASSERT_EQUAL_INT32(1, raw);
    TEST_ASSERT_TRUE(m == iot::PinMode::InputPullup);
    TEST_ASSERT_TRUE(f.dev.sampleInput(static_cast<uint8_t>(adc), raw, m));
    TEST_ASSERT_EQUAL_INT32(2100, raw);
    TEST_ASSERT_TRUE(m == iot::PinMode::Adc);
    TEST_ASSERT_FALSE(f.dev.sampleInput(static_cast<uint8_t>(out), raw, m));            // outputs are not sampled
    TEST_ASSERT_FALSE(f.dev.sampleInput(static_cast<uint8_t>(p.pinIndex(2)), raw, m));  // unused
    TEST_ASSERT_FALSE(f.dev.sampleInput(p.pinCount, raw, m));
    f.dev.storeInput(static_cast<uint8_t>(in), 1);
    f.dev.storeInput(static_cast<uint8_t>(out), 1);  // ignored
    iot::PinState s{};
    TEST_ASSERT_TRUE(f.dev.pin(4, s));
    TEST_ASSERT_EQUAL_INT32(1, s.value);
    TEST_ASSERT_TRUE(f.dev.pin(5, s));
    TEST_ASSERT_EQUAL_INT32(0, s.value);
}

void testReapplyKeepsInputLevel() {
    Fixture f;
    f.hw.level[4] = 1;
    f.hw.level[34] = 2100;
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":4,"m":"input_pullup"})")).status == iot::AckStatus::Ok);
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"adc"})")).status == iot::AckStatus::Ok);
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":4,"m":"input_pullup"})")).status == iot::AckStatus::Ok);  // same mode again
    TEST_ASSERT_TRUE(f.dev.pinMode(A(R"({"p":34,"m":"adc"})")).status == iot::AckStatus::Ok);
    iot::PinState s{};
    TEST_ASSERT_TRUE(f.dev.pin(4, s));
    TEST_ASSERT_EQUAL_INT32(1, s.value);  // the level read, not 0
    TEST_ASSERT_TRUE(f.dev.pin(34, s));
    TEST_ASSERT_EQUAL_INT32(2100, s.value);
}

void testLoopOut() {
    Fixture f;
    TEST_ASSERT_TRUE(f.dev.setPin(2, iot::PinState{true, iot::PinMode::Output, 0, true, 0}) == iot::Result::Ok);
    TEST_ASSERT_TRUE(f.dev.setPin(5, iot::PinState{true, iot::PinMode::Pwm, 0, false, 0}) == iot::Result::Ok);
    f.dev.loopOut(2, 7, 0);  // any non-zero level is 1
    TEST_ASSERT_EQUAL_INT32(1, f.hw.level[2]);
    iot::PinState s{};
    TEST_ASSERT_TRUE(f.dev.pin(2, s) && s.value == 1);
    f.dev.loopOut(5, 250, 2000);
    TEST_ASSERT_EQUAL_INT32(250, f.hw.level[5]);
    TEST_ASSERT_EQUAL_UINT32(2000, f.hw.freq[5]);
    TEST_ASSERT_TRUE(f.dev.pin(5, s) && s.value == 250);
    f.dev.loopOut(4, 1, 0);  // not configured: ignored
    TEST_ASSERT_EQUAL_INT32(0, f.hw.level[4]);
}

void runDeviceTests() {
    RUN_TEST(testReapplyKeepsInputLevel);
    RUN_TEST(testPinModeRules);
    RUN_TEST(testPinWrite);
    RUN_TEST(testOutputLevelSetBeforeMode);
    RUN_TEST(testPinRead);
    RUN_TEST(testPwmSet);
    RUN_TEST(testFailSafe);
    RUN_TEST(testConfigSetIntKeys);
    RUN_TEST(testConfigSetTaskmanKeys);
    RUN_TEST(testConfigSetPinAndTaskKeys);
    RUN_TEST(testOtaStart);
    RUN_TEST(testRebootRequest);
    RUN_TEST(testDesiredEntryPoints);
    RUN_TEST(testSamplerEntryPoints);
    RUN_TEST(testLoopOut);
}
