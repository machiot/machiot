#include "iot_ulid.h"

#include "iot_assert.h"

namespace iot {
namespace ulid {
namespace {
constexpr char kAlphabet[] = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
constexpr size_t kTimeChars = 10;

int8_t digit(char c) {
    for (size_t i = 0; i < 32; ++i) {
        if (kAlphabet[i] == c) {
            return static_cast<int8_t>(i);
        }
    }
    return -1;
}

bool isCrockford(char c) { return digit(c) >= 0; }
}

bool decode(const char (&s)[kIdLen + 1], uint8_t (&out)[16]) {
    if (s[kIdLen] != '\0' || !isValid(s, kIdLen)) {
        return false;
    }
    // 26 digits of 5 bits, the first holding only 3 (it is 0..7): exactly 128 bits.
    uint32_t acc = 0;
    uint8_t bits = 0;
    size_t n = 0;
    for (size_t i = 0; i < kIdLen; ++i) {
        acc = (acc << 5U) | static_cast<uint32_t>(digit(s[i]));
        bits = static_cast<uint8_t>(bits + (i == 0U ? 3U : 5U));
        while (bits >= 8U && n < sizeof out) {
            bits = static_cast<uint8_t>(bits - 8U);
            out[n++] = static_cast<uint8_t>(acc >> bits);
        }
    }
    IOT_ASSERT(n == sizeof out && bits == 0U);
    return true;
}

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
    for (size_t i = 0; i < kTimeChars; ++i) {
        out[kTimeChars - 1 - i] = kAlphabet[t & 31U];
        t >>= 5;
    }
    for (size_t i = 0; i < 16; ++i) {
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

}
}
