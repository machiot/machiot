#include "iot_loop_store.h"

#include "iot_assert.h"

namespace iot {
namespace {

// No storage: the loop stays stopped (a Runtime without a store never runs the device loop) and every
// commit fails, so loop.run and loop.stop ack error storage.
bool noLoad(void*, uint8_t* out, size_t cap, size_t& len) {
    if (cap < kStopRecordBytes) {
        return false;
    }
    len = encodeStop(true, out);
    return true;
}
bool noSave(void*, const uint8_t*, size_t) { return false; }

}  // namespace

const LoopStore kNoLoopStore = {nullptr, noLoad, noSave};

size_t encodeStop(bool stopped, uint8_t* rec) {
    IOT_ASSERT(rec != nullptr);
    rec[0] = 'L';
    rec[1] = 'S';
    rec[2] = static_cast<uint8_t>(stopped ? 1U : 0U);
    return kStopRecordBytes;
}

bool loopStopped(const LoopStore& s) {
    IOT_ASSERT(s.load != nullptr);
    uint8_t rec[kStopRecordBytes] = {};
    size_t n = 0;
    return s.load(s.ctx, rec, sizeof rec, n) && n == kStopRecordBytes && rec[0] == 'L' && rec[1] == 'S' &&
           rec[2] == 1U;
}

}  // namespace iot
