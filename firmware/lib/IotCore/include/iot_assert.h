#pragma once
#include <stdint.h>

namespace iot {
// Called when an IOT_ASSERT fails. The HAL defines it on devices: log (debug
// builds), drive outputs to fail-safe, persist the fault, reboot. The native
// test suite defines it to count failures.
void assertFailed(const char* file, uint32_t line);
}  // namespace iot

// Stays enabled in release builds (coding standard rule 5).
#define IOT_ASSERT(cond) ((cond) ? static_cast<void>(0) : ::iot::assertFailed(__FILE__, __LINE__))
