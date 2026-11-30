#pragma once
// HTTP transport helpers with no vendor code (protocol §7.3). Board Http classes use these.
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"
#include "iot_mqtt.h"
#include "iot_types.h"

namespace iot {

constexpr size_t kMaxAuth = 7 + kIdLen + 1 + kMaxSecret;  // "Device " id ":" secret

// base without one trailing '/', then suffix. Invalid (and out empty) if longer than kMaxUrl.
[[nodiscard]] Result endpointUrl(const char* base, const char* suffix, char (&out)[kMaxUrl + 1]);

// Cuts a JSON array of objects, fed in chunks, into one inbox entry per object.
// The caller owns buf (at least kMaxEnvelopeBytes): a board shares it with its POST body buffer.
class ArraySplitter {
public:
    ArraySplitter(char* buf, size_t cap);
    void reset();
    void feed(const char* data, size_t len, Inbox& inbox);
    uint32_t dropped() const { return dropped_; }

private:
    void append(char c);
    void emit(Inbox& inbox);

    char* buf_;
    size_t cap_;
    size_t len_ = 0;
    uint32_t depth_ = 0;  // 0 outside the array, 1 inside it, 2+ inside an object
    bool inString_ = false;
    bool escape_ = false;
    bool overflow_ = false;
    uint32_t dropped_ = 0;
};

}  // namespace iot
