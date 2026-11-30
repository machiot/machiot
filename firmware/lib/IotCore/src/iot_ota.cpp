#include "iot_ota.h"
#include <string.h>
#include "iot_assert.h"
namespace iot {
namespace {
int8_t b64(char c) {
    if (c >= 'A' && c <= 'Z') { return static_cast<int8_t>(c - 'A'); }
    if (c >= 'a' && c <= 'z') { return static_cast<int8_t>(c - 'a' + 26); }
    if (c >= '0' && c <= '9') { return static_cast<int8_t>(c - '0' + 52); }
    return static_cast<int8_t>(c == '+' ? 62 : (c == '/' ? 63 : -1));
}
// d (32 bytes) against 64 hex characters of either case; '| 0x20' lowercases A-F and keeps digits.
bool sameHex(const uint8_t* d, const char* hex) {
    IOT_ASSERT(d != nullptr); IOT_ASSERT(hex != nullptr);
    static const char kHex[] = "0123456789abcdef";
    bool same = true;
    for (size_t i = 0; i < 64U; ++i) {
        const unsigned v = (i % 2U == 0U) ? (d[i / 2U] >> 4U) : (d[i / 2U] & 0xFU);
        same = same && static_cast<char>(hex[i] | 0x20) == kHex[v];
    }
    return same;
}
}  // namespace
size_t base64Decode(const char* s, uint8_t* out, size_t cap) {
    IOT_ASSERT(s != nullptr); IOT_ASSERT(out != nullptr);
    const size_t max = (cap + 2U) / 3U * 4U;  // the longest input that could fit
    const size_t len = strnlen(s, max + 1U);
    if (len == 0U || len > max || len % 4U != 0U) { return 0; }
    size_t n = 0;
    for (size_t i = 0; i < len; i += 4U) {
        size_t pad = 0;  // '=' only at the end of the last quad
        if (i + 4U == len && s[i + 3U] == '=') { pad = (s[i + 2U] == '=') ? 2U : 1U; }
        uint32_t v = 0;
        for (size_t k = 0; k < 4U; ++k) {
            const int8_t d = (k + pad >= 4U) ? 0 : b64(s[i + k]);
            if (d < 0) { return 0; }
            v = (v << 6) | static_cast<uint32_t>(d);
        }
        if (n + 3U - pad > cap) { return 0; }
        for (size_t k = 0; k < 3U - pad; ++k) { out[n++] = static_cast<uint8_t>((v >> (16U - 8U * k)) & 0xFFU); }
    }
    return n;
}
Result OtaWriter::begin(const OtaJob& job) {
    IOT_ASSERT(hal_.begin != nullptr); IOT_ASSERT(hal_.shaBegin != nullptr);
    open_ = false;
    got_ = 0;
    sigLen_ = base64Decode(job.sig, sig_, sizeof sig_);
    const bool hex = strspn(job.sha256, "0123456789abcdefABCDEF") == 64U && job.sha256[64] == '\0';
    if (sigLen_ == 0U || !hex || job.size == 0U) { return Result::Invalid; }
    memcpy(want_, job.sha256, sizeof want_);
    if (job.size > kOtaMaxImage || !hal_.begin(hal_.ctx, job.size)) { return Result::NoSpace; }
    hal_.shaBegin(hal_.ctx);
    size_ = job.size;
    open_ = true;
    return Result::Ok;
}
Result OtaWriter::feed(const uint8_t* p, size_t n) {
    IOT_ASSERT(p != nullptr || n == 0U); IOT_ASSERT(got_ <= size_);
    if (!open_) { return Result::Invalid; }
    if (n > size_ - got_ || !hal_.write(hal_.ctx, p, n)) { open_ = false; return Result::Invalid; }
    hal_.shaUpdate(hal_.ctx, p, n);
    got_ += static_cast<uint32_t>(n);
    return Result::Ok;
}
Result OtaWriter::finish() {
    IOT_ASSERT(hal_.shaEnd != nullptr); IOT_ASSERT(hal_.verify != nullptr);
    if (!open_) { return Result::Invalid; }
    open_ = false;  // an image that never reaches end() is never activated
    uint8_t got[32] = {};
    if (got_ == size_) { hal_.shaEnd(hal_.ctx, got); }
    if (got_ != size_ || !sameHex(got, want_) || !hal_.verify(hal_.ctx, got, sig_, sigLen_)) { return Result::Invalid; }
    return hal_.end(hal_.ctx) ? Result::Ok : Result::Invalid;
}
OtaBoot otaOnBoot(OtaRecord& rec, const char* fw) {
    IOT_ASSERT(fw != nullptr); IOT_ASSERT(sizeof rec.job.ver == kMaxVer + 1U);
    if (rec.magic != kOtaMagic) { return OtaBoot::Normal; }
    // Persisted strings may lack a terminator after corruption: end each at its last byte.
    rec.job.url[sizeof rec.job.url - 1U] = '\0';
    rec.job.ver[sizeof rec.job.ver - 1U] = '\0';
    rec.job.sha256[sizeof rec.job.sha256 - 1U] = '\0';
    rec.job.sig[sizeof rec.job.sig - 1U] = '\0';
    if (rec.state == OtaState::Download) { return OtaBoot::Download; }
    if (rec.state != OtaState::Trial) { return OtaBoot::Normal; }  // Idle, or corrupt
    if (strcmp(fw, rec.job.ver) != 0) {
        rec = OtaRecord{};
        rec.magic = kOtaMagic;  // Idle
        return OtaBoot::RolledBack;
    }
    if (rec.boots < 0xFFU) { ++rec.boots; }
    return rec.boots > kOtaMaxTrialBoots ? OtaBoot::Rollback : OtaBoot::Trial;
}
OtaAgent::OtaAgent(Device& device, const SysHal& sys, const OtaHal& hal, OtaBoot boot)
    : device_(device), sys_(sys), hal_(hal), trial_(boot == OtaBoot::Trial) {
    IOT_ASSERT(sys.restart != nullptr); IOT_ASSERT(hal.save != nullptr);
    IOT_ASSERT(hal.confirm != nullptr); IOT_ASSERT(hal.rollback != nullptr);
    if (trial_) { device_.setOtaActive(true); }  // ota.start is busy until the image is confirmed
}
void OtaAgent::step(uint32_t nowMs, bool online) {
    IOT_ASSERT(hal_.save != nullptr); IOT_ASSERT(sys_.restart != nullptr);
    if (trial_) { stepTrial(nowMs, online); return; }
    if (!device_.otaActive()) { return; }
    if (!saved_) {
        OtaRecord rec{};
        rec.magic = kOtaMagic;
        rec.state = OtaState::Download;
        rec.job = device_.otaJob();
        saved_ = hal_.save(hal_.ctx, rec);
        if (!saved_) { device_.setOtaActive(false); }
        sinceMs_ = nowMs;
        return;
    }
    if (nowMs - sinceMs_ >= kOtaRestartGraceMs) { sys_.restart(sys_.ctx); }
}
void OtaAgent::stepTrial(uint32_t nowMs, bool online) {
    IOT_ASSERT(trial_); IOT_ASSERT(hal_.confirm != nullptr);
    if (!started_) { started_ = true; sinceMs_ = nowMs; }
    if (online) {
        hal_.confirm(hal_.ctx);  // repeated if the save fails; harmless
        OtaRecord rec{};
        rec.magic = kOtaMagic;  // Idle
        if (hal_.save(hal_.ctx, rec)) { trial_ = false; device_.setOtaActive(false); }
        return;
    }
    if (nowMs - sinceMs_ >= kOtaWindowMs) { hal_.rollback(hal_.ctx); }
}
bool otaBackupPlan(uint32_t oldSize, uint32_t newSize, uint32_t fsStart, uint32_t& backupAddr) {
    IOT_ASSERT(oldSize > 0U && newSize > 0U); IOT_ASSERT(oldSize <= kOtaMaxImage && newSize <= kOtaMaxImage);
    constexpr uint32_t kSector = 4096;
    const uint32_t rOld = (oldSize + kSector - 1U) / kSector * kSector;
    const uint32_t rNew = (newSize + kSector - 1U) / kSector * kSector;
    const uint32_t big = rOld > rNew ? rOld : rNew;
    // [0, big) holds the sketch before and after. Updater stages either image in [fsStart - big, fsStart).
    if (big + rOld + big > fsStart) { return false; }
    backupAddr = big;
    return true;
}
}  // namespace iot
