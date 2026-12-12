#include <esp32_vendor.h>
#include <iot_board_profiles.h>
#include <iot_hal_esp32.h>
#include <type_traits>

extern const char kCaPem[] asm("_binary_certs_ca_pem_start");
#include <iot_ota_key.h>

SET_LOOP_TASK_STACK_SIZE(16 * 1024);

namespace {

constexpr const char* kFw = IOT_FW_VERSION;
static_assert(int(iot::kTransportMqtt) + int(iot::kTransportWs) + int(iot::kTransportHttp) == 1,
              "set exactly one IOT_TRANSPORT_* flag to 1");
using Transport = std::conditional_t<iot::kTransportWs, iot::esp32::Ws,
                                        std::conditional_t<iot::kTransportHttp, iot::esp32::Http, iot::esp32::Mqtt>>;

iot::esp32::Ota& updater() {
    static iot::esp32::Ota u(kOtaKeyPem, sizeof kOtaKeyPem, kOtaBuildKeyPem, kOtaBuildKeyLen);
    return u;
}

struct Board {
    iot::esp32::Pins pins;
    iot::esp32::I2c i2c;
    iot::esp32::Sys sys;
    Transport net;
    iot::Scheduler rt{iot::kEsp32Devkit};
    iot::Device device{iot::kEsp32Devkit, pins.hal(), i2c.hal(), &rt};
};

Board& board() {
    static Board b;
    return b;
}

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

void rtLoop(void*) {
    if (esp_task_wdt_add(nullptr) != ESP_OK) {
        iot::assertFailed(__FILE__, __LINE__);
    }
    for (;;) {
        runtime().rtTick();
        vTaskDelay(1);
    }
}

}

void setup() {
    Serial.begin(115200);
    iot::esp32::Ota& u = updater();
    if (u.boot(kFw) == iot::OtaBoot::Rollback) { u.rollback(); }
    Board& b = board();
    iot::Credentials creds{};
    const bool background = iot::kFeatureLoop && !iot::loopStopped(iot::esp32::loopStore()) && u.booted() != iot::OtaBoot::Download;
    const char* ca = kCaPem;
    if (iot::esp32::ensureProvisioned(creds, iot::kEsp32Devkit.id, kFw, ca, background) != iot::Result::Ok) {
        esp_restart();
    }
    check(b.sys.begin(), __LINE__);
    if (u.booted() == iot::OtaBoot::Download) { u.download(creds, ca); }
    check(b.net.begin(creds, ca, &deliver, &runtime()), __LINE__);
    check(b.device.scheduler().addTask("transport", 0, 0, &pollNet, &b.net), __LINE__);
    check(b.device.scheduler().addTask("ota", 0, 0, &otaStep, &ota()), __LINE__);
    check(runtime().begin(), __LINE__);
    if (xTaskCreatePinnedToCore(&rtLoop, "iot_rt", 4096, nullptr, 3, nullptr, 1) != pdPASS) {
        iot::assertFailed(__FILE__, __LINE__);
    }
    creds = iot::Credentials{};
}

void loop() {
    runtime().loop();
}
