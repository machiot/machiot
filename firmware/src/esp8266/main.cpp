// NodeMCU (ESP8266) firmware: provisioning, then the IotCore runtime over the compiled transport.
#include <esp8266_vendor.h>
#include <iot_board_profiles.h>
#include <iot_ca.h>  // kCaPem, generated from certs/ca.pem by scripts/embed_ca.py
#include <iot_ota_key.h>  // kOtaKeyQ and the optional build key, from scripts/embed_ota_key.py
#include <iot_hal_esp8266.h>
#include <type_traits>

namespace {

constexpr const char* kFw = IOT_FW_VERSION;  // iot_config.h
static_assert(int(iot::kTransportMqtt) + int(iot::kTransportWs) + int(iot::kTransportHttp) == 1,
              "set exactly one IOT_TRANSPORT_* flag to 1");
using Transport = std::conditional_t<iot::kTransportWs, iot::esp8266::Ws,
                                     std::conditional_t<iot::kTransportHttp, iot::esp8266::Http, iot::esp8266::Mqtt>>;

// Outside Board: checked, and the download run, before board() allocates the transport buffers.
iot::esp8266::Ota& updater() {
    static iot::esp8266::Ota u(kOtaKeyQ, kOtaBuildKeyQ);
    return u;
}

struct Board {
    iot::esp8266::Pins pins;
    iot::esp8266::I2c i2c;  // declared before device, which keeps its hal()
    iot::esp8266::Sys sys;
    Transport net;
    iot::Device device{iot::kEsp8266Nodemcu, pins.hal(), i2c.hal()};
};

// First called after provisioning: the MQTT buffers are allocated here, not during it.
Board& board() {
    static Board b;
    return b;
}

iot::Runtime& runtime() {
    Board& b = board();
    static iot::Runtime r(b.device, b.sys.hal(), b.net.link(), iot::HelloInfo{kFw, updater().booted() == iot::OtaBoot::RolledBack ? iot::ResetReason::Ota : b.sys.resetReason()}, iot::esp8266::loopStore());
    return r;
}

iot::OtaAgent& ota() {
    Board& b = board();
    static iot::OtaAgent a(b.device, b.sys.hal(), updater().hal(), updater().booted());
    return a;
}

void otaStep(void* ctx, uint32_t nowMs) {
    static_cast<iot::OtaAgent*>(ctx)->step(nowMs, runtime().linkState() == iot::LinkState::Ready);
}

void deliver(void* ctx, const char* data, size_t len) { static_cast<iot::Runtime*>(ctx)->receive(data, len); }

// The built-in transport task (task-manager.md): keep the link alive, deliver inbound envelopes.
void pollNet(void* ctx, uint32_t nowMs) {
    static_cast<Transport*>(ctx)->poll(nowMs, static_cast<uint8_t>(ESP.random()));
}

void check(iot::Result r, uint32_t line) {
    if (r != iot::Result::Ok) {
        iot::assertFailed(__FILE__, line);
    }
}

}  // namespace

void setup() {
    Serial.begin(115200);
    iot::esp8266::Ota& u = updater();
    if (u.boot(kFw) == iot::OtaBoot::Rollback) { u.rollback(); }  // the trial image booted twice unconfirmed
    iot::Credentials creds{};
    // A stored loop in loop mode scans while WiFi joins; an OTA download needs the network first.
    const bool background = iot::kFeatureLoop && !iot::loopStopped(iot::esp8266::loopStore()) && u.booted() != iot::OtaBoot::Download;
    const char* ca = kCaPem;  // or the server's own CA from serial setup
    if (iot::esp8266::ensureProvisioned(creds, iot::kEsp8266Nodemcu.id, kFw, ca, background) != iot::Result::Ok) {
        ESP.restart();  // portal timed out, WiFi or the clock failed: try again from a clean boot
    }
    if (u.booted() == iot::OtaBoot::Download) { u.download(creds, ca); }  // before board(): one TLS client
    Board& b = board();
    check(b.sys.begin(), __LINE__);
    check(b.net.begin(creds, ca, &deliver, &runtime()), __LINE__);
    // Budget 0: poll blocks on reconnects and HTTP requests (10b), so it is measured, never an overrun.
    check(b.device.scheduler().addTask("transport", 0, 0, &pollNet, &b.net), __LINE__);
    // Budget 0, like transport: a flash or EEPROM commit in a step can exceed 500 us.
    check(b.device.scheduler().addTask("ota", 0, 0, &otaStep, &ota()), __LINE__);
    check(runtime().begin(), __LINE__);
    creds = iot::Credentials{};  // Mqtt keeps its own copy
}

void loop() {
    runtime().loop();  // watchdog, link tracking, then the scheduler: transport, taskman
}
