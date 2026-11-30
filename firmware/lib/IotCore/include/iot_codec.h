#pragma once
#include <stddef.h>
#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_config.h"
#include "iot_pool.h"
#include "iot_types.h"

namespace iot {

enum class [[nodiscard]] DecodeStatus : uint8_t { Ok, Malformed, TooLarge };
const char* toString(DecodeStatus s);  // "ok", "malformed", "too_large"

// A decoded envelope (protocol §2). body points into the Codec's document and
// is valid only until the next call on that Codec.
struct Envelope {
    int32_t version;
    char id[kIdLen + 1];
    MsgType type;
    int64_t ts;
    uint32_t seq;
    bool hasExp;
    int64_t exp;  // 0 when hasExp is false
    ArduinoJson::JsonObjectConst body;
};

// Header fields of an envelope this device sends. id must be a ULID.
struct OutHeader {
    const char* id;
    int64_t ts;
    uint32_t seq;
};

// JSON codec (ADR 0014) on a fixed pool. One decode or encode at a time.
class Codec {
public:
    Codec() : doc_(&pool_) {}
    Codec(const Codec&) = delete;
    Codec& operator=(const Codec&) = delete;

    // Decodes and validates one envelope header; data need not be NUL-terminated.
    DecodeStatus decode(const char* data, size_t len, Envelope& out);

    // Writes the ack for command ref into out, NUL-terminated, and sets written.
    // NoSpace if it needs cap or more bytes, or more than kMaxEnvelopeBytes.
    // Invalidates the body of the last decoded Envelope.
    [[nodiscard]] Result encodeAck(const OutHeader& h, const char* ref, const Ack& ack, char* out, size_t cap,
                                   size_t& written);

    uint32_t poolFailures() const { return pool_.failures(); }

private:
    FixedPool<kJsonPoolBytes> pool_;  // declared before doc_, which uses it
    ArduinoJson::JsonDocument doc_;
};

}  // namespace iot
