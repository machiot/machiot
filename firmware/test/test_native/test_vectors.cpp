#include <unity.h>

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include <filesystem>
#include <fstream>
#include <initializer_list>
#include <iterator>
#include <string>
#include <vector>

#include <ArduinoJson.h>
#include <iot_codec.h>
#include <iot_device.h>
#include <iot_dispatch.h>
#include <iot_loop_rt.h>
#include <iot_ota.h>
#include <iot_messages.h>
#include <iot_profile.h>

#include "fake_hal.h"

namespace fs = std::filesystem;

namespace {

constexpr int kRunnable = 79;  // every file in spec/vectors; update when it grows

iot::Codec codec;

// "" when every key of the object v is in allowed, else the first unknown one.
std::string unknownKey(JsonVariantConst v, std::initializer_list<const char*> allowed, const std::string& where) {
    for (JsonPairConst kv : v.as<JsonObjectConst>()) {
        bool known = false;
        for (const char* k : allowed) {
            known = known || strcmp(kv.key().c_str(), k) == 0;
        }
        if (!known) {
            return "unknown field " + where + kv.key().c_str();
        }
    }
    return "";
}

// Protocol §9 file rules. "" or the first problem.
std::string checkShape(JsonObjectConst v) {
    std::string why = unknownKey(v, {"name", "board", "given", "now", "pad_bytes", "steps", "ticks", "expect"}, "");
    if (why.empty()) why = unknownKey(v["given"], {"pins", "ota_active", "i2c", "loop"}, "given.");
    if (why.empty()) why = unknownKey(v["given"]["i2c"], {"sda", "scl", "hz", "chips"}, "given.i2c.");
    if (why.empty()) why = unknownKey(v["expect"], {"decode", "ack", "pins", "loop", "i2c", "i2c_sent"}, "expect.");
    if (why.empty()) why = unknownKey(v["expect"]["ack"], {"s", "r", "d"}, "expect.ack.");
    if (why.empty()) why = unknownKey(v["expect"]["loop"], {"state", "r"}, "expect.loop.");
    if (!why.empty()) return why;
    if (!v["expect"]["loop"].isNull() && !v["expect"]["loop"].is<JsonObjectConst>()) return "expect.loop is an object";
    const char* gl = v["given"]["loop"] | "";
    if (!v["given"]["loop"].isNull() && strcmp(gl, "run") != 0 && strcmp(gl, "stop") != 0) {
        return "given.loop is \"run\" or \"stop\"";
    }
    if (!v["name"].is<const char*>() || v["steps"].as<JsonArrayConst>().size() == 0) {
        return "needs name and a non-empty steps array";
    }
    if (!v["pad_bytes"].isNull() && !v["pad_bytes"].is<uint32_t>()) return "pad_bytes must be a non-negative integer";
    if (!v["ticks"].isNull() && !v["ticks"].is<JsonArrayConst>()) return "ticks must be an array";
    const bool isDecode = v["expect"]["decode"].is<const char*>();
    const bool isAck = v["expect"]["ack"].is<JsonObjectConst>();
    const bool isI2c = v["expect"]["i2c"].is<JsonObjectConst>();
    if (int{isDecode} + int{isAck} + int{isI2c} != 1) return "expect needs exactly one of decode, ack and i2c";
    if (!isDecode && (!v["board"].is<const char*>() || !v["now"].is<int64_t>())) {
        return "board and now are required unless expect.decode";
    }
    if (isAck && !v["expect"]["ack"]["s"].is<const char*>()) return "expect.ack.s is required";
    return "";
}

// The step as compact JSON, with the pad_bytes "_pad" string added.
std::string stepText(JsonVariantConst step, uint32_t pad) {
    JsonDocument doc;
    doc.set(step);
    if (pad > 0) {
        doc["_pad"] = std::string(pad, 'x');
    }
    std::string out;
    serializeJson(doc, out);
    return out;
}

// given.pins and given.ota_active, applied directly (protocol §9: no command checks).
std::string applyGiven(JsonObjectConst given, iot::Device& dev, testsupport::FakePins& hw) {
    dev.setOtaActive(given["ota_active"] | false);
    for (JsonObjectConst p : given["pins"].as<JsonArrayConst>()) {
        iot::PinState s{};
        s.used = true;
        s.value = p["v"] | 0;
        s.hasFs = !p["fs"].isNull();
        s.fs = p["fs"].as<uint8_t>();
        const uint8_t pin = p["p"].as<uint8_t>();
        if (!iot::parsePinMode(p["m"] | "", s.mode) || dev.setPin(pin, s) != iot::Result::Ok) {
            return "given.pins entry is not valid on this board";
        }
        hw.level[pin] = s.value;
    }
    return "";
}

// given.i2c: the chips go into the fake bus, then the bus starts directly (protocol §9: no profile check).
std::string applyGivenI2c(JsonVariantConst i2c, iot::Device& dev, testsupport::FakeI2c& bus) {
    if (i2c.isNull()) return "";
    for (JsonPairConst c : i2c["chips"].as<JsonObjectConst>()) {
        const std::string hex = c.value() | "";
        if (hex.size() % 2U != 0U || hex.find_first_not_of("0123456789abcdefABCDEF") != std::string::npos) {
            return std::string("given.i2c.chips.") + c.key().c_str() + " is not hex";
        }
        std::vector<uint8_t> bytes;
        for (size_t i = 0; i < hex.size(); i += 2) {
            bytes.push_back(static_cast<uint8_t>(strtoul(hex.substr(i, 2).c_str(), nullptr, 16)));
        }
        bus.chips[static_cast<uint8_t>(atoi(c.key().c_str()))] = bytes;
    }
    if (dev.setI2c(i2c["sda"].as<uint8_t>(), i2c["scl"].as<uint8_t>(), i2c["hz"].as<uint32_t>()) !=
        iot::Result::Ok) {
        return "given.i2c does not start";
    }
    return "";
}

// Encodes ack as the device would, decodes it back and compares b with want.
std::string checkAck(const iot::Ack& ack, const std::string& ref, JsonObjectConst want) {
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8CZZ", 1731052801, 1};
    char buf[512];
    size_t n = 0;
    iot::Envelope out{};
    if (codec.encodeAck(h, ref.c_str(), ack, buf, sizeof buf, n) != iot::Result::Ok ||
        codec.decode(buf, n, out) != iot::DecodeStatus::Ok) {
        return "the ack does not encode";
    }
    JsonDocument expected;
    expected["ref"] = ref;
    for (const char* k : {"s", "r", "d"}) {
        if (!want[k].isNull()) expected[k] = want[k];
    }
    std::string gotText;
    std::string wantText;
    serializeJson(out.body, gotText);
    serializeJson(expected, wantText);
    // ponytail: compares compact text, so keys must follow encodeAck's order (ref,s,r,d). Every d in the
    // vectors has one key ("v", "found", "r" or "op"); a multi-key d would need a parsed compare.
    return gotText == wantText ? "" : "ack " + gotText + ", want " + wantText;
}

// The device's configured pins against expect.pins, else given.pins, else [].
std::string checkPins(const iot::Device& dev, JsonObjectConst v) {
    JsonDocument got;
    got.to<JsonArray>();
    const iot::BoardProfile& prof = dev.profile();
    for (uint8_t i = 0; i < prof.pinCount; ++i) {
        iot::PinState s{};
        if (!dev.pin(prof.pins[i].p, s)) continue;
        JsonObject o = got.add<JsonObject>();
        o["p"] = prof.pins[i].p;
        o["m"] = iot::toString(s.mode);
        o["v"] = s.value;
        if (s.hasFs) o["fs"] = s.fs;
    }
    JsonVariantConst want = v["expect"]["pins"];
    if (want.isNull()) want = v["given"]["pins"];
    std::string gotText;
    std::string wantText = "[]";
    serializeJson(got, gotText);
    if (!want.isNull()) {
        wantText.clear();
        serializeJson(want, wantText);
    }
    // ponytail: compact-text compare, so vectors list pins in pin order with keys p, m, v, fs.
    return gotText == wantText ? "" : "pins " + gotText + ", want " + wantText;
}

// expect.loop against the runtime's hello(): "" when absent or equal. The id is the build's, not checked.
std::string checkLoop(const iot::LoopHello& h, JsonVariantConst want) {
    if (want.isNull()) return "";
    const char* state = want["state"] | "";
    const char* r = want["r"] | "";
    const char* gotR = h.r != nullptr ? h.r : "";
    if (strcmp(state, h.state) == 0 && strcmp(r, gotR) == 0) return "";
    return std::string("loop ") + h.state + " " + gotR + ", want " + state + " " + r;
}

// The bus as compact text, as state reports it (protocol §3.3): sda, scl, hz, then err and jobs_err if set.
std::string busText(const iot::I2cBus& b) {
    std::string s = R"({"sda":)" + std::to_string(b.sda) + R"(,"scl":)" + std::to_string(b.scl) + R"(,"hz":)" +
                    std::to_string(b.hz);
    if (b.err != iot::AckReason::None) s += std::string(R"(,"err":")") + iot::toString(b.err) + "\"";
    if (b.jobsErr != iot::AckReason::None) s += std::string(R"(,"jobs_err":")") + iot::toString(b.jobsErr) + "\"";
    return s + "}";
}

// A flush: the body of the i2c message it encodes to, as compact text.
bool recordBody(void* ctx, const iot::I2cSample* s, uint8_t n) {
    static char buf[iot::kMaxEnvelopeBytes];
    std::vector<std::string>& sent = *static_cast<std::vector<std::string>*>(ctx);
    size_t len = 0;
    const iot::OutHeader h{"01JC6Z7Q8M2W3X4Y5Z6A7B8C9D", 1795430400, 1};
    JsonDocument doc;
    if (iot::encodeI2c(h, s, n, buf, sizeof buf, len) != iot::Result::Ok ||
        deserializeJson(doc, buf, len) != DeserializationError::Ok) {
        sent.emplace_back("unencodable");
        return true;
    }
    std::string body;
    serializeJson(doc["b"], body);
    sent.push_back(body);
    return true;
}

// expect.i2c: a hello step applies its desired.i2c as the runtime does; other steps are dispatched. Then
// each tick runs every due job (as the server reference does; the runtime runs one per loop) and flushes
// an old batch. A d op waits on a fake clock that moves 100 us a call.
std::string runJobs(JsonObjectConst v, uint32_t pad, iot::Device& dev, iot::Dispatcher& d) {
    iot::Envelope env{};
    for (JsonVariantConst step : v["steps"].as<JsonArrayConst>()) {
        const std::string text = stepText(step, pad);
        if (codec.decode(text.data(), text.size(), env) != iot::DecodeStatus::Ok) return "step does not decode: " + text;
        if (env.type == iot::MsgType::Hello) {
            (void)dev.applyDesiredI2c(env.body["desired"]["i2c"]);  // the result is in the bus, checked below
        } else {
            (void)d.dispatch(env, v["now"].as<int64_t>());
        }
    }
    std::vector<std::string> sent;
    iot::I2cBatch batch(dev.profile().maxEnvelope);
    uint32_t us = 0;
    const iot::MicrosFn usNow = [](void* c) {
        uint32_t& t = *static_cast<uint32_t*>(c);
        t += 100U;
        return t;
    };
    for (JsonVariantConst tick : v["ticks"].as<JsonArrayConst>()) {
        const int64_t ms = tick.as<int64_t>();
        iot::I2cSample s{};
        while (dev.runDueJob(static_cast<uint32_t>(ms), ms, usNow, &us, s)) batch.add(s, recordBody, &sent);
        batch.flushIfOld(ms, recordBody, &sent);
    }
    std::string wantBus;
    serializeJson(v["expect"]["i2c"], wantBus);
    const std::string gotBus = busText(dev.i2cBus());
    if (gotBus != wantBus) return "i2c " + gotBus + ", want " + wantBus;
    if (v["expect"]["i2c_sent"].isNull()) return "";
    std::string gotSent = "[";
    for (size_t i = 0; i < sent.size(); ++i) gotSent += (i == 0 ? "" : ",") + sent[i];
    gotSent += "]";
    std::string wantSent;
    serializeJson(v["expect"]["i2c_sent"], wantSent);
    // ponytail: compact-text compare, so vectors list sample keys in the order j, t, r or e.
    return gotSent == wantSent ? "" : "i2c_sent " + gotSent + ", want " + wantSent;
}

std::string runVector(JsonObjectConst v) {
    const std::string shape = checkShape(v);
    if (!shape.empty()) return shape;
    const JsonArrayConst steps = v["steps"];
    const uint32_t pad = v["pad_bytes"] | 0U;
    iot::Envelope env{};
    if (v["expect"]["decode"].is<const char*>()) {  // only the first step; nothing executes
        const std::string text = stepText(steps[0], pad);
        const std::string got = iot::toString(codec.decode(text.data(), text.size(), env));
        return got == v["expect"]["decode"].as<const char*>() ? "" : "decode gave " + got;
    }
    const iot::BoardProfile* prof = iot::findProfile(v["board"].as<const char*>());
    if (prof == nullptr) return "unknown board";
    testsupport::FakePins hw;
    testsupport::FakeI2c bus;
    iot::Device dev(*prof, hw.hal(), bus.hal());
    iot::Sampler sampler(dev);
    testsupport::FakeLoopStore store;
    iot::LoopRuntime rt(dev, sampler, store.hal());
    // The bus first, as Runtime::applyDesired does: a given pin on a bus pin then fails loudly.
    std::string given = applyGivenI2c(v["given"]["i2c"], dev, bus);
    if (given.empty()) given = applyGiven(v["given"], dev, hw);
    if (!given.empty()) return given;
    const char* gl = v["given"]["loop"] | "";
    if (gl[0] != '\0') {  // the device loop (spec/loop/device-loop.json), run from given.pins' state
        if (rt.run().status != iot::AckStatus::Ok) return "given.loop did not run";
        if (strcmp(gl, "stop") == 0 && rt.stop().status != iot::AckStatus::Ok) return "given.loop did not stop";
    }
    iot::Dispatcher d;  // a fresh dedupe ring for every vector
    if (dev.registerCommands(d) != iot::Result::Ok) return "commands did not register";
    if (rt.registerCommands(d) != iot::Result::Ok) return "loop commands did not register";
    d.freeze();
    if (v["expect"]["i2c"].is<JsonObjectConst>()) return runJobs(v, pad, dev, d);
    iot::Ack ack = iot::Ack::ok();
    std::string ref;
    for (JsonVariantConst step : steps) {
        const std::string text = stepText(step, pad);
        if (codec.decode(text.data(), text.size(), env) != iot::DecodeStatus::Ok) return "step does not decode: " + text;
        ref = env.id;
        ack = d.dispatch(env, v["now"].as<int64_t>());
    }
    const std::string why = checkAck(ack, ref, v["expect"]["ack"]);
    if (!why.empty()) return why;
    const std::string pins = checkPins(dev, v);
    return pins.empty() ? checkLoop(rt.hello(), v["expect"]["loop"]) : pins;
}

std::string runFile(const fs::path& path) {
    std::ifstream in(path, std::ios::binary);
    if (!in) return "cannot open";
    const std::string text((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
    JsonDocument doc;
    const DeserializationError err = deserializeJson(doc, text);
    if (err) return std::string("not JSON: ") + err.c_str();
    if (!doc.is<JsonObjectConst>()) return "root is not an object";
    return runVector(doc.as<JsonObjectConst>());
}

fs::path vectorsDir() {
    const char* dir = getenv("IOT_VECTORS_DIR");
    return (dir != nullptr && dir[0] != '\0') ? fs::path(dir) : fs::path("../spec/vectors");
}

void testVectors() {
    const fs::path dir = vectorsDir();
    std::error_code ec;
    const std::string missing = "no vectors at " + dir.string() + " (set IOT_VECTORS_DIR)";
    TEST_ASSERT_TRUE_MESSAGE(fs::is_directory(dir, ec), missing.c_str());
    std::string failures;
    int ran = 0;
    for (const fs::directory_entry& f : fs::directory_iterator(dir, ec)) {
        if (f.path().extension() != ".json") continue;
        const std::string stem = f.path().stem().string();
        ++ran;
        const std::string why = runFile(f.path());
        if (!why.empty()) failures += "\n  " + stem + ": " + why;
    }
    TEST_ASSERT_TRUE_MESSAGE(failures.empty(), failures.c_str());
    TEST_ASSERT_EQUAL_INT(kRunnable, ran);
}

void testRunnerRejectsBadVectors() {
    const char* const bad[] = {
        R"({"name":"x","board":"b","now":1,"steps":[{}],"expect":{"ack":{"s":"ok"}},"extra":1})",
        R"({"name":"x","board":"b","now":1,"steps":[{}],"expect":{"ack":{"s":"ok","x":1}}})",
        R"({"name":"x","board":"b","now":1,"given":{"pin":[]},"steps":[{}],"expect":{"ack":{"s":"ok"}}})",
        R"({"name":"x","steps":[{}],"expect":{"decode":"ok","ack":{"s":"ok"}}})",
        R"({"name":"x","now":1,"steps":[{}],"expect":{"ack":{"s":"ok"}}})",
        R"({"name":"x","board":"b","now":1,"steps":[{}],"expect":{"ack":{}}})",
        R"({"name":"x","steps":[],"expect":{"decode":"ok"}})",
        R"({"name":"x","pad_bytes":-1,"steps":[{}],"expect":{"decode":"ok"}})",
        R"({"name":"x","board":"b","now":1,"given":{"i2c":{"sda":21,"chip":{}}},"steps":[{}],"expect":{"ack":{"s":"ok"}}})",
        R"({"name":"x","board":"b","now":1,"given":{"loop":"maybe"},"steps":[{}],"expect":{"ack":{"s":"ok"}}})",  // given.loop not run/stop
        R"({"name":"x","board":"b","now":1,"given":{},"steps":[{}],"expect":{"ack":{"s":"ok"},"loop":{"id":"x"}}})",  // unknown expect.loop key
        R"({"name":"x","board":"b","now":1,"steps":[{}],"expect":{"ack":{"s":"ok"},"i2c":{}}})",
        R"({"name":"x","board":"b","now":1,"ticks":5,"steps":[{}],"expect":{"i2c":{}}})",
    };
    for (const char* json : bad) {
        JsonDocument doc;
        TEST_ASSERT_TRUE(deserializeJson(doc, json) == DeserializationError::Ok);
        TEST_ASSERT_FALSE_MESSAGE(checkShape(doc.as<JsonObjectConst>()).empty(), json);
    }
    JsonDocument good;
    TEST_ASSERT_TRUE(deserializeJson(good, R"({"name":"x","board":"b","now":1,)"
                                           R"("given":{"pins":[],"i2c":{"sda":21,"scl":22,"hz":400000,"chips":{}}},)"
                                           R"("steps":[{}],"expect":{"ack":{"s":"ok"},"pins":[]}})") ==
                     DeserializationError::Ok);
    TEST_ASSERT_EQUAL_STRING("", checkShape(good.as<JsonObjectConst>()).c_str());
}

}  // namespace

void runVectorTests() {
    RUN_TEST(testVectors);
    RUN_TEST(testRunnerRejectsBadVectors);
}
