// A loop's I2C bus work (docs/loop.md "Running on the device"): reads before the scan, writes from the last one.
#pragma once

#include <stdint.h>

#include "iot_device.h"
#include "iot_loop_lib.h"

namespace iot {

// ponytail: 4 transactions keep a scan inside kLoopBudgetUs at 100 kHz; raise it with the bus speed if reads lag.
// The cap holds the budget only when transactions complete: a bus that hangs (no Wire timeout is set) can overrun
// kLoopBudgetUs and fault the loop to fail-safe; set a Wire timeout in the HAL if that shows on hardware.
constexpr uint8_t kLoopI2cPerScan = 4;

class LoopI2c {
public:
    LoopI2c(Device& device, const loop::Meta& meta) : device_(device), meta_(meta) {}

    // Loop (re)start: forgets every read and queued write. With I2C nodes and no running bus, starts the
    // bus on the profile's first SDA/SCL pair at 100 kHz (desired.i2c is not kept across a reboot).
    void start();
    // Before the scan: queued writes, then due reads, at most kLoopI2cPerScan transactions. A raw write
    // (I2C_DISP, up to ~3.3 ms) leaves room for one read only, and takes turns with pending I2C_WR writes.
    // A raw write the chip nacks is dropped and named in in.i2cNack. Sets in.value and in.ok for every I2C_RD node.
    void service(uint32_t nowMs, loop::Inputs& in);
    // After the scan: its I2C_WR changes, to write at the next service.
    void queue(const loop::ScanResult& r);

private:
    enum class Kind : uint8_t { Read, Write, Disp };

    struct Slot {
        uint8_t node;
        Kind kind;
        bool seen;     // read at least once (a read is due on the first service)
        bool pending;  // I2C_WR: want is not written yet
        bool ok;       // I2C_RD: the last read succeeded
        int32_t v;     // I2C_RD: the last good reading; I2C_WR: the value to write
        uint32_t last; // I2C_RD: when it was last read
        bool got;      // I2C_RD: read successfully in this service
    };

    I2cResult read(Slot& s);
    I2cResult write(const Slot& s);

    Device& device_;
    const loop::Meta& meta_;
    Slot slot_[loop::kMaxI2c] = {};
    uint8_t count_ = 0;
    uint8_t next_ = 0;   // the slot the next round of reads starts at
    uint8_t wnext_ = 0;  // the slot the next round of writes starts at
    loop::I2cRawWrite raw_ = {};
    bool rawPending_ = false;
    bool rawLast_ = false;  // the last service sent the raw write: pending I2C_WR writes go first in this one
};

}  // namespace iot
