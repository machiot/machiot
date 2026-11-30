// Compile-time checks on the generated loop opcode header (loopfmt/cheader.go).
#include "iot_loop_ops.h"

namespace {

using iot::loop::kOps;
using iot::loop::Limit;
using iot::loop::Op;
using iot::loop::PinUse;

constexpr uint8_t code(Op op) { return static_cast<uint8_t>(op); }

static_assert(sizeof(kOps) / sizeof(kOps[0]) == 36, "one entry per opcode, plus entry 0");
static_assert(!kOps[0].known, "opcode 0 is never valid");
static_assert(code(Op::EmitTelem) == 35 && kOps[code(Op::EmitTelem)].known, "last opcode");
static_assert(kOps[code(Op::And)].in == 2 && kOps[code(Op::And)].opt == 1, "AND takes 2 or 3 inputs");
static_assert(kOps[code(Op::TEdge)].pin == PinUse::DigitalIn && kOps[code(Op::TEdge)].limit == Limit::Triggers,
              "T_EDGE reads a pin and uses a watcher");

}  // namespace
