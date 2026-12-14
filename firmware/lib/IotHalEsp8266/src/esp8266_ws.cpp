#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <stdio.h>
#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
constexpr uint32_t kPingMs = 15000;
constexpr uint32_t kPongMs = 10000;
constexpr uint8_t kMissedPongs = 2;
constexpr uint32_t kStableMs = 60000U;

Ws& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Ws*>(ctx);
}
}

Ws::Ws() : client_(this) {}

Result Ws::begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx) {
    IOT_ASSERT(deliver != nullptr);
    if (deliver == nullptr || checkCredentials(c) != Result::Ok) {
        return Result::Invalid;
    }
    memcpy(urlText_, c.url, sizeof urlText_);
    char header[15 + kMaxAuth + 1];
    const int n = snprintf(header, sizeof header, "Authorization: Device %s:%s", c.deviceId, c.secret);
    if (parseUrl(urlText_, url_) != Result::Ok || n < 0 || static_cast<size_t>(n) >= sizeof header) {
        memset(header, 0, sizeof header);
        return Result::Invalid;
    }
    deliver_ = deliver;
    ctx_ = ctx;
    const char* path = url_.path[0] != '\0' ? url_.path : "/";
    if (url_.tls()) {
        if (!trustCa(ca_, caPem)) {
            return Result::Invalid;
        }
        client_.beginSslWithCA(url_.host, url_.port, path, &ca_, "");
    } else {
        client_.begin(url_.host, url_.port, path, "");
    }
    client_.setExtraHeaders(header);
    memset(header, 0, sizeof header);
    client_.setReconnectInterval(kBackoffMinMs);
    client_.enableHeartbeat(kPingMs, kPongMs, kMissedPongs);
    return Result::Ok;
}

void Ws::poll(uint32_t nowMs, uint8_t jitter) {
    IOT_ASSERT(deliver_ != nullptr);
    jitter_ = jitter;
    if (up_ || WiFi.status() == WL_CONNECTED) {
        // ponytail: no handshake timeout in the library; a stalled handshake blocks until the TCP timeout.
        client_.loop();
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

// The library's own wss connect allocates a WiFiClientSecure with 16 KB buffers on every attempt, which the ESP8266
// heap cannot hold during the handshake. The client owns one TLS object instead, connects it with fitTlsBuffers and
// leaves the rest to the library; clientDisconnect and the destructor keep the library from deleting it.
// ponytail: mirrors WebSocketsClient::loop's connect branch and clientDisconnect of links2004/WebSockets 2.6.1;
// recheck on upgrade.
void Ws::OwnedClient::loop() {
    if (_port == 0 || !_client.isSSL || clientIsConnected(&_client)) {
        WebSocketsClient::loop();
        return;
    }
    if (millis() - _lastConnectionFail < _reconnectInterval) {
        return;
    }
    tls.stop();
    _client.ssl = &tls;
    _client.tcp = &tls;
    tls.setTrustAnchors(_CA_cert);
    fitTlsBuffers(tls, owner->url_);
    if (tls.connect(_host.c_str(), _port)) {
        connectedCb();
        _lastConnectionFail = 0;
    } else {
        connectFailedCb();
        _lastConnectionFail = millis();
    }
}

void Ws::OwnedClient::clientDisconnect(WSclient_t* client) {
    const bool owned = client->ssl == &tls;
    if (owned) {
        if (tls.connected()) {
            tls.flush();
            tls.stop();
        }
        client->ssl = nullptr;
        client->tcp = nullptr;
    }
    WebSocketsClient::clientDisconnect(client);
    if (owned) {
        runCbEvent(WStype_DISCONNECTED, nullptr, 0);
    }
}

Ws::OwnedClient::~OwnedClient() {
    if (_client.ssl == &tls) {
        _client.ssl = nullptr;
        _client.tcp = nullptr;
    }
}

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

}
}
