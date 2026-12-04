#include "iot_hal_esp8266.h"

#include <stdio.h>
#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
constexpr uint8_t kFlashPin = 0;  // the NodeMCU FLASH button
constexpr uint32_t kPortalSec = 600;
constexpr uint16_t kHttpTimeoutMs = 10000;
constexpr uint16_t kPollMs = 10;
constexpr uint16_t kWindowPolls = 100;    // 1 s to press FLASH after boot
constexpr uint16_t kHoldPolls = 300;      // then hold it for 3 s
constexpr time_t kMinEpoch = 1735689600;  // 2025-01-01: anything earlier means no SNTP answer yet
constexpr uint16_t kClockPolls = 200;     // 200 x 50 ms = 10 s

// Waits without delay(), which the coding standard bans; yield() keeps the watchdog fed.
void pauseMs(uint32_t ms) {
    const uint32_t start = millis();
    while (millis() - start < ms) {
        yield();
    }
}

// ponytail: costs 1 s on every boot, as on ESP32.
bool factoryResetHeld() {
    pinMode(kFlashPin, INPUT_PULLUP);
    uint16_t i = 0;
    while (i < kWindowPolls && digitalRead(kFlashPin) == HIGH) {
        pauseMs(kPollMs);
        ++i;
    }
    if (i == kWindowPolls) {
        return false;
    }
    uint16_t held = 0;
    while (held < kHoldPolls && digitalRead(kFlashPin) == LOW) {
        pauseMs(kPollMs);
        ++held;
    }
    IOT_ASSERT(held <= kHoldPolls);
    return held == kHoldPolls;
}

// ponytail: public NTP servers. A site without internet access needs an NTP field in the portal.
bool clockOk() {
    configTime(0, 0, "pool.ntp.org", "time.nist.gov");
    uint16_t i = 0;
    while (i < kClockPolls && time(nullptr) < kMinEpoch) {
        pauseMs(50);
        ++i;
    }
    IOT_ASSERT(i <= kClockPolls);
    return time(nullptr) >= kMinEpoch || kAllowPlaintext;
}

constexpr uint32_t kSerialWindowMs = 5000;  // only on an unprovisioned board
constexpr uint32_t kLineMs = 120000;
constexpr uint32_t kJoinMs = 20000;
constexpr size_t kMaxSsid = 32;
constexpr size_t kMaxWifiPass = 63;

bool serialChosen() {
    Serial.println("setup: send s within 5 s for serial setup; otherwise the Wi-Fi portal starts");
    const uint32_t start = millis();
    while (millis() - start < kSerialWindowMs) {
        if (Serial.available() > 0 && Serial.read() == 's') {
            pauseMs(100);
            while (Serial.available() > 0) {
                (void)Serial.read();  // the rest of the "s" line
            }
            return true;
        }
        pauseMs(kPollMs);
    }
    return false;
}

// One line, up to 3 tries. Values are never echoed: the password and token pass through here.
template <size_t N>
bool ask(const char* prompt, char (&out)[N], bool allowEmpty) {
    for (uint8_t tries = 0; tries < 3; ++tries) {
        Serial.printf("%s: ", prompt);
        char raw[N + 1];
        const size_t n = Serial.readBytesUntil('\n', raw, sizeof raw);
        if (n == sizeof raw) {
            while (Serial.available() > 0 && Serial.read() != '\n') {
            }
        }
        const Result r = takeLine(raw, n, out, N);
        memset(raw, 0, sizeof raw);
        if (r == Result::Ok && (allowEmpty || out[0] != '\0')) {
            Serial.println("ok");
            return true;
        }
        Serial.println(r == Result::NoSpace ? "too long" : "invalid, try again");
    }
    return false;
}

// Serial setup, as on ESP32: Wi-Fi, server URL, token and an optional server CA (into ca, PEM, empty for the
// built-in one), then join the Wi-Fi and store it in flash (so autoConnect finds it on later boots).
// False when not chosen or it fails: the portal runs then.
bool serialSetup(char (&server)[kMaxUrl + 1], char (&token)[kMaxSecret + 1], char (&ca)[kMaxCaPem]) {
    if (!serialChosen()) {
        return false;
    }
    Serial.setTimeout(kLineMs);
    char ssid[kMaxSsid + 1] = {};
    char pass[kMaxWifiPass + 1] = {};
    bool ok = ask("Wi-Fi name", ssid, false) && ask("Wi-Fi password (empty for open)", pass, true) &&
              ask("Server URL", server, false) && ask("Token", token, false);
    if (ok) {
        char b64[kMaxCaB64 + 1] = {};
        ok = ask("CA certificate (base64, empty for built-in)", b64, true);
        if (ok && b64[0] != '\0' && caPemFromBase64(b64, ca, sizeof ca) != Result::Ok) {
            Serial.println("CA certificate invalid");
            ok = false;
        }
    }
    const size_t passLen = strnlen(pass, sizeof pass);
    if (ok && passLen > 0 && passLen < 8) {
        Serial.println("Wi-Fi password must be empty or 8-63 characters");
        ok = false;
    }
    Serial.setTimeout(1000);  // the Stream default
    if (ok) {
        WiFi.mode(WIFI_STA);
        // Core 3.x defaults to persistent(false): without this the join is RAM-only, and after the
        // restart autoConnect finds no saved Wi-Fi and opens the portal. Off again so later calls don't wear flash.
        WiFi.persistent(true);
        WiFi.begin(ssid, passLen > 0 ? pass : nullptr);
        WiFi.persistent(false);
        const uint32_t start = millis();
        while (WiFi.status() != WL_CONNECTED && millis() - start < kJoinMs) {
            pauseMs(100);
        }
        ok = WiFi.status() == WL_CONNECTED;
        Serial.println(ok ? "Wi-Fi connected" : "Wi-Fi join failed");
    }
    memset(pass, 0, sizeof pass);
    if (!ok) {
        ca[0] = '\0';  // the portal uses the built-in CA
        Serial.println("serial setup failed: starting the Wi-Fi portal");
    }
    return ok;
}

void apName(char (&out)[21]) {
    uint8_t mac[6] = {};
    WiFi.macAddress(mac);
    (void)snprintf(out, sizeof out, "machiot-setup-%02X%02X%02X", mac[3], mac[4], mac[5]);
}

template <size_t N>
bool copyField(char (&dst)[N], const char* src) {
    const size_t n = src != nullptr ? strnlen(src, N) : N;
    if (n == 0 || n >= N) {
        return false;
    }
    memcpy(dst, src, n);
    dst[n] = '\0';
    return true;
}

// WiFiManager lives only inside these two helpers: its heap is freed before the HTTPS request.
bool joinWifi(const char* ap) {
    WiFiManager wm;
    wm.setConfigPortalTimeout(kPortalSec);
    return wm.autoConnect(ap);
}

// ponytail: open AP, as on ESP32 (single-use token, 15-minute expiry).
bool portal(const char* ap, bool wipe, char (&server)[kMaxUrl + 1], char (&token)[kMaxSecret + 1]) {
    WiFiManager wm;
    wm.setConfigPortalTimeout(kPortalSec);
    if (wipe) {
        wm.resetSettings();
    }
    WiFiManagerParameter s("server", "Server URL (https://...)", "", static_cast<int>(kMaxUrl));
    WiFiManagerParameter t("token", "Device token", "", static_cast<int>(kMaxSecret));
    wm.addParameter(&s);
    wm.addParameter(&t);
    return wm.startConfigPortal(ap) && copyField(server, s.getValue()) && copyField(token, t.getValue());
}

Result readResponse(HTTPClient& http, Credentials& out) {
    const int size = http.getSize();  // Content-Length; the server always sends it
    WiFiClient* s = http.getStreamPtr();
    if (size <= 0 || static_cast<size_t>(size) > kMaxProvisionResponse || s == nullptr) {
        return Result::Invalid;
    }
    char buf[kMaxProvisionResponse];
    const size_t n = s->readBytes(buf, static_cast<size_t>(size));
    IOT_ASSERT(n <= sizeof buf);
    return n == static_cast<size_t>(size) ? parseProvisionResponse(buf, n, out) : Result::Invalid;
}

Result requestCredentials(const char* server, const char* token, const char* board, const char* fw,
                          const char* caPem, Credentials& out) {
    IOT_ASSERT(server != nullptr && token != nullptr);
    IOT_ASSERT(caPem != nullptr);
    Url u{};
    if (parseUrl(server, u) != Result::Ok ||
        !(u.scheme == Scheme::Https || (kAllowPlaintext && u.scheme == Scheme::Http))) {
        return Result::Invalid;
    }
    size_t n = strnlen(server, kMaxUrl + 1);
    n = (n > 0 && server[n - 1] == '/') ? n - 1 : n;
    char url[kMaxUrl + 1];
    char body[256];
    size_t len = 0;
    const int w = snprintf(url, sizeof url, "%.*s/v1/device/provision", static_cast<int>(n), server);
    if (w <= 0 || static_cast<size_t>(w) >= sizeof url ||
        encodeProvisionRequest(token, board, fw, body, sizeof body, len) != Result::Ok) {
        return Result::Invalid;
    }
    BearSSL::WiFiClientSecure tls;
    BearSSL::X509List ca;
    WiFiClient plain;
    if (u.tls()) {
        if (!ca.append(caPem)) {
            return Result::Invalid;
        }
        tls.setTrustAnchors(&ca);
        fitTlsBuffers(tls, u);
    }
    WiFiClient& net = u.tls() ? static_cast<WiFiClient&>(tls) : plain;
    HTTPClient http;
    http.setTimeout(kHttpTimeoutMs);
    if (!http.begin(net, url)) {
        return Result::Invalid;
    }
    http.addHeader("Content-Type", "application/json");
    const int code = http.POST(reinterpret_cast<uint8_t*>(body), len);
    const Result r = code == 200 ? readResponse(http, out) : Result::Invalid;
    if (kLog && r != Result::Ok) {
        Serial.printf("provision: http %d\n", code);  // never the token or the body
    }
    http.end();
    return r;
}

}  // namespace

bool netReady() { return WiFi.status() == WL_CONNECTED && (time(nullptr) >= kMinEpoch || kAllowPlaintext); }

Result ensureProvisioned(Credentials& out, const char* board, const char* fw, const char*& caPem, bool background) {
    IOT_ASSERT(board != nullptr && fw != nullptr);
    IOT_ASSERT(caPem != nullptr);
    const bool wipe = factoryResetHeld();
    if (wipe) {
        clearCredentials();
    }
    char ap[21];
    apName(ap);
    static char ca[kMaxCaPem];  // the server's own CA, kept for the transport and OTA
    if (loadCredentials(out) == Result::Ok) {
        if (loadCa(ca) == Result::Ok) {
            caPem = ca;
        }
        if (background) {
            // ponytail: no portal on a failed join in loop mode; a factory reset reaches it (and drops the loop)
            WiFi.mode(WIFI_STA);
            WiFi.begin();  // the network WiFiManager saved
            configTime(0, 0, "pool.ntp.org", "time.nist.gov");  // SNTP answers once the join completes
            return Result::Ok;
        }
        return joinWifi(ap) && clockOk() ? Result::Ok : Result::Invalid;
    }
    char server[kMaxUrl + 1] = {};
    char token[kMaxSecret + 1] = {};
    const bool got = (serialSetup(server, token, ca) || portal(ap, wipe, server, token)) && clockOk() &&
                     requestCredentials(server, token, board, fw, ca[0] != '\0' ? ca : caPem, out) == Result::Ok;
    memset(token, 0, sizeof token);
    // The CA first: credentials without their CA would fail every TLS connect until a factory reset.
    if (!got || saveCa(ca) != Result::Ok || saveCredentials(out) != Result::Ok) {
        return Result::Invalid;
    }
    if (kLog) {
        Serial.printf("provisioned as %s, restarting\n", out.deviceId);
    }
    ESP.restart();  // D-002: start the runtime from a clean heap
    return Result::Ok;
}

}  // namespace esp8266
}  // namespace iot
