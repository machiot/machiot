#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr const char* kNs = "iot";
constexpr const char* kRstKey = "rst";
// ponytail: 30 s because MQTT connect and the TLS handshake block the loop. Lower it once they
// run in their own task or time out sooner.
constexpr uint32_t kWatchdogSec = 30;

uint8_t takeRestartFlag() {
    Preferences p;
    if (!p.begin(kNs, false)) {
        return 0;
    }
    const uint8_t v = p.getUChar(kRstKey, 0);
    if (v != 0U) {
        (void)p.remove(kRstKey);
    }
    p.end();
    return v;
}

ResetReason mapReset(esp_reset_reason_t r, uint8_t flag) {
    switch (r) {
        case ESP_RST_POWERON: return ResetReason::PowerOn;
        case ESP_RST_INT_WDT:
        case ESP_RST_TASK_WDT:
        case ESP_RST_WDT: return ResetReason::Watchdog;
        case ESP_RST_BROWNOUT: return ResetReason::Brownout;
        case ESP_RST_SW:
            return flag == 1U ? ResetReason::Assert : (flag == 2U ? ResetReason::Ota : ResetReason::Software);
        default: return ResetReason::Unknown;
    }
}

uint32_t sysMillis(void*) { return static_cast<uint32_t>(millis()); }
void sysFeed(void*) { (void)esp_task_wdt_reset(); }
void sysRestart(void*) { esp_restart(); }
void sysRandom(void*, uint8_t* out, size_t n) {
    IOT_ASSERT(out != nullptr);
    esp_fill_random(out, n);  // hardware RNG; truly random while the radio is on
}
uint32_t sysMicros(void*) { return static_cast<uint32_t>(micros()); }
void sysMemory(void*, MemReport& out) {
    out.free = ESP.getFreeHeap();
    out.min = ESP.getMinFreeHeap();
    out.blk = ESP.getMaxAllocHeap();
    // The loop task's stack high-water mark; ESP-IDF counts it in bytes.
    out.stack = static_cast<uint32_t>(uxTaskGetStackHighWaterMark(nullptr));
    if (out.min > out.free) { out.min = out.free; }  // the heap moves between the reads
    if (out.blk > out.free) { out.blk = out.free; }
}
int32_t sysRssi(void*) { return WiFi.status() == WL_CONNECTED ? static_cast<int32_t>(WiFi.RSSI()) : 0; }
void sysLock(void* ctx) { static_cast<Sys*>(ctx)->lock(); }
void sysUnlock(void* ctx) { static_cast<Sys*>(ctx)->unlock(); }
}  // namespace

Result Sys::begin() {
    IOT_ASSERT(!begun_);
    if (begun_) {
        return Result::Frozen;
    }
    reset_ = mapReset(esp_reset_reason(), takeRestartFlag());
    mutex_ = xSemaphoreCreateMutex();  // a mutex, not a binary semaphore: it inherits priority
    if (mutex_ == nullptr || esp_task_wdt_init(kWatchdogSec, true) != ESP_OK || esp_task_wdt_add(nullptr) != ESP_OK) {
        return Result::Invalid;
    }
    begun_ = true;
    IOT_ASSERT(begun_);
    return Result::Ok;
}

void Sys::lock() {
    IOT_ASSERT(mutex_ != nullptr);
    (void)xSemaphoreTake(mutex_, portMAX_DELAY);  // a deadlock starves the watchdog and restarts the board
}

void Sys::unlock() {
    IOT_ASSERT(mutex_ != nullptr);
    (void)xSemaphoreGive(mutex_);
}

SysHal Sys::hal() {
    IOT_ASSERT(begun_);
    return SysHal{this, &sysMillis, &sysFeed, &sysRestart, &sysRandom, &sysMicros, &sysMemory, &sysRssi, kWatchdogSec * 1000U, &sysLock, &sysUnlock};
}

void noteRestart(ResetReason why) {
    Preferences p;
    if (p.begin(kNs, false)) {
        (void)p.putUChar(kRstKey, why == ResetReason::Ota ? 2 : 1);
        p.end();
    }
}

}  // namespace esp32

void assertFailed(const char* file, uint32_t line) {
    if (kLog) {
        Serial.printf("assert %s:%lu\n", file != nullptr ? file : "?", static_cast<unsigned long>(line));
        Serial.flush();
    }
    esp32::noteRestart(ResetReason::Assert);
    esp_restart();
}

}  // namespace iot
