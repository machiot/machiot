#include "iot_ulid.h"

#include "iot_assert.h"

namespace iot {
namespace ulid {
namespace {
constexpr char kAlphabet[] = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
constexpr size_t kTimeChars = 10;

bool isCrockford(char c) {
    for (size_t i = 0; i < 32; ++i) {
        if (kAlphabet[i] == c) {
            return true;
        }
    }
    return false;
}
}  // namespace

bool isValid(const char* s, size_t len) {
    IOT_ASSERT(s != nullptr || len == 0);
    if (s == nullptr || len != kIdLen || s[0] < '0' || s[0] > '7') {
        return false;
    }
    for (size_t i = 0; i < kIdLen; ++i) {
        if (!isCrockford(s[i])) {
            return false;
        }
    }
    return true;
}

void encode(uint64_t unixMs, const uint8_t (&random)[10], char (&out)[kIdLen + 1]) {
    IOT_ASSERT(unixMs < (1ULL << 48));
    uint64_t t = unixMs;
    for (size_t i = 0; i < kTimeChars; ++i) {  // 5 bits per character, last first
        out[kTimeChars - 1 - i] = kAlphabet[t & 31U];
        t >>= 5;
    }
    for (size_t i = 0; i < 16; ++i) {  // 80 bits read as a big-endian bit string
        const size_t bit = i * 5;
        const size_t byte = bit / 8;
        const uint32_t hi = random[byte];
        const uint32_t lo = (byte + 1 < 10) ? random[byte + 1] : 0U;
        const uint32_t window = (hi << 8) | lo;
        out[kTimeChars + i] = kAlphabet[(window >> (11 - bit % 8)) & 31U];
    }
    out[kIdLen] = '\0';
    IOT_ASSERT(isValid(out, kIdLen));
}

}  // namespace ulid
}  // namespace iot
