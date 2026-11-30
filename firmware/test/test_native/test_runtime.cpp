#include <unity.h>

#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

#include <ArduinoJson.h>
#include <iot_device.h>
#include <iot_loop_lib.h>
#include <iot_profile.h>
#include <iot_runtime.h>

#include "fake_hal.h"
#include "support.h"

namespace {

using iot::LinkState;
using iot::Result;

constexpr int64_t kTime = 1731052800;
const iot::HelloInfo kInfo{"1.0.0", iot::ResetReason::PowerOn};

struct Rig {
    testsupport::FakePins hw;
    testsupport::FakeI2c i2c;
    testsupport::FakeSys sys;
    testsupport::FakeLink link;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal(), i2c.hal()};
    iot::Runtime rt{dev, sys.hal(), link.hal(), kInfo};
};

struct LoopRig {
    testsupport::FakePins hw;
    testsupport::FakeSys sys;
    testsupport::FakeLink link;
    testsupport::FakeLoopStore store;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
    iot::Runtime rt{dev, sys.hal(), link.hal(), kInfo, store.hal()};
};

// The ESP32 layout: sample_inputs and loop on a second scheduler, run by rtTick().
struct RtRig {
    testsupport::FakePins hw;
    testsupport::FakeSys sys;
    testsupport::FakeLink link;
    testsupport::FakeLoopStore store;
    iot::Scheduler rts{*iot::findProfile("esp32-devkit")};
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal(), iot::kNoI2c, &rts};
    iot::Runtime rt{dev, sys.hal(), link.hal(), kInfo, store.hal()};
};

template <typename R>
void startRig(R& r) {
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Ok);
    r.link.up = true;
    r.rt.loop();
}
template <typename R>
void feedRig(R& r, const std::string& s) { r.rt.receive(s.data(), s.size()); }
template <typename R>
void step(R& r, uint32_t ms) {
    for (uint32_t end = r.sys.ms + ms; r.sys.ms < end;) {
        r.sys.ms += 10U;
        r.rt.loop();
    }
}
void rtStep(RtRig& r, uint32_t ms) {
    for (uint32_t end = r.sys.ms + ms; r.sys.ms < end;) {
        r.sys.ms += 10U;
        r.rt.rtTick();
        r.rt.loop();
    }
}
// The last sent envelope of type t, or an empty document.
template <typename R>
JsonDocument lastOf(const R& r, const char* t) {
    JsonDocument d;
    for (size_t i = r.link.sent.size(); i > 0U; --i) {
        d.clear();
        TEST_ASSERT_TRUE(deserializeJson(d, r.link.sent[i - 1U]) == DeserializationError::Ok);
        if (strcmp(d["t"] | "", t) == 0) {
            return d;
        }
    }
    d.clear();
    return d;
}



std::string env(const char* t, const char* id, const std::string& body, const char* extra = "") {
    return std::string(R"({"v":1,"id":")") + id + R"(","t":")" + t + R"(","ts":1731052800,"seq":1)" + extra +
           R"(,"b":)" + body + "}";
}
std::string cmd(const char* id, const char* body, const char* exp = R"(,"exp":1731052830)") {
    return env("cmd", id, body, exp);
}
std::string serverHello(const std::string& desired, int proto = 1) {
    std::string b = std::string(R"({"time":)") + std::to_string(kTime) + R"(,"proto":)" + std::to_string(proto);
    if (!desired.empty()) {
        b += R"(,"desired":)" + desired;
    }
    return env("hello", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9F", b + "}");
}
void feed(Rig& r, const std::string& s) { r.rt.receive(s.data(), s.size()); }

JsonDocument sentAt(const Rig& r, size_t i) {
    JsonDocument d;
    TEST_ASSERT_TRUE(i < r.link.sent.size());
    TEST_ASSERT_TRUE(deserializeJson(d, r.link.sent[i]) == DeserializationError::Ok);
    return d;
}
const char* text(JsonVariantConst v) { return v.as<const char*>(); }

void start(Rig& r) {
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Ok);
    r.link.up = true;
    r.rt.loop();
}

void testHelloOnConnect() {
    Rig r;
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Ok);
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Frozen);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Down);
    TEST_ASSERT_EQUAL_size_t(0, r.link.sent.size());
    r.link.up = true;
    r.rt.loop();
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::AwaitHello);
    TEST_ASSERT_EQUAL_size_t(1, r.link.sent.size());  // one hello per connection
    JsonDocument h = sentAt(r, 0);
    TEST_ASSERT_EQUAL_STRING("hello", text(h["t"]));
    TEST_ASSERT_EQUAL_INT(1, h["seq"].as<int>());
    TEST_ASSERT_EQUAL_STRING("esp32-devkit", text(h["b"]["board"]));
    TEST_ASSERT_EQUAL_STRING("power_on", text(h["b"]["reset"]));
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9A", R"({"n":"ping"})"));  // before the server hello: no ack
    TEST_ASSERT_EQUAL_size_t(1, r.link.sent.size());
    TEST_ASSERT_EQUAL_UINT32(3, r.sys.feeds);
}

void testServerHelloAppliesI2c() {
    Rig r;
    start(r);
    feed(r, serverHello(R"({"i2c":{"sda":21,"scl":22,"hz":400000},)"
                        R"("pins":[{"p":21,"m":"output","v":1},{"p":4,"m":"output","v":1}]})"));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Ready);
    TEST_ASSERT_TRUE(r.dev.i2cBus().running());
    TEST_ASSERT_EQUAL_INT(1, static_cast<int>(r.i2c.begins));
    TEST_ASSERT_EQUAL_INT(21, static_cast<int>(r.i2c.lastSda));
    TEST_ASSERT_EQUAL_INT(22, static_cast<int>(r.i2c.lastScl));
    TEST_ASSERT_TRUE(static_cast<int64_t>(r.i2c.lastHz) == 400000);
    TEST_ASSERT_EQUAL_UINT32(1, r.rt.stats().desiredRejected);  // pin 21 is a bus pin: reserved_pin
    TEST_ASSERT_EQUAL_size_t(3, r.link.sent.size());
    TEST_ASSERT_TRUE(sentAt(r, 1)["b"]["i2c"].isNull());  // the state before desired: bus off
    JsonDocument after = sentAt(r, 2);
    std::string bus;
    std::string pins;
    serializeJson(after["b"]["i2c"], bus);
    serializeJson(after["b"]["pins"], pins);
    TEST_ASSERT_EQUAL_STRING(R"({"sda":21,"scl":22,"hz":400000})", bus.c_str());
    TEST_ASSERT_EQUAL_STRING(R"([{"p":4,"m":"output","v":1,"fs":0}])", pins.c_str());

    Rig bad;  // a speed the profile does not allow: refused, reported with err
    start(bad);
    feed(bad, serverHello(R"({"i2c":{"sda":21,"scl":22,"hz":1000000}})"));
    TEST_ASSERT_FALSE(bad.dev.i2cBus().running());
    TEST_ASSERT_EQUAL_INT(0, static_cast<int>(bad.i2c.begins));
    TEST_ASSERT_EQUAL_UINT32(1, bad.rt.stats().desiredRejected);
    std::string refused;
    serializeJson(sentAt(bad, 2)["b"]["i2c"], refused);
    TEST_ASSERT_EQUAL_STRING(R"({"sda":21,"scl":22,"hz":1000000,"err":"invalid"})", refused.c_str());
}

void testServerHelloAppliesDesired() {
    Rig r;
    r.sys.ms = 0xFFFFFC18U;  // 1000 ms before millis() wraps
    start(r);
    feed(r, serverHello(R"({"pins":[{"p":4,"m":"output","v":1,"fs":0},{"p":6,"m":"output","v":1},7],)"
                        R"("config":{"inputs.debounce":50,"no.such.key":1}})"));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Ready);
    TEST_ASSERT_EQUAL_size_t(3, r.link.sent.size());  // hello, state before desired, state after
    JsonDocument before = sentAt(r, 1);
    TEST_ASSERT_EQUAL_STRING("state", text(before["t"]));
    TEST_ASSERT_EQUAL_INT(2, before["seq"].as<int>());
    TEST_ASSERT_TRUE(before["ts"].as<int64_t>() == kTime);
    TEST_ASSERT_EQUAL_size_t(0, before["b"]["pins"].size());
    TEST_ASSERT_EQUAL_INT(20, before["b"]["config"]["inputs.debounce"].as<int>());
    JsonDocument after = sentAt(r, 2);
    std::string pins;
    serializeJson(after["b"]["pins"], pins);
    TEST_ASSERT_EQUAL_STRING(R"([{"p":4,"m":"output","v":1,"fs":0}])", pins.c_str());
    TEST_ASSERT_EQUAL_INT(50, after["b"]["config"]["inputs.debounce"].as<int>());
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[4]);
    TEST_ASSERT_EQUAL_UINT32(3, r.rt.stats().desiredRejected);  // reserved pin 6, the bare 7, the unknown key
    r.sys.ms += 1500U;                                          // wraps
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.nowSec() == kTime + 1);
    feed(r, serverHello(""));  // a second server hello on the same connection changes nothing
    TEST_ASSERT_EQUAL_size_t(3, r.link.sent.size());
}

void testCommandsAndReboot() {
    Rig r;
    start(r);
    feed(r, serverHello(""));
    TEST_ASSERT_EQUAL_size_t(2, r.link.sent.size());  // no desired: one state
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9A", R"({"n":"ping"})"));
    JsonDocument a = sentAt(r, 2);
    TEST_ASSERT_EQUAL_STRING("ack", text(a["t"]));
    TEST_ASSERT_EQUAL_INT(3, a["seq"].as<int>());
    TEST_ASSERT_EQUAL_STRING("01JC6Z7Q8M2W3X4Y5Z6A7B8C9A", text(a["b"]["ref"]));
    TEST_ASSERT_EQUAL_STRING("ok", text(a["b"]["s"]));
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9B", R"({"n":"ping"})", R"(,"exp":1731052799)"));  // before server time
    TEST_ASSERT_EQUAL_STRING("expired", text(sentAt(r, 3)["b"]["s"]));
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9C", R"({"n":"reboot"})"));
    TEST_ASSERT_EQUAL_STRING("ok", text(sentAt(r, 4)["b"]["s"]));
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.restarts);  // the ack goes out first
    r.rt.loop();
    TEST_ASSERT_EQUAL_UINT32(1, r.sys.restarts);
    r.link.fail = true;
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", R"({"n":"ping"})"));
    TEST_ASSERT_EQUAL_UINT32(1, r.rt.stats().sendFailures);
}

void testLinkLossFailSafe() {
    Rig r;
    TEST_ASSERT_TRUE(r.dev.setPin(4, iot::PinState{true, iot::PinMode::Output, 1, true, 0}) == Result::Ok);
    r.hw.level[4] = 1;
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Ok);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[4]);  // failSafe at boot
    r.link.up = true;
    r.rt.loop();
    feed(r, serverHello(R"({"pins":[{"p":4,"m":"output","v":1,"fs":0}]})"));
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[4]);
    const std::string firstId = text(sentAt(r, 0)["id"]);
    r.link.up = false;
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Down);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[4]);
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9A", R"({"n":"pin.write","a":{"p":4,"v":1}})"));  // ignored while down
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[4]);
    r.sys.ms = 5000U;  // 5 s after boot: the next hello reports up = 5
    r.link.up = true;
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(4, r.link.sent.size());
    JsonDocument h = sentAt(r, 3);
    TEST_ASSERT_EQUAL_STRING("hello", text(h["t"]));
    TEST_ASSERT_EQUAL_INT(1, h["seq"].as<int>());  // seq restarts on each connection
    TEST_ASSERT_EQUAL_INT(5, h["b"]["up"].as<int>());
    TEST_ASSERT_TRUE(firstId != text(h["id"]));
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[4]);  // not restored before the server hello
}

void testVersionRejected() {
    Rig r;
    start(r);
    const std::string helloId = text(sentAt(r, 0)["id"]);
    const std::string reject = R"(","s":"rejected","r":"unsupported_version"})";
    feed(r, env("ack", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", R"({"ref":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9A)" + reject));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::AwaitHello);  // not our hello
    r.rt.receive("{not json", 9);
    feed(r, R"({"v":2,"id":"01JC6Z7Q8M2W3X4Y5Z6A7B8C9A","t":"hello","ts":1,"seq":1,"b":{}})");
    feed(r, env("hello", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9B", R"({"time":"soon","proto":1})"));
    TEST_ASSERT_EQUAL_UINT32(3, r.rt.stats().badInput);
    feed(r, env("ack", "01JC6Z7Q8M2W3X4Y5Z6A7B8C9E", R"({"ref":")" + helloId + reject));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Rejected);
    feed(r, serverHello(""));  // ignored once rejected
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Rejected);
    TEST_ASSERT_EQUAL_size_t(1, r.link.sent.size());
    r.link.up = false;
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::AwaitHello);
    feed(r, serverHello("", 2));  // the server picked a version this firmware does not speak
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Rejected);
    TEST_ASSERT_EQUAL_size_t(2, r.link.sent.size());  // two hellos, no state
}

}  // namespace

constexpr char kLateExp[] = R"(,"exp":1731056400)";

// The last envelope sent, which must be a stats report.
JsonDocument lastStats(const Rig& r) {
    JsonDocument d = sentAt(r, r.link.sent.size() - 1);
    TEST_ASSERT_EQUAL_STRING("stats", text(d["t"]));
    return d;
}

void testStatsReport() {
    Rig r;
    start(r);  // the first tick runs taskman before the server hello: nothing sent
    feed(r, serverHello(""));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Ready);
    const size_t n = r.link.sent.size();
    r.sys.ms += 29999;
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(n, r.link.sent.size());
    r.sys.ms += 1;
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(n + 1, r.link.sent.size());
    JsonDocument st = lastStats(r);
    JsonVariantConst b = st["b"];
    TEST_ASSERT_EQUAL_size_t(5, b.size());
    TEST_ASSERT_EQUAL_STRING("sample_inputs", text(b["tasks"][0]["n"]));  // registered before taskman
    TEST_ASSERT_EQUAL_STRING("taskman", text(b["tasks"][1]["n"]));
    TEST_ASSERT_EQUAL_INT(1, b["tasks"][1]["c"].as<int>());  // the boot run; this run is still going
    TEST_ASSERT_EQUAL_INT(30000, b["tasks"][1]["per"].as<int>());
    TEST_ASSERT_EQUAL_INT(40000, b["mem"]["free"].as<int>());
    TEST_ASSERT_FALSE(b["mem"]["stack"].is<int>());
    TEST_ASSERT_EQUAL_INT(0, b["net"]["rc"].as<int>());
    TEST_ASSERT_EQUAL_INT(30, b["health"]["up"].as<int>());
    TEST_ASSERT_EQUAL_STRING("power_on", text(b["health"]["reset"]));
    TEST_ASSERT_EQUAL_INT(0, b["health"]["asr"].as<int>());

    r.link.up = false;
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();  // a second connection: hello again
    feed(r, serverHello(""));
    r.sys.ms += 30000;
    r.rt.loop();
    TEST_ASSERT_EQUAL_INT(1, lastStats(r)["b"]["net"]["rc"].as<int>());
}

void testStatsFollowsConfig() {
    Rig r;
    start(r);
    feed(r, serverHello(""));
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9A", R"({"n":"config.set","a":{"k":"taskman.groups","v":["mem"]}})",
                kLateExp));
    r.sys.ms += 30000;
    r.rt.loop();
    JsonDocument st = lastStats(r);
    TEST_ASSERT_EQUAL_size_t(1, st["b"].size());
    TEST_ASSERT_TRUE(st["b"]["mem"].is<JsonObjectConst>());
    feed(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C9B", R"({"n":"config.set","a":{"k":"taskman.enabled","v":false}})",
                kLateExp));
    const size_t n = r.link.sent.size();
    r.sys.ms += 30000;
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(n, r.link.sent.size());  // disabled: no report
}

size_t countType(const Rig& r, const char* t) {
    size_t n = 0;
    for (size_t i = 0; i < r.link.sent.size(); ++i) {
        n += std::string(text(sentAt(r, i)["t"])) == t ? 1U : 0U;
    }
    return n;
}

void testInputEventsWhenReady() {
    Rig r;
    TEST_ASSERT_TRUE(r.dev.setPin(4, iot::PinState{true, iot::PinMode::Input, 0, false, 0}) == iot::Result::Ok);
    start(r);  // arms pin 4 at level 0, sends hello
    r.hw.level[4] = 1;
    for (int k = 0; k < 5; ++k) {  // AwaitHello: the change is not sent
        r.sys.ms += 10;
        r.rt.loop();
    }
    TEST_ASSERT_EQUAL_size_t(0, countType(r, "event"));
    feed(r, serverHello(""));  // Ready; state reports level 1
    r.hw.level[4] = 0;
    for (int k = 0; k < 5; ++k) {
        r.sys.ms += 10;
        r.rt.loop();
    }
    TEST_ASSERT_EQUAL_size_t(1, countType(r, "event"));
    const JsonDocument d = sentAt(r, r.link.sent.size() - 1);
    TEST_ASSERT_EQUAL_STRING("event", text(d["t"]));
    TEST_ASSERT_EQUAL_INT(4, d["b"]["p"].as<int>());
    TEST_ASSERT_EQUAL_INT(0, d["b"]["v"].as<int>());
    TEST_ASSERT_EQUAL_STRING("change", text(d["b"]["k"]));
    uint32_t period = 0;
    TEST_ASSERT_TRUE(r.dev.scheduler().period("sample_inputs", period));
    TEST_ASSERT_EQUAL_UINT32(10, period);
}

const char* kJobs = R"({"i2c":{"sda":21,"scl":22,"hz":400000,"jobs":[{"j":1,"a":72,"every":500,"ops":[{"r":2}]}]}})";

void testI2cJobsSendBatches() {
    Rig r;
    r.i2c.chips[72] = {0x7F, 0xF0};
    start(r);
    feed(r, serverHello(kJobs));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Ready);
    for (uint32_t ms : {0U, 250U, 500U, 750U}) {  // samples at 0 and 500; the oldest is under 1 s old
        r.sys.ms = ms;
        r.rt.loop();
    }
    TEST_ASSERT_EQUAL_size_t(0, countType(r, "i2c"));
    const uint32_t failures = r.rt.stats().sendFailures;
    r.link.fail = true;
    r.sys.ms = 1000;  // a third sample, and the oldest is 1 s old: the send is refused, the samples stay
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(0, countType(r, "i2c"));
    TEST_ASSERT_EQUAL_UINT32(failures + 1U, r.rt.stats().sendFailures);
    r.link.fail = false;
    r.sys.ms = 1001;
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(1, countType(r, "i2c"));
    const JsonDocument d = sentAt(r, r.link.sent.size() - 1);
    TEST_ASSERT_EQUAL_STRING("i2c", text(d["t"]));
    JsonVariantConst s = d["b"]["s"];
    TEST_ASSERT_EQUAL_size_t(3, s.size());
    TEST_ASSERT_EQUAL_INT(1, s[0]["j"].as<int>());
    TEST_ASSERT_EQUAL_STRING("7FF0", text(s[0]["r"][0]));
    TEST_ASSERT_TRUE(s[1]["t"].as<int64_t>() - s[0]["t"].as<int64_t>() == 500);
    uint32_t per = 1;
    TEST_ASSERT_TRUE(r.dev.scheduler().period("i2c_jobs", per));
    TEST_ASSERT_EQUAL_UINT32(0, per);  // every loop; each job keeps its own every
}

void testI2cJobsOnePerTickDropWhileDown() {
    Rig r;
    r.i2c.chips[72] = {0x7F, 0xF0};
    r.sys.ms = 0xFFFFFC18U;  // 1 s before millis() wraps
    start(r);
    feed(r, serverHello(R"({"i2c":{"sda":21,"scl":22,"hz":400000,"jobs":[)"
                        R"({"j":1,"a":72,"every":1000,"ops":[{"r":1}]},{"j":2,"a":72,"every":1000,"ops":[{"r":2}]}]}})"));
    r.i2c.log.clear();
    r.rt.loop();
    TEST_ASSERT_EQUAL_STRING("r72:1 ", r.i2c.log.c_str());  // one job per loop: a long run cannot stack
    r.rt.loop();
    TEST_ASSERT_EQUAL_STRING("r72:1 r72:2 ", r.i2c.log.c_str());
    r.link.up = false;
    r.sys.ms += 1000U;  // across the wrap
    r.rt.loop();
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Down);
    TEST_ASSERT_EQUAL_STRING("r72:1 r72:2 r72:1 r72:2 ", r.i2c.log.c_str());  // the jobs keep running
    r.link.up = true;
    r.sys.ms += 2000U;  // AwaitHello: the samples taken while down are gone, new ones are not kept
    r.rt.loop();
    r.rt.loop();
    TEST_ASSERT_EQUAL_size_t(0, countType(r, "i2c"));
}

void testFailedSendKeepsEvent() {
    Rig r;
    TEST_ASSERT_TRUE(r.dev.setPin(4, iot::PinState{true, iot::PinMode::Input, 0, false, 0}) == iot::Result::Ok);
    start(r);
    feed(r, serverHello(""));  // Ready
    r.link.fail = true;
    r.hw.level[4] = 1;
    for (int k = 0; k < 5; ++k) {  // the change is detected and its send is refused
        r.sys.ms += 10;
        r.rt.loop();
    }
    TEST_ASSERT_EQUAL_size_t(0, countType(r, "event"));
    TEST_ASSERT_TRUE(r.rt.stats().sendFailures >= 1);
    r.link.fail = false;
    r.sys.ms += 10;
    r.rt.loop();  // the next pass sends the event that was kept
    TEST_ASSERT_EQUAL_size_t(1, countType(r, "event"));
    TEST_ASSERT_EQUAL_INT(1, sentAt(r, r.link.sent.size() - 1)["b"]["v"].as<int>());
}

void testTelemetrySendsAdcPins() {
    Rig r;
    start(r);  // the boot run of telemetry comes before the server hello: nothing sent
    feed(r, serverHello(""));
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Ready);
    TEST_ASSERT_TRUE(r.dev.setPin(34, iot::PinState{true, iot::PinMode::Adc, 0, false, 0}) == Result::Ok);
    TEST_ASSERT_TRUE(r.dev.setPin(4, iot::PinState{true, iot::PinMode::Input, 0, false, 0}) == Result::Ok);
    r.hw.level[34] = 2048;
    const size_t n = r.link.sent.size();
    r.sys.ms += 30000;
    r.rt.loop();
    size_t telems = 0;
    JsonDocument d;
    for (size_t i = n; i < r.link.sent.size(); ++i) {
        JsonDocument e = sentAt(r, i);
        if (strcmp(text(e["t"]), "telem") == 0) {
            d = e;
            ++telems;
        }
    }
    TEST_ASSERT_EQUAL_size_t(1, telems);
    JsonVariantConst rd = d["b"]["r"];
    TEST_ASSERT_EQUAL_size_t(1, rd.size());  // the digital input goes out as events, not telem
    TEST_ASSERT_EQUAL_STRING("adc.34", text(rd[0]["k"]));
    TEST_ASSERT_EQUAL_INT(2048, rd[0]["v"].as<int>());
    TEST_ASSERT_FALSE(d["b"]["h"].is<JsonObjectConst>());
}

void testTelemetryQuietWithoutAdcPins() {
    Rig r;
    start(r);
    feed(r, serverHello(""));
    r.sys.ms += 30000;
    r.rt.loop();
    for (size_t i = 0; i < r.link.sent.size(); ++i) {
        TEST_ASSERT_TRUE(strcmp(text(sentAt(r, i)["t"]), "telem") != 0);
    }
}

std::string loopId() {
    char id[9];
    snprintf(id, sizeof id, "%08x", static_cast<unsigned>(iot::loop::gen::kMeta.id));
    return id;
}

void testLoopRunsAndSurvivesLinkLoss() {
    LoopRig r;  // empty store: begin() runs the loop
    startRig(r);
    feedRig(r, serverHello(""));
    r.hw.level[4] = 1;
    step(r, 300);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);
    r.link.up = false;
    r.rt.loop();
    TEST_ASSERT_TRUE(r.rt.linkState() == LinkState::Down);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // a running loop keeps its outputs on link loss
    r.hw.level[4] = 0;
    step(r, 300);
    TEST_ASSERT_EQUAL_INT32(0, r.hw.level[2]);  // still scanning while offline
    r.link.up = true;
    r.rt.loop();
    JsonDocument h = lastOf(r, "hello");
    TEST_ASSERT_EQUAL_STRING(loopId().c_str(), text(h["b"]["loop"]["id"]));
    TEST_ASSERT_EQUAL_STRING("run", text(h["b"]["loop"]["state"]));
    TEST_ASSERT_TRUE(h["b"]["loop"]["r"].isNull());
}

void testBootHonoursTheStopFlag() {
    LoopRig r;
    r.store.data = {'L', 'S', 1};
    r.hw.level[4] = 1;
    TEST_ASSERT_TRUE(r.rt.begin() == Result::Ok);
    step(r, 300);
    iot::PinState s{};
    TEST_ASSERT_FALSE(r.dev.pin(2, s) && s.used);  // stopped: the loop's pins stay unconfigured
    r.link.up = true;
    r.rt.loop();
    TEST_ASSERT_EQUAL_STRING("stop", text(lastOf(r, "hello")["b"]["loop"]["state"]));
    feedRig(r, serverHello(""));
    feedRig(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C90", R"({"n":"loop.run","a":{}})"));
    TEST_ASSERT_EQUAL_STRING("ok", text(lastOf(r, "ack")["b"]["s"]));
    TEST_ASSERT_TRUE(r.store.data == std::vector<uint8_t>({'L', 'S', 0}));
    step(r, 300);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);
}

void testLoopStopOverTheWire() {
    LoopRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    step(r, 100);
    feedRig(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C91", R"({"n":"loop.stop","a":{}})"));
    TEST_ASSERT_EQUAL_STRING("ok", text(lastOf(r, "ack")["b"]["s"]));
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // fail-safe
    r.link.up = false;
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    TEST_ASSERT_EQUAL_STRING("stop", text(lastOf(r, "hello")["b"]["loop"]["state"]));
}

void testLoopEmitsAndTelem() {
    LoopRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    r.hw.level[4] = 1;
    step(r, 300);
    JsonDocument e = lastOf(r, "event");
    TEST_ASSERT_EQUAL_STRING("loop", text(e["b"]["k"]));
    TEST_ASSERT_EQUAL_INT(4, e["b"]["n"].as<int>());
    TEST_ASSERT_EQUAL_INT(1, e["b"]["v"].as<int>());
    step(r, iot::kTelemetryPeriodMs);
    JsonDocument t = lastOf(r, "telem");
    TEST_ASSERT_EQUAL_STRING("loop.5", text(t["b"]["r"][0]["k"]));
    TEST_ASSERT_EQUAL_INT(40, t["b"]["r"][0]["v"].as<int>());
}

void testDesiredLoopRunAndParams() {
    LoopRig r;
    startRig(r);
    feedRig(r, serverHello(R"({"loop":{"run":false}})"));
    TEST_ASSERT_FALSE(r.rt.loopRuntime().running());
    TEST_ASSERT_TRUE(r.store.data == std::vector<uint8_t>({'L', 'S', 1}));
    r.link.up = false;
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    const uint32_t before = r.rt.stats().desiredRejected;
    feedRig(r, serverHello(R"({"pins":[{"p":5,"m":"output","v":1}],"loop":{"run":true,"params":[55,1]}})"));
    TEST_ASSERT_TRUE(r.rt.loopRuntime().running());
    iot::PinState s{};
    TEST_ASSERT_FALSE(r.dev.pin(5, s) && s.used);  // pins are ignored while the loop runs
    TEST_ASSERT_EQUAL_UINT32(before + 1U, r.rt.stats().desiredRejected);  // param 1 does not exist
    step(r, 100);
    step(r, iot::kTelemetryPeriodMs);
    TEST_ASSERT_EQUAL_INT(55, lastOf(r, "telem")["b"]["r"][0]["v"].as<int>());
    r.link.up = false;  // a repeated hello on one connection is ignored: reconnect first
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    feedRig(r, serverHello(R"({"loop":{"mode":"loop"}})"));  // the old shape
    TEST_ASSERT_EQUAL_UINT32(before + 2U, r.rt.stats().desiredRejected);
}

void testLoopBudgetFaultOverTheWire() {
    LoopRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    step(r, 100);
    r.sys.usStep = 6000;
    step(r, 50);
    r.sys.usStep = 0;
    step(r, 100);
    JsonDocument e = lastOf(r, "event");
    TEST_ASSERT_EQUAL_STRING("loop_fault", text(e["b"]["k"]));
    TEST_ASSERT_EQUAL_STRING("budget", text(e["b"]["r"]));
    r.link.up = false;
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    JsonDocument h = lastOf(r, "hello");
    TEST_ASSERT_EQUAL_STRING("fault", text(h["b"]["loop"]["state"]));
    TEST_ASSERT_EQUAL_STRING("budget", text(h["b"]["loop"]["r"]));
}

// The network side holds the lock except across Link::send.
template <typename R>
void checkLockFree(const R& r) {
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.depth);
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.nested);
    TEST_ASSERT_EQUAL_UINT32(0, r.link.sentLocked);
}

void testLockNeverHeldAcrossSend() {
    LoopRig r;  // hello, state, ack, loop events, telem and stats
    r.link.lockDepth = &r.sys.depth;
    startRig(r);
    checkLockFree(r);
    feedRig(r, serverHello(""));
    checkLockFree(r);
    feedRig(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C93", R"({"n":"ping"})"));
    checkLockFree(r);
    r.hw.level[4] = 1;
    step(r, iot::kTaskmanPeriodMs + 100U);
    checkLockFree(r);
    TEST_ASSERT_TRUE(lastOf(r, "ack")["b"]["s"].is<const char*>());
    TEST_ASSERT_TRUE(lastOf(r, "event")["b"]["k"].is<const char*>());
    TEST_ASSERT_TRUE(lastOf(r, "telem")["b"].is<JsonObjectConst>());
    TEST_ASSERT_TRUE(lastOf(r, "stats")["b"].is<JsonObjectConst>());
    TEST_ASSERT_TRUE(r.sys.locks > 10U);  // the rule was exercised, not skipped

    Rig p;  // input events
    p.link.lockDepth = &p.sys.depth;
    TEST_ASSERT_TRUE(p.dev.setPin(4, iot::PinState{true, iot::PinMode::Input, 0, false, 0}) == iot::Result::Ok);
    start(p);
    feed(p, serverHello(""));
    p.hw.level[4] = 1;
    step(p, 100);
    checkLockFree(p);
    TEST_ASSERT_TRUE(countType(p, "event") >= 1U);
}

void testLockHooksBothOrNeither() {
    testsupport::FakePins hw;
    testsupport::FakeSys sys;
    testsupport::FakeLink link;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
    iot::SysHal h = sys.hal();
    h.unlock = nullptr;
    iot::Runtime rt{dev, h, link.hal(), kInfo};
    (void)testsupport::takeAsserts();  // the constructor's halOk assertion is not under test
    TEST_ASSERT_TRUE(rt.begin() == Result::Invalid);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
}

void testRtSchedulerRunsInputsAndLoop() {
    RtRig r;  // empty store: begin() runs the loop
    r.link.lockDepth = &r.sys.depth;
    startRig(r);
    feedRig(r, serverHello(""));
    uint32_t per = 0;
    TEST_ASSERT_TRUE(r.rts.period("sample_inputs", per));
    TEST_ASSERT_TRUE(r.rts.period("loop", per));
    TEST_ASSERT_FALSE(r.dev.scheduler().period("loop", per));
    TEST_ASSERT_FALSE(r.dev.scheduler().period("sample_inputs", per));
    TEST_ASSERT_TRUE(r.dev.scheduler().period("taskman", per));
    TEST_ASSERT_TRUE(r.rts.frozen());
    TEST_ASSERT_EQUAL_STRING("loop", r.rts.report(1).name);

    const uint64_t runs = r.rts.report(1).runs;
    step(r, 300);  // the network side alone never scans the loop
    TEST_ASSERT_TRUE(r.rts.report(1).runs == runs);

    r.hw.level[4] = 1;
    rtStep(r, 300);
    TEST_ASSERT_TRUE(r.rts.report(1).runs > runs);
    TEST_ASSERT_EQUAL_INT32(1, r.hw.level[2]);  // DIN 4 -> DOUT 2, as in testLoopRunsAndSurvivesLinkLoss

    const uint32_t feeds = r.sys.feeds;
    r.rt.rtTick();
    TEST_ASSERT_EQUAL_UINT32(feeds + 1U, r.sys.feeds);  // the real-time task feeds its own watchdog entry
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.depth);
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.nested);
    TEST_ASSERT_EQUAL_UINT32(0, r.link.sentLocked);
}

void testRtTickWithoutRtSchedulerDoesNothing() {
    LoopRig r;
    startRig(r);
    const uint32_t feeds = r.sys.feeds;
    const uint32_t locks = r.sys.locks;
    r.sys.ms += 100U;
    r.rt.rtTick();
    TEST_ASSERT_EQUAL_UINT32(feeds, r.sys.feeds);
    TEST_ASSERT_EQUAL_UINT32(locks, r.sys.locks);
}

void testRtTaskPeriodOverTheWire() {
    RtRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    feedRig(r, cmd("01JC6Z7Q8M2W3X4Y5Z6A7B8C94", R"({"n":"config.set","a":{"k":"task.loop.period","v":100}})"));
    TEST_ASSERT_EQUAL_STRING("ok", text(lastOf(r, "ack")["b"]["s"]));
    uint32_t per = 0;
    TEST_ASSERT_TRUE(r.rts.period("loop", per));
    TEST_ASSERT_EQUAL_UINT32(100, per);
    r.link.up = false;  // reconnect: the next server hello brings a fresh state
    r.rt.loop();
    r.link.up = true;
    r.rt.loop();
    feedRig(r, serverHello(""));
    JsonDocument s = lastOf(r, "state");
    TEST_ASSERT_EQUAL_INT(100, s["b"]["config"]["task.loop.period"].as<int>());
    TEST_ASSERT_TRUE(s["b"]["config"]["task.sample_inputs.period"].is<int>());
    TEST_ASSERT_TRUE(s["b"]["config"]["task.taskman.period"].is<int>());
}

void testRtLoopBudgetFault() {
    RtRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    rtStep(r, 100);
    r.sys.usStep = 6000;
    rtStep(r, 50);
    r.sys.usStep = 0;
    rtStep(r, 100);
    JsonDocument e = lastOf(r, "event");
    TEST_ASSERT_EQUAL_STRING("loop_fault", text(e["b"]["k"]));
    TEST_ASSERT_EQUAL_STRING("budget", text(e["b"]["r"]));
}

void testRtStatsListBothSchedulers() {
    RtRig r;
    startRig(r);
    feedRig(r, serverHello(""));
    bool got = false;
    r.sys.usStep = 1;  // every task then records a non-zero duration, so a window that was not reset shows it
    for (uint32_t k = 0; k < 4000U && !got; ++k) {  // up to 40 s: one taskman period and a bit
        r.sys.ms += 10U;
        r.rt.rtTick();
        r.rt.loop();
        got = !lastOf(r, "stats").isNull();
    }
    r.sys.usStep = 0;
    TEST_ASSERT_TRUE(got);
    // The pass that sent the report reset both windows. runs counts since boot, so the
    // window's own numbers show the reset: no sample in the new window yet.
    TEST_ASSERT_TRUE(r.rts.report(0).avgUs == 0U && r.rts.report(0).maxUs == 0U);
    TEST_ASSERT_TRUE(r.rts.report(1).avgUs == 0U && r.rts.report(1).maxUs == 0U);
    JsonDocument st = lastOf(r, "stats");
    JsonArrayConst t = st["b"]["tasks"];
    const size_t n = t.size();
    TEST_ASSERT_TRUE(n >= 3U);
    TEST_ASSERT_EQUAL_STRING("taskman", text(t[0]["n"]));  // the main scheduler's tasks come first
    TEST_ASSERT_EQUAL_STRING("sample_inputs", text(t[n - 2U]["n"]));
    TEST_ASSERT_EQUAL_STRING("loop", text(t[n - 1U]["n"]));
    TEST_ASSERT_TRUE(t[n - 1U]["c"].as<int>() > 0);
    TEST_ASSERT_EQUAL_INT(50, t[n - 1U]["per"].as<int>());
    TEST_ASSERT_TRUE(t[n - 2U]["c"].as<int>() > t[n - 1U]["c"].as<int>());  // 10 ms against 50 ms
}

// The ESP8266 layout: lock and unlock both null, one scheduler. Hello, an input event and stats must still go out.
struct NullLockRig {
    testsupport::FakePins hw;
    testsupport::FakeSys sys;
    testsupport::FakeLink link;
    iot::Device dev{*iot::findProfile("esp32-devkit"), hw.hal()};
    iot::Runtime rt{dev, nullLockSys(sys), link.hal(), kInfo};

    static iot::SysHal nullLockSys(testsupport::FakeSys& s) {
        iot::SysHal h = s.hal();
        h.lock = nullptr;
        h.unlock = nullptr;
        return h;
    }
};

void testNullLockHooksSingleScheduler() {
    NullLockRig r;
    TEST_ASSERT_TRUE(r.dev.setPin(4, iot::PinState{true, iot::PinMode::Input, 0, false, 0}) == iot::Result::Ok);
    startRig(r);  // no lock hooks: the runtime must run unlocked
    feedRig(r, serverHello(""));
    TEST_ASSERT_FALSE(lastOf(r, "hello").isNull());
    r.hw.level[4] = 1;
    step(r, 50);
    r.hw.level[4] = 0;
    step(r, 50);
    TEST_ASSERT_FALSE(lastOf(r, "event").isNull());
    step(r, 30000);  // taskman's period
    TEST_ASSERT_FALSE(lastOf(r, "stats").isNull());
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.locks);
    TEST_ASSERT_EQUAL_UINT32(0, r.sys.depth);
}

void runRuntimeTests() {
    RUN_TEST(testFailedSendKeepsEvent);
    RUN_TEST(testHelloOnConnect);
    RUN_TEST(testServerHelloAppliesDesired);
    RUN_TEST(testServerHelloAppliesI2c);
    RUN_TEST(testCommandsAndReboot);
    RUN_TEST(testLinkLossFailSafe);
    RUN_TEST(testVersionRejected);
    RUN_TEST(testStatsReport);
    RUN_TEST(testTelemetrySendsAdcPins);
    RUN_TEST(testTelemetryQuietWithoutAdcPins);
    RUN_TEST(testStatsFollowsConfig);
    RUN_TEST(testInputEventsWhenReady);
    RUN_TEST(testLoopRunsAndSurvivesLinkLoss);
    RUN_TEST(testBootHonoursTheStopFlag);
    RUN_TEST(testLoopStopOverTheWire);
    RUN_TEST(testLoopEmitsAndTelem);
    RUN_TEST(testDesiredLoopRunAndParams);
    RUN_TEST(testLoopBudgetFaultOverTheWire);
    RUN_TEST(testLockNeverHeldAcrossSend);
    RUN_TEST(testLockHooksBothOrNeither);
    RUN_TEST(testRtSchedulerRunsInputsAndLoop);
    RUN_TEST(testRtTickWithoutRtSchedulerDoesNothing);
    RUN_TEST(testRtTaskPeriodOverTheWire);
    RUN_TEST(testRtLoopBudgetFault);
    RUN_TEST(testRtStatsListBothSchedulers);
    RUN_TEST(testI2cJobsSendBatches);
    RUN_TEST(testI2cJobsOnePerTickDropWhileDown);
    RUN_TEST(testNullLockHooksSingleScheduler);
}
