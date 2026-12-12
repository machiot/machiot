#pragma once
#include <stdint.h>

namespace iot {
void assertFailed(const char* file, uint32_t line);
}

#define IOT_ASSERT(cond) ((cond) ? static_cast<void>(0) : ::iot::assertFailed(__FILE__, __LINE__))
