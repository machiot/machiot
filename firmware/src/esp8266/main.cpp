#include <esp8266_vendor.h>
#include <iot_board_profiles.h>
#include <iot_ota_key.h>
#include <iot_hal_esp8266.h>
#include <Schedule.h>
#include <type_traits>
#include <umm_malloc/umm_heap_select.h>

namespace {

constexpr const char* kFw = IOT_FW_VERSION;
static_assert(iot::kEsp8266Nodemcu.pinCount <= iot::kMaxPins, "IOT_MAX_PINS is smaller than the board profile");
static_assert(int(iot::kTransportMqtt) + int(iot::kTransportWs) + int(iot::kTransportHttp) == 1,
              "set exactly one IOT_TRANSPORT_* flag to 1");
using Transport = std::conditional_t<iot::kTransportWs, iot::esp8266::Ws,
                                     std::conditional_t<iot::kTransportHttp, iot::esp8266::Http, iot::esp8266::Mqtt>>;

iot::esp8266::Ota& updater() {
    static iot::esp8266::Ota u(kOtaKeyQ, kOtaBuildKeyQ);
    return u;
}

struct Board {
    iot::esp8266::Pins pins;
    iot::esp8266::I2c i2c;
    iot::esp8266::Sys sys;
    Transport net;
    iot::Scheduler rt{iot::kEsp8266Nodemcu};
    iot::Device device{iot::kEsp8266Nodemcu, pins.hal(), i2c.hal(), &rt};
};

// ponytail: Board and Runtime (18.6 KB) live on the heap, created on first use after provisioning, so that the
// provisioning TLS handshake (6.2 KB thunk + 6.5 KB BearSSL contexts + buffers) has that RAM; as statics they left it
// ~130 bytes short (OOM). Created once, never freed, so no fragmentation; the ceiling is the 80 KB of DRAM itself.
Board& board() {
    static Board* b = new Board;
    return *b;
}

iot::Runtime* makeRuntime(Board& b) {
    // In esp8266-standard-iram (MMU_IRAM_HEAP) this puts Runtime in the IRAM second heap; elsewhere it selects DRAM.
    HeapSelectIram heap;
    return new iot::Runtime(b.device, b.sys.hal(), b.net.link(), iot::HelloInfo{kFw, updater().booted() == iot::OtaBoot::RolledBack ? iot::ResetReason::Ota : b.sys.resetReason()}, iot::esp8266::loopStore());
}

iot::Runtime& runtime() {
    static iot::Runtime* r = makeRuntime(board());
    return *r;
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
    static_cast<Transport*>(ctx)->poll(nowMs, static_cast<uint8_t>(ESP.random()));
}

void check(iot::Result r, uint32_t line) {
    if (r != iot::Result::Ok) {
        iot::assertFailed(__FILE__, line);
    }
}

}

void setup() {
    Serial.begin(115200);
    iot::esp8266::Ota& u = updater();
    if (u.boot(kFw) == iot::OtaBoot::Rollback) { u.rollback(); }
    iot::Credentials creds{};
    const bool background = iot::kFeatureLoop && !iot::loopStopped(iot::esp8266::loopStore()) && u.booted() != iot::OtaBoot::Download;
    // ponytail: a CA stored at serial setup is rare, so its 835-byte buffer is heap, and is freed (before Board
    // exists, so no hole is left behind it) when the built-in CA is used; a stored one is kept for the device's life.
    char (*caBuf)[iot::kMaxCaPem] = new char[1][iot::kMaxCaPem];
    if (iot::esp8266::ensureProvisioned(creds, iot::kEsp8266Nodemcu.id, kFw, *caBuf, background) != iot::Result::Ok) {
        ESP.restart();
    }
    const char* ca = (*caBuf)[0] != '\0' ? *caBuf : nullptr;  // nullptr: the built-in CA
    if (ca == nullptr) {
        delete[] caBuf;
    }
    if (u.booted() == iot::OtaBoot::Download) { u.download(creds, ca); }
    Board& b = board();
    check(b.sys.begin(), __LINE__);
    check(b.net.begin(creds, ca, &deliver, &runtime()), __LINE__);
    check(b.device.scheduler().addTask("transport", 0, 0, &pollNet, &b.net), __LINE__);
    check(b.device.scheduler().addTask("ota", 0, 0, &otaStep, &ota()), __LINE__);
    check(runtime().begin(), __LINE__);
    // The core runs recurrent functions after loop() and at every yield, including those inside blocking TLS
    // connects and writes, so the loop and input sampling keep their period while the transport blocks.
    // ponytail: ESP8266 has no rt lock (SysHal.lock is null); rt tasks only queue events, sending stays in loop().
    if (!schedule_recurrent_function_us([] { runtime().rtTick(); return true; }, 1000)) {
        iot::assertFailed(__FILE__, __LINE__);
    }
    creds = iot::Credentials{};
}

void loop() {
    runtime().loop();
}
