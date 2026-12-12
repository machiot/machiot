#pragma once
#include <stdint.h>

#include "esp32_vendor.h"
#include <iot_device.h>
#include <iot_http.h>
#include <iot_loop_store.h>
#include <iot_messages.h>
#include <iot_mqtt.h>
#include <iot_ota.h>
#include <iot_provision.h>
#include <iot_runtime.h>

namespace iot {
namespace esp32 {

constexpr size_t kMaxIp = 15;
bool resolveLocal(const Url& u, char (&out)[kMaxIp + 1]);
const char* localUrl(const char* url, char* buf, size_t cap);

constexpr uint8_t kGpioCount = 40;
constexpr uint8_t kPwmChannels = 16;

class Pins {
public:
    PinHal hal();
    uint32_t pwmFailures() const { return pwmFailures_; }

private:
    static void setMode(void* ctx, uint8_t pin, PinMode mode);
    static void write(void* ctx, uint8_t pin, uint8_t level);
    static int32_t read(void* ctx, uint8_t pin, PinMode mode);
    static void pwm(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz);
    bool attach(uint8_t pin, uint8_t& channel);
    void release(uint8_t pin);

    uint8_t chanPlus1_[kGpioCount] = {};
    uint8_t level_[kGpioCount] = {};
    uint16_t usedChannels_ = 0;
    uint32_t pwmFailures_ = 0;
};

class I2c {
public:
    I2cHal hal();

private:
    static bool begin(void* ctx, uint8_t sda, uint8_t scl, uint32_t hz);
    static void end(void* ctx);
    static I2cResult probe(void* ctx, uint8_t addr);
    static I2cResult write(void* ctx, uint8_t addr, const uint8_t* data, size_t len, bool stop);
    static I2cResult read(void* ctx, uint8_t addr, uint8_t* out, size_t len);
};

class Sys {
public:
    [[nodiscard]] Result begin();
    SysHal hal();
    ResetReason resetReason() const { return reset_; }
    void lock();
    void unlock();

private:
    ResetReason reset_ = ResetReason::Unknown;
    bool begun_ = false;
    SemaphoreHandle_t mutex_ = nullptr;
};

void noteRestart(ResetReason why);

[[nodiscard]] Result loadCredentials(Credentials& out);
[[nodiscard]] Result saveCredentials(const Credentials& c);
void clearCredentials();
[[nodiscard]] Result loadCa(char (&out)[kMaxCaPem]);
[[nodiscard]] Result saveCa(const char* pem);

const LoopStore& loopStore();

using Deliver = void (*)(void* ctx, const char* data, size_t len);

class Mqtt {
public:
    Mqtt();
    [[nodiscard]] Result begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx);
    void poll(uint32_t nowMs, uint8_t jitter);
    Link link();
    uint32_t drops() const { return inbox_.drops(); }

private:
    static constexpr int kBufBytes = static_cast<int>(kMaxEnvelopeBytes + kMaxTopic + 16);
    struct OwnedClient : MQTTClient {
        explicit OwnedClient(Mqtt* o) : MQTTClient(kBufBytes), owner(o) {}
        Mqtt* owner;
    };
    static void onMessage(MQTTClient* client, char topic[], char bytes[], int length);
    static bool linkConnected(void* ctx);
    static bool linkSend(void* ctx, const char* data, size_t len);
    bool connectOnce();

    WiFiClientSecure tls_;
    WiFiClient plain_;
    OwnedClient client_;
    Inbox inbox_;
    Backoff backoff_;
    Credentials creds_{};
    Url url_{};
    char down_[kMaxTopic + 1] = {};
    char lwt_[kMaxTopic + 1] = {};
    Deliver deliver_ = nullptr;
    void* ctx_ = nullptr;
    uint32_t retryAtMs_ = 0;
    uint32_t connectedAtMs_ = 0;
    bool stable_ = false;
    bool subscribed_ = false;
};

class Ws {
public:
    Ws();
    [[nodiscard]] Result begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx);
    void poll(uint32_t nowMs, uint8_t jitter);
    Link link();
    uint32_t drops() const { return inbox_.drops(); }

private:
    struct OwnedClient : WebSocketsClient {
        explicit OwnedClient(Ws* o) : owner(o) {}
        void runCbEvent(WStype_t type, uint8_t* payload, size_t length) override;
        Ws* owner;
    };
    static bool linkConnected(void* ctx);
    static bool linkSend(void* ctx, const char* data, size_t len);

    OwnedClient client_;
    Inbox inbox_;
    Backoff backoff_;
    Url url_{};
    char urlText_[kMaxUrl + 1] = {};
    Deliver deliver_ = nullptr;
    void* ctx_ = nullptr;
    uint8_t jitter_ = 0;
    uint32_t upAtMs_ = 0;
    bool up_ = false;
    bool stable_ = false;
};

class Http {
public:
    Http();
    [[nodiscard]] Result begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx);
    void poll(uint32_t nowMs, uint8_t jitter);
    Link link();
    uint32_t drops() const { return inbox_.drops() + split_.dropped(); }

private:
    struct Sink : Stream {
        explicit Sink(Http* o) : owner(o) {}
        size_t write(uint8_t c) override { return write(&c, 1); }
        size_t write(const uint8_t* data, size_t len) override;
        int available() override { return 0; }
        int read() override { return -1; }
        int peek() override { return -1; }
        Http* owner;
    };
    static bool linkConnected(void* ctx);
    static bool linkSend(void* ctx, const char* data, size_t len);
    bool exchange(const char* url, size_t bodyLen);

    WiFiClientSecure tls_;
    WiFiClient plain_;
    WiFiClient* net_ = &plain_;
    HTTPClient http_;
    Sink sink_;
    Inbox inbox_;
    char scratch_[kMaxEnvelopeBytes + 2] = {};
    ArraySplitter split_{scratch_, kMaxEnvelopeBytes};
    Backoff backoff_;
    char msgs_[kMaxUrl + 1] = {};
    char cmds_[kMaxUrl + 1] = {};
    char auth_[kMaxAuth + 1] = {};
    Deliver deliver_ = nullptr;
    void* ctx_ = nullptr;
    uint32_t retryAtMs_ = 0;
    uint32_t pollAtMs_ = 0;
    bool failed_ = false;
    bool down_ = false;
    bool session_ = false;
};

[[nodiscard]] Result ensureProvisioned(Credentials& out, const char* board, const char* fw, const char*& caPem,
                                       bool background);

class Ota {
public:
    Ota(const char* keyPem, size_t keyLen, const char* buildPem = nullptr, size_t buildLen = 0)
        : keyPem_(keyPem), keyLen_(keyLen), buildPem_(buildPem), buildLen_(buildLen) {}
    OtaBoot boot(const char* fw);
    OtaBoot booted() const { return booted_; }
    void download(const Credentials& creds, const char* caPem);
    void rollback();
    OtaHal hal();
private:
    friend struct OtaOps;
    bool fetch(const Credentials& creds, const char* caPem);
    const char* keyPem_; size_t keyLen_;
    const char* buildPem_; size_t buildLen_;
    OtaBoot booted_ = OtaBoot::Normal; OtaRecord rec_ = {};
    mbedtls_sha256_context sha_ = {};
    uint8_t buf_[1024] = {};
};

}
}
