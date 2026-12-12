#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"

namespace iot {

enum class PinMode : uint8_t { Input, InputPullup, InputPulldown, Output, Adc, Pwm };
constexpr uint8_t kPinModeCount = 6;
constexpr uint8_t modeBit(PinMode m) { return static_cast<uint8_t>(1U << static_cast<uint8_t>(m)); }
bool parsePinMode(const char* s, PinMode& out);
const char* toString(PinMode m);

constexpr uint8_t kCapGpio = 0x01;
constexpr uint8_t kCapAdc = 0x02;
constexpr uint8_t kCapPwm = 0x04;
constexpr uint8_t kCapOta = 0x08;
constexpr uint8_t kCapTaskman = 0x10;
constexpr uint8_t kCapI2c = 0x20;
constexpr uint8_t kCapLoop = 0x40;

constexpr uint8_t buildCaps(bool pins, bool taskman, bool i2c, bool loop) {
    return static_cast<uint8_t>(kCapOta | (pins ? (kCapGpio | kCapAdc | kCapPwm) : 0U) |
                                (taskman ? kCapTaskman : 0U) | (i2c ? kCapI2c : 0U) | (loop ? kCapLoop : 0U));
}
constexpr uint8_t kBuildCaps = buildCaps(kFeaturePins, kFeatureTaskman, kFeatureI2c, kFeatureLoop);

struct PinInfo {
    uint8_t p;
    uint8_t modes;
    bool reserved;
    bool inputOnly;
};

struct TaskBounds {
    const char* name;
    uint32_t minMs;
    uint32_t maxMs;
};

struct I2cPins {
    uint8_t sda;
    uint8_t scl;
};

struct BoardProfile {
    const char* id;
    uint8_t caps;
    uint16_t adcMax;
    uint32_t pwmFreqMin;
    uint32_t pwmFreqMax;
    uint16_t maxEnvelope;
    const PinInfo* pins;
    uint8_t pinCount;
    const TaskBounds* tasks;
    uint8_t taskCount;
    const I2cPins* i2cPins;
    uint8_t i2cPinCount;
    const uint32_t* i2cHz;
    uint8_t i2cHzCount;
    uint8_t i2cMaxXfer;

    bool hasCap(uint8_t cap) const { return (caps & kBuildCaps & cap) != 0; }
    int16_t pinIndex(int64_t p) const;
    int16_t taskIndex(const char* name, size_t len) const;
    bool i2cAllows(int64_t sda, int64_t scl, int64_t hz) const;
};

const BoardProfile* findProfile(const char* id);

}
