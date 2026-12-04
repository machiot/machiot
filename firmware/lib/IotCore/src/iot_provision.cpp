#include "iot_provision.h"

#include <string.h>

#include <ArduinoJson.h>

#include "iot_assert.h"
#include "iot_mqtt.h"
#include "iot_pool.h"
#include "iot_ulid.h"

using namespace ArduinoJson;

namespace iot {

namespace {

constexpr size_t kMaxField = 32;

// ArduinoJson 7 pages are about 4 KB: a near-limit response takes about 5.5 KB, so the default 12 KB leaves margin.
// Both documents share it: each is freed before its function returns, and the calls never overlap.
FixedPool<kProvisionPoolBytes>& provisionPool() {
    static FixedPool<kProvisionPoolBytes> pool;  // static: keeps the buffer off the task stack
    return pool;
}

bool isBase64Url(const char* s, size_t maxLen) {
    IOT_ASSERT(s != nullptr);
    size_t n = 0;
    while (n <= maxLen && s[n] != '\0') {
        const char c = s[n];
        const bool ok = (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' ||
                        c == '_';
        if (!ok) {
            return false;
        }
        ++n;
    }
    return n > 0 && n <= maxLen;
}

struct TransportInfo {
    const char* key;  // in the provisioning response's "endpoints" object
    Scheme secure;
    Scheme plain;
};

constexpr TransportInfo kTransports[] = {{"mqtt", Scheme::Mqtts, Scheme::Mqtt},
                                         {"ws", Scheme::Wss, Scheme::Ws},
                                         {"http", Scheme::Https, Scheme::Http}};
static_assert(sizeof kTransports / sizeof kTransports[0] == 3, "one row per Transport");

const TransportInfo& transportInfo(Transport t) {
    const size_t i = static_cast<size_t>(t);
    IOT_ASSERT(i < 3);
    return kTransports[i < 3 ? i : 0];
}

bool fieldOk(const char* s) { return s != nullptr && s[0] != '\0' && strnlen(s, kMaxField + 1) <= kMaxField; }

bool copyText(JsonVariantConst v, char* out, size_t cap) {
    IOT_ASSERT(out != nullptr);
    if (!v.is<const char*>()) {
        return false;
    }
    const char* s = v.as<const char*>();
    const size_t n = strnlen(s, cap);
    if (n == 0 || n >= cap) {
        return false;
    }
    memcpy(out, s, n + 1);
    return true;
}

}  // namespace

Result checkCredentials(const Credentials& c, Transport t) {
    const TransportInfo& k = transportInfo(t);
    Url u{};
    const bool idOk = ulid::isValid(c.deviceId, strnlen(c.deviceId, sizeof c.deviceId));
    const bool urlOk =
        parseUrl(c.url, u) == Result::Ok && (u.scheme == k.secure || (kAllowPlaintext && u.scheme == k.plain));
    IOT_ASSERT(sizeof c.secret == kMaxSecret + 1);
    IOT_ASSERT(sizeof c.url == kMaxUrl + 1);
    return idOk && urlOk && isBase64Url(c.secret, kMaxSecret) ? Result::Ok : Result::Invalid;
}

Result encodeProvisionRequest(const char* token, const char* board, const char* fw, char* out, size_t cap,
                              size_t& written) {
    IOT_ASSERT(out != nullptr);
    IOT_ASSERT(cap > 0);
    written = 0;
    if (out == nullptr || token == nullptr || !isBase64Url(token, kMaxSecret) || !fieldOk(board) || !fieldOk(fw)) {
        return Result::Invalid;
    }
    JsonDocument doc(&provisionPool());
    doc["token"] = token;
    doc["board"] = board;
    doc["fw"] = fw;
    if (doc.overflowed() || measureJson(doc) >= cap) {
        return Result::NoSpace;
    }
    written = serializeJson(doc, out, cap);
    return Result::Ok;
}

Result parseProvisionResponse(const char* data, size_t len, Credentials& out, Transport t) {
    IOT_ASSERT(data != nullptr);
    out = Credentials{};
    if (data == nullptr || len > kMaxProvisionResponse) {
        return Result::Invalid;
    }
    JsonDocument doc(&provisionPool());
    if (deserializeJson(doc, data, len, DeserializationOption::NestingLimit(3)) != DeserializationError::Ok) {
        return Result::Invalid;
    }
    const JsonObjectConst root = doc.as<JsonObjectConst>();
    const bool copied = !root.isNull() && copyText(root["device_id"], out.deviceId, sizeof out.deviceId) &&
                        copyText(root["secret"], out.secret, sizeof out.secret) &&
                        copyText(root["endpoints"][transportInfo(t).key], out.url, sizeof out.url);
    if (!copied || checkCredentials(out, t) != Result::Ok) {
        out = Credentials{};
        return Result::Invalid;
    }
    IOT_ASSERT(out.deviceId[0] != '\0');
    return Result::Ok;
}

Result takeLine(const char* raw, size_t n, char* out, size_t cap) {
    IOT_ASSERT(raw != nullptr || n == 0);
    IOT_ASSERT(out != nullptr && cap > 0);
    out[0] = '\0';
    if (n > 0 && raw[n - 1] == '\r') {
        --n;
    }
    for (size_t i = 0; i < n; ++i) {
        const auto b = static_cast<unsigned char>(raw[i]);
        if (b < 0x20 || b == 0x7F) {
            return Result::Invalid;
        }
    }
    if (n >= cap) {
        return Result::NoSpace;
    }
    memcpy(out, raw, n);
    out[n] = '\0';
    return Result::Ok;
}

namespace {
bool isBase64Char(char c) {
    return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/';
}
}  // namespace

Result caPemFromBase64(const char* b64, char* out, size_t cap) {
    IOT_ASSERT(out != nullptr && cap > 0);
    static const char kBegin[] = "-----BEGIN CERTIFICATE-----\n";
    static const char kEnd[] = "-----END CERTIFICATE-----\n";
    out[0] = '\0';
    if (b64 == nullptr) {
        return Result::Invalid;
    }
    const size_t n = strnlen(b64, kMaxCaB64 + 1);
    if (n == 0 || n > kMaxCaB64 || n % 4 != 0) {
        return Result::Invalid;
    }
    for (size_t i = 0; i < n; ++i) {
        // '=' pads only the last one or two characters.
        const bool pad = b64[i] == '=' && i + 2 >= n && (i + 1 == n || b64[i + 1] == '=');
        if (!isBase64Char(b64[i]) && !pad) {
            return Result::Invalid;
        }
    }
    const size_t lines = (n + 63) / 64;
    const size_t need = sizeof kBegin - 1 + n + lines + sizeof kEnd;  // sizeof kEnd counts the NUL
    if (need > cap) {
        return Result::NoSpace;
    }
    char* w = out;
    memcpy(w, kBegin, sizeof kBegin - 1);
    w += sizeof kBegin - 1;
    for (size_t i = 0; i < n; i += 64) {
        const size_t k = (n - i < 64) ? n - i : 64;
        memcpy(w, b64 + i, k);
        w += k;
        *w++ = '\n';
    }
    memcpy(w, kEnd, sizeof kEnd);  // with the NUL
    IOT_ASSERT(static_cast<size_t>(w - out) + sizeof kEnd == need);
    return Result::Ok;
}

}  // namespace iot
