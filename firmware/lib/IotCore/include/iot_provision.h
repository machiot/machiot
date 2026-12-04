#pragma once
// Provisioning (protocol §8): the request body, and the checked response the device stores.
#include <stddef.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

struct Credentials {
    char deviceId[kIdLen + 1];
    char secret[kMaxSecret + 1];
    char url[kMaxUrl + 1];  // the endpoint of the compiled transport, from the provisioning response
};

// Ok when the credentials are safe to store and use: ULID id, base64url secret, and a URL of transport t's
// secure scheme (mqtts, wss, https), or its plaintext one when IOT_ALLOW_PLAINTEXT.
[[nodiscard]] Result checkCredentials(const Credentials& c, Transport t = kTransport);
[[nodiscard]] Result encodeProvisionRequest(const char* token, const char* board, const char* fw, char* out,
                                            size_t cap, size_t& written);
[[nodiscard]] Result parseProvisionResponse(const char* data, size_t len, Credentials& out,
                                            Transport t = kTransport);

// Serial setup: copies one console line (the n bytes before '\n') into out, dropping one trailing CR.
// Invalid for a byte below 0x20 or 0x7F (no line editing); NoSpace when it does not fit cap with the NUL.
// An empty line is Ok. out is empty on any error.
[[nodiscard]] Result takeLine(const char* raw, size_t n, char* out, size_t cap);

// A server's own CA, sent in serial setup as one line of base64 DER (PEM armour spans lines). It replaces the
// built-in CA, so a self-hosted server with a private CA (machiotd --desktop) works with release firmware.
// 768 base64 characters hold a 576-byte certificate: an EC P-256 CA, not RSA.
constexpr size_t kMaxCaB64 = 768;
constexpr size_t kMaxCaPem = kMaxCaB64 + kMaxCaB64 / 64 + 55;  // + a newline per 64 characters, 54 of armour, NUL

// Wraps b64 in PEM armour, 64 characters a line, into out. Invalid unless b64 is non-empty padded base64 of at
// most kMaxCaB64 characters; NoSpace when out cannot hold it. out is empty on any error.
[[nodiscard]] Result caPemFromBase64(const char* b64, char* out, size_t cap);

}  // namespace iot
