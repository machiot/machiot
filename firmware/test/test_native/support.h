#pragma once
#include <stddef.h>
#include <stdint.h>

namespace testsupport {
uint32_t takeAsserts();

inline bool base64(const uint8_t* in, size_t n, char* out, size_t cap) {
    static const char k[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    if ((n + 2U) / 3U * 4U + 1U > cap) {
        return false;
    }
    size_t o = 0;
    for (size_t i = 0; i < n; i += 3U) {
        const uint32_t v = (uint32_t{in[i]} << 16) | (i + 1U < n ? uint32_t{in[i + 1U]} << 8 : 0U) |
                           (i + 2U < n ? in[i + 2U] : 0U);
        out[o++] = k[(v >> 18) & 63U];
        out[o++] = k[(v >> 12) & 63U];
        out[o++] = i + 1U < n ? k[(v >> 6) & 63U] : '=';
        out[o++] = i + 2U < n ? k[v & 63U] : '=';
    }
    out[o] = '\0';
    return true;
}
}
