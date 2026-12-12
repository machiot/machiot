#pragma once
#include <stddef.h>
#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_config.h"
#include "iot_pool.h"
#include "iot_types.h"

namespace iot {

enum class [[nodiscard]] DecodeStatus : uint8_t { Ok, Malformed, TooLarge };
const char* toString(DecodeStatus s);

struct Envelope {
    int32_t version;
    char id[kIdLen + 1];
    MsgType type;
    int64_t ts;
    uint32_t seq;
    bool hasExp;
    int64_t exp;
    ArduinoJson::JsonObjectConst body;
};

struct OutHeader {
    const char* id;
    int64_t ts;
    uint32_t seq;
};

class Codec {
public:
    Codec() : doc_(&pool_) {}
    Codec(const Codec&) = delete;
    Codec& operator=(const Codec&) = delete;

    DecodeStatus decode(const char* data, size_t len, Envelope& out);

    [[nodiscard]] Result encodeAck(const OutHeader& h, const char* ref, const Ack& ack, char* out, size_t cap,
                                   size_t& written);

    uint32_t poolFailures() const { return pool_.failures(); }

private:
    FixedPool<kJsonPoolBytes> pool_;
    ArduinoJson::JsonDocument doc_;
};

}
