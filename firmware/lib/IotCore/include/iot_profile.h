#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"

namespace iot {

// Protocol §5.1. Order matches the mode bits written by profiles/cheader.go.
enum class PinMode : uint8_t { Input, InputPullup, InputPulldown, Output, Adc, Pwm };
constexpr uint8_t kPinModeCount = 6;
constexpr uint8_t modeBit(PinMode m) { return static_cast<uint8_t>(1U << static_cast<uint8_t>(m)); }
bool parsePinMode(const char* s, PinMode& out);  // false for null or an unknown spelling
const char* toString(PinMode m);

// Capability bits, same order as capBits in profiles/cheader.go.
constexpr uint8_t kCapGpio = 0x01;
constexpr uint8_t kCapAdc = 0x02;
constexpr uint8_t kCapPwm = 0x04;
constexpr uint8_t kCapOta = 0x08;
constexpr uint8_t kCapTaskman = 0x10;
constexpr uint8_t kCapI2c = 0x20;
constexpr uint8_t kCapLoop = 0x40;  // hello reports it once the loop runtime exists

// The caps this build kept. OTA is never left out: it is the way to another image.
constexpr uint8_t buildCaps(bool pins, bool taskman, bool i2c, bool loop) {
    return static_cast<uint8_t>(kCapOta | (pins ? (kCapGpio | kCapAdc | kCapPwm) : 0U) |
                                (taskman ? kCapTaskman : 0U) | (i2c ? kCapI2c : 0U) | (loop ? kCapLoop : 0U));
}
constexpr uint8_t kBuildCaps = buildCaps(kFeaturePins, kFeatureTaskman, kFeatureI2c, kFeatureLoop);

struct PinInfo {
    uint8_t p;
    uint8_t modes;  // modeBit() values
    bool reserved;
    bool inputOnly;
};

struct TaskBounds {
    const char* name;
    uint32_t minMs;
    uint32_t maxMs;
};

// One allowed SDA/SCL pair of the board's I2C bus (profiles/*.json "i2c.pins").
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
    const PinInfo* pins;  // sorted by p
    uint8_t pinCount;
    const TaskBounds* tasks;  // sorted by name
    uint8_t taskCount;
    const I2cPins* i2cPins;  // nullptr and 0 counts on a board without the i2c cap
    uint8_t i2cPinCount;
    const uint32_t* i2cHz;  // allowed bus speeds
    uint8_t i2cHzCount;
    uint8_t i2cMaxXfer;  // most bytes in one write or read op

    // The profile has the cap and this build kept it. A constant cap folds to false when the build left it out.
    bool hasCap(uint8_t cap) const { return (caps & kBuildCaps & cap) != 0; }
    int16_t pinIndex(int64_t p) const;                      // index into pins, or -1
    int16_t taskIndex(const char* name, size_t len) const;  // index into tasks for name[0, len), or -1
    bool i2cAllows(int64_t sda, int64_t scl, int64_t hz) const;  // profiles.I2C.Allows
};

const BoardProfile* findProfile(const char* id);  // a generated profile, or nullptr

}  // namespace iot
