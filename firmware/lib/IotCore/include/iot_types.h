#pragma once
#include <stdint.h>

#include "iot_config.h"

namespace iot {

enum class [[nodiscard]] Result : uint8_t { Ok, Invalid, NoSpace, Frozen };

enum class MsgType : uint8_t { Hello, State, Event, Telem, Stats, Cmd, Ack, I2c };

enum class EventKind : uint8_t { Change, Threshold };

struct InputEvent {
    uint8_t p;
    int32_t v;
    EventKind k;
};

enum class AckStatus : uint8_t { Ok, Rejected, Expired, Error };

enum class AckReason : uint8_t {
    None,
    Unsupported,
    ReservedPin,
    InputOnly,
    OutOfRange,
    Invalid,
    Busy,
    UnsupportedVersion,
    Nack,
    BusError,
    Storage,
    TooManyJobs,
    BadPeriod,
    BadOp,
    TooManyOps,
    ReadTooBig,
    WaitTooLong,
    RateTooHigh,
};

enum class AckValue : uint8_t { Int, Bool, Groups };

inline constexpr const char* kMetricGroups[] = {"task", "loop", "mem", "net", "health"};
constexpr uint8_t kMetricGroupCount = 5;
constexpr uint8_t kMaxGroupEcho = 10;
static_assert(sizeof kMetricGroups / sizeof kMetricGroups[0] == kMetricGroupCount, "one name per group");

constexpr int32_t packGroup(int32_t packed, uint8_t i, uint8_t g) {
    return static_cast<int32_t>(static_cast<uint32_t>(packed) | ((g + 1U) << (3U * i)));
}

struct AckDetail {
    uint32_t gen;
    char text[kAckDetailBytes];
};

struct Ack {
    AckStatus status;
    AckReason reason;
    bool hasValue;
    int32_t value;
    AckValue kind;
    const AckDetail* detail;
    uint32_t gen;

    static constexpr Ack ok() { return {AckStatus::Ok, AckReason::None, false, 0, AckValue::Int, nullptr, 0U}; }
    static constexpr Ack okValue(int32_t v) {
        return {AckStatus::Ok, AckReason::None, true, v, AckValue::Int, nullptr, 0U};
    }
    static constexpr Ack okBool(bool b) {
        return {AckStatus::Ok, AckReason::None, true, b ? 1 : 0, AckValue::Bool, nullptr, 0U};
    }
    static constexpr Ack okGroups(int32_t packed) {
        return {AckStatus::Ok, AckReason::None, true, packed, AckValue::Groups, nullptr, 0U};
    }
    static constexpr Ack rejected(AckReason r) { return {AckStatus::Rejected, r, false, 0, AckValue::Int, nullptr, 0U}; }
    static constexpr Ack expired() { return {AckStatus::Expired, AckReason::None, false, 0, AckValue::Int, nullptr, 0U}; }
    static Ack okDetail(const AckDetail& d) { return {AckStatus::Ok, AckReason::None, false, 0, AckValue::Int, &d, d.gen}; }
    static Ack error(AckReason r, const AckDetail& d) { return {AckStatus::Error, r, false, 0, AckValue::Int, &d, d.gen}; }
    static Ack rejectedDetail(AckReason r, const AckDetail& d) {
        return {AckStatus::Rejected, r, false, 0, AckValue::Int, &d, d.gen};
    }
    static constexpr Ack failed(AckReason r) { return {AckStatus::Error, r, false, 0, AckValue::Int, nullptr, 0U}; }

    const char* detailText() const { return detail != nullptr && detail->gen == gen ? detail->text : nullptr; }
};

constexpr bool operator==(const Ack& a, const Ack& b) {
    return a.status == b.status && a.reason == b.reason && a.hasValue == b.hasValue && a.value == b.value &&
           a.kind == b.kind && a.detail == b.detail && a.gen == b.gen;
}

bool parseMsgType(const char* s, MsgType& out);
const char* toString(MsgType t);
const char* toString(AckStatus s);
const char* toString(AckReason r);

}
