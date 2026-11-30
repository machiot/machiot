// OTA core: the job kept by ota.start, base64, the image writer, the boot record and the agent.
#include <ArduinoJson.h>
#include <unity.h>
#include <cstring>
#include <string>
#include <vector>
#include "fake_hal.h"
#include "iot_device.h"
#include "iot_ota.h"
#include "iot_profile.h"
using iot::Ack; using iot::AckReason; using iot::Result;
namespace {
const char* const kUrl = "https://iot.example.com/v1/device/firmware/01J9Z3K4X5Y6Z7A8B9C0D1E2F3";
const char* const kSig = "MEUCIQ==";  // 4 bytes of DER; the fake verify only counts them
const uint8_t kImg[] = {1, 2, 3, 4, 5};
// The fake hash is the byte sum, repeated: kImg hashes to 32 bytes of 0x0f.
std::string sha(const char* pair) { std::string s; for (int i = 0; i < 32; ++i) { s += pair; } return s; }
std::string job(const std::string& url, const std::string& ver, uint32_t size, const std::string& sig = kSig) {
    return R"({"url":")" + url + R"(","ver":")" + ver + R"(","size":)" + std::to_string(size) +
           R"(,"sha256":")" + sha("0f") + R"(","sig":")" + sig + R"("})";
}
iot::OtaJob jobOf(uint32_t size, const std::string& digest, const char* sig = kSig) {
    iot::OtaJob j{};
    std::strcpy(j.url, kUrl), std::strcpy(j.ver, "1.1.0"), std::strcpy(j.sha256, digest.c_str()), std::strcpy(j.sig, sig);
    j.size = size;
    return j;
}
struct Dev { testsupport::FakePins pins; iot::Device dev{*iot::findProfile("esp32-devkit"), pins.hal()}; };
Ack start(iot::Device& d, const std::string& json) {
    JsonDocument doc;
    (void)deserializeJson(doc, json);
    return d.otaStart(doc.as<JsonObjectConst>());
}
struct FakeOta {
    std::vector<uint8_t> flash;
    bool beginOk = true, verifyOk = true, saveOk = true;
    uint32_t begun = 0, sum = 0;
    int ends = 0, confirms = 0, rollbacks = 0, saves = 0;
    size_t sigLen = 0;
    iot::OtaRecord saved{};
    static FakeOta& of(void* c) { return *static_cast<FakeOta*>(c); }
    iot::OtaHal hal() {
        iot::OtaHal h{};
        h.ctx = this;
        h.save = [](void* c, const iot::OtaRecord& r) { ++of(c).saves; if (of(c).saveOk) { of(c).saved = r; } return of(c).saveOk; };
        h.begin = [](void* c, uint32_t size) { of(c).begun = size; return of(c).beginOk; };
        h.write = [](void* c, const uint8_t* p, size_t n) { of(c).flash.insert(of(c).flash.end(), p, p + n); return true; };
        h.end = [](void* c) { return ++of(c).ends > 0; };
        h.shaBegin = [](void* c) { of(c).sum = 0; };
        h.shaUpdate = [](void* c, const uint8_t* p, size_t n) { for (size_t i = 0; i < n; ++i) { of(c).sum += p[i]; } };
        h.shaEnd = [](void* c, uint8_t* out) { std::memset(out, static_cast<int>(of(c).sum & 0xFFU), 32); };
        h.verify = [](void* c, const uint8_t*, const uint8_t*, size_t len) { of(c).sigLen = len; return of(c).verifyOk; };
        h.confirm = [](void* c) { ++of(c).confirms; }, h.rollback = [](void* c) { ++of(c).rollbacks; };
        return h;
    }
};
// begin, feed n bytes of kImg, finish. Returns the first non-Ok result.
Result install(FakeOta& f, const iot::OtaJob& j, size_t n) {
    iot::OtaWriter w(f.hal());
    Result r = w.begin(j);
    if (r == Result::Ok) { r = w.feed(kImg, n); }
    return r == Result::Ok ? w.finish() : r;
}
// Serves kImg at most `chunk` bytes per read; read number zeroAt (1-based) returns 0.
struct FakeStream {
    size_t pos = 0, chunk = 8, reads = 0;
    size_t zeroAt = 0;
    size_t readBytes(uint8_t* buf, size_t n) {
        ++reads;
        if (reads == zeroAt) { return 0; }
        size_t k = n < chunk ? n : chunk;
        if (k > sizeof kImg - pos) { k = sizeof kImg - pos; }
        std::memcpy(buf, kImg + pos, k);
        pos += k;
        return k;
    }
};
int gTicks = 0;
void tickOnce() { ++gTicks; }
void testOtaStartKeepsJob() {
    Dev d;
    const Ack invalid = Ack::rejected(AckReason::Invalid);
    TEST_ASSERT_TRUE(start(d.dev, job(std::string(128, 'u'), "1.1.0", 5)) == invalid);  // over kMaxUrl
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, std::string(32, '1'), 5)) == invalid);     // over kMaxVer
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "1.1.0", iot::kOtaMaxImage + 1U)) == invalid);
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "1.1.0", 5, std::string(97, 'A'))) == invalid);
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "1.1.0", 5)) == Ack::ok());
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "2.0.0", 5)) == Ack::rejected(AckReason::Busy));
    const iot::OtaJob& j = d.dev.otaJob();  // the first valid job, kept whole
    TEST_ASSERT_EQUAL_STRING(kUrl, j.url);
    TEST_ASSERT_EQUAL_STRING("1.1.0", j.ver);
    TEST_ASSERT_EQUAL_STRING(sha("0f").c_str(), j.sha256);
    TEST_ASSERT_EQUAL_STRING(kSig, j.sig);
    TEST_ASSERT_EQUAL_UINT32(5, j.size);
}
void testBase64() {
    uint8_t out[8] = {};
    const uint8_t der[] = {0x30, 0x45, 0x02, 0x21};
    TEST_ASSERT_EQUAL_UINT32(4, iot::base64Decode(kSig, out, sizeof out));
    TEST_ASSERT_EQUAL_UINT8_ARRAY(der, out, 4);
    TEST_ASSERT_EQUAL_UINT32(6, iot::base64Decode("AAECAwQF", out, sizeof out));
    TEST_ASSERT_EQUAL_UINT32(5, iot::base64Decode("AAECAwQ=", out, sizeof out));
    TEST_ASSERT_EQUAL_UINT8(4, out[4]);
    const char* const bad[] = {"", "MEUCIQ", "MEUCIQ=", "ME=CIQ==", "MEUC!Q==", "M===", "AB=C",
                               "AAECAwQFBgcICQ=="};  // the last is 10 bytes, over the cap
    for (const char* s : bad) { TEST_ASSERT_EQUAL_UINT32_MESSAGE(0, iot::base64Decode(s, out, sizeof out), s); }
}
void testOtaWriter() {
    const iot::OtaJob good = jobOf(5, sha("0f"));
    FakeOta ok;
    TEST_ASSERT_TRUE(install(ok, good, 5) == Result::Ok);
    TEST_ASSERT_TRUE(ok.begun == 5 && ok.flash.size() == 5 && ok.sigLen == 4 && ok.ends == 1);
    FakeOta shortImg, digest, sig, over;
    sig.verifyOk = false;
    TEST_ASSERT_TRUE(install(shortImg, good, 4) == Result::Invalid);
    TEST_ASSERT_TRUE(install(digest, jobOf(5, sha("00")), 5) == Result::Invalid);
    TEST_ASSERT_TRUE(install(sig, good, 5) == Result::Invalid);
    TEST_ASSERT_TRUE(install(over, jobOf(4, sha("0f")), 5) == Result::Invalid);
    for (const FakeOta* f : {&shortImg, &digest, &sig, &over}) { TEST_ASSERT_EQUAL(0, f->ends); }  // never activated
    FakeOta fields;
    TEST_ASSERT_TRUE(install(fields, jobOf(5, sha("0f"), "MEUCIQ="), 5) == Result::Invalid);
    TEST_ASSERT_TRUE(install(fields, jobOf(5, sha("0g")), 5) == Result::Invalid);
    TEST_ASSERT_EQUAL_UINT32(0, fields.begun);  // nothing touched flash
    TEST_ASSERT_TRUE(install(fields, jobOf(iot::kOtaMaxImage + 1U, sha("0f")), 5) == Result::NoSpace);
    fields.beginOk = false;
    TEST_ASSERT_TRUE(install(fields, good, 5) == Result::NoSpace);
    iot::OtaWriter closed(fields.hal());
    TEST_ASSERT_TRUE(closed.feed(kImg, 1) == Result::Invalid && closed.finish() == Result::Invalid);
}
void testOtaPump() {
    uint8_t buf[8] = {};
    const iot::OtaJob good = jobOf(5, sha("0f"));
    gTicks = 0;
    // Full read: one read fills the image, then the writer finishes.
    FakeOta full;
    iot::OtaWriter w1(full.hal());
    FakeStream s1;
    TEST_ASSERT_TRUE(w1.begin(good) == Result::Ok);
    TEST_ASSERT_TRUE(iot::otaPump(s1, w1, buf, sizeof buf, tickOnce));
    TEST_ASSERT_TRUE(w1.finish() == Result::Ok);
    TEST_ASSERT_EQUAL_UINT32(1, s1.reads);
    TEST_ASSERT_EQUAL_INT(1, gTicks);
    // Short reads: 2, 2, 1 bytes; the pump keeps reading until the image is complete.
    FakeOta shortRead;
    iot::OtaWriter w2(shortRead.hal());
    FakeStream s2;
    s2.chunk = 2;
    TEST_ASSERT_TRUE(w2.begin(good) == Result::Ok);
    TEST_ASSERT_TRUE(iot::otaPump(s2, w2, buf, sizeof buf, tickOnce));
    TEST_ASSERT_TRUE(w2.finish() == Result::Ok);
    TEST_ASSERT_EQUAL_UINT32(3, s2.reads);
    // Zero read: the stream stalls after 2 bytes; the pump gives up and the image is never activated.
    FakeOta stalled;
    iot::OtaWriter w3(stalled.hal());
    FakeStream s3;
    s3.chunk = 2;
    s3.zeroAt = 2;
    TEST_ASSERT_TRUE(w3.begin(good) == Result::Ok);
    TEST_ASSERT_FALSE(iot::otaPump(s3, w3, buf, sizeof buf, tickOnce));
    TEST_ASSERT_EQUAL_UINT32(2, w3.received());
    TEST_ASSERT_TRUE(w3.finish() == Result::Invalid);
    TEST_ASSERT_EQUAL(0, stalled.ends);
}
using iot::OtaBoot; using iot::OtaState;
iot::OtaRecord record(OtaState s, uint8_t boots) {
    iot::OtaRecord r{};
    r.magic = iot::kOtaMagic, r.state = s, r.boots = boots;
    std::strcpy(r.job.ver, "1.1.0");
    return r;
}
void testOtaOnBoot() {
    iot::OtaRecord r{};
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.0.0") == OtaBoot::Normal);  // blank storage
    r = record(OtaState::Idle, 0);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.0.0") == OtaBoot::Normal);
    r = record(OtaState::Download, 0);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.0.0") == OtaBoot::Download);
    r = record(OtaState::Trial, 0);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.1.0") == OtaBoot::Trial && r.boots == 1);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.1.0") == OtaBoot::Rollback);  // booted again unconfirmed
    r.boots = 255;
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.1.0") == OtaBoot::Rollback && r.boots == 255);  // capped
    r = record(OtaState::Trial, 2);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.0.0") == OtaBoot::RolledBack);  // the old image runs again
    TEST_ASSERT_TRUE(r.state == OtaState::Idle && r.magic == iot::kOtaMagic);
}
void testOtaOnBootTerminates() {
    // Every job string is full, with no terminator: otaOnBoot must end each one at its last byte.
    iot::OtaRecord r = record(OtaState::Download, 0);
    std::memset(r.job.url, 'A', sizeof r.job.url);
    std::memset(r.job.ver, 'A', sizeof r.job.ver);
    std::memset(r.job.sha256, 'A', sizeof r.job.sha256);
    std::memset(r.job.sig, 'A', sizeof r.job.sig);
    TEST_ASSERT_TRUE(iot::otaOnBoot(r, "1.0.0") == OtaBoot::Download);
    TEST_ASSERT_EQUAL_UINT32(sizeof r.job.url - 1U, std::strlen(r.job.url));
    TEST_ASSERT_EQUAL_UINT32(sizeof r.job.ver - 1U, std::strlen(r.job.ver));
    TEST_ASSERT_EQUAL_UINT32(sizeof r.job.sha256 - 1U, std::strlen(r.job.sha256));
    TEST_ASSERT_EQUAL_UINT32(sizeof r.job.sig - 1U, std::strlen(r.job.sig));
}
void testOtaAgentDownload() {
    Dev d, d2;
    testsupport::FakeSys sys;
    FakeOta f, g;
    iot::OtaAgent a(d.dev, sys.hal(), f.hal(), OtaBoot::Normal);
    a.step(0, true);
    TEST_ASSERT_TRUE(!a.trial() && f.saves == 0);  // nothing to do
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "1.1.0", 5)) == Ack::ok());
    a.step(100, true);
    TEST_ASSERT_TRUE(f.saved.state == OtaState::Download);
    TEST_ASSERT_EQUAL_STRING("1.1.0", f.saved.job.ver);
    a.step(100 + iot::kOtaRestartGraceMs - 1U, true);
    TEST_ASSERT_EQUAL_UINT32(0, sys.restarts);  // the ok ack goes out first
    a.step(100 + iot::kOtaRestartGraceMs, true);
    TEST_ASSERT_TRUE(sys.restarts == 1 && f.saves == 1);
    g.saveOk = false;
    iot::OtaAgent b(d2.dev, sys.hal(), g.hal(), OtaBoot::Normal);
    TEST_ASSERT_TRUE(start(d2.dev, job(kUrl, "1.1.0", 5)) == Ack::ok());
    b.step(0, true);
    b.step(5000, true);
    TEST_ASSERT_FALSE(d2.dev.otaActive());  // not saved: dropped, no restart; the server times the job out
    TEST_ASSERT_EQUAL_UINT32(1, sys.restarts);
}
void testOtaAgentTrial() {
    Dev d, d2;
    testsupport::FakeSys sys;
    FakeOta f, g;
    iot::OtaAgent a(d.dev, sys.hal(), f.hal(), OtaBoot::Trial);
    TEST_ASSERT_TRUE(a.trial());
    TEST_ASSERT_TRUE(start(d.dev, job(kUrl, "1.2.0", 5)) == Ack::rejected(AckReason::Busy));
    a.step(1000, false);  // the window starts at the first step
    a.step(1000 + iot::kOtaWindowMs - 1U, false);
    TEST_ASSERT_EQUAL(0, f.rollbacks);
    a.step(1000 + iot::kOtaWindowMs, false);
    TEST_ASSERT_TRUE(f.rollbacks == 1 && f.confirms == 0);
    g.saveOk = false;
    iot::OtaAgent b(d2.dev, sys.hal(), g.hal(), OtaBoot::Trial);
    b.step(0, true);
    TEST_ASSERT_TRUE(b.trial());  // the save failed: retried on the next step
    g.saveOk = true;
    b.step(10, true);
    TEST_ASSERT_TRUE(g.confirms == 2 && !b.trial() && !d2.dev.otaActive() && g.saved.state == OtaState::Idle);
    b.step(10 + iot::kOtaWindowMs, false);
    TEST_ASSERT_EQUAL(0, g.rollbacks);
}
void testOtaBackupPlan() {
    uint32_t addr = 0;
    TEST_ASSERT_TRUE(iot::otaBackupPlan(400000, 450000, 0x200000, addr));
    TEST_ASSERT_EQUAL_UINT32(450560, addr);  // above both images, on a 4 KB sector
    TEST_ASSERT_TRUE(iot::otaBackupPlan(450000, 400000, 0x200000, addr));
    TEST_ASSERT_EQUAL_UINT32(450560, addr);
    TEST_ASSERT_TRUE(iot::otaBackupPlan(696320, 696320, 0x200000, addr));  // 3 x 170 sectors fit
    TEST_ASSERT_FALSE(iot::otaBackupPlan(720896, 720896, 0x200000, addr));
}
}  // namespace
void runOtaTests() {
    RUN_TEST(testOtaStartKeepsJob);
    RUN_TEST(testBase64);
    RUN_TEST(testOtaWriter);
    RUN_TEST(testOtaPump);
    RUN_TEST(testOtaOnBoot);
    RUN_TEST(testOtaOnBootTerminates);
    RUN_TEST(testOtaAgentDownload);
    RUN_TEST(testOtaAgentTrial);
    RUN_TEST(testOtaBackupPlan);
}
