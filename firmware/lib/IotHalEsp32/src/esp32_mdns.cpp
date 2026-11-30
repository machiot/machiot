#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr uint32_t kTtlMs = 60000U;   // a DHCP move is picked up within a minute
constexpr uint32_t kQueryMs = 1500U;  // under the transport's 2 s connect timeout
constexpr size_t kSuffixLen = 6;      // ".local"

bool started = false;
char cachedHost[kMaxHost + 1] = {};
char cachedIp[kMaxIp + 1] = {};
uint32_t cachedAtMs = 0;
}  // namespace

bool resolveLocal(const Url& u, char (&out)[kMaxIp + 1]) {
    if (!kMdns || u.tls() || !isLocalHost(u.host) || WiFi.status() != WL_CONNECTED) {
        return false;
    }
    const uint32_t now = millis();
    if (cachedIp[0] == '\0' || strcmp(cachedHost, u.host) != 0 || now - cachedAtMs >= kTtlMs) {
        if (!started) {
            const char* me = WiFi.getHostname();
            started = MDNS.begin(me != nullptr ? me : "iot");
        }
        char name[kMaxHost + 1] = {};
        memcpy(name, u.host, strlen(u.host) - kSuffixLen);  // queryHost wants the name without ".local"
        const IPAddress ip = started ? MDNS.queryHost(name, kQueryMs) : IPAddress();
        if (static_cast<uint32_t>(ip) == 0) {
            if (kLog) {
                Serial.printf("mdns: %s did not answer\n", u.host);
            }
            return false;
        }
        strlcpy(cachedIp, ip.toString().c_str(), sizeof cachedIp);
        strlcpy(cachedHost, u.host, sizeof cachedHost);
        cachedAtMs = now;
    }
    memcpy(out, cachedIp, sizeof out);
    return true;
}

const char* localUrl(const char* url, char* buf, size_t cap) {
    IOT_ASSERT(url != nullptr);
    Url u{};
    char ip[kMaxIp + 1];
    if (parseUrl(url, u) != Result::Ok || !resolveLocal(u, ip) || withHost(url, ip, buf, cap) != Result::Ok) {
        return url;
    }
    return buf;
}

}  // namespace esp32
}  // namespace iot
