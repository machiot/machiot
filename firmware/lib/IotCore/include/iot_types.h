#pragma once
#include <stdint.h>

#include "iot_config.h"

namespace iot {

// Outcome of a fallible call. Callers must handle it (coding standard rule 7).
enum class [[nodiscard]] Result : uint8_t { Ok, Invalid, NoSpace, Frozen };

// Envelope "t" values (protocol §3).
enum class MsgType : uint8_t { Hello, State, Event, Telem, Stats, Cmd, Ack, I2c };

// event k (protocol §3.4).
enum class EventKind : uint8_t { Change, Threshold };

// One input event waiting to be sent: p is the board pin number, v the level or the ADC reading.
struct InputEvent {
    uint8_t p;
    int32_t v;
    EventKind k;
};

// Ack "s" values (protocol §3.8).
enum class AckStatus : uint8_t { Ok, Rejected, Expired, Error };

// Ack "r" values (protocol §3.8). None means no "r" field.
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
    Storage,   // error: the loop record did not commit
    TooManyJobs,  // the job reasons (protocol §3.2): only in state's i2c.jobs_err
    BadPeriod,
    BadOp,
    TooManyOps,
    ReadTooBig,
    WaitTooLong,
    RateTooHigh,
};

// Kind of the ack's "d.v" when hasValue is set.
enum class AckValue : uint8_t { Int, Bool, Groups };

// Metric groups (task-manager.md, hello.metrics). The index is the group's bit.
inline constexpr const char* kMetricGroups[] = {"task", "loop", "mem", "net", "health"};
constexpr uint8_t kMetricGroupCount = 5;
constexpr uint8_t kMaxGroupEcho = 10;  // group-list entries an Ack can echo (3 bits each in value)
static_assert(sizeof kMetricGroups / sizeof kMetricGroups[0] == kMetricGroupCount, "one name per group");

// Entry i of a packed group list is g + 1 in bits 3i..3i+2; 0 ends the list.
constexpr int32_t packGroup(int32_t packed, uint8_t i, uint8_t g) {
    return static_cast<int32_t>(static_cast<uint32_t>(packed) | ((g + 1U) << (3U * i)));
}

// JSON text of an ack's "d" that is not {"v": value}: the i2c results and {"op": i} (protocol §4.3).
// The Device owns it and adds 1 to gen each time it rewrites text.
struct AckDetail {
    uint32_t gen;
    char text[kAckDetailBytes];
};

// Result of one command. "d" is {"v": value} when hasValue is set, encoded by kind:
// Int as the number, Bool as true/false, Groups as the unpacked list of group names.
// Otherwise "d" is detail->text while detail->gen still equals gen.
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

    // nullptr when there is no detail or it was rewritten since (an old ack resent for a duplicate).
    const char* detailText() const { return detail != nullptr && detail->gen == gen ? detail->text : nullptr; }
};

constexpr bool operator==(const Ack& a, const Ack& b) {
    return a.status == b.status && a.reason == b.reason && a.hasValue == b.hasValue && a.value == b.value &&
           a.kind == b.kind && a.detail == b.detail && a.gen == b.gen;
}

// Sets out and returns true if s is exactly one of the protocol §3 type names.
bool parseMsgType(const char* s, MsgType& out);
const char* toString(MsgType t);
const char* toString(AckStatus s);
const char* toString(AckReason r);  // "" for None

}  // namespace iot
