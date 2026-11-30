#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_loop_ops.h"
#include "iot_profile.h"

namespace iot {
namespace loop {

// One node record (see docs/loop.md, Node table). Node i writes slot i; unused inputs are kUnused.
struct Node {
    uint8_t op;
    uint8_t flags;
    uint8_t in[3];
    int32_t p[2];
};

// loop.put rejection reasons (protocol §4); Ok when there is none.
enum class Reason : uint8_t { Ok, Invalid, Unsupported, ReservedPin, InputOnly, OutOfRange };
const char* toString(Reason r);  // "ok", "invalid", "unsupported", "reserved_pin", "input_only", "out_of_range"

constexpr uint8_t kOpCount = static_cast<uint8_t>(sizeof(kOps) / sizeof(kOps[0]));

// The two int16 halves of a packed parameter (MAP ranges, PARAM min and max).
constexpr int16_t lo16(int32_t p) { return static_cast<int16_t>(static_cast<uint32_t>(p) & 0xFFFFU); }
constexpr int16_t hi16(int32_t p) { return static_cast<int16_t>(static_cast<uint32_t>(p) >> 16U); }

// The pin.mode nd needs on the pin in p[0]. False when the node uses no pin.
bool pinModeOf(const Node& nd, PinMode& out);

}  // namespace loop
}  // namespace iot
