#pragma once
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"

namespace iot {
namespace ulid {
bool isValid(const char* s, size_t len);

// The 128 bits a valid ULID encodes, big-endian; false (out unset) when s is not a valid ULID.
[[nodiscard]] bool decode(const char (&s)[kIdLen + 1], uint8_t (&out)[16]);

void encode(uint64_t unixMs, const uint8_t (&random)[10], char (&out)[kIdLen + 1]);
}
}
