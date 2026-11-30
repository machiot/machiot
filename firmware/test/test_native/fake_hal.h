#pragma once

#include <stdint.h>
#include <string.h>

#include <map>
#include <string>
#include <vector>

#include <iot_device.h>
#include <iot_loop_store.h>
#include <iot_runtime.h>

namespace testsupport {

// Records what the device asked of the hardware. read() returns level[], which
// write() and pwm() also set; tests seed it to fake an input.
struct FakePins {
    int32_t level[256] = {};
    uint32_t freq[256] = {};
    uint32_t calls = 0;
    int32_t levelAtMode[256] = {};  // level a pin is driven to when setMode(Output) runs, as the esp32 HAL does

    static FakePins& self(void* c) { return *static_cast<FakePins*>(c); }
    static void setMode(void* c, uint8_t p, iot::PinMode m) {
        ++self(c).calls;
        if (m == iot::PinMode::Output) self(c).levelAtMode[p] = self(c).level[p];
    }
    static void write(void* c, uint8_t p, uint8_t v) { ++self(c).calls; self(c).level[p] = v; }
    static int32_t read(void* c, uint8_t p, iot::PinMode) { ++self(c).calls; return self(c).level[p]; }
    static void pwm(void* c, uint8_t p, uint16_t duty, uint32_t f) {
        ++self(c).calls;
        self(c).level[p] = duty;
        if (f != 0) self(c).freq[p] = f;
    }
    iot::PinHal hal() { return iot::PinHal{this, setMode, write, read, pwm}; }
};

// Millisecond clock, watchdog/restart counters, task clock and heap figures for the runtime tests.
struct FakeSys {
    uint32_t ms = 0;
    uint32_t us = 0;
    uint32_t usStep = 0;  // each micros() call advances by this: simulates slow tasks, and a job's d op needs it above 0
    uint32_t feeds = 0;
    uint32_t restarts = 0;
    uint8_t nextByte = 0;  // randomBytes counts up, so every ULID differs
    iot::MemReport mem{40000, 30000, 20000, 0};
    int32_t rssi = -61;
    uint32_t depth = 0;   // the runtime's lock: held when above 0
    uint32_t nested = 0;  // a lock while held, or an unlock while free: both are bugs
    uint32_t locks = 0;

    iot::SysHal hal() {
        return iot::SysHal{this,
                           [](void* c) { return static_cast<FakeSys*>(c)->ms; },
                           [](void* c) { ++static_cast<FakeSys*>(c)->feeds; },
                           [](void* c) { ++static_cast<FakeSys*>(c)->restarts; },
                           [](void* c, uint8_t* out, size_t n) {
                               FakeSys* s = static_cast<FakeSys*>(c);
                               for (size_t i = 0; i < n; ++i) {
                                   out[i] = s->nextByte++;
                               }
                           },
                           [](void* c) {
                               FakeSys* s = static_cast<FakeSys*>(c);
                               s->us += s->usStep;  // each call advances: simulates slow tasks
                               return s->us;
                           },
                           [](void* c, iot::MemReport& out) { out = static_cast<FakeSys*>(c)->mem; },
                           [](void* c) { return static_cast<FakeSys*>(c)->rssi; },
                           30000,
                           [](void* c) {
                               FakeSys* s = static_cast<FakeSys*>(c);
                               s->nested += s->depth != 0U ? 1U : 0U;
                               ++s->depth;
                               ++s->locks;
                           },
                           [](void* c) {
                               FakeSys* s = static_cast<FakeSys*>(c);
                               if (s->depth == 0U) {
                                   ++s->nested;
                               } else {
                                   --s->depth;
                               }
                           }};
    }
};

// Records every envelope the runtime sends. fail makes send() refuse.
struct FakeLink {
    bool up = false;
    bool fail = false;
    std::vector<std::string> sent;
    const uint32_t* lockDepth = nullptr;  // FakeSys::depth: a send while it is above 0 counts in sentLocked
    uint32_t sentLocked = 0;

    iot::Link hal() {
        return iot::Link{this, [](void* c) { return static_cast<FakeLink*>(c)->up; },
                         [](void* c, const char* data, size_t len) {
                             FakeLink* l = static_cast<FakeLink*>(c);
                             if (l->lockDepth != nullptr && *l->lockDepth > 0U) {
                                 ++l->sentLocked;
                             }
                             if (l->fail) {
                                 return false;
                             }
                             l->sent.emplace_back(data, len);
                             return true;
                         }};
    }
};

// A bus of chips. chips[addr] is what every read returns from its start, then zeros; writes do not change it.
// An address not in chips answers Nack. busErrorAt is the probe/write/read call (counted from 0) that fails
// with BusError; -1 means never. log records each write as "w<addr>:<HEX>" plus "+stop" and each read as "r<addr>:<len>".
struct FakeI2c {
    std::map<uint8_t, std::vector<uint8_t>> chips;
    bool beginOk = true;
    int32_t busErrorAt = -1;
    int32_t calls = 0;
    uint32_t begins = 0;
    uint32_t ends = 0;
    uint8_t lastSda = 0;
    uint8_t lastScl = 0;
    uint32_t lastHz = 0;
    std::string log;

    static FakeI2c& self(void* c) { return *static_cast<FakeI2c*>(c); }
    bool fails() { return calls++ == busErrorAt; }
    iot::I2cResult answer(uint8_t addr) const {
        return chips.count(addr) != 0U ? iot::I2cResult::Ok : iot::I2cResult::Nack;
    }
    static bool begin(void* c, uint8_t sdaPin, uint8_t sclPin, uint32_t freq) {
        FakeI2c& f = self(c);
        ++f.begins;
        f.lastSda = sdaPin;
        f.lastScl = sclPin;
        f.lastHz = freq;
        return f.beginOk;
    }
    static void end(void* c) { ++self(c).ends; }
    static iot::I2cResult probe(void* c, uint8_t addr) {
        FakeI2c& f = self(c);
        return f.fails() ? iot::I2cResult::BusError : f.answer(addr);
    }
    static iot::I2cResult write(void* c, uint8_t addr, const uint8_t* data, size_t len, bool stop) {
        static const char kHex[] = "0123456789ABCDEF";
        FakeI2c& f = self(c);
        f.log += "w" + std::to_string(addr) + ":";
        for (size_t i = 0; i < len; ++i) {
            f.log += kHex[data[i] >> 4];
            f.log += kHex[data[i] & 0x0F];
        }
        f.log += stop ? "+stop " : " ";
        return f.fails() ? iot::I2cResult::BusError : f.answer(addr);
    }
    static iot::I2cResult read(void* c, uint8_t addr, uint8_t* out, size_t len) {
        FakeI2c& f = self(c);
        f.log += "r" + std::to_string(addr) + ":" + std::to_string(len) + " ";
        if (f.fails()) return iot::I2cResult::BusError;
        const auto chip = f.chips.find(addr);
        if (chip == f.chips.end()) return iot::I2cResult::Nack;
        for (size_t i = 0; i < len; ++i) {
            out[i] = i < chip->second.size() ? chip->second[i] : static_cast<uint8_t>(0);
        }
        return iot::I2cResult::Ok;
    }
    iot::I2cHal hal() { return iot::I2cHal{this, begin, end, probe, write, read}; }
};

// LoopStore over a vector. fail makes save return false and keep the old record.
struct FakeLoopStore {
    std::vector<uint8_t> data;
    bool fail = false;
    bool failLoad = false;  // load returns false, as after a failed flash write
    uint32_t saves = 0;

    iot::LoopStore hal() {
        return iot::LoopStore{this,
                              [](void* c, uint8_t* out, size_t cap, size_t& len) {
                                  const FakeLoopStore* s = static_cast<FakeLoopStore*>(c);
                                  if (s->failLoad || s->data.empty() || s->data.size() > cap) {
                                      return false;
                                  }
                                  memcpy(out, s->data.data(), s->data.size());
                                  len = s->data.size();
                                  return true;
                              },
                              [](void* c, const uint8_t* rec, size_t n) {
                                  FakeLoopStore* s = static_cast<FakeLoopStore*>(c);
                                  if (s->fail) {
                                      return false;
                                  }
                                  s->data.assign(rec, rec + n);
                                  ++s->saves;
                                  return true;
                              }};
    }
};

}  // namespace testsupport
