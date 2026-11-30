#pragma once
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"

namespace iot {
namespace ulid {
// True if s[0..len) is a canonical ULID: 26 upper-case Crockford base32
// characters, the first 0-7. Envelope IDs use this check (protocol §2).
bool isValid(const char* s, size_t len);

// Writes a ULID for unixMs (< 2^48) and 80 random bits, NUL-terminated.
void encode(uint64_t unixMs, const uint8_t (&random)[10], char (&out)[kIdLen + 1]);
}  // namespace ulid
}  // namespace iot
