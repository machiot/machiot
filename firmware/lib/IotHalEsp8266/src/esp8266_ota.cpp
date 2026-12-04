// ESP8266 OTA: Updater stages the image, eboot copies it over the sketch. BearSSL hashes and verifies.
#include <stdio.h>
#include <string.h>
#include "esp8266_vendor.h"
#include "iot_assert.h"
#include "iot_hal_esp8266.h"
extern "C" uint32_t _FS_start;
namespace iot::esp8266 {
namespace {
constexpr uint32_t kSector = 4096;
constexpr uint32_t kFlashBase = 0x40200000UL;  // where flash is mapped
constexpr uint32_t kReadTimeoutMs = 5000;
void feedWdt() { ESP.wdtFeed(); }

bool verifyQ(const uint8_t* q, const uint8_t* digest, const uint8_t* sig, size_t len) {
    // ponytail: runs on the 4 KB loop stack (shallow chain). If it overflows, wrap it in stack_thunk.
    const br_ec_public_key pk = {BR_EC_secp256r1, const_cast<unsigned char*>(q), 65};
    return br_ecdsa_vrfy_asn1_get_default()(br_ec_get_default(), digest, 32, &pk, sig, len) == 1;
}
static_assert(kOtaOffset + sizeof(OtaRecord) <= kEepromBytes, "the OTA record must fit the sector");
bool saveRecord(const OtaRecord& r) {
    EEPROM.begin(kEepromBytes);  // vendor RAM copy of the sector, freed by end() (D-005)
    EEPROM.put(kOtaOffset, r);
    const bool ok = EEPROM.commit();
    (void)EEPROM.end();
    return ok;
}
}  // namespace
struct OtaOps {
    static Ota& of(void* c) { return *static_cast<Ota*>(c); }
    static bool save(void*, const OtaRecord& r) { return saveRecord(r); }
    static bool begin(void* c, uint32_t size) {
        if (!of(c).backup(size)) { return false; }
        if (kLog) { Serial.printf("ota: heap %u, max block %u\n", ESP.getFreeHeap(), ESP.getMaxFreeBlockSize()); Serial.flush(); }
        return Update.begin(size);
    }
    static bool write(void*, const uint8_t* p, size_t n) { return Update.write(const_cast<uint8_t*>(p), n) == n; }
    static bool end(void*) { return Update.end(false); }
    static void shaBegin(void* c) { br_sha256_init(&of(c).sha_); }
    static void shaUpdate(void* c, const uint8_t* p, size_t n) { br_sha256_update(&of(c).sha_, p, n); }
    static void shaEnd(void* c, uint8_t* out) { br_sha256_out(&of(c).sha_, out); }
    static bool verify(void* c, const uint8_t* digest, const uint8_t* sig, size_t len) {
        return verifyQ(of(c).keyQ_, digest, sig, len) ||
               (of(c).buildQ_ != nullptr && verifyQ(of(c).buildQ_, digest, sig, len));
    }
    static void confirm(void*) {}                   // eboot has no trial state; the record is the trial
    static void rollback(void*) { ESP.restart(); }  // the next boot is a Rollback and restores
};
OtaHal Ota::hal() {
    IOT_ASSERT(keyQ_ != nullptr); IOT_ASSERT(keyQ_[0] == 0x04U);
    IOT_ASSERT(buildQ_ == nullptr || buildQ_[0] == 0x04U);
    return OtaHal{this, &OtaOps::save, &OtaOps::begin, &OtaOps::write, &OtaOps::end, &OtaOps::shaBegin,
                  &OtaOps::shaUpdate, &OtaOps::shaEnd, &OtaOps::verify, &OtaOps::confirm, &OtaOps::rollback};
}
OtaBoot Ota::boot(const char* fw) {
    IOT_ASSERT(fw != nullptr);
    rec_ = OtaRecord{};
    EEPROM.begin(kEepromBytes);
    EEPROM.get(kOtaOffset, rec_);  // an erased sector reads 0xFF: wrong magic, so Normal
    (void)EEPROM.end();
    booted_ = otaOnBoot(rec_, fw);
    if (booted_ == OtaBoot::Download && (rec_.job.size == 0U || rec_.job.size > kOtaMaxImage)) {
        // A corrupt record in EEPROM: drop the job rather than boot-loop on it.
        rec_ = OtaRecord{};
        rec_.magic = kOtaMagic;
        (void)saveRecord(rec_);
        booted_ = OtaBoot::Normal;
    }
    if (booted_ != OtaBoot::Normal && booted_ != OtaBoot::Download) { (void)saveRecord(rec_); }
    return booted_;
}
// Copies the running sketch, a sector at a time, to the address otaBackupPlan picks.
bool Ota::backup(uint32_t newSize) {
    const uint32_t old = ESP.getSketchSize();
    const uint32_t fsStart = static_cast<uint32_t>(reinterpret_cast<uintptr_t>(&_FS_start)) - kFlashBase;
    uint32_t addr = 0;
    if (!otaBackupPlan(old, newSize, fsStart, addr)) { return false; }
    IOT_ASSERT(addr % kSector == 0U);
    const uint32_t sectors = (old + kSector - 1U) / kSector;  // at most kOtaMaxImage / 4 KB
    for (uint32_t s = 0; s < sectors; ++s) {
        ESP.wdtFeed(); yield();
        if (!ESP.flashEraseSector(addr / kSector + s)) { return false; }
        for (uint32_t off = 0; off < kSector; off += sizeof buf_) {
            const uint32_t from = s * kSector + off;
            if (!ESP.flashRead(from, buf_, sizeof buf_) || !ESP.flashWrite(addr + from, buf_, sizeof buf_)) {
                return false;
            }
        }
    }
    rec_.backupAddr = addr;
    rec_.backupSize = old;
    IOT_ASSERT(rec_.backupSize > 0U);
    return true;
}
void Ota::download(const Credentials& creds, const char* caPem) {
    IOT_ASSERT(booted_ == OtaBoot::Download); IOT_ASSERT(caPem != nullptr);
    const bool ok = fetch(creds, caPem);
    rec_.state = ok ? OtaState::Trial : OtaState::Idle;  // keeps backupAddr and backupSize
    rec_.boots = 0;
    const bool saved = saveRecord(rec_);
    if (kLog) { Serial.printf("ota: %s\n", ok ? "staged" : "failed"); Serial.flush(); }
    if (ok && !saved) { eboot_command_clear(); rollback(); }  // eboot would copy the image unguarded: stage the backup instead
    // Also on failure: the hello then reports an OTA reset on the old version, and the server marks the job
    // rolled back at once instead of waiting for its timeout.
    noteRestart(ResetReason::Ota);
    ESP.restart();
}
bool Ota::fetch(const Credentials& creds, const char* caPem) {
    IOT_ASSERT(creds.deviceId[0] != '\0');
    const OtaJob& job = rec_.job;
    Url u{};
    if (parseUrl(job.url, u) != Result::Ok || (!u.tls() && !kAllowPlaintext)) { return false; }
    OtaWriter w(hal());
    if (w.begin(job) != Result::Ok) { return false; }  // bad fields, no room for the backup, or too big
    BearSSL::WiFiClientSecure tls; WiFiClient plain;
    BearSSL::X509List ca(caPem);
    HTTPClient http;
    char auth[kMaxAuth + 1] = {};
    const int n = snprintf(auth, sizeof auth, "Device %s:%s", creds.deviceId, creds.secret);
    bool ok = n > 0 && static_cast<size_t>(n) < sizeof auth;
    if (ok && u.tls()) { tls.setTrustAnchors(&ca); fitTlsBuffers(tls, u); }
    ok = ok && (u.tls() ? http.begin(tls, job.url) : http.begin(plain, job.url));
    if (ok) {
        http.addHeader("Authorization", auth); http.setTimeout(kReadTimeoutMs);
        ok = http.GET() == HTTP_CODE_OK && http.getSize() == static_cast<int>(job.size) &&
             otaPump(http.getStream(), w, reinterpret_cast<uint8_t*>(buf_), sizeof buf_, &feedWdt);
        http.end();
    }
    memset(auth, 0, sizeof auth);
    const Result r = w.finish();
    IOT_ASSERT(r == Result::Ok || r == Result::Invalid);
    return ok && r == Result::Ok;
}
// Stages the backup copy through Updater. On restart, eboot copies it back over the sketch.
void Ota::rollback() {
    const uint32_t addr = rec_.backupAddr, size = rec_.backupSize;
    if (addr % kSector != 0U || size == 0U) {  // a corrupt record: no backup to restore, keep this image
        rec_.state = OtaState::Idle;
        (void)saveRecord(rec_);
        return;
    }
    bool ok = size > 0U && size <= kOtaMaxImage && Update.begin(size);
    for (uint32_t off = 0; ok && off < size; off += sizeof buf_) {  // bounded: size <= kOtaMaxImage
        const uint32_t left = size - off;
        const size_t n = left < sizeof buf_ ? left : sizeof buf_;
        ESP.wdtFeed();
        ok = ESP.flashRead(addr + off, buf_, sizeof buf_) && Update.write(reinterpret_cast<uint8_t*>(buf_), n) == n;
    }
    ok = ok && Update.end(false);
    if (!ok) { rec_ = OtaRecord{}; (void)saveRecord(rec_); }  // nothing to go back to: keep this image
    noteRestart(ResetReason::Ota);
    ESP.restart();
}
}  // namespace iot::esp8266
