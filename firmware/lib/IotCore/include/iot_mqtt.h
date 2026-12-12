#pragma once
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

enum class Scheme : uint8_t { Mqtt, Mqtts, Http, Https, Ws, Wss };

struct Url {
    Scheme scheme;
    char host[kMaxHost + 1];
    uint16_t port;
    const char* path;
    bool tls() const { return scheme == Scheme::Mqtts || scheme == Scheme::Https || scheme == Scheme::Wss; }
};

[[nodiscard]] Result parseUrl(const char* url, Url& out);
bool isLocalHost(const char* host);
[[nodiscard]] Result withHost(const char* url, const char* host, char* out, size_t cap);
[[nodiscard]] Result upTopic(const char* deviceId, const char* type, char (&out)[kMaxTopic + 1]);
[[nodiscard]] Result downTopic(const char* deviceId, char (&out)[kMaxTopic + 1]);

bool uplinkType(const char* data, size_t len, char (&out)[8]);

class Backoff {
public:
    uint32_t next(uint8_t jitter);
    void reset() { delayMs_ = kBackoffMinMs; }

private:
    uint32_t delayMs_ = kBackoffMinMs;
};

class Inbox {
public:
    bool push(const char* data, size_t len);
    bool peek(const char*& data, size_t& len) const;
    void pop();
    uint32_t drops() const { return drops_; }

private:
    char buf_[kInboxSlots][kMaxEnvelopeBytes] = {};
    size_t len_[kInboxSlots] = {};
    uint8_t head_ = 0;
    uint8_t count_ = 0;
    uint32_t drops_ = 0;
};

}
