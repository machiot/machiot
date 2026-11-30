#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
constexpr uint32_t kRtcBlock = 32;  // 4-byte blocks; 0-31 belong to eboot (OTA)
constexpr uint32_t kRtcMagic = 0x10A70000UL;
constexpr uint32_t kMagicMask = 0xFFFF0000UL;

uint8_t takeRestartFlag() {
    uint32_t w = 0;
    if (!ESP.rtcUserMemoryRead(kRtcBlock, &w, sizeof w)) {
        return 0;
    }
    uint32_t zero = 0;
    (void)ESP.rtcUserMemoryWrite(kRtcBlock, &zero, sizeof zero);
    return (w & kMagicMask) == kRtcMagic ? static_cast<uint8_t>(w & 0xFFU) : 0;
}

ResetReason mapReset(uint32_t r, uint8_t flag) {
    switch (r) {
        case REASON_DEFAULT_RST: return ResetReason::PowerOn;
        case REASON_WDT_RST:
        case REASON_SOFT_WDT_RST: return ResetReason::Watchdog;
        case REASON_SOFT_RESTART:
            return flag == 1U ? ResetReason::Assert : (flag == 2U ? ResetReason::Ota : ResetReason::Software);
        default: return ResetReason::Unknown;
    }
}

uint32_t sysMillis(void*) { return static_cast<uint32_t>(millis()); }
void sysFeed(void*) { ESP.wdtFeed(); }
void sysRestart(void*) { ESP.restart(); }
void sysRandom(void*, uint8_t* out, size_t n) {
    IOT_ASSERT(out != nullptr && n <= 0xFFFFU);
    ESP.random(out, n);  // hardware RNG; random while the radio is on
}
uint32_t sysMicros(void*) { return static_cast<uint32_t>(micros()); }
int32_t sysRssi(void*) { return WiFi.status() == WL_CONNECTED ? static_cast<int32_t>(WiFi.RSSI()) : 0; }
// The hardware watchdog (about 8 s). The 3 s soft watchdog is fed by every yield() inside vendor calls,
// so a long pass is a near-miss only against the hardware one.
constexpr uint32_t kWatchdogMs = 8000;
}  // namespace

void Sys::memory(void* ctx, MemReport& out) {
    IOT_ASSERT(ctx != nullptr);
    Sys& s = *static_cast<Sys*>(ctx);
    out.free = ESP.getFreeHeap();
    // ponytail: the core keeps no low-water mark, so min is the lowest of the report-time samples and can
    // miss a dip during a TLS handshake. Build with UMM_STATS_FULL and use umm_free_heap_size_lw_min() if
    // low_memory alerts need to be exact.
    s.minHeap_ = out.free < s.minHeap_ ? out.free : s.minHeap_;
    out.min = s.minHeap_;
    out.blk = ESP.getMaxFreeBlockSize();
    out.stack = 0;  // task-manager.md: ESP32 only
    if (out.blk > out.free) { out.blk = out.free; }  // the heap moves between the reads
}

Result Sys::begin() {
    IOT_ASSERT(!begun_);
    if (begun_) {
        return Result::Frozen;
    }
    const rst_info* info = ESP.getResetInfoPtr();
    IOT_ASSERT(info != nullptr);
    reset_ = mapReset(info != nullptr ? info->reason : 0xFFUL, takeRestartFlag());
    begun_ = true;
    return Result::Ok;
}

SysHal Sys::hal() {
    IOT_ASSERT(begun_);
    return SysHal{this, &sysMillis, &sysFeed, &sysRestart, &sysRandom, &sysMicros, &Sys::memory, &sysRssi, kWatchdogMs, nullptr, nullptr};
}

void noteRestart(ResetReason why) {
    uint32_t w = kRtcMagic | (why == ResetReason::Ota ? 2UL : 1UL);
    (void)ESP.rtcUserMemoryWrite(kRtcBlock, &w, sizeof w);
}

}  // namespace esp8266

void assertFailed(const char* file, uint32_t line) {
    if (kLog) {
        Serial.printf("assert %s:%lu\n", file != nullptr ? file : "?", static_cast<unsigned long>(line));
        Serial.flush();
    }
    esp8266::noteRestart(ResetReason::Assert);
    ESP.restart();
}

}  // namespace iot
