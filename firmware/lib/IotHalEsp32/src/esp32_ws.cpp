#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <stdio.h>
#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr uint32_t kPingMs = 15000;
constexpr uint32_t kPongMs = 10000;
constexpr uint8_t kMissedPongs = 2;          // protocol §7.2
constexpr uint32_t kStableMs = 60000U;       // an upgrade this long is healthy: only then is the backoff reset

Ws& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Ws*>(ctx);
}
}  // namespace

Ws::Ws() : client_(this) {}

Result Ws::begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx) {
    IOT_ASSERT(caPem != nullptr);
    IOT_ASSERT(deliver != nullptr);
    if (caPem == nullptr || deliver == nullptr || checkCredentials(c) != Result::Ok) {
        return Result::Invalid;
    }
    memcpy(urlText_, c.url, sizeof urlText_);  // url_.path points into urlText_, not into c (main.cpp wipes c)
    char header[15 + kMaxAuth + 1];
    const int n = snprintf(header, sizeof header, "Authorization: Device %s:%s", c.deviceId, c.secret);
    if (parseUrl(urlText_, url_) != Result::Ok || n < 0 || static_cast<size_t>(n) >= sizeof header) {
        memset(header, 0, sizeof header);
        return Result::Invalid;
    }
    deliver_ = deliver;
    ctx_ = ctx;
    const char* path = url_.path[0] != '\0' ? url_.path : "/";
    char ip[kMaxIp + 1];
    if (url_.tls()) {
        client_.beginSslWithCA(url_.host, url_.port, path, caPem, "");
    } else {
        // ponytail: resolved once; a server that moves needs a reboot here, unlike MQTT and HTTP
        client_.begin(resolveLocal(url_, ip) ? ip : url_.host, url_.port, path, "");
    }
    client_.setExtraHeaders(header);  // the library copies it; it replaces the default "Origin: file://"
    memset(header, 0, sizeof header);
    client_.setReconnectInterval(kBackoffMinMs);
    client_.enableHeartbeat(kPingMs, kPongMs, kMissedPongs);
    return Result::Ok;
}

void Ws::poll(uint32_t nowMs, uint8_t jitter) {
    IOT_ASSERT(deliver_ != nullptr);
    jitter_ = jitter;
    if (up_ || WiFi.status() == WL_CONNECTED) {
        // ponytail: the library builds its own WiFiClientSecure per connect and has no handshake timeout;
        // a server that stalls TLS blocks here up to 120 s and the 30 s watchdog restarts the board.
        // Replace the client (D-003) if this shows up in the field. A failed TCP or TLS connect fires no
        // event, so it retries at the last interval without growing the back-off.
        client_.loop();  // reconnects when due
    }
    if (up_ && !stable_ && nowMs - upAtMs_ >= kStableMs) {
        backoff_.reset();
        stable_ = true;
    }
    const char* data = nullptr;
    size_t len = 0;
    for (uint8_t i = 0; i < kInboxSlots && inbox_.peek(data, len); ++i) {
        deliver_(ctx_, data, len);
        inbox_.pop();
    }
}

// Runs inside client_.loop(), so it only copies. Failed upgrades and drops both come here.
void Ws::OwnedClient::runCbEvent(WStype_t type, uint8_t* payload, size_t length) {
    IOT_ASSERT(owner != nullptr);
    Ws& w = *owner;
    switch (type) {
    case WStype_CONNECTED:
        w.up_ = true;
        w.stable_ = false;
        w.upAtMs_ = static_cast<uint32_t>(millis());
        setReconnectInterval(kBackoffMinMs);
        if (kLog) {
            Serial.printf("ws: connected heap=%u\n", static_cast<unsigned>(ESP.getFreeHeap()));
        }
        break;
    case WStype_DISCONNECTED:
        if (w.up_ && kLog) {
            Serial.println("ws: down");
        }
        w.up_ = false;
        setReconnectInterval(w.backoff_.next(w.jitter_));
        break;
    case WStype_TEXT:
        // Network input is checked, never asserted on: a full inbox or over-size frame counts a drop.
        if (payload != nullptr) {
            (void)w.inbox_.push(reinterpret_cast<const char*>(payload), length);
        }
        break;
    default:
        // ponytail: binary frames and fragments are ignored; the server sends neither (protocol 5a)
        break;
    }
}

Link Ws::link() { return Link{this, &Ws::linkConnected, &Ws::linkSend}; }

bool Ws::linkConnected(void* ctx) {
    Ws& w = self(ctx);
    return w.up_ && w.client_.isConnected();
}

bool Ws::linkSend(void* ctx, const char* data, size_t len) {
    Ws& w = self(ctx);
    IOT_ASSERT(data != nullptr);
    if (!w.up_ || data == nullptr || len > kMaxEnvelopeBytes) {
        return false;
    }
    return w.client_.sendTXT(data, len);
}

}  // namespace esp32
}  // namespace iot
