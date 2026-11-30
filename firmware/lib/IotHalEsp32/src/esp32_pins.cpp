#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr uint8_t kPwmBits = 10;
constexpr uint32_t kPwmMax = (1U << kPwmBits) - 1U;
constexpr uint32_t kPwmDefaultHz = 1000;

Pins& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Pins*>(ctx);
}
}  // namespace

PinHal Pins::hal() { return PinHal{this, &Pins::setMode, &Pins::write, &Pins::read, &Pins::pwm}; }

bool Pins::attach(uint8_t pin, uint8_t& channel) {
    IOT_ASSERT(pin < kGpioCount);
    if (chanPlus1_[pin] != 0) {
        channel = static_cast<uint8_t>(chanPlus1_[pin] - 1U);
        return true;
    }
    for (uint8_t c = 0; c < kPwmChannels; ++c) {
        if ((usedChannels_ & (1U << c)) == 0U) {
            usedChannels_ = static_cast<uint16_t>(usedChannels_ | (1U << c));
            chanPlus1_[pin] = static_cast<uint8_t>(c + 1U);
            (void)ledcSetup(c, kPwmDefaultHz, kPwmBits);
            ledcAttachPin(pin, c);
            ledcWrite(c, 0);
            channel = c;
            return true;
        }
    }
    // ponytail: 16 LEDC channels, one per pin, no sharing. The ESP32 profile has fewer pwm pins;
    // share a channel per frequency if a board ever needs more.
    ++pwmFailures_;
    return false;
}

void Pins::release(uint8_t pin) {
    IOT_ASSERT(pin < kGpioCount);
    if (chanPlus1_[pin] == 0) {
        return;
    }
    const uint8_t c = static_cast<uint8_t>(chanPlus1_[pin] - 1U);
    IOT_ASSERT(c < kPwmChannels);
    ledcDetachPin(pin);
    usedChannels_ = static_cast<uint16_t>(usedChannels_ & ~(1U << c));
    chanPlus1_[pin] = 0;
}

void Pins::setMode(void* ctx, uint8_t pin, PinMode mode) {
    Pins& p = self(ctx);
    IOT_ASSERT(pin < kGpioCount);
    if (pin >= kGpioCount) {
        return;
    }
    if (mode != PinMode::Pwm) {
        p.release(pin);
    }
    uint8_t c = 0;
    switch (mode) {
        case PinMode::Input: pinMode(pin, INPUT); break;
        case PinMode::InputPullup: pinMode(pin, INPUT_PULLUP); break;
        case PinMode::InputPulldown: pinMode(pin, INPUT_PULLDOWN); break;
        case PinMode::Output:
            digitalWrite(pin, p.level_[pin]);  // the level first, so the pin does not glitch
            pinMode(pin, OUTPUT);
            break;
        case PinMode::Adc: pinMode(pin, ANALOG); break;
        case PinMode::Pwm: (void)p.attach(pin, c); break;
    }
}

void Pins::write(void* ctx, uint8_t pin, uint8_t level) {
    Pins& p = self(ctx);
    IOT_ASSERT(pin < kGpioCount && level <= 1U);
    if (pin >= kGpioCount) {
        return;
    }
    p.level_[pin] = static_cast<uint8_t>(level != 0U ? 1U : 0U);
    digitalWrite(pin, p.level_[pin]);
}

int32_t Pins::read(void* ctx, uint8_t pin, PinMode mode) {
    IOT_ASSERT(ctx != nullptr);
    IOT_ASSERT(pin < kGpioCount);
    if (mode == PinMode::Adc) {
        return static_cast<int32_t>(analogRead(pin));  // raw 12-bit, 0..4095
    }
    return digitalRead(pin) == HIGH ? 1 : 0;
}

void Pins::pwm(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz) {
    Pins& p = self(ctx);
    IOT_ASSERT(pin < kGpioCount && dutyPerMille <= 1000U);
    uint8_t c = 0;
    if (pin >= kGpioCount || !p.attach(pin, c)) {
        return;
    }
    // ponytail: LEDC 10-bit resolution has a frequency floor of about 76 Hz; a profile freq_min
    // below that is refused here and counted. Drop to 8-bit LEDC or software PWM if a board needs it.
    if (freqHz != 0U && ledcChangeFrequency(c, freqHz, kPwmBits) == 0U) {
        ++p.pwmFailures_;
        return;
    }
    ledcWrite(c, static_cast<uint32_t>(dutyPerMille) * kPwmMax / 1000U);
}

}  // namespace esp32
}  // namespace iot
