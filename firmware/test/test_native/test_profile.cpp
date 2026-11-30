#include <unity.h>

#include <iot_profile.h>

namespace {

void testFindsGeneratedProfiles() {
    TEST_ASSERT_NULL(iot::findProfile("no-such-board"));
    TEST_ASSERT_NOT_NULL(iot::findProfile("esp8266-nodemcu"));
    const iot::BoardProfile* p = iot::findProfile("esp32-devkit");
    TEST_ASSERT_NOT_NULL(p);
    TEST_ASSERT_TRUE(p->hasCap(iot::kCapOta) && p->hasCap(iot::kCapTaskman));
    TEST_ASSERT_EQUAL_UINT16(4095, p->adcMax);
    TEST_ASSERT_EQUAL_UINT32(40000, p->pwmFreqMax);
    const int16_t gpio6 = p->pinIndex(6);
    TEST_ASSERT_TRUE(gpio6 >= 0 && p->pins[gpio6].reserved);
    const int16_t gpio34 = p->pinIndex(34);
    TEST_ASSERT_TRUE(gpio34 >= 0 && p->pins[gpio34].inputOnly);
    TEST_ASSERT_EQUAL_HEX8(iot::modeBit(iot::PinMode::Input) | iot::modeBit(iot::PinMode::Adc), p->pins[gpio34].modes);
    TEST_ASSERT_EQUAL_INT16(-1, p->pinIndex(20));
    TEST_ASSERT_EQUAL_INT16(-1, p->pinIndex(-1));
    const int16_t t = p->taskIndex("telemetry", 9);
    TEST_ASSERT_TRUE(t >= 0);
    TEST_ASSERT_EQUAL_UINT32(1000, p->tasks[t].minMs);
    TEST_ASSERT_EQUAL_UINT32(3600000, p->tasks[t].maxMs);
    TEST_ASSERT_EQUAL_INT16(-1, p->taskIndex("telem", 5));
}

// The compiled features mask the profile's caps; OTA always stays.
void testBuildCapsMasksFeatures() {
    using iot::buildCaps;
    const uint8_t pinCaps = iot::kCapGpio | iot::kCapAdc | iot::kCapPwm;
    TEST_ASSERT_EQUAL_HEX8(iot::kCapOta, buildCaps(false, false, false, false));
    TEST_ASSERT_EQUAL_HEX8(iot::kCapOta | pinCaps, buildCaps(true, false, false, false));
    TEST_ASSERT_EQUAL_HEX8(iot::kCapOta | iot::kCapTaskman, buildCaps(false, true, false, false));
    TEST_ASSERT_EQUAL_HEX8(iot::kCapOta | iot::kCapI2c, buildCaps(false, false, true, false));
    TEST_ASSERT_EQUAL_HEX8(iot::kCapOta | iot::kCapLoop, buildCaps(false, false, false, true));
    TEST_ASSERT_EQUAL_HEX8(0x7F, buildCaps(true, true, true, true));
    // The native build keeps every feature, so hasCap is the profile's caps unchanged.
    TEST_ASSERT_EQUAL_HEX8(0x7F, iot::kBuildCaps);
}

void testHasCapIsMaskedByTheBuild() {
    iot::BoardProfile p{};
    p.caps = 0xFF;  // more than any build keeps
    TEST_ASSERT_TRUE(p.hasCap(iot::kCapOta));
    TEST_ASSERT_FALSE(p.hasCap(0x80));  // no feature owns this bit, so no build keeps it
    p.caps = 0;
    TEST_ASSERT_FALSE(p.hasCap(iot::kCapOta));  // the profile must have it too
}

void testPinModeNames() {
    for (uint8_t i = 0; i < iot::kPinModeCount; ++i) {
        iot::PinMode m = iot::PinMode::Input;
        TEST_ASSERT_TRUE(iot::parsePinMode(iot::toString(static_cast<iot::PinMode>(i)), m));
        TEST_ASSERT_EQUAL_UINT8(i, static_cast<uint8_t>(m));
    }
    iot::PinMode m = iot::PinMode::Input;
    TEST_ASSERT_FALSE(iot::parsePinMode("INPUT", m));  // case-sensitive
    TEST_ASSERT_FALSE(iot::parsePinMode("analog", m));
    TEST_ASSERT_FALSE(iot::parsePinMode(nullptr, m));
}

void testI2cProfileFields() {
    const iot::BoardProfile& esp32 = *iot::findProfile("esp32-devkit");
    const iot::BoardProfile& esp8266 = *iot::findProfile("esp8266-nodemcu");
    TEST_ASSERT_TRUE(esp32.i2cAllows(21, 22, 400000));
    TEST_ASSERT_TRUE(esp32.i2cAllows(21, 22, 100000));
    TEST_ASSERT_FALSE(esp32.i2cAllows(21, 22, 1000000));
    TEST_ASSERT_FALSE(esp32.i2cAllows(22, 21, 100000));  // SDA and SCL are not interchangeable
    TEST_ASSERT_FALSE(esp32.i2cAllows(4, 5, 100000));
    TEST_ASSERT_TRUE(esp8266.i2cAllows(4, 5, 100000));
    TEST_ASSERT_EQUAL_UINT8(128, esp32.i2cMaxXfer);
    TEST_ASSERT_EQUAL_UINT8(128, esp8266.i2cMaxXfer);
    iot::BoardProfile none = esp32;
    none.i2cPinCount = 0;
    TEST_ASSERT_FALSE(none.i2cAllows(21, 22, 400000));
}

}  // namespace

void runProfileTests() {
    RUN_TEST(testFindsGeneratedProfiles);
    RUN_TEST(testBuildCapsMasksFeatures);
    RUN_TEST(testHasCapIsMaskedByTheBuild);
    RUN_TEST(testPinModeNames);
    RUN_TEST(testI2cProfileFields);
}
