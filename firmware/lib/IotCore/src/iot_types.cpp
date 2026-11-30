#include "iot_types.h"

#include <string.h>

#include "iot_assert.h"

namespace iot {
namespace {

struct TypeName {
    const char* name;
    MsgType type;
};

constexpr TypeName kTypeNames[] = {
    {"hello", MsgType::Hello}, {"state", MsgType::State}, {"event", MsgType::Event},
    {"telem", MsgType::Telem}, {"stats", MsgType::Stats}, {"cmd", MsgType::Cmd},
    {"ack", MsgType::Ack},     {"i2c", MsgType::I2c},
};

}  // namespace

bool parseMsgType(const char* s, MsgType& out) {
    IOT_ASSERT(s != nullptr);
    if (s == nullptr) {
        return false;
    }
    for (const TypeName& tn : kTypeNames) {  // bounded: 8 entries
        // cppcheck-suppress useStlAlgorithm // bounded 8-entry table, find_if would need a lambda
        if (strcmp(tn.name, s) == 0) {
            out = tn.type;
            return true;
        }
    }
    return false;
}

const char* toString(MsgType t) {
    for (const TypeName& tn : kTypeNames) {
        // cppcheck-suppress useStlAlgorithm // bounded 8-entry table, find_if would need a lambda
        if (tn.type == t) {
            return tn.name;
        }
    }
    IOT_ASSERT(false);  // every MsgType is in the table
    return "";
}

const char* toString(AckStatus s) {
    switch (s) {
        case AckStatus::Ok: return "ok";
        case AckStatus::Rejected: return "rejected";
        case AckStatus::Expired: return "expired";
        case AckStatus::Error: return "error";
    }
    IOT_ASSERT(false);
    return "";
}

const char* toString(AckReason r) {
    switch (r) {
        case AckReason::None: return "";
        case AckReason::Unsupported: return "unsupported";
        case AckReason::ReservedPin: return "reserved_pin";
        case AckReason::InputOnly: return "input_only";
        case AckReason::OutOfRange: return "out_of_range";
        case AckReason::Invalid: return "invalid";
        case AckReason::Busy: return "busy";
        case AckReason::UnsupportedVersion: return "unsupported_version";
        case AckReason::Nack: return "nack";
        case AckReason::BusError: return "bus_error";
        case AckReason::Storage: return "storage";
        case AckReason::TooManyJobs: return "too_many_jobs";
        case AckReason::BadPeriod: return "bad_period";
        case AckReason::BadOp: return "bad_op";
        case AckReason::TooManyOps: return "too_many_ops";
        case AckReason::ReadTooBig: return "read_too_big";
        case AckReason::WaitTooLong: return "wait_too_long";
        case AckReason::RateTooHigh: return "rate_too_high";
    }
    IOT_ASSERT(false);
    return "";
}

}  // namespace iot
