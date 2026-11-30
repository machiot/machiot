#pragma once
// Transport helpers with no vendor code: URLs, MQTT topics (protocol §7.1), reconnect back-off
// and the inbound envelope ring. Board transports use these; everything here runs on the host.
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"
#include "iot_types.h"

namespace iot {

enum class Scheme : uint8_t { Mqtt, Mqtts, Http, Https, Ws, Wss };

struct Url {
    Scheme scheme;
    char host[kMaxHost + 1];
    uint16_t port;     // the scheme default when the URL has none
    const char* path;  // points into the parsed string: "" or "/..."
    bool tls() const { return scheme == Scheme::Mqtts || scheme == Scheme::Https || scheme == Scheme::Wss; }
};

[[nodiscard]] Result parseUrl(const char* url, Url& out);
// True for an mDNS name: the host ends in ".local" (any case) and has a label before it.
bool isLocalHost(const char* host);
// url with its host replaced by host, into out. Invalid when url does not parse or out is too small.
[[nodiscard]] Result withHost(const char* url, const char* host, char* out, size_t cap);
[[nodiscard]] Result upTopic(const char* deviceId, const char* type, char (&out)[kMaxTopic + 1]);
[[nodiscard]] Result downTopic(const char* deviceId, char (&out)[kMaxTopic + 1]);

// The "t" of an envelope our encoders wrote (keys v, id, t first). False when absent or unknown.
bool uplinkType(const char* data, size_t len, char (&out)[8]);

class Backoff {
public:
    uint32_t next(uint8_t jitter);  // jitter 0..255 adds 0..25 %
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

}  // namespace iot
