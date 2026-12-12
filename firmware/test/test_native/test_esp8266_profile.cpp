#include <unity.h>

#include <iot_board_profiles.h>

namespace {

void testEsp8266ProfileMatchesHal() {
    const iot::BoardProfile& p = iot::kEsp8266Nodemcu;
    TEST_ASSERT_EQUAL_UINT16(1023, p.adcMax);
    TEST_ASSERT_EQUAL_UINT32(100, p.pwmFreqMin);
    TEST_ASSERT_EQUAL_UINT32(40000, p.pwmFreqMax);
    TEST_ASSERT_EQUAL_UINT16(1024, p.maxEnvelope);
    const uint8_t adc = iot::modeBit(iot::PinMode::Adc);
    const uint8_t down = iot::modeBit(iot::PinMode::InputPulldown);
    const uint8_t up = iot::modeBit(iot::PinMode::InputPullup);
    const uint8_t pwm = iot::modeBit(iot::PinMode::Pwm);
    TEST_ASSERT_EQUAL_UINT8(18, p.pinCount);
    for (uint8_t i = 0; i < p.pinCount; ++i) {
        const iot::PinInfo& pin = p.pins[i];
        TEST_ASSERT_TRUE(pin.p <= 17);
        TEST_ASSERT_EQUAL(pin.p == 17, (pin.modes & adc) != 0);
        TEST_ASSERT_EQUAL(pin.p == 16, (pin.modes & down) != 0);
        if (pin.p == 16) {
            TEST_ASSERT_EQUAL_HEX8(0, pin.modes & (up | pwm));
        }
    }
}

}

void runEsp8266ProfileTests() { RUN_TEST(testEsp8266ProfileMatchesHal); }
