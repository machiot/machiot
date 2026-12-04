#pragma once
// ESP8266 implementations of the IotCore HAL. Same shape as iot_hal_esp32.h.
#include <stdint.h>

#include "esp8266_vendor.h"

#include <iot_device.h>
#include <iot_http.h>
#include <iot_loop_store.h>
#include <iot_messages.h>
#include <iot_mqtt.h>
#include <iot_ota.h>
#include <iot_provision.h>
#include <iot_runtime.h>

namespace iot {
namespace esp8266 {

constexpr uint8_t kGpioCount = 18;    // GPIO0-16, plus A0 as pin 17
constexpr uint8_t kAdcPin = 17;
constexpr uint32_t kPwmRange = 1000;  // duty is per mille, so it needs no scaling

class Pins {
public:
    PinHal hal();

private:
    static void setMode(void* ctx, uint8_t pin, PinMode mode);
    static void write(void* ctx, uint8_t pin, uint8_t level);
    static int32_t read(void* ctx, uint8_t pin, PinMode mode);
    static void pwm(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz);

    uint8_t level_[kGpioCount] = {};  // last pin.write level (0 or 1), reapplied when the pin becomes an output
    uint32_t pwmPins_ = 0;            // one bit per GPIO in Pwm mode
    uint32_t freqHz_ = 0;             // the one frequency all PWM pins share; 0 = core default, 1 kHz
};

// The board's one I2C bus on the global Wire. The core has no Wire.end(), so end()
// sets both pins back to input itself and needs to know them.
class I2c {
public:
    I2cHal hal();

private:
    static bool begin(void* ctx, uint8_t sda, uint8_t scl, uint32_t hz);
    static void end(void* ctx);
    static I2cResult probe(void* ctx, uint8_t addr);
    static I2cResult write(void* ctx, uint8_t addr, const uint8_t* data, size_t len, bool stop);
    static I2cResult read(void* ctx, uint8_t addr, uint8_t* out, size_t len);

    uint8_t sda_ = 0;
    uint8_t scl_ = 0;
};

class Sys {
public:
    // Reads the reset reason. Call once, in setup().
    [[nodiscard]] Result begin();
    SysHal hal();
    ResetReason resetReason() const { return reset_; }

private:
    static void memory(void* ctx, MemReport& out);
    ResetReason reset_ = ResetReason::Unknown;
    uint32_t minHeap_ = 0xFFFFFFFFU;  // lowest free heap seen by memory()
    bool begun_ = false;
};

// Records why the next software reset happens (Assert or Ota). Call right before ESP.restart().
void noteRestart(ResetReason why);

[[nodiscard]] Result loadCredentials(Credentials& out);
[[nodiscard]] Result saveCredentials(const Credentials& c);
void clearCredentials();
// The server CA from serial setup, PEM, in the EEPROM sector at kCaOffset. Saving an empty one removes it;
// clearCredentials drops it.
[[nodiscard]] Result loadCa(char (&out)[kMaxCaPem]);
[[nodiscard]] Result saveCa(const char* pem);
// The loop record: the last sector of the ldscript's FS region. clearCredentials() erases it.
const LoopStore& loopStore();

using Deliver = void (*)(void* ctx, const char* data, size_t len);

// WiFi joined and the clock set (or plaintext allowed): a TLS connect can succeed.
bool netReady();

// 1 KB buffers each way when the server accepts MFLN, else a full 16 KB receive buffer.
// Call with WiFi up: the probe opens a TCP connection.
void fitTlsBuffers(BearSSL::WiFiClientSecure& tls, const Url& u);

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
    bool fit();

    BearSSL::WiFiClientSecure tls_;
    BearSSL::X509List ca_;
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
    bool fitted_ = false;  // fitTlsBuffers ran (first connect with the network up)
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
    BearSSL::X509List ca_;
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
        int availableForWrite() override { return static_cast<int>(kMaxEnvelopeBytes); }
        int available() override { return 0; }
        int read() override { return -1; }
        int peek() override { return -1; }
        Http* owner;
    };
    static bool linkConnected(void* ctx);
    static bool linkSend(void* ctx, const char* data, size_t len);
    bool exchange(const char* url, size_t bodyLen);  // bodyLen 0: GET, else POST scratch_

    BearSSL::WiFiClientSecure tls_;
    BearSSL::X509List ca_;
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
    bool fitted_ = false;   // fitTlsBuffers ran (first request with the network up)
    Url url_{};             // host and port for that probe; path is not used
};

// Joins WiFi, sets the clock and returns stored credentials, or runs first-boot provisioning
// (which restarts).
// background: with stored credentials, start the WiFi join and SNTP and return Ok at once.
// The transports wait for netReady(), and fit their TLS buffers on the first connect, not in begin().
// caPem passes in the built-in CA; it comes back pointing at the server's own CA when serial setup stored one.
[[nodiscard]] Result ensureProvisioned(Credentials& out, const char* board, const char* fw, const char*& caPem,
                                       bool background);

// One emulated EEPROM sector: the credential record at 0, the OTA record at kOtaOffset, the CA at kCaOffset.
// An older image used 1024 bytes, so its sector reads erased (no CA) past them.
constexpr size_t kEepromBytes = 2048;
constexpr size_t kOtaOffset = 512;
constexpr size_t kCaOffset = 1024;
// OTA through Updater. The running sketch is copied to spare flash first, so rollback can stage it back.
class Ota {
public:
    explicit Ota(const uint8_t* keyQ, const uint8_t* buildQ = nullptr) : keyQ_(keyQ), buildQ_(buildQ) {}
    OtaBoot boot(const char* fw);
    OtaBoot booted() const { return booted_; }
    void download(const Credentials& creds, const char* caPem);  // saves the outcome, restarts
    void rollback();                                             // stages the backup, restarts
    OtaHal hal();
private:
    friend struct OtaOps;
    bool fetch(const Credentials& creds, const char* caPem);
    bool backup(uint32_t newSize);
    const uint8_t* keyQ_;
    const uint8_t* buildQ_;  // machiotd's build key, or null
    OtaBoot booted_ = OtaBoot::Normal; OtaRecord rec_ = {};
    br_sha256_context sha_ = {};
    uint32_t buf_[128] = {};  // 512 B, word-aligned for flashRead and flashWrite
};

}  // namespace esp8266
}  // namespace iot
