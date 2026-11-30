#include <unity.h>

#include <iot_board_profiles.h>

namespace {

// What IotHalEsp8266 assumes about profiles/esp8266-nodemcu.json. A profile change that breaks
// one of these needs a HAL change as well.
void testEsp8266ProfileMatchesHal() {
    const iot::BoardProfile& p = iot::kEsp8266Nodemcu;
    TEST_ASSERT_EQUAL_UINT16(1023, p.adcMax);        // analogRead(A0), 10 bit
    TEST_ASSERT_EQUAL_UINT32(100, p.pwmFreqMin);     // analogWriteFreq range
    TEST_ASSERT_EQUAL_UINT32(40000, p.pwmFreqMax);
    TEST_ASSERT_EQUAL_UINT16(2048, p.maxEnvelope);   // IOT_MAX_ENVELOPE_BYTES in [esp8266]
    const uint8_t adc = iot::modeBit(iot::PinMode::Adc);
    const uint8_t down = iot::modeBit(iot::PinMode::InputPulldown);
    const uint8_t up = iot::modeBit(iot::PinMode::InputPullup);
    const uint8_t pwm = iot::modeBit(iot::PinMode::Pwm);
    TEST_ASSERT_EQUAL_UINT8(18, p.pinCount);
    for (uint8_t i = 0; i < p.pinCount; ++i) {
        const iot::PinInfo& pin = p.pins[i];
        TEST_ASSERT_TRUE(pin.p <= 17);                                // kGpioCount 18
        TEST_ASSERT_EQUAL(pin.p == 17, (pin.modes & adc) != 0);       // only A0 is analog
        TEST_ASSERT_EQUAL(pin.p == 16, (pin.modes & down) != 0);      // INPUT_PULLDOWN_16
        if (pin.p == 16) {
            TEST_ASSERT_EQUAL_HEX8(0, pin.modes & (up | pwm));        // no pull-up, no PWM
        }
    }
}

}  // namespace

void runEsp8266ProfileTests() { RUN_TEST(testEsp8266ProfileMatchesHal); }
