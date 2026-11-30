#include "iot_hal_esp8266.h"

#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
constexpr int kKeepAliveSec = 30;  // protocol §7.1
constexpr int kTimeoutMs = 2000;
constexpr uint16_t kMfln = 1024;
constexpr int kFullRecord = 16709;  // BR_SSL_BUFSIZE_INPUT: one 16 KB record plus overhead
constexpr int kSmallSend = 512;     // BearSSL's minimum; larger uplinks span records
constexpr uint32_t kStableMs = 60000U;  // a session this long is healthy: only then is the backoff reset

Mqtt& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Mqtt*>(ctx);
}
}  // namespace

void fitTlsBuffers(BearSSL::WiFiClientSecure& tls, const Url& u) {
    IOT_ASSERT(u.tls());
    IOT_ASSERT(u.host[0] != '\0');
    const bool mfln = BearSSL::WiFiClientSecure::probeMaxFragmentLength(u.host, u.port, kMfln);
    if (mfln) {
        tls.setBufferSizes(kMfln, kMfln);
    } else {
        tls.setBufferSizes(kFullRecord, kSmallSend);
    }
    if (kLog) {
        Serial.printf("tls: mfln=%d heap=%u\n", mfln ? 1 : 0, static_cast<unsigned>(ESP.getFreeHeap()));
    }
}

Mqtt::Mqtt() : client_(this) {}

Result Mqtt::begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx) {
    IOT_ASSERT(caPem != nullptr);
    IOT_ASSERT(deliver != nullptr);
    creds_ = c;  // url_ points into creds_.url, so it is parsed from the copy
    if (caPem == nullptr || deliver == nullptr || checkCredentials(creds_) != Result::Ok ||
        parseUrl(creds_.url, url_) != Result::Ok || downTopic(creds_.deviceId, down_) != Result::Ok ||
        upTopic(creds_.deviceId, "lwt", lwt_) != Result::Ok) {
        return Result::Invalid;
    }
    deliver_ = deliver;
    ctx_ = ctx;
    ::Client* net = &plain_;
    if (url_.tls()) {
        if (!ca_.append(caPem)) {
            return Result::Invalid;
        }
        tls_.setTrustAnchors(&ca_);  // buffers are fitted on the first connect: the probe needs WiFi
        net = &tls_;
    }
    client_.begin(url_.host, url_.port, *net);
    client_.setKeepAlive(kKeepAliveSec);
    client_.setCleanSession(true);
    client_.setTimeout(kTimeoutMs);
    // Empty will payloads are refused by the broker (protocol 7.1), so the will carries "offline".
    client_.setWill(lwt_, "offline", false, 1);
    client_.onMessageAdvanced(&Mqtt::onMessage);
    return Result::Ok;
}

bool Mqtt::fit() {
    if (!fitted_ && url_.tls()) {
        fitTlsBuffers(tls_, url_);
    }
    fitted_ = true;
    return true;
}

bool Mqtt::connectOnce() {
    IOT_ASSERT(creds_.deviceId[0] != '\0');
    IOT_ASSERT(!client_.connected());
    if (!client_.connect(creds_.deviceId, creds_.deviceId, creds_.secret)) {
        if (kLog) {
            Serial.printf("mqtt: connect failed err=%d rc=%d tls=%d\n", static_cast<int>(client_.lastError()),
                          static_cast<int>(client_.returnCode()), tls_.getLastSSLError());
        }
        return false;
    }
    subscribed_ = client_.subscribe(down_, 1);
    if (!subscribed_) {
        (void)client_.disconnect();
    }
    if (kLog && subscribed_) {
        Serial.printf("mqtt: connected heap=%u\n", static_cast<unsigned>(ESP.getFreeHeap()));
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
        // The drop is visible to Runtime::loop (linkConnected is false) for at least one pass before any retry.
        subscribed_ = false;
        retryAtMs_ = nowMs + backoff_.next(jitter);
    } else if (static_cast<int32_t>(nowMs - retryAtMs_) >= 0) {
        if (netReady() && fit() && connectOnce()) {
            connectedAtMs_ = nowMs;
            stable_ = false;  // a CONNACK alone does not reset the backoff; a refused session would retry at the minimum
        } else {
            retryAtMs_ = nowMs + backoff_.next(jitter);
        }
    }
    const char* data = nullptr;
    size_t len = 0;
    for (uint8_t i = 0; i < kInboxSlots && inbox_.peek(data, len); ++i) {
        deliver_(ctx_, data, len);  // may publish, and so push more; those wait for the next pass
        inbox_.pop();
    }
}

// Runs inside client_.loop() and inside publish() while it waits for the PUBACK, so it only copies.
void Mqtt::onMessage(MQTTClient* client, char topic[], char bytes[], int length) {
    IOT_ASSERT(client != nullptr);
    Mqtt& m = *static_cast<OwnedClient*>(client)->owner;
    // Network input is checked, never asserted on: a bad message is dropped, not a reboot.
    if (length <= 0 || bytes == nullptr || topic == nullptr || strcmp(topic, m.down_) != 0) {
        return;
    }
    (void)m.inbox_.push(bytes, static_cast<size_t>(length));  // a full inbox counts a drop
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
    // QoS 0: QoS 1 blocks here until PUBACK, and on one scheduler that stalls input
    // sampling and the loop. A lost uplink is a lost reading; acks and state are resent by the protocol.
    return m.client_.publish(topic, data, static_cast<int>(len), false, 0);
}

}  // namespace esp8266
}  // namespace iot
