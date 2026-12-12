#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_loop.h"

namespace iot {

struct LoopStore {
    void* ctx;
    bool (*load)(void* ctx, uint8_t* out, size_t cap, size_t& len);
    bool (*save)(void* ctx, const uint8_t* rec, size_t len);
};

extern const LoopStore kNoLoopStore;

constexpr size_t kStopRecordBytes = 3;
size_t encodeStop(bool stopped, uint8_t* rec);
bool loopStopped(const LoopStore& s);

}
