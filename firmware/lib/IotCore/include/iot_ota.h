// OTA core: the image writer, the boot record and the ota task. Boards supply OtaHal.
#pragma once
#include <stddef.h>
#include <stdint.h>
#include "iot_assert.h"
#include "iot_config.h"
#include "iot_device.h"
#include "iot_runtime.h"
#include "iot_types.h"
namespace iot {
// Padded standard base64. Returns the decoded length, or 0 on any error or overflow.
size_t base64Decode(const char* s, uint8_t* out, size_t cap);
enum class OtaState : uint8_t { Idle, Download, Trial };
// Kept by the board across restarts: NVS on ESP32, EEPROM on ESP8266.
// boots counts trial boots; backupAddr and backupSize locate the ESP8266 copy of the previous sketch.
struct OtaRecord { uint32_t magic; OtaState state; uint8_t boots; OtaJob job; uint32_t backupAddr; uint32_t backupSize; };
constexpr uint32_t kOtaMagic = 0x10A70A01UL;
// Pinned on the 32-bit boards and the host alike: a layout change must bump kOtaMagic.
static_assert(sizeof(OtaRecord) == 344, "OtaRecord layout changed: bump kOtaMagic");
// Board operations; every pointer is set. A staged image boots only after end() returns true.
struct OtaHal {
    void* ctx;
    bool (*save)(void* ctx, const OtaRecord& r);
    bool (*begin)(void* ctx, uint32_t size);
    bool (*write)(void* ctx, const uint8_t* p, size_t n);
    bool (*end)(void* ctx);
    void (*shaBegin)(void* ctx); void (*shaUpdate)(void* ctx, const uint8_t* p, size_t n); void (*shaEnd)(void* ctx, uint8_t* out32);
    bool (*verify)(void* ctx, const uint8_t* digest32, const uint8_t* sig, size_t len);  // ECDSA P-256, DER
    void (*confirm)(void* ctx);   // the running image is good
    void (*rollback)(void* ctx);  // go back to the previous image; restarts
};
// Streams one image into flash. finish() activates it only if the size, the SHA-256 and the signature match.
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
    char want_[65] = {};  // the expected SHA-256, hex
    uint8_t sig_[kMaxSig] = {};
    size_t sigLen_ = 0;
    uint32_t size_ = 0, got_ = 0;
    bool open_ = false;
};
// Feeds the rest of the image from an Arduino Stream; tick() feeds the watchdog after each read.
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
constexpr uint8_t kOtaMaxTrialBoots = 1;       // a second unconfirmed boot rolls back
constexpr uint32_t kOtaRestartGraceMs = 1000;  // time for the ota.start ack to leave
// Download: fetch the saved job, then restart. Trial: first boot of the new image, confirm within kOtaWindowMs.
// Rollback: the unconfirmed image booted again, go back now. RolledBack: the old image runs; hello says reset "ota".
enum class OtaBoot : uint8_t { Normal, Download, Trial, Rollback, RolledBack };
// Applies one boot to the record. The board saves rec when the result is Trial, Rollback or RolledBack.
OtaBoot otaOnBoot(OtaRecord& rec, const char* fw);
// The built-in "ota" task (period 0, budget 0, like transport). Register it before Runtime::begin().
class OtaAgent {
public:
    OtaAgent(Device& device, const SysHal& sys, const OtaHal& hal, OtaBoot boot);
    void step(uint32_t nowMs, bool online);  // online: the link is Ready
    bool trial() const { return trial_; }
private:
    void stepTrial(uint32_t nowMs, bool online);
    Device& device_;
    SysHal sys_;
    OtaHal hal_;
    uint32_t sinceMs_ = 0;
    bool started_ = false, saved_ = false, trial_;
};
// ESP8266: where to copy the running sketch so that neither staging the update nor restoring the copy
// overwrites it. Sizes round up to 4 KB sectors. fsStart is the flash offset of the file system.
bool otaBackupPlan(uint32_t oldSize, uint32_t newSize, uint32_t fsStart, uint32_t& backupAddr);
}  // namespace iot
