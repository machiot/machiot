// ESP32 OTA: Update on the A/B slots, mbedTLS for SHA-256 and ECDSA, the record in NVS.
#include <stdio.h>
#include <string.h>
#include "esp32_vendor.h"
#include "iot_assert.h"
#include "iot_hal_esp32.h"

// Arduino core 2.0.x asks this before it marks the app valid at start-up. true: the ota task decides.
extern "C" bool verifyRollbackLater() { return true; }

namespace iot::esp32 {
namespace {

constexpr uint16_t kReadTimeoutMs = 5000;

bool verifyPem(const char* pem, size_t len, const uint8_t* digest, const uint8_t* sig, size_t n) {
    mbedtls_pk_context pk;
    mbedtls_pk_init(&pk);  // mbedTLS allocates the parsed key (D-005)
    const auto* key = reinterpret_cast<const unsigned char*>(pem);
    const bool ok = mbedtls_pk_parse_public_key(&pk, key, len) == 0 &&
                    mbedtls_pk_can_do(&pk, MBEDTLS_PK_ECKEY) != 0 &&
                    mbedtls_pk_verify(&pk, MBEDTLS_MD_SHA256, digest, 32, sig, n) == 0;
    mbedtls_pk_free(&pk);
    return ok;
}

void feedWdt() { (void)esp_task_wdt_reset(); }

bool saveRecord(const OtaRecord& r) {
    Preferences p;
    if (!p.begin("iot", false)) { return false; }
    const bool ok = p.putBytes("ota", &r, sizeof r) == sizeof r;
    p.end();
    return ok;
}

}  // namespace

struct OtaOps {
    static Ota& of(void* c) { return *static_cast<Ota*>(c); }
    static bool save(void*, const OtaRecord& r) { return saveRecord(r); }
    static bool begin(void*, uint32_t size) { return Update.begin(size, U_FLASH); }
    static bool write(void*, const uint8_t* p, size_t n) { return Update.write(const_cast<uint8_t*>(p), n) == n; }
    static bool end(void*) { return Update.end(false); }  // checks the size, then sets the boot slot
    static void shaBegin(void* c) { mbedtls_sha256_init(&of(c).sha_); (void)mbedtls_sha256_starts_ret(&of(c).sha_, 0); }
    static void shaUpdate(void* c, const uint8_t* p, size_t n) { (void)mbedtls_sha256_update_ret(&of(c).sha_, p, n); }
    static void shaEnd(void* c, uint8_t* out) { (void)mbedtls_sha256_finish_ret(&of(c).sha_, out); mbedtls_sha256_free(&of(c).sha_); }
    static bool verify(void* c, const uint8_t* digest, const uint8_t* sig, size_t len) {
        const Ota& o = of(c);
        return verifyPem(o.keyPem_, o.keyLen_, digest, sig, len) ||
               (o.buildPem_ != nullptr && verifyPem(o.buildPem_, o.buildLen_, digest, sig, len));
    }
    static void confirm(void*) { (void)esp_ota_mark_app_valid_cancel_rollback(); }
    static void rollback(void* c) { of(c).rollback(); }
};

OtaHal Ota::hal() {
    IOT_ASSERT(keyPem_ != nullptr); IOT_ASSERT(keyLen_ > 0U);
    return OtaHal{this, &OtaOps::save, &OtaOps::begin, &OtaOps::write, &OtaOps::end, &OtaOps::shaBegin,
                  &OtaOps::shaUpdate, &OtaOps::shaEnd, &OtaOps::verify, &OtaOps::confirm, &OtaOps::rollback};
}

OtaBoot Ota::boot(const char* fw) {
    IOT_ASSERT(fw != nullptr);
    rec_ = OtaRecord{};
    Preferences p;
    if (p.begin("iot", true)) {
        (void)p.getBytes("ota", &rec_, sizeof rec_);  // missing: stays zero, reads as Normal
        p.end();
    }
    booted_ = otaOnBoot(rec_, fw);
    if (booted_ == OtaBoot::Download && (rec_.job.size == 0U || rec_.job.size > kOtaMaxImage)) {
        // A corrupt record in NVS: drop the job rather than boot-loop on it.
        rec_ = OtaRecord{};
        rec_.magic = kOtaMagic;
        (void)saveRecord(rec_);
        booted_ = OtaBoot::Normal;
    }
    if (booted_ != OtaBoot::Normal && booted_ != OtaBoot::Download) { (void)saveRecord(rec_); }
    if (booted_ != OtaBoot::Trial) { (void)esp_ota_mark_app_valid_cancel_rollback(); }
    return booted_;
}

void Ota::download(const Credentials& creds, const char* caPem) {
    IOT_ASSERT(booted_ == OtaBoot::Download); IOT_ASSERT(caPem != nullptr);
    const bool ok = fetch(creds, caPem);
    rec_.state = ok ? OtaState::Trial : OtaState::Idle;
    rec_.boots = 0;
    if (!saveRecord(rec_) && ok) {
        // Without a record there is no trial and no rollback: do not boot the image unguarded.
        (void)esp_ota_set_boot_partition(esp_ota_get_running_partition());
    }
    if (kLog) { Serial.printf("ota: %s\n", ok ? "staged" : "failed"); Serial.flush(); }
    // Also on failure: the hello then reports an OTA reset on the old version, and the server marks the job
    // rolled back at once instead of waiting for its timeout.
    noteRestart(ResetReason::Ota);
    esp_restart();
}

bool Ota::fetch(const Credentials& creds, const char* caPem) {
    IOT_ASSERT(creds.deviceId[0] != '\0');
    const OtaJob& job = rec_.job;
    Url u{};
    if (parseUrl(job.url, u) != Result::Ok || (!u.tls() && !kAllowPlaintext)) { return false; }
    OtaWriter w(hal());
    if (w.begin(job) != Result::Ok) { return false; }  // bad fields, or the image does not fit the slot
    WiFiClientSecure tls;
    WiFiClient plain;
    tls.setCACert(caPem);
    HTTPClient http;
    char auth[kMaxAuth + 1] = {};
    const int n = snprintf(auth, sizeof auth, "Device %s:%s", creds.deviceId, creds.secret);
    bool ok = n > 0 && static_cast<size_t>(n) < sizeof auth;
    char local[kMaxUrl + 1];
    ok = ok && (u.tls() ? http.begin(tls, job.url) : http.begin(plain, localUrl(job.url, local, sizeof local)));
    if (ok) {
        http.addHeader("Authorization", auth);
        http.setTimeout(kReadTimeoutMs);
        ok = http.GET() == HTTP_CODE_OK && http.getSize() == static_cast<int>(job.size) &&
             otaPump(http.getStream(), w, buf_, sizeof buf_, &feedWdt);
        http.end();
    }
    memset(auth, 0, sizeof auth);
    const Result r = w.finish();  // Invalid after a failed transfer; the staged image never boots
    IOT_ASSERT(r == Result::Ok || r == Result::Invalid);
    return ok && r == Result::Ok;
}

void Ota::rollback() {
    IOT_ASSERT(booted_ == OtaBoot::Trial || booted_ == OtaBoot::Rollback);
    IOT_ASSERT(esp_ota_get_running_partition() != nullptr);
    // With two slots, the next update partition is the one that ran before. A slot without a valid app is refused.
    const esp_partition_t* other = esp_ota_get_next_update_partition(nullptr);
    if (other == nullptr || esp_ota_set_boot_partition(other) != ESP_OK) {
        rec_ = OtaRecord{};  // nothing valid to go back to: keep this image rather than loop
        (void)saveRecord(rec_);
    }
    noteRestart(ResetReason::Ota);
    esp_restart();
}

}  // namespace iot::esp32
