#pragma once
// ESP32 implementations of the IotCore HAL. Vendor types stay in the .cpp files; the one
// exception is Mqtt, which owns its vendor clients.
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

// mDNS for a plaintext dev server named "*.local", so a DHCP move of the server needs no re-provisioning.
// The main task only: the one-entry cache is not locked. A TLS URL is left alone (its certificate names the host).
constexpr size_t kMaxIp = 15;  // "255.255.255.255"
// The address of u's host into out, when u is plaintext, the host is .local and it answers (cached 60 s).
bool resolveLocal(const Url& u, char (&out)[kMaxIp + 1]);
// url with a resolved .local host, copied into buf; url itself otherwise, for the system resolver to try.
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

    uint8_t chanPlus1_[kGpioCount] = {};  // 0 = no LEDC channel
    uint8_t level_[kGpioCount] = {};      // last pin.write level (0 or 1), reapplied when the pin becomes an output
    uint16_t usedChannels_ = 0;           // one bit per LEDC channel
    uint32_t pwmFailures_ = 0;
};

// The board's one I2C bus on the global Wire. Wire keeps all the state.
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
    // Reads the reset reason and arms the task watchdog. Call once, first thing in setup().
    [[nodiscard]] Result begin();
    SysHal hal();
    ResetReason resetReason() const { return reset_; }
    // The device-state lock, shared by loopTask and the real-time task. Created in
    // begin(). The SysHal hooks call these; pollNet releases the lock around Transport::poll.
    void lock();
    void unlock();

private:
    ResetReason reset_ = ResetReason::Unknown;
    bool begun_ = false;
    SemaphoreHandle_t mutex_ = nullptr;
};

// Records why the next software reset happens (Assert or Ota). Call right before esp_restart().
void noteRestart(ResetReason why);

[[nodiscard]] Result loadCredentials(Credentials& out);
[[nodiscard]] Result saveCredentials(const Credentials& c);
void clearCredentials();
// The server CA from serial setup, PEM, NVS key "ca". Saving an empty one removes it; clearCredentials drops it.
[[nodiscard]] Result loadCa(char (&out)[kMaxCaPem]);
[[nodiscard]] Result saveCa(const char* pem);

// The loop record: one NVS blob, key "loop" in the "iot" namespace.
// clearCredentials() clears the whole namespace, so a factory reset drops the loop too.
const LoopStore& loopStore();

using Deliver = void (*)(void* ctx, const char* data, size_t len);

// The MQTT Link (protocol §7.1). One instance per board, in a function-local static.
class Mqtt {
public:
    Mqtt();
    [[nodiscard]] Result begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx);
    // Once per main-loop pass, before Runtime::loop(): keep-alive, reconnect, inbound delivery.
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
    uint32_t connectedAtMs_ = 0;  // when the last CONNACK was accepted
    bool stable_ = false;         // backoff already reset for this session
    bool subscribed_ = false;
};

// The WebSocket Link (protocol §7.2). Same API as Mqtt; one per board, in a function-local static.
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
    char urlText_[kMaxUrl + 1] = {};  // url_.path points in here
    Deliver deliver_ = nullptr;
    void* ctx_ = nullptr;
    uint8_t jitter_ = 0;
    uint32_t upAtMs_ = 0;  // millis() when the last upgrade was accepted
    bool up_ = false;
    bool stable_ = false;  // backoff already reset for this session
};

// The HTTP polling Link (protocol §7.3). Same API as Mqtt; one per board, in a function-local static.
class Http {
public:
    Http();
    [[nodiscard]] Result begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx);
    void poll(uint32_t nowMs, uint8_t jitter);
    Link link();
    uint32_t drops() const { return inbox_.drops() + split_.dropped(); }

private:
    // Response bytes go straight into the splitter, so a reply is never held whole.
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
    bool exchange(const char* url, size_t bodyLen);  // bodyLen 0: GET, else POST scratch_

    WiFiClientSecure tls_;
    WiFiClient plain_;
    WiFiClient* net_ = &plain_;
    HTTPClient http_;
    Sink sink_;
    Inbox inbox_;
    // The POST body and the reply splitter never live at once (the body is sent before the reply
    // is read), so they share one buffer: no second 2 KB on the 80 KB ESP8266.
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
    bool failed_ = false;   // set by a failed request; poll turns it into down_
    bool down_ = false;
    bool session_ = false;  // a hello POST succeeded
};

// background: with stored credentials, start the WiFi join and return Ok at once; the transport waits for
// WL_CONNECTED. setup() sets it when a stored loop runs in loop mode.
// caPem passes in the built-in CA; it comes back pointing at the server's own CA when serial setup stored one.
[[nodiscard]] Result ensureProvisioned(Credentials& out, const char* board, const char* fw, const char*& caPem,
                                       bool background);

// OTA on the min_spiffs.csv A/B slots. One instance, in a function-local static.
class Ota {
public:
    // keyPem is the release key; buildPem, when not null, machiotd's build key.
    Ota(const char* keyPem, size_t keyLen, const char* buildPem = nullptr, size_t buildLen = 0)
        : keyPem_(keyPem), keyLen_(keyLen), buildPem_(buildPem), buildLen_(buildLen) {}
    OtaBoot boot(const char* fw);  // reads the record and applies otaOnBoot; first thing in setup()
    OtaBoot booted() const { return booted_; }
    void download(const Credentials& creds, const char* caPem);  // saves the outcome, restarts
    void rollback();                                             // boots the other slot, restarts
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

}  // namespace esp32
}  // namespace iot
