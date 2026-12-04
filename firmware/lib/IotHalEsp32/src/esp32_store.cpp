#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr const char* kNs = "iot";
constexpr const char* kLoopKey = "loop";

bool loadLoop(void*, uint8_t* out, size_t cap, size_t& len) {
    IOT_ASSERT(out != nullptr);
    Preferences p;
    if (!p.begin(kNs, true)) {
        return false;  // namespace absent: nothing stored
    }
    const size_t n = p.getBytesLength(kLoopKey);
    const bool ok = n > 0U && n <= cap && p.getBytes(kLoopKey, out, cap) == n;
    p.end();
    if (ok) {
        len = n;
    }
    return ok;
}

// One NVS blob write: NVS writes the new entry before erasing the old, so a failure keeps the old record.
bool saveLoop(void*, const uint8_t* rec, size_t len) {
    IOT_ASSERT(rec != nullptr && len <= kStopRecordBytes);
    Preferences p;
    if (!p.begin(kNs, false)) {
        return false;
    }
    const bool ok = p.putBytes(kLoopKey, rec, len) == len;
    p.end();
    return ok;
}

const LoopStore kStore = {nullptr, &loadLoop, &saveLoop};
}  // namespace

Result loadCredentials(Credentials& out) {
    out = Credentials{};
    Preferences p;
    if (!p.begin(kNs, true)) {
        return Result::Invalid;  // namespace absent: never provisioned
    }
    const bool ok = p.getString("id", out.deviceId, sizeof out.deviceId) > 0 &&
                    p.getString("secret", out.secret, sizeof out.secret) > 0 &&
                    p.getString("mqtt", out.url, sizeof out.url) > 0;
    p.end();
    if (!ok || checkCredentials(out) != Result::Ok) {
        out = Credentials{};
        return Result::Invalid;
    }
    IOT_ASSERT(out.deviceId[0] != '\0');
    return Result::Ok;
}

Result saveCredentials(const Credentials& c) {
    IOT_ASSERT(c.deviceId[0] != '\0');
    if (checkCredentials(c) != Result::Ok) {
        return Result::Invalid;
    }
    Preferences p;
    if (!p.begin(kNs, false)) {
        return Result::Invalid;
    }
    const bool ok = p.putString("id", c.deviceId) > 0 && p.putString("secret", c.secret) > 0 &&
                    p.putString("mqtt", c.url) > 0;
    p.end();
    IOT_ASSERT(ok);
    return ok ? Result::Ok : Result::NoSpace;
}

Result loadCa(char (&out)[kMaxCaPem]) {
    out[0] = '\0';
    Preferences p;
    if (!p.begin(kNs, true)) {
        return Result::Invalid;
    }
    const bool ok = p.isKey("ca") && p.getString("ca", out, sizeof out) > 1;
    p.end();
    if (!ok) {
        out[0] = '\0';
    }
    return ok ? Result::Ok : Result::Invalid;
}

Result saveCa(const char* pem) {
    IOT_ASSERT(pem != nullptr);
    Preferences p;
    if (!p.begin(kNs, false)) {
        return Result::Invalid;
    }
    const bool ok = pem[0] == '\0' ? (!p.isKey("ca") || p.remove("ca")) : p.putString("ca", pem) > 0;
    p.end();
    return ok ? Result::Ok : Result::NoSpace;
}

void clearCredentials() {
    Preferences p;
    if (p.begin(kNs, false)) {
        (void)p.clear();
        p.end();
    }
}

const LoopStore& loopStore() { return kStore; }

}  // namespace esp32
}  // namespace iot
