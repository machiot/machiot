#include <unity.h>

#include <iot_assert.h>

#include "support.h"

namespace {
uint32_t gAsserts = 0;
}

namespace iot {
void assertFailed(const char* file, uint32_t line) {
    (void)file;
    (void)line;
    ++gAsserts;
}
}

namespace testsupport {
uint32_t takeAsserts() {
    const uint32_t n = gAsserts;
    gAsserts = 0;
    return n;
}
}

void setUp() { gAsserts = 0; }
void tearDown() { TEST_ASSERT_EQUAL_UINT32_MESSAGE(0, gAsserts, "unexpected IOT_ASSERT failure"); }

void runTypesTests();
void runUlidTests();
void runPoolTests();
void runCodecTests();
void runDedupeTests();
void runDispatchTests();
void runVectorTests();
void runProfileTests();
void runDeviceTests();
void runSchedulerTests();
void runMessageTests();
void runRuntimeTests();
void runMqttTests();
void runProvisionTests();
void runEsp8266ProfileTests();
void runHttpTests();
void runOtaTests();
void runSamplerTests();
void runI2cTests();
void runLoopScanTests();
void runLoopStoreTests();
void runLoopRtTests();
void runLoopLibTests();
void runLoopI2cTests();

int main() {
    UNITY_BEGIN();
    runTypesTests();
    runUlidTests();
    runPoolTests();
    runCodecTests();
    runDedupeTests();
    runDispatchTests();
    runVectorTests();
    runProfileTests();
    runDeviceTests();
    runSchedulerTests();
    runMessageTests();
    runRuntimeTests();
    runMqttTests();
    runProvisionTests();
    runEsp8266ProfileTests();
    runHttpTests();
    runOtaTests();
    runSamplerTests();
    runI2cTests();
    runLoopScanTests();
    runLoopStoreTests();
    runLoopRtTests();
    runLoopLibTests();
    runLoopI2cTests();
    return UNITY_END();
}
