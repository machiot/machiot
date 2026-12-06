#include <unity.h>

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include <filesystem>
#include <fstream>
#include <initializer_list>
#include <iterator>
#include <map>
#include <string>

#include <ArduinoJson.h>
#include <iot_loop.h>
#include <iot_profile.h>

#include "loop_vectors/index.h"

namespace fs = std::filesystem;

namespace {

constexpr int kScanVectors = 20;  // spec/loop/scan-*.json; update when it grows

using iot::loop::Node;
using iot::loop::Op;

// A node table as build() fills it: the vector's nodes, validated by Go's loopfmt.Validate.
struct Program {
    iot::loop::Node nodes[iot::loop::kMaxNodes];
    uint8_t count;
};

fs::path loopDir() {
    const char* dir = getenv("IOT_LOOP_DIR");
    return (dir != nullptr && dir[0] != '\0') ? fs::path(dir) : fs::path("../spec/loop");
}

std::string readJson(const fs::path& path, JsonDocument& doc) {
    std::ifstream in(path, std::ios::binary);
    if (!in) return "cannot open " + path.string();
    const std::string text((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
    const DeserializationError err = deserializeJson(doc, text);
    return err ? std::string("not JSON: ") + err.c_str() : "";
}

// "" when every key of v is in allowed, else the first unknown one.
std::string unknownKey(JsonObjectConst v, std::initializer_list<const char*> allowed, const std::string& where) {
    for (JsonPairConst kv : v) {
        bool known = false;
        for (const char* k : allowed) {
            known = known || strcmp(kv.key().c_str(), k) == 0;
        }
        if (!known) return "unknown field " + where + kv.key().c_str();
    }
    return "";
}

int32_t param(JsonVariantConst p) {
    if (!p.is<JsonArrayConst>()) return p.as<int32_t>();
    const uint16_t lo = static_cast<uint16_t>(p[0].as<int16_t>());
    const uint16_t hi = static_cast<uint16_t>(p[1].as<int16_t>());
    return static_cast<int32_t>(static_cast<uint32_t>(lo) | (static_cast<uint32_t>(hi) << 16U));
}

std::string build(JsonArrayConst nodes, const std::map<std::string, uint8_t>& codes, Program& prog) {
    prog = Program{};
    if (nodes.size() == 0 || nodes.size() > iot::loop::kMaxNodes) return "needs 1 to 64 nodes";
    for (JsonObjectConst x : nodes) {
        std::string why = unknownKey(x, {"op", "flags", "in", "p"}, "nodes[].");
        const auto it = codes.find(x["op"] | "");
        if (why.empty() && it == codes.end()) why = "unknown op " + std::string(x["op"] | "");
        if (why.empty() && (x["in"].size() > 3 || x["p"].size() > 2)) why = "too many inputs or params";
        if (!why.empty()) return why;
        Node& nd = prog.nodes[prog.count++];
        nd = Node{it->second, x["flags"] | uint8_t{0}, {iot::loop::kUnused, iot::loop::kUnused, iot::loop::kUnused}, {0, 0}};
        uint8_t k = 0;
        for (JsonVariantConst in : x["in"].as<JsonArrayConst>()) nd.in[k++] = in.as<uint8_t>();
        k = 0;
        for (JsonVariantConst p : x["p"].as<JsonArrayConst>()) nd.p[k++] = param(p);
    }
    return "";
}

// The latched inputs for one scan: levels by pin for DIN/AIN nodes, fired by node, held reads for I2C_RD nodes.
std::string latch(const Program& prog, const std::map<int32_t, int32_t>& levels,
                  const std::map<int, std::pair<int32_t, bool>>& i2c, JsonObjectConst fired, uint32_t t,
                  iot::loop::Inputs& in) {
    in.nowMs = t;
    for (uint8_t i = 0; i < prog.count; ++i) {
        const Node& nd = prog.nodes[i];
        const bool reads = nd.op == static_cast<uint8_t>(Op::Din) || nd.op == static_cast<uint8_t>(Op::Ain);
        const auto it = levels.find(nd.p[0]);
        in.value[i] = (reads && it != levels.end()) ? it->second : 0;
        in.fired[i] = 0;
        in.ok[i] = false;
        const auto r = i2c.find(i);
        if (nd.op == static_cast<uint8_t>(Op::I2cRd) && r != i2c.end()) {
            in.value[i] = r->second.first;
            in.ok[i] = r->second.second;
        }
    }
    for (JsonPairConst kv : fired) {
        const int node = atoi(kv.key().c_str());
        if (node < 0 || node >= prog.count) return "fired names no node " + std::string(kv.key().c_str());
        in.fired[node] = kv.value().as<uint8_t>();
    }
    return "";
}

// got against want; a missing want means [].
std::string pairs(const char* what, const JsonDocument& got, JsonVariantConst want) {
    std::string g;
    std::string w = "[]";
    serializeJson(got, g);
    if (!want.isNull()) {
        w.clear();
        serializeJson(want, w);
    }
    return g == w ? "" : std::string(what) + " " + g + ", want " + w;
}

std::string checkExpect(JsonObjectConst e, const Program& prog, const int32_t* slots,
                        const iot::loop::ScanResult& r) {
    std::string why = unknownKey(e, {"slots", "writes", "events", "telem", "i2c"}, "expect.");
    for (JsonPairConst kv : e["slots"].as<JsonObjectConst>()) {
        const int s = atoi(kv.key().c_str());
        if (!why.empty()) break;
        if (s < 0 || s >= prog.count) return "slot " + std::string(kv.key().c_str()) + " is not a node";
        const int32_t got = slots[s];
        if (got != kv.value().as<int32_t>()) {
            why = "slot " + std::string(kv.key().c_str()) + " = " + std::to_string(got) + ", want " +
                  std::to_string(kv.value().as<int32_t>());
        }
    }
    JsonDocument w;
    JsonArray wa = w.to<JsonArray>();
    for (uint8_t k = 0; k < r.writeCount; ++k) {
        JsonArray x = wa.add<JsonArray>();
        x.add(r.writes[k].pin);
        x.add(r.writes[k].v);
    }
    if (why.empty()) why = pairs("writes", w, e["writes"]);
    JsonDocument ev;
    JsonArray ea = ev.to<JsonArray>();
    for (uint8_t k = 0; k < r.eventCount; ++k) {
        JsonArray x = ea.add<JsonArray>();
        x.add(r.events[k].node);
        x.add(r.events[k].v);
    }
    if (why.empty()) why = pairs("events", ev, e["events"]);
    JsonDocument iw;
    JsonArray ia = iw.to<JsonArray>();
    for (uint8_t k = 0; k < r.i2cCount; ++k) {
        JsonArray x = ia.add<JsonArray>();
        x.add(r.i2c[k].node);
        x.add(r.i2c[k].v);
    }
    if (why.empty()) why = pairs("i2c", iw, e["i2c"]);
    if (!why.empty() || e["telem"].isNull()) return why;
    JsonDocument tm;
    JsonArray ta = tm.to<JsonArray>();
    for (uint8_t i = 0; i < prog.count; ++i) {
        if (prog.nodes[i].op != static_cast<uint8_t>(Op::EmitTelem)) continue;
        JsonArray x = ta.add<JsonArray>();
        x.add(i);
        x.add(slots[i]);
    }
    return pairs("telem", tm, e["telem"]);
}

// Applies one scan's commands to a generated loop, in the Go runner's order.
std::string commandsGen(JsonObjectConst sc, iot::loop::Ctx& c, const iot::loop::Meta& m) {
    for (JsonArrayConst t : sc["tune"].as<JsonArrayConst>()) {
        if (!iot::loop::checkTune(m, t[0].as<int32_t>(), t[1].as<int32_t>(), t[2].as<int32_t>())) {
            return "loop.tune rejected";
        }
    }
    for (JsonArrayConst t : sc["tune"].as<JsonArrayConst>()) {
        iot::loop::tune(c, m, t[0].as<uint8_t>(), t[1].as<int32_t>(), t[2].as<int32_t>());
    }
    for (JsonArrayConst pv : sc["params"].as<JsonArrayConst>()) {
        if (iot::loop::setParam(c, m, pv[0].as<uint8_t>(), pv[1].as<int32_t>()) != iot::loop::Reason::Ok) {
            return "loop.param rejected";
        }
    }
    for (JsonArrayConst rv : sc["remote"].as<JsonArrayConst>()) {
        if (iot::loop::setRemote(c, m, rv[0].as<uint8_t>(), rv[1].as<int32_t>(), rv[2].as<int32_t>() != 0) !=
            iot::loop::Reason::Ok) {
            return "loop.in rejected";
        }
    }
    if (sc["unlink"] | false) iot::loop::unlink(c);
    return "";
}

const testsupport::LoopVector* findGen(const std::string& stem) {
    for (uint8_t i = 0; i < testsupport::kLoopVectorCount; ++i) {
        if (stem == testsupport::kLoopVectors[i].stem) return &testsupport::kLoopVectors[i];
    }
    return nullptr;
}

// The EMIT_TELEM values the generated loop stored in c.telem, in node order, against expect.telem.
std::string checkTelem(JsonObjectConst e, const Program& prog, const iot::loop::Ctx& c) {
    if (e["telem"].isNull()) return "";
    JsonDocument tm;
    JsonArray ta = tm.to<JsonArray>();
    uint8_t k = 0;
    for (uint8_t i = 0; i < prog.count; ++i) {
        if (prog.nodes[i].op != static_cast<uint8_t>(Op::EmitTelem)) continue;
        JsonArray x = ta.add<JsonArray>();
        x.add(i);
        x.add(c.telem[k++]);
    }
    return pairs("generated telem", tm, e["telem"]);
}

// The same scans on the vector's generated loop.
std::string runGen(JsonArrayConst scans, const Program& prog, const testsupport::LoopVector& v) {
    if (v.meta->count != prog.count) return "generated source is stale: go test ./loopfmt -run TestVectorSources -update";
    static iot::loop::Ctx c;  // off the test stack
    iot::loop::start(c, *v.meta);
    v.restart(c);
    std::map<int32_t, int32_t> levels;
    std::map<int, std::pair<int32_t, bool>> i2c;
    iot::loop::Inputs in{};
    int k = 0;
    for (JsonObjectConst sc : scans) {
        const std::string at = "generated scan " + std::to_string(k++) + " (t=" + std::to_string(sc["t"].as<uint32_t>()) + "): ";
        for (JsonPairConst kv : sc["levels"].as<JsonObjectConst>()) {
            levels[atoi(kv.key().c_str())] = kv.value().as<int32_t>();
        }
        for (JsonPairConst kv : sc["i2c"].as<JsonObjectConst>()) {
            const int node = atoi(kv.key().c_str());
            if (node < 0 || node >= prog.count || prog.nodes[node].op != static_cast<uint8_t>(Op::I2cRd)) {
                return at + "i2c names no I2C_RD node " + std::string(kv.key().c_str());
            }
            auto& held = i2c[node];
            const bool ok = kv.value()[1].as<int32_t>() != 0;
            if (ok) held.first = kv.value()[0].as<int32_t>();
            held.second = ok;
        }
        std::string why = unknownKey(sc, {"t", "levels", "i2c", "fired", "tune", "params", "remote", "unlink", "expect"}, "scans[].");
        if (why.empty()) why = commandsGen(sc, c, *v.meta);
        if (why.empty()) why = latch(prog, levels, i2c, sc["fired"], sc["t"].as<uint32_t>(), in);
        if (!why.empty()) return at + why;
        v.run(in, c);
        why = checkExpect(sc["expect"], prog, c.slot, c.out);
        if (why.empty()) why = checkTelem(sc["expect"], prog, c);
        if (!why.empty()) return at + why;
    }
    return "";
}

// stem names the vector's generated loop, which runs the scans. Go's Validate checks the vector itself.
std::string runVector(JsonObjectConst v, const std::map<std::string, uint8_t>& codes, const char* stem) {
    std::string why = unknownKey(v, {"name", "board", "nodes", "scans"}, "");
    if (why.empty() && (!v["name"].is<const char*>() || v["scans"].size() == 0)) why = "needs a name and scans";
    const iot::BoardProfile* prof = iot::findProfile(v["board"] | "");
    if (why.empty() && prof == nullptr) why = "unknown board";
    if (!why.empty()) return why;
    static Program prog;  // 1 KB; kept off the test stack
    why = build(v["nodes"], codes, prog);
    if (!why.empty()) return why;
    const testsupport::LoopVector* g = findGen(stem);
    if (g == nullptr) return "no generated source: go test ./loopfmt -run TestVectorSources -update";
    return runGen(v["scans"], prog, *g);
}

std::string opCodes(std::map<std::string, uint8_t>& codes) {
    JsonDocument doc;
    const std::string why = readJson(loopDir() / "opcodes.json", doc);
    if (!why.empty()) return why;
    for (JsonObjectConst o : doc["ops"].as<JsonArrayConst>()) {
        codes[o["name"].as<const char*>()] = o["code"].as<uint8_t>();
    }
    return codes.size() == iot::loop::kOpCount - 1U ? "" : "opcodes.json does not list every opcode";
}

void testScanVectors() {
    std::map<std::string, uint8_t> codes;
    const std::string why = opCodes(codes);
    TEST_ASSERT_TRUE_MESSAGE(why.empty(), (why + " (set IOT_LOOP_DIR)").c_str());
    std::error_code ec;
    std::string failures;
    int ran = 0;
    for (const fs::directory_entry& f : fs::directory_iterator(loopDir(), ec)) {
        const std::string stem = f.path().stem().string();
        if (f.path().extension() != ".json" || stem.rfind("scan-", 0) != 0) continue;
        ++ran;
        JsonDocument doc;
        std::string fail = readJson(f.path(), doc);
        if (fail.empty()) fail = runVector(doc.as<JsonObjectConst>(), codes, stem.c_str());
        if (!fail.empty()) failures += "\n  " + stem + ": " + fail;
    }
    TEST_ASSERT_TRUE_MESSAGE(failures.empty(), failures.c_str());
    TEST_ASSERT_EQUAL_INT(kScanVectors, ran);
    TEST_ASSERT_EQUAL_INT(kScanVectors, testsupport::kLoopVectorCount);
}

// Each bad vector is scan-ton's node table with one thing wrong, so it reaches the check that rejects it.
void testRunnerRejectsBadVectors() {
    std::map<std::string, uint8_t> codes;
    const std::string why = opCodes(codes);
    TEST_ASSERT_TRUE_MESSAGE(why.empty(), (why + " (set IOT_LOOP_DIR)").c_str());
    const std::string nodes =
        R"("nodes":[{"op":"DIN","p":[4]},{"op":"TON","in":[0],"p":[100]},{"op":"DOUT","in":[1],"p":[2]}],)";
    const std::string head = R"({"name":"x","board":"esp32-devkit",)" + nodes;
    const std::string bad[] = {
        head + R"("scans":[{"t":0}],"extra":1})",
        R"({"name":"x","board":"esp32-devkit","nodes":[{"op":"DIN","p":[4],"x":0},{"op":"TON","in":[0],"p":[100]},)"
        R"({"op":"DOUT","in":[1],"p":[2]}],"scans":[{"t":0}]})",
        R"({"name":"x","board":"esp32-devkit","nodes":[{"op":"NOPE"}],"scans":[{"t":0}]})",
        head + R"("scans":[{"t":0,"wait":1}]})",
        head + R"("scans":[{"t":0,"expect":{"slot":{}}}]})",
        head + R"("scans":[{"t":0,"expect":{"slots":{"0":2}}}]})",
        R"({"name":"x","board":"nope",)" + nodes + R"("scans":[{"t":0}]})",
    };
    for (const std::string& json : bad) {
        JsonDocument doc;
        TEST_ASSERT_TRUE(deserializeJson(doc, json) == DeserializationError::Ok);
        TEST_ASSERT_FALSE_MESSAGE(runVector(doc.as<JsonObjectConst>(), codes, "scan-ton").empty(), json.c_str());
    }
    JsonDocument good;
    TEST_ASSERT_TRUE(deserializeJson(good, head + R"("scans":[{"t":0,"expect":{"slots":{"0":0,"1":0},"writes":[[2,0]]}}]})") ==
                     DeserializationError::Ok);
    TEST_ASSERT_EQUAL_STRING("", runVector(good.as<JsonObjectConst>(), codes, "scan-ton").c_str());
}

// After restart, T_BOOT fires once more and T_TICK does not fire from the zeroed period (scan-tick-boot).
void testRestartResetsBoot() {
    const testsupport::LoopVector* g = findGen("scan-tick-boot");
    TEST_ASSERT_NOT_NULL(g);
    static iot::loop::Ctx c;
    c = iot::loop::Ctx{};
    iot::loop::start(c, *g->meta);
    g->restart(c);
    iot::loop::Inputs in{};
    auto scanAt = [&](uint32_t t) {  // slot 0 is T_TICK, slot 1 is T_BOOT
        in.nowMs = t;
        g->run(in, c);
    };
    scanAt(0);
    TEST_ASSERT_EQUAL_INT32(0, c.slot[0]);
    TEST_ASSERT_EQUAL_INT32(1, c.slot[1]);
    scanAt(100);
    TEST_ASSERT_EQUAL_INT32(1, c.slot[0]);
    TEST_ASSERT_EQUAL_INT32(0, c.slot[1]);
    g->restart(c);
    scanAt(150);
    TEST_ASSERT_EQUAL_INT32(0, c.slot[0]);
    TEST_ASSERT_EQUAL_INT32(1, c.slot[1]);
    scanAt(160);
    TEST_ASSERT_EQUAL_INT32(0, c.slot[0]);
    TEST_ASSERT_EQUAL_INT32(0, c.slot[1]);
    scanAt(250);
    TEST_ASSERT_EQUAL_INT32(1, c.slot[0]);
}

}  // namespace

void runLoopScanTests() {
    RUN_TEST(testScanVectors);
    RUN_TEST(testRunnerRejectsBadVectors);
    RUN_TEST(testRestartResetsBoot);
}
