#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

#include <stdio.h>
#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp32 {

namespace {
constexpr uint8_t kBootPin = 0;
constexpr uint32_t kPortalSec = 600;
constexpr uint32_t kHttpTimeoutMs = 10000;
constexpr uint16_t kPollMs = 10;
constexpr uint16_t kWindowPolls = 100;
constexpr uint16_t kHoldPolls = 300;

// ponytail: costs 1 s on every boot. A "reset" command or a long-press during operation removes it.
bool factoryResetHeld() {
    pinMode(kBootPin, INPUT_PULLUP);
    uint16_t i = 0;
    while (i < kWindowPolls && digitalRead(kBootPin) == HIGH) {
        vTaskDelay(pdMS_TO_TICKS(kPollMs));
        ++i;
    }
    if (i == kWindowPolls) {
        return false;
    }
    uint16_t held = 0;
    while (held < kHoldPolls && digitalRead(kBootPin) == LOW) {
        vTaskDelay(pdMS_TO_TICKS(kPollMs));
        ++held;
    }
    IOT_ASSERT(held <= kHoldPolls);
    return held == kHoldPolls;
}

constexpr uint32_t kSerialWindowMs = 5000;
constexpr uint32_t kLineMs = 120000;
constexpr uint32_t kJoinMs = 20000;
constexpr size_t kMaxSsid = 32;
constexpr size_t kMaxWifiPass = 63;

bool serialChosen() {
    Serial.println("setup: send s within 5 s for serial setup; otherwise the Wi-Fi portal starts");
    const uint32_t start = millis();
    while (millis() - start < kSerialWindowMs) {
        if (Serial.available() > 0 && Serial.read() == 's') {
            vTaskDelay(pdMS_TO_TICKS(100));
            while (Serial.available() > 0) {
                (void)Serial.read();
            }
            return true;
        }
        vTaskDelay(pdMS_TO_TICKS(kPollMs));
    }
    return false;
}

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
    Serial.setTimeout(1000);
    if (ok) {
        WiFi.mode(WIFI_STA);
        WiFi.begin(ssid, passLen > 0 ? pass : nullptr);
        const uint32_t start = millis();
        while (WiFi.status() != WL_CONNECTED && millis() - start < kJoinMs) {
            vTaskDelay(pdMS_TO_TICKS(100));
        }
        ok = WiFi.status() == WL_CONNECTED;
        Serial.println(ok ? "Wi-Fi connected" : "Wi-Fi join failed");
    }
    memset(pass, 0, sizeof pass);
    if (!ok) {
        ca[0] = '\0';
        Serial.println("serial setup failed: starting the Wi-Fi portal");
    }
    return ok;
}

void apName(char (&out)[21]) {
    uint8_t mac[6] = {};
    WiFi.macAddress(mac);
    (void)snprintf(out, sizeof out, "machiot-setup-%02X%02X%02X", mac[3], mac[4], mac[5]);
}

Result readResponse(HTTPClient& http, Credentials& out) {
    const int size = http.getSize();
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
    if (parseUrl(server, u) != Result::Ok) {
        return Result::Invalid;
    }
    const bool schemeOk = u.scheme == Scheme::Https || (kAllowPlaintext && u.scheme == Scheme::Http);
    if (!schemeOk) {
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
    WiFiClientSecure tls;
    WiFiClient plain;
    tls.setCACert(caPem);
    WiFiClient& net = u.tls() ? static_cast<WiFiClient&>(tls) : plain;
    HTTPClient http;
    http.setTimeout(kHttpTimeoutMs);
    char local[kMaxUrl + 1];
    if (!http.begin(net, localUrl(url, local, sizeof local))) {
        return Result::Invalid;
    }
    http.addHeader("Content-Type", "application/json");
    const int code = http.POST(reinterpret_cast<uint8_t*>(body), len);
    const Result r = code == 200 ? readResponse(http, out) : Result::Invalid;
    if (kLog && r != Result::Ok) {
        Serial.printf("provision: http %d\n", code);
    }
    http.end();
    return r;
}

}

Result ensureProvisioned(Credentials& out, const char* board, const char* fw, const char*& caPem, bool background) {
    IOT_ASSERT(board != nullptr && fw != nullptr);
    IOT_ASSERT(caPem != nullptr);
    WiFiManager wm;
    wm.setConfigPortalTimeout(kPortalSec);
    if (factoryResetHeld()) {
        clearCredentials();
        wm.resetSettings();
    }
    char ap[21];
    apName(ap);
    static char ca[kMaxCaPem];
    if (loadCredentials(out) == Result::Ok) {
        if (loadCa(ca) == Result::Ok) {
            caPem = ca;
        }
        if (background) {
            // ponytail: no portal on a failed join in loop mode; a factory reset reaches it (and drops the loop)
            WiFi.mode(WIFI_STA);
            WiFi.begin();
            return Result::Ok;
        }
        return wm.autoConnect(ap) ? Result::Ok : Result::Invalid;
    }
    char server[kMaxUrl + 1] = {};
    char token[kMaxSecret + 1] = {};
    Result r = Result::Invalid;
    if (serialSetup(server, token, ca)) {
        r = requestCredentials(server, token, board, fw, ca[0] != '\0' ? ca : caPem, out);
    } else {
        // ponytail: open AP. The token is single-use and expires in 15 min, so sniffing it gains little;
        WiFiManagerParameter s("server", "Server URL (https://...)", "", static_cast<int>(kMaxUrl));
        WiFiManagerParameter t("token", "Device token", "", static_cast<int>(kMaxSecret));
        wm.addParameter(&s);
        wm.addParameter(&t);
        if (wm.startConfigPortal(ap)) {
            r = requestCredentials(s.getValue(), t.getValue(), board, fw, caPem, out);
        }
    }
    memset(token, 0, sizeof token);
    if (r != Result::Ok || saveCa(ca) != Result::Ok || saveCredentials(out) != Result::Ok) {
        if (kLog) {
            Serial.println("provisioning failed, restarting");
        }
        return Result::Invalid;
    }
    if (kLog) {
        Serial.printf("provisioned as %s, restarting\n", out.deviceId);
    }
    esp_restart();
    return Result::Ok;
}

}
}
