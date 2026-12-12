#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr int kKeepAliveSec = 30;
constexpr int kTimeoutMs = 2000;
constexpr unsigned long kHandshakeSec = 10;
constexpr uint32_t kStableMs = 60000U;

Mqtt& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Mqtt*>(ctx);
}
}

Mqtt::Mqtt() : client_(this) {}

Result Mqtt::begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx) {
    IOT_ASSERT(caPem != nullptr);
    IOT_ASSERT(deliver != nullptr);
    creds_ = c;
    if (caPem == nullptr || deliver == nullptr || checkCredentials(creds_) != Result::Ok ||
        parseUrl(creds_.url, url_) != Result::Ok || downTopic(creds_.deviceId, down_) != Result::Ok ||
        upTopic(creds_.deviceId, "lwt", lwt_) != Result::Ok) {
        return Result::Invalid;
    }
    deliver_ = deliver;
    ctx_ = ctx;
    ::Client* net = &plain_;
    if (url_.tls()) {
        tls_.setCACert(caPem);
        tls_.setHandshakeTimeout(kHandshakeSec);
        net = &tls_;
    }
    client_.begin(url_.host, url_.port, *net);
    client_.setKeepAlive(kKeepAliveSec);
    client_.setCleanSession(true);
    client_.setTimeout(kTimeoutMs);
    client_.setWill(lwt_, "offline", false, 1);
    client_.onMessageAdvanced(&Mqtt::onMessage);
    return Result::Ok;
}

bool Mqtt::connectOnce() {
    IOT_ASSERT(creds_.deviceId[0] != '\0');
    IOT_ASSERT(!client_.connected());
    char ip[kMaxIp + 1];
    if (resolveLocal(url_, ip)) {
        client_.setHost(ip, url_.port);
    }
    if (!client_.connect(creds_.deviceId, creds_.deviceId, creds_.secret)) {
        if (kLog) {
            Serial.printf("mqtt: connect failed err=%d rc=%d\n", static_cast<int>(client_.lastError()),
                          static_cast<int>(client_.returnCode()));
        }
        return false;
    }
    subscribed_ = client_.subscribe(down_, 1);
    if (!subscribed_) {
        (void)client_.disconnect();
    }
    return subscribed_;
}

void Mqtt::poll(uint32_t nowMs, uint8_t jitter) {
    IOT_ASSERT(deliver_ != nullptr);
    if (client_.connected()) {
        (void)client_.loop();
        if (!stable_ && nowMs - connectedAtMs_ >= kStableMs) {
            backoff_.reset();
            stable_ = true;
        }
    } else if (subscribed_) {
        subscribed_ = false;
        retryAtMs_ = nowMs + backoff_.next(jitter);
    } else if (static_cast<int32_t>(nowMs - retryAtMs_) >= 0) {
        if (WiFi.status() == WL_CONNECTED && connectOnce()) {
            connectedAtMs_ = nowMs;
            stable_ = false;
        } else {
            retryAtMs_ = nowMs + backoff_.next(jitter);
        }
    }
    const char* data = nullptr;
    size_t len = 0;
    for (uint8_t i = 0; i < kInboxSlots && inbox_.peek(data, len); ++i) {
        deliver_(ctx_, data, len);
        inbox_.pop();
    }
}

void Mqtt::onMessage(MQTTClient* client, char topic[], char bytes[], int length) {
    IOT_ASSERT(client != nullptr);
    Mqtt& m = *static_cast<OwnedClient*>(client)->owner;
    if (length <= 0 || bytes == nullptr || topic == nullptr || strcmp(topic, m.down_) != 0) {
        return;
    }
    (void)m.inbox_.push(bytes, static_cast<size_t>(length));
}

Link Mqtt::link() { return Link{this, &Mqtt::linkConnected, &Mqtt::linkSend}; }

bool Mqtt::linkConnected(void* ctx) {
    Mqtt& m = self(ctx);
    return m.subscribed_ && m.client_.connected();
}

bool Mqtt::linkSend(void* ctx, const char* data, size_t len) {
    Mqtt& m = self(ctx);
    IOT_ASSERT(data != nullptr);
    char type[8];
    char topic[kMaxTopic + 1];
    if (!m.subscribed_ || len > kMaxEnvelopeBytes || !uplinkType(data, len, type) ||
        upTopic(m.creds_.deviceId, type, topic) != Result::Ok) {
        return false;
    }
    return m.client_.publish(topic, data, static_cast<int>(len), false, 1);
}

}
}
