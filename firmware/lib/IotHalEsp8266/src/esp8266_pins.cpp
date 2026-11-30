#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

static_assert(kAdcPin == A0, "the nodemcu variant numbers A0 as 17");

namespace {
Pins& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Pins*>(ctx);
}
uint32_t pinBit(uint8_t pin) { return 1UL << pin; }
}  // namespace

PinHal Pins::hal() { return PinHal{this, &Pins::setMode, &Pins::write, &Pins::read, &Pins::pwm}; }

void Pins::setMode(void* ctx, uint8_t pin, PinMode mode) {
    Pins& p = self(ctx);
    IOT_ASSERT(pin < kGpioCount);
    if (pin >= kGpioCount) {
        return;
    }
    if (mode != PinMode::Pwm && (p.pwmPins_ & pinBit(pin)) != 0U) {
        analogWrite(pin, 0);  // stops the waveform
        p.pwmPins_ &= ~pinBit(pin);
    }
    switch (mode) {
        case PinMode::Input: pinMode(pin, INPUT); break;
        case PinMode::InputPullup: pinMode(pin, INPUT_PULLUP); break;
        case PinMode::InputPulldown:
            IOT_ASSERT(pin == 16);  // the profile allows it on GPIO16 only
            pinMode(pin, INPUT_PULLDOWN_16);
            break;
        case PinMode::Output:
            digitalWrite(pin, p.level_[pin]);  // the level first, so the pin does not glitch
            pinMode(pin, OUTPUT);
            break;
        case PinMode::Adc: IOT_ASSERT(pin == kAdcPin); break;  // A0 needs no setup
        case PinMode::Pwm:
            pinMode(pin, OUTPUT);
            analogWriteRange(kPwmRange);
            analogWrite(pin, 0);
            p.pwmPins_ |= pinBit(pin);
            break;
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
    if (pin >= kGpioCount) {
        return 0;
    }
    if (mode == PinMode::Adc) {
        return static_cast<int32_t>(analogRead(A0));  // raw 10-bit, 0..1023
    }
    return digitalRead(pin) == HIGH ? 1 : 0;
}

void Pins::pwm(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz) {
    Pins& p = self(ctx);
    IOT_ASSERT(pin < kGpioCount && dutyPerMille <= kPwmRange);
    if (pin >= kGpioCount) {
        return;
    }
    // ponytail: one PWM frequency for the whole chip, so the last pwm.set with freq wins for
    // every PWM pin. Per-pin frequencies would need a timer-based PWM library.
    if (freqHz != 0U && freqHz != p.freqHz_) {
        analogWriteFreq(freqHz);
        p.freqHz_ = freqHz;
    }
    analogWrite(pin, static_cast<int>(dutyPerMille));
}

}  // namespace esp8266
}  // namespace iot
