#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <stdio.h>
#include <string.h>

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
constexpr uint16_t kTimeoutMs = 10000;

Http& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<Http*>(ctx);
}

bool due(uint32_t nowMs, uint32_t atMs) { return static_cast<int32_t>(nowMs - atMs) >= 0; }
}  // namespace

Http::Http() : sink_(this) {}

size_t Http::Sink::write(const uint8_t* data, size_t len) {
    IOT_ASSERT(owner != nullptr);
    IOT_ASSERT(data != nullptr || len == 0);
    owner->split_.feed(reinterpret_cast<const char*>(data), len, owner->inbox_);
    return len;  // always "written": HTTPClient treats a short write as an error
}

Result Http::begin(const Credentials& c, const char* caPem, Deliver deliver, void* ctx) {
    IOT_ASSERT(caPem != nullptr);
    IOT_ASSERT(deliver != nullptr);
    Url u{};
    if (caPem == nullptr || deliver == nullptr || checkCredentials(c) != Result::Ok ||
        parseUrl(c.url, u) != Result::Ok || endpointUrl(c.url, "/messages", msgs_) != Result::Ok ||
        endpointUrl(c.url, "/commands?wait=0", cmds_) != Result::Ok) {
        return Result::Invalid;
    }
    const int n = snprintf(auth_, sizeof auth_, "Device %s:%s", c.deviceId, c.secret);
    if (n < 0 || static_cast<size_t>(n) >= sizeof auth_) {
        return Result::Invalid;
    }
    deliver_ = deliver;
    ctx_ = ctx;
    if (u.tls()) {
        if (!ca_.append(caPem)) {
            return Result::Invalid;
        }
        tls_.setTrustAnchors(&ca_);
        url_ = u;
        // buffers are fitted on the first request: the probe needs WiFi
        net_ = &tls_;
    }
    http_.setReuse(true);  // one keep-alive connection for every request
    http_.setTimeout(kTimeoutMs);
    return Result::Ok;
}

// One request. The reply is read only on 200 and goes through the splitter into the inbox.
bool Http::exchange(const char* url, size_t bodyLen) {
    IOT_ASSERT(url != nullptr);
    IOT_ASSERT(bodyLen <= sizeof scratch_);
    split_.reset();
    if (!fitted_ && net_ == &tls_) {
        fitTlsBuffers(tls_, url_);
    }
    fitted_ = true;
    int code = -1;
    bool ok = false;
    if (http_.begin(*net_, url)) {
        http_.addHeader("Authorization", auth_);
        if (bodyLen > 0) {
            http_.addHeader("Content-Type", "application/json");
            code = http_.POST(reinterpret_cast<uint8_t*>(scratch_), bodyLen);
        } else {
            code = http_.GET();
        }
        ok = code == 200 && http_.writeToStream(&sink_) >= 0;
        http_.end();
    }
    if (ok) {
        backoff_.reset();
        return true;
    }
    if (kLog) {
        Serial.printf("http: %s failed code=%d\n", bodyLen > 0 ? "post" : "get", code);
    }
    if (code != 400 && code != 413) {
        failed_ = true;
        session_ = false;
    }
    return false;
}

void Http::poll(uint32_t nowMs, uint8_t jitter) {
    IOT_ASSERT(deliver_ != nullptr);
    if (failed_) {
        failed_ = false;
        down_ = true;
        session_ = false;
        retryAtMs_ = nowMs + backoff_.next(jitter);
    } else if (down_) {
        if (due(nowMs, retryAtMs_) && netReady()) {
            down_ = false;  // the runtime sees the link up and sends a hello
        }
    } else if (session_ && due(nowMs, pollAtMs_)) {
        // ponytail: downlinks are short-polled with wait=0 every kHttpPollMs, not long-polled: a
        // long poll blocks HTTPClient for up to 30 s and stalls every uplink. Upgrade path: a
        // non-blocking client on a second connection, on boards with the RAM.
        pollAtMs_ = nowMs + kHttpPollMs;
        (void)exchange(cmds_, 0);
    }
    // Pop before deliver: Runtime::receive decodes into its own pool before it sends, so the slot
    // is free for the ack reply that exchange() may push from inside deliver().
    const char* data = nullptr;
    size_t len = 0;
    for (uint8_t i = 0; i < kInboxSlots && inbox_.peek(data, len); ++i) {
        inbox_.pop();
        deliver_(ctx_, data, len);
    }
}

Link Http::link() { return Link{this, &Http::linkConnected, &Http::linkSend}; }

bool Http::linkConnected(void* ctx) {
    Http& h = self(ctx);
    return !h.down_ && !h.failed_ && netReady();
}

bool Http::linkSend(void* ctx, const char* data, size_t len) {
    Http& h = self(ctx);
    IOT_ASSERT(data != nullptr);
    char type[8];
    if (h.down_ || h.failed_ || data == nullptr || len == 0 || len > kMaxEnvelopeBytes ||
        !uplinkType(data, len, type)) {
        return false;
    }
    const bool hello = strcmp(type, "hello") == 0;
    if (!hello && !h.session_) {
        return false;  // 5b would answer 409 hello_required
    }
    // ponytail: one envelope per POST, no batching (the protocol allows 16). Batch when uplink rate matters.
    h.scratch_[0] = '[';
    memcpy(h.scratch_ + 1, data, len);
    h.scratch_[len + 1] = ']';
    const bool ok = h.exchange(h.msgs_, len + 2);
    if (ok && hello) {
        h.session_ = true;
        h.pollAtMs_ = static_cast<uint32_t>(millis());
    } else if (hello) {
        h.failed_ = true;  // a 400/413 hello would retry at once; poll() applies the back-off
    }
    return ok;
}

}  // namespace esp8266
}  // namespace iot
