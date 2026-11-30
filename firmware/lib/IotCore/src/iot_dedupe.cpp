#include "iot_dedupe.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_ulid.h"

namespace iot {

bool DedupeRing::find(const char (&id)[kIdLen + 1], Ack& out) const {
    IOT_ASSERT(next_ < kDedupeSize);
    IOT_ASSERT(id[kIdLen] == '\0');
    for (const Entry& e : entries_) {  // bound: kDedupeSize
        // cppcheck-suppress useStlAlgorithm // bounded by kDedupeSize, find_if would need a lambda
        if (e.id[0] != '\0' && memcmp(e.id, id, kIdLen) == 0) {
            out = e.ack;
            return true;
        }
    }
    return false;
}

void DedupeRing::remember(const char (&id)[kIdLen + 1], const Ack& ack) {
    IOT_ASSERT(next_ < kDedupeSize);
    const bool valid = id[kIdLen] == '\0' && ulid::isValid(id, kIdLen);
    IOT_ASSERT(valid);
    if (!valid) {
        return;
    }
    Entry& e = entries_[next_];
    memcpy(e.id, id, kIdLen);
    e.id[kIdLen] = '\0';
    e.ack = ack;
    next_ = static_cast<uint8_t>((next_ + 1U) % kDedupeSize);
}

}  // namespace iot
