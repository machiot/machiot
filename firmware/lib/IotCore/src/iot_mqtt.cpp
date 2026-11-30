#include "iot_mqtt.h"

#include <stdio.h>
#include <string.h>

#include "iot_assert.h"
#include "iot_ulid.h"

namespace iot {

namespace {

struct SchemeInfo {
    const char* prefix;
    size_t len;
    Scheme scheme;
    uint16_t port;
};

constexpr SchemeInfo kSchemes[] = {{"mqtts://", 8, Scheme::Mqtts, 8883}, {"mqtt://", 7, Scheme::Mqtt, 1883},
                                   {"https://", 8, Scheme::Https, 443},  {"http://", 7, Scheme::Http, 80},
                                   {"wss://", 6, Scheme::Wss, 443},      {"ws://", 5, Scheme::Ws, 80}};
constexpr size_t kMaxTypeLen = 7;
constexpr size_t kTypeWindow = 64;

bool hostChar(char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-';
}

bool digit(char c) { return c >= '0' && c <= '9'; }

// Parses ":port" at p, if present. Advances p past it.
bool parsePort(const char*& p, uint16_t& port) {
    IOT_ASSERT(p != nullptr);
    if (*p != ':') {
        return true;
    }
    ++p;
    uint32_t v = 0;
    size_t n = 0;
    while (n < 5U && digit(p[n])) {
        v = v * 10U + static_cast<uint32_t>(p[n] - '0');
        ++n;
    }
    p += n;
    IOT_ASSERT(n <= 5U);
    if (n == 0U || v == 0U || v > 65535U) {
        return false;
    }
    port = static_cast<uint16_t>(v);
    return true;
}

bool append(char (&out)[kMaxTopic + 1], size_t& n, const char* s) {
    IOT_ASSERT(n <= kMaxTopic);
    const size_t len = strnlen(s, kMaxTopic + 1);
    if (len > kMaxTopic - n) {
        return false;
    }
    memcpy(out + n, s, len);
    n += len;
    out[n] = '\0';
    return true;
}

bool validId(const char* id) { return ulid::isValid(id, strnlen(id, kIdLen + 1)); }

bool validType(const char* t) {
    size_t n = 0;
    while (n <= kMaxTypeLen && t[n] >= 'a' && t[n] <= 'z') {
        ++n;
    }
    return n > 0 && n <= kMaxTypeLen && t[n] == '\0';
}

}  // namespace

Result parseUrl(const char* url, Url& out) {
    IOT_ASSERT(url != nullptr);
    if (url == nullptr) {
        return Result::Invalid;
    }
    const SchemeInfo* s = nullptr;
    for (const SchemeInfo& k : kSchemes) {
        // cppcheck-suppress useStlAlgorithm // bounded 2-entry table, find_if would need a lambda
        if (strncmp(url, k.prefix, k.len) == 0) {
            s = &k;
            break;
        }
    }
    if (s == nullptr) {
        return Result::Invalid;
    }
    const char* p = url + s->len;
    size_t n = 0;
    while (n <= kMaxHost && hostChar(p[n])) {
        ++n;
    }
    if (n == 0 || n > kMaxHost) {
        return Result::Invalid;
    }
    memcpy(out.host, p, n);
    out.host[n] = '\0';
    p += n;
    out.port = s->port;
    if (!parsePort(p, out.port) || (*p != '\0' && *p != '/')) {
        return Result::Invalid;
    }
    out.scheme = s->scheme;
    out.path = p;
    IOT_ASSERT(out.port != 0);
    return Result::Ok;
}

bool isLocalHost(const char* host) {
    IOT_ASSERT(host != nullptr);
    static constexpr char kSuffix[] = ".local";
    constexpr size_t kLen = sizeof kSuffix - 1;
    const size_t n = strlen(host);
    if (n <= kLen) {
        return false;
    }
    for (size_t i = 0; i < kLen; ++i) {
        const char c = host[n - kLen + i];
        if ((c >= 'A' && c <= 'Z' ? static_cast<char>(c - 'A' + 'a') : c) != kSuffix[i]) {
            return false;
        }
    }
    return true;
}

Result withHost(const char* url, const char* host, char* out, size_t cap) {
    IOT_ASSERT(url != nullptr);
    IOT_ASSERT(host != nullptr);
    IOT_ASSERT(out != nullptr && out != url);
    Url u{};
    const char* start = strstr(url, "://");
    if (parseUrl(url, u) != Result::Ok || start == nullptr) {
        return Result::Invalid;
    }
    start += 3;
    const int n = snprintf(out, cap, "%.*s%s%s", static_cast<int>(start - url), url, host, start + strlen(u.host));
    if (n < 0 || static_cast<size_t>(n) >= cap) {
        if (cap > 0) {
            out[0] = '\0';
        }
        return Result::Invalid;
    }
    return Result::Ok;
}

Result upTopic(const char* deviceId, const char* type, char (&out)[kMaxTopic + 1]) {
    IOT_ASSERT(deviceId != nullptr);
    IOT_ASSERT(type != nullptr);
    out[0] = '\0';
    if (deviceId == nullptr || type == nullptr || !validId(deviceId) || !validType(type)) {
        return Result::Invalid;
    }
    size_t n = 0;
    const bool ok = append(out, n, "d/") && append(out, n, deviceId) && append(out, n, "/up/") && append(out, n, type);
    return ok ? Result::Ok : Result::NoSpace;
}

Result downTopic(const char* deviceId, char (&out)[kMaxTopic + 1]) {
    IOT_ASSERT(deviceId != nullptr);
    out[0] = '\0';
    if (deviceId == nullptr || !validId(deviceId)) {
        return Result::Invalid;
    }
    size_t n = 0;
    const bool ok = append(out, n, "d/") && append(out, n, deviceId) && append(out, n, "/down");
    IOT_ASSERT(ok);  // 2 + 26 + 5 always fits
    return ok ? Result::Ok : Result::NoSpace;
}

bool uplinkType(const char* data, size_t len, char (&out)[8]) {
    IOT_ASSERT(data != nullptr);
    static constexpr char kKey[] = "\"t\":\"";
    constexpr size_t kKeyLen = sizeof kKey - 1;
    out[0] = '\0';
    const size_t end = len < kTypeWindow ? len : kTypeWindow;
    // cppcheck-suppress knownConditionTrueFalse // false positive: len 64 gives end 64 and i 0 passes
    for (size_t i = 0; i + kKeyLen < end; ++i) {
        if (memcmp(data + i, kKey, kKeyLen) != 0) {
            continue;
        }
        const size_t start = i + kKeyLen;
        size_t n = 0;
        while (n < kMaxTypeLen && start + n < len && data[start + n] != '"') {
            out[n] = data[start + n];
            ++n;
        }
        out[n] = '\0';
        MsgType t{};
        return start + n < len && data[start + n] == '"' && parseMsgType(out, t);
    }
    return false;
}

uint32_t Backoff::next(uint8_t jitter) {
    IOT_ASSERT(delayMs_ >= kBackoffMinMs);
    IOT_ASSERT(delayMs_ <= kBackoffMaxMs);
    const uint32_t d = delayMs_ + (delayMs_ / 4U) * jitter / 255U;
    delayMs_ = (delayMs_ >= kBackoffMaxMs / 2U) ? kBackoffMaxMs : delayMs_ * 2U;
    return d;
}

bool Inbox::push(const char* data, size_t len) {
    IOT_ASSERT(data != nullptr);
    IOT_ASSERT(count_ <= kInboxSlots);
    if (data == nullptr || len > kMaxEnvelopeBytes || count_ >= kInboxSlots) {
        ++drops_;
        return false;
    }
    const uint8_t slot = static_cast<uint8_t>((head_ + count_) % kInboxSlots);
    memcpy(buf_[slot], data, len);
    len_[slot] = len;
    ++count_;
    return true;
}

bool Inbox::peek(const char*& data, size_t& len) const {
    IOT_ASSERT(count_ <= kInboxSlots);
    if (count_ == 0) {
        return false;
    }
    data = buf_[head_];
    len = len_[head_];
    return true;
}

void Inbox::pop() {
    IOT_ASSERT(count_ > 0);
    if (count_ == 0) {
        return;
    }
    head_ = static_cast<uint8_t>((head_ + 1U) % kInboxSlots);
    --count_;
}

}  // namespace iot
