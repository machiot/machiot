#pragma once
#include <stddef.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

struct Credentials {
    char deviceId[kIdLen + 1];
    char secret[kMaxSecret + 1];
    char url[kMaxUrl + 1];
};

[[nodiscard]] Result checkCredentials(const Credentials& c, Transport t = kTransport);
[[nodiscard]] Result encodeProvisionRequest(const char* token, const char* board, const char* fw, char* out,
                                            size_t cap, size_t& written);
[[nodiscard]] Result parseProvisionResponse(const char* data, size_t len, Credentials& out,
                                            Transport t = kTransport);

[[nodiscard]] Result takeLine(const char* raw, size_t n, char* out, size_t cap);

constexpr size_t kMaxCaB64 = 768;
constexpr size_t kMaxCaPem = kMaxCaB64 + kMaxCaB64 / 64 + 55;

[[nodiscard]] Result caPemFromBase64(const char* b64, char* out, size_t cap);

}
