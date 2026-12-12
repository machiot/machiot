#include "iot_dedupe.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_ulid.h"

namespace iot {

bool DedupeRing::find(const char (&id)[kIdLen + 1], Ack& out) const {
    IOT_ASSERT(next_ < kDedupeSize);
    uint8_t key[16];
    if (!ulid::decode(id, key)) {
        return false;
    }
    for (uint8_t i = 0; i < used_; ++i) {
        if (memcmp(entries_[i].id, key, sizeof key) == 0) {
            out = entries_[i].ack;
            return true;
        }
    }
    return false;
}

void DedupeRing::remember(const char (&id)[kIdLen + 1], const Ack& ack) {
    IOT_ASSERT(next_ < kDedupeSize);
    Entry& e = entries_[next_];
    const bool valid = ulid::decode(id, e.id);
    IOT_ASSERT(valid);
    if (!valid) {
        return;
    }
    e.ack = ack;
    used_ = used_ < kDedupeSize ? static_cast<uint8_t>(used_ + 1U) : used_;
    next_ = static_cast<uint8_t>((next_ + 1U) % kDedupeSize);
}

}
