// ESP32 DevKitC firmware: provisioning, then the IotCore runtime over the compiled transport.
#include <esp32_vendor.h>
#include <iot_board_profiles.h>
#include <iot_hal_esp32.h>
#include <type_traits>

// firmware/certs/ca.pem, embedded by board_build.embed_txtfiles (NUL-terminated).
extern const char kCaPem[] asm("_binary_certs_ca_pem_start");
#include <iot_ota_key.h>  // kOtaKeyPem and the optional build key, from scripts/embed_ota_key.py

// Arduino's 8 KB loopTask overflowed in the provisioning TLS handshake (ECDSA verify of a desktop CA under
// WiFiManager and HTTPClient frames). 16 KB comes from the heap at boot, so the size gate does not see it.
SET_LOOP_TASK_STACK_SIZE(16 * 1024);

namespace {

constexpr const char* kFw = IOT_FW_VERSION;  // iot_config.h
static_assert(int(iot::kTransportMqtt) + int(iot::kTransportWs) + int(iot::kTransportHttp) == 1,
              "set exactly one IOT_TRANSPORT_* flag to 1");
using Transport = std::conditional_t<iot::kTransportWs, iot::esp32::Ws,
                                        std::conditional_t<iot::kTransportHttp, iot::esp32::Http, iot::esp32::Mqtt>>;

// Outside Board: boot() runs before WiFi, so a crash loop in a trial image rolls back early.
iot::esp32::Ota& updater() {
    static iot::esp32::Ota u(kOtaKeyPem, sizeof kOtaKeyPem, kOtaBuildKeyPem, kOtaBuildKeyLen);
    return u;
}

// Board objects are function-local statics: built on first use inside setup(), after the core
// is up, never during static initialisation (NVS and WiFi are not ready then).
struct Board {
    iot::esp32::Pins pins;
    iot::esp32::I2c i2c;  // declared before device, which keeps its hal()
    iot::esp32::Sys sys;
    Transport net;
    iot::Scheduler rt{iot::kEsp32Devkit};  // sample_inputs and loop, ticked by rtLoop
    iot::Device device{iot::kEsp32Devkit, pins.hal(), i2c.hal(), &rt};
};

Board& board() {
    static Board b;
    return b;
}

// First called after sys.begin(), so the reset reason is known.
iot::Runtime& runtime() {
    Board& b = board();
    static iot::Runtime r(b.device, b.sys.hal(), b.net.link(), iot::HelloInfo{kFw, updater().booted() == iot::OtaBoot::RolledBack ? iot::ResetReason::Ota : b.sys.resetReason()}, iot::esp32::loopStore());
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
// It runs inside Runtime::loop(), which holds the lock. Release it for the network I/O: receive() takes it
// again for each envelope, and the real-time task keeps running meanwhile.
void pollNet(void* ctx, uint32_t nowMs) {
    iot::esp32::Sys& s = board().sys;
    s.unlock();
    static_cast<Transport*>(ctx)->poll(nowMs, static_cast<uint8_t>(esp_random()));
    s.lock();
}

void check(iot::Result r, uint32_t line) {
    if (r != iot::Result::Ok) {
        iot::assertFailed(__FILE__, line);
    }
}

// The real-time task: sample_inputs and loop. Core 1 at priority 3, so it preempts
// loopTask (priority 1) whenever it wakes; Wi-Fi and lwIP stay on core 0. rtTick feeds this task's watchdog
// entry, so a hang or a deadlock restarts the board instead of freezing its outputs.
void rtLoop(void*) {
    if (esp_task_wdt_add(nullptr) != ESP_OK) {
        iot::assertFailed(__FILE__, __LINE__);
    }
    for (;;) {
        runtime().rtTick();
        vTaskDelay(1);  // one tick is 1 ms (CONFIG_FREERTOS_HZ=1000)
    }
}

}  // namespace

void setup() {
    Serial.begin(115200);
    iot::esp32::Ota& u = updater();
    if (u.boot(kFw) == iot::OtaBoot::Rollback) { u.rollback(); }  // the trial image booted twice unconfirmed
    Board& b = board();
    iot::Credentials creds{};
    // A stored loop in loop mode scans while WiFi joins; an OTA download needs the network first.
    const bool background = iot::kFeatureLoop && !iot::loopStopped(iot::esp32::loopStore()) && u.booted() != iot::OtaBoot::Download;
    const char* ca = kCaPem;  // or the server's own CA from serial setup
    if (iot::esp32::ensureProvisioned(creds, iot::kEsp32Devkit.id, kFw, ca, background) != iot::Result::Ok) {
        esp_restart();  // portal timed out or WiFi failed: try again from a clean boot
    }
    check(b.sys.begin(), __LINE__);
    if (u.booted() == iot::OtaBoot::Download) { u.download(creds, ca); }  // one TLS client at a time
    check(b.net.begin(creds, ca, &deliver, &runtime()), __LINE__);
    // Budget 0: poll blocks on reconnects and HTTP requests (10b), so it is measured, never an overrun.
    check(b.device.scheduler().addTask("transport", 0, 0, &pollNet, &b.net), __LINE__);
    // Budget 0, like transport: a flash or NVS commit in a step can exceed 500 us.
    check(b.device.scheduler().addTask("ota", 0, 0, &otaStep, &ota()), __LINE__);
    check(runtime().begin(), __LINE__);
    // After begin(): both tables are frozen and the stored loop has booted.
    if (xTaskCreatePinnedToCore(&rtLoop, "iot_rt", 4096, nullptr, 3, nullptr, 1) != pdPASS) {
        iot::assertFailed(__FILE__, __LINE__);
    }
    creds = iot::Credentials{};  // the transport keeps its own copy
}

void loop() {
    runtime().loop();  // watchdog, link tracking, then the main scheduler: transport, ota, taskman, telemetry
}
