#pragma once

#include <stdint.h>

#include "iot_device.h"
#include "iot_loop_lib.h"

namespace iot {

// ponytail: 4 transactions keep a scan inside kLoopBudgetUs at 100 kHz; raise it with the bus speed if reads lag.
constexpr uint8_t kLoopI2cPerScan = 4;

class LoopI2c {
public:
    LoopI2c(Device& device, const loop::Meta& meta) : device_(device), meta_(meta) {}

    void start();
    void service(uint32_t nowMs, loop::Inputs& in);
    void queue(const loop::ScanResult& r);

private:
    enum class Kind : uint8_t { Read, Write, Disp };

    struct Slot {
        uint8_t node;
        Kind kind;
        bool seen;
        bool pending;
        bool ok;
        int32_t v;
        uint32_t last;
        bool got;
    };

    I2cResult read(Slot& s);
    I2cResult write(const Slot& s);

    Device& device_;
    const loop::Meta& meta_;
    Slot slot_[loop::kMaxI2c] = {};
    uint8_t count_ = 0;
    uint8_t next_ = 0;
    uint8_t wnext_ = 0;
    loop::I2cRawWrite raw_ = {};
    bool rawPending_ = false;
    bool rawLast_ = false;
};

}
