#include "iot_loop.h"

namespace iot {
namespace loop {

const char* toString(Reason r) {
    switch (r) {
        case Reason::Ok:
            return "ok";
        case Reason::Invalid:
            return "invalid";
        case Reason::Unsupported:
            return "unsupported";
        case Reason::ReservedPin:
            return "reserved_pin";
        case Reason::InputOnly:
            return "input_only";
        case Reason::OutOfRange:
            return "out_of_range";
    }
    return "invalid";
}

bool pinModeOf(const Node& nd, PinMode& out) {
    if (nd.op >= kOpCount) return false;
    const uint8_t pull = static_cast<uint8_t>(nd.flags & kFlagPullMask);
    switch (kOps[nd.op].pin) {
        case PinUse::DigitalIn:
            out = pull == kFlagPullUp     ? PinMode::InputPullup
                  : pull == kFlagPullDown ? PinMode::InputPulldown
                                          : PinMode::Input;
            return true;
        case PinUse::AnalogIn:
            out = PinMode::Adc;
            return true;
        case PinUse::DigitalOut:
            out = PinMode::Output;
            return true;
        case PinUse::PwmOut:
            out = PinMode::Pwm;
            return true;
        case PinUse::None:
            break;
    }
    return false;
}

}  // namespace loop
}  // namespace iot
