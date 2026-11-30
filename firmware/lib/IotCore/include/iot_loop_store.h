#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_loop.h"

namespace iot {

// Where the stop record lives: ESP32 NVS, the ESP8266 raw flash sector.
// load: false when nothing is stored. save: true only once the record has committed.
struct LoopStore {
    void* ctx;
    bool (*load)(void* ctx, uint8_t* out, size_t cap, size_t& len);
    bool (*save)(void* ctx, const uint8_t* rec, size_t len);
};

// No storage: loads a stop record (the loop stays stopped); every commit fails (loop.run and loop.stop ack error storage).
extern const LoopStore kNoLoopStore;

// The stop record: "LS" then 1 when loop.stop ran, 0 after loop.run. Nothing stored
// means run, so a fresh flash runs its loop.
constexpr size_t kStopRecordBytes = 3;
size_t encodeStop(bool stopped, uint8_t* rec);
// True only when the store holds a stop record that says stopped.
bool loopStopped(const LoopStore& s);

}  // namespace iot
