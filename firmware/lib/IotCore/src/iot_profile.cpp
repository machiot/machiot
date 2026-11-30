#include "iot_profile.h"

#include <string.h>

#include "iot_assert.h"
#include "iot_board_profiles.h"

namespace iot {

namespace {
const char* const kModeNames[kPinModeCount] = {"input", "input_pullup", "input_pulldown", "output", "adc", "pwm"};
constexpr size_t kProfileCount = sizeof kAllProfiles / sizeof kAllProfiles[0];
}  // namespace

bool parsePinMode(const char* s, PinMode& out) {
    IOT_ASSERT(kModeNames[kPinModeCount - 1] != nullptr);
    if (s == nullptr) {
        return false;
    }
    for (uint8_t i = 0; i < kPinModeCount; ++i) {
        if (strcmp(s, kModeNames[i]) == 0) {
            out = static_cast<PinMode>(i);
            return true;
        }
    }
    return false;
}

const char* toString(PinMode m) {
    const uint8_t i = static_cast<uint8_t>(m);
    IOT_ASSERT(i < kPinModeCount);
    return i < kPinModeCount ? kModeNames[i] : "";
}

int16_t BoardProfile::pinIndex(int64_t p) const {
    IOT_ASSERT(pins != nullptr);
    IOT_ASSERT(pinCount <= kMaxPins);
    for (uint8_t i = 0; i < pinCount && i < kMaxPins; ++i) {
        if (pins[i].p == p) {
            return i;
        }
    }
    return -1;
}

int16_t BoardProfile::taskIndex(const char* name, size_t len) const {
    IOT_ASSERT(name != nullptr);
    IOT_ASSERT(taskCount <= kMaxProfileTasks);
    for (uint8_t i = 0; name != nullptr && i < taskCount && i < kMaxProfileTasks; ++i) {
        if (strlen(tasks[i].name) == len && strncmp(tasks[i].name, name, len) == 0) {
            return i;
        }
    }
    return -1;
}

bool BoardProfile::i2cAllows(int64_t sda, int64_t scl, int64_t hz) const {
    bool pair = false;
    for (uint8_t i = 0; i < i2cPinCount; ++i) {
        pair = pair || (i2cPins[i].sda == sda && i2cPins[i].scl == scl);
    }
    bool speed = false;
    for (uint8_t i = 0; i < i2cHzCount; ++i) {
        speed = speed || i2cHz[i] == hz;
    }
    return pair && speed;
}

const BoardProfile* findProfile(const char* id) {
    IOT_ASSERT(id != nullptr);
    IOT_ASSERT(kProfileCount > 0);
    for (size_t i = 0; id != nullptr && i < kProfileCount; ++i) {
        if (strcmp(kAllProfiles[i]->id, id) == 0) {
            return kAllProfiles[i];
        }
    }
    return nullptr;
}

}  // namespace iot
