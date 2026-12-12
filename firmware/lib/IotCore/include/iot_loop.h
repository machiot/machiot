#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_loop_ops.h"
#include "iot_profile.h"

namespace iot {
namespace loop {

struct Node {
    uint8_t op;
    uint8_t flags;
    uint8_t in[3];
    int32_t p[2];
};

enum class Reason : uint8_t { Ok, Invalid, Unsupported, ReservedPin, InputOnly, OutOfRange };
const char* toString(Reason r);

constexpr uint8_t kOpCount = static_cast<uint8_t>(sizeof(kOps) / sizeof(kOps[0]));

constexpr int16_t lo16(int32_t p) { return static_cast<int16_t>(static_cast<uint32_t>(p) & 0xFFFFU); }
constexpr int16_t hi16(int32_t p) { return static_cast<int16_t>(static_cast<uint32_t>(p) >> 16U); }

bool pinModeOf(const Node& nd, PinMode& out);

}
}
