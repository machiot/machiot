#pragma once
#include <stdint.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

// Acks of the last kDedupeSize commands this device executed (protocol §6.2).
// A repeated command id gets its original ack back and is not run again.
class DedupeRing {
public:
    // True, with the original ack in out, when id was remembered.
    bool find(const char (&id)[kIdLen + 1], Ack& out) const;

    // Remembers ack for id (a ULID); replaces the oldest entry when full.
    void remember(const char (&id)[kIdLen + 1], const Ack& ack);

private:
    struct Entry {
        char id[kIdLen + 1];  // "" while the slot is unused
        Ack ack;
    };
    Entry entries_[kDedupeSize] = {};
    uint8_t next_ = 0;  // slot the next remember() writes
};

}  // namespace iot
