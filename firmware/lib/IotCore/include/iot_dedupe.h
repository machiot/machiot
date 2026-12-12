#pragma once
#include <stdint.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

class DedupeRing {
public:
    bool find(const char (&id)[kIdLen + 1], Ack& out) const;

    void remember(const char (&id)[kIdLen + 1], const Ack& ack);

private:
    struct Entry {
        uint8_t id[16];  // the ULID's 128 bits, not its 26 characters (32 entries: 384 bytes less)
        Ack ack;
    };
    Entry entries_[kDedupeSize] = {};
    uint8_t next_ = 0;
    uint8_t used_ = 0;
};

}
