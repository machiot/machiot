#include "iot_codec.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_ulid.h"

using namespace ArduinoJson;

namespace iot {
namespace {

// Checks the protocol §2 header fields of root and copies them into out.
bool readHeader(JsonObjectConst root, Envelope& out) {
    IOT_ASSERT(!root.isNull());
    const JsonVariantConst id = root["id"];
    const JsonVariantConst t = root["t"];
    const JsonVariantConst exp = root["exp"];
    if (!root["v"].is<int32_t>() || !root["ts"].is<int64_t>() || !root["seq"].is<uint32_t>() ||
        !root["b"].is<JsonObjectConst>() || !id.is<const char*>() || !t.is<const char*>()) {
        return false;
    }
    const JsonString idStr = id.as<JsonString>();
    if (!ulid::isValid(idStr.c_str(), idStr.size()) || !parseMsgType(t.as<const char*>(), out.type)) {
        return false;
    }
    out.hasExp = !exp.isNull();
    if ((out.hasExp && !exp.is<int64_t>()) || (out.type == MsgType::Cmd && !out.hasExp)) {
        return false;
    }
    const int32_t version = root["v"].as<int32_t>();
    const uint32_t seq = root["seq"].as<uint32_t>();
    if (version < 1 || seq < 1) {  // parity with the server codec (json_codec.go)
        return false;
    }
    memcpy(out.id, idStr.c_str(), kIdLen);
    out.id[kIdLen] = '\0';
    out.version = version;
    out.ts = root["ts"].as<int64_t>();
    out.seq = seq;
    out.exp = out.hasExp ? exp.as<int64_t>() : 0;
    out.body = root["b"].as<JsonObjectConst>();
    IOT_ASSERT(!out.body.isNull());
    return true;
}

// d.v by the ack's value kind; a group list unpacks packGroup's 3-bit entries.
void putValue(JsonObject d, const Ack& ack) {
    IOT_ASSERT(ack.hasValue);
    if (ack.kind == AckValue::Int) {
        d["v"] = ack.value;
        return;
    }
    if (ack.kind == AckValue::Bool) {
        d["v"] = ack.value != 0;
        return;
    }
    JsonArray list = d["v"].to<JsonArray>();
    uint32_t bits = static_cast<uint32_t>(ack.value);
    for (uint8_t i = 0; i < kMaxGroupEcho && (bits & 7U) != 0U; ++i) {
        const uint32_t g = (bits & 7U) - 1U;
        IOT_ASSERT(g < kMetricGroupCount);
        if (g < kMetricGroupCount) {
            list.add(kMetricGroups[g]);
        }
        bits >>= 3U;
    }
    IOT_ASSERT(bits == 0U);
}

}  // namespace

const char* toString(DecodeStatus s) {
    switch (s) {
        case DecodeStatus::Ok: return "ok";
        case DecodeStatus::Malformed: return "malformed";
        case DecodeStatus::TooLarge: return "too_large";
    }
    IOT_ASSERT(false);
    return "";
}

DecodeStatus Codec::decode(const char* data, size_t len, Envelope& out) {
    IOT_ASSERT(data != nullptr || len == 0);
    if (data == nullptr || len == 0) {
        return DecodeStatus::Malformed;
    }
    if (len > kMaxEnvelopeBytes) {
        return DecodeStatus::TooLarge;
    }
    // The default nesting limit (10) bounds the parser's recursion (deviation D-007).
    const DeserializationError err = deserializeJson(doc_, data, len);
    if (err == DeserializationError::NoMemory) {
        return DecodeStatus::TooLarge;
    }
    if (err) {
        return DecodeStatus::Malformed;
    }
    const JsonObjectConst root = doc_.as<JsonObjectConst>();
    if (root.isNull() || !readHeader(root, out)) {
        return DecodeStatus::Malformed;
    }
    IOT_ASSERT(pool_.used() <= kJsonPoolBytes);
    return DecodeStatus::Ok;
}

Result Codec::encodeAck(const OutHeader& h, const char* ref, const Ack& ack, char* out, size_t cap,
                        size_t& written) {
    IOT_ASSERT(out != nullptr && h.id != nullptr && ref != nullptr);
    const bool needsReason = ack.status == AckStatus::Rejected || ack.status == AckStatus::Error;
    IOT_ASSERT(needsReason == (ack.reason != AckReason::None));  // protocol §3.8
    written = 0;
    if (out == nullptr || h.id == nullptr || ref == nullptr) {
        return Result::Invalid;
    }
    doc_.clear();
    doc_["v"] = 1;
    doc_["id"] = h.id;
    doc_["t"] = "ack";
    doc_["ts"] = h.ts;
    doc_["seq"] = h.seq;
    JsonObject b = doc_["b"].to<JsonObject>();
    b["ref"] = ref;
    b["s"] = toString(ack.status);
    if (needsReason) {
        b["r"] = toString(ack.reason);
    }
    if (ack.hasValue) {
        putValue(b["d"].to<JsonObject>(), ack);
    } else if (ack.detailText() != nullptr) {
        b["d"] = serialized(ack.detailText());  // the Device wrote it as JSON
    }
    const size_t n = measureJson(doc_);
    if (doc_.overflowed() || n >= cap || n > kMaxEnvelopeBytes) {
        return Result::NoSpace;
    }
    written = serializeJson(doc_, out, cap);
    IOT_ASSERT(written == n);
    return Result::Ok;
}

}  // namespace iot
