#pragma once
#include <stddef.h>
#include <stdint.h>
#include "iot_assert.h"
#include "iot_config.h"
#include "iot_device.h"
#include "iot_runtime.h"
#include "iot_types.h"
namespace iot {
size_t base64Decode(const char* s, uint8_t* out, size_t cap);
enum class OtaState : uint8_t { Idle, Download, Trial };
struct OtaRecord { uint32_t magic; OtaState state; uint8_t boots; OtaJob job; uint32_t backupAddr; uint32_t backupSize; };
constexpr uint32_t kOtaMagic = 0x10A70A01UL;
static_assert(sizeof(OtaRecord) == 344, "OtaRecord layout changed: bump kOtaMagic");
struct OtaHal {
    void* ctx;
    bool (*save)(void* ctx, const OtaRecord& r);
    bool (*begin)(void* ctx, uint32_t size);
    bool (*write)(void* ctx, const uint8_t* p, size_t n);
    bool (*end)(void* ctx);
    void (*shaBegin)(void* ctx); void (*shaUpdate)(void* ctx, const uint8_t* p, size_t n); void (*shaEnd)(void* ctx, uint8_t* out32);
    bool (*verify)(void* ctx, const uint8_t* digest32, const uint8_t* sig, size_t len);
    void (*confirm)(void* ctx);
    void (*rollback)(void* ctx);
};
class OtaWriter {
public:
    explicit OtaWriter(const OtaHal& hal) : hal_(hal) {}
    [[nodiscard]] Result begin(const OtaJob& job);
    [[nodiscard]] Result feed(const uint8_t* p, size_t n);
    [[nodiscard]] Result finish();
    uint32_t received() const { return got_; }
    uint32_t size() const { return size_; }
private:
    OtaHal hal_;
    char want_[65] = {};
    uint8_t sig_[kMaxSig] = {};
    size_t sigLen_ = 0;
    uint32_t size_ = 0, got_ = 0;
    bool open_ = false;
};
template <typename In>
bool otaPump(In& in, OtaWriter& w, uint8_t* buf, size_t cap, void (*tick)()) {
    IOT_ASSERT(buf != nullptr && cap > 0U); IOT_ASSERT(w.size() <= kOtaMaxImage);
    const uint32_t maxReads = kOtaMaxImage / static_cast<uint32_t>(cap) + 1U;
    for (uint32_t i = 0; i < maxReads && w.received() < w.size(); ++i) {
        const uint32_t left = w.size() - w.received();
        const size_t got = in.readBytes(buf, left < cap ? left : cap);
        tick();
        if (got == 0U || w.feed(buf, got) != Result::Ok) { return false; }
    }
    return w.received() == w.size();
}
constexpr uint8_t kOtaMaxTrialBoots = 1;
constexpr uint32_t kOtaRestartGraceMs = 1000;
enum class OtaBoot : uint8_t { Normal, Download, Trial, Rollback, RolledBack };
OtaBoot otaOnBoot(OtaRecord& rec, const char* fw);
class OtaAgent {
public:
    OtaAgent(Device& device, const SysHal& sys, const OtaHal& hal, OtaBoot boot);
    void step(uint32_t nowMs, bool online);
    bool trial() const { return trial_; }
private:
    void stepTrial(uint32_t nowMs, bool online);
    Device& device_;
    SysHal sys_;
    OtaHal hal_;
    uint32_t sinceMs_ = 0;
    bool started_ = false, saved_ = false, trial_;
};
bool otaBackupPlan(uint32_t oldSize, uint32_t newSize, uint32_t fsStart, uint32_t& backupAddr);
}
