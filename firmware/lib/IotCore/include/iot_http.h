#pragma once
#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"
#include "iot_mqtt.h"
#include "iot_types.h"

namespace iot {

constexpr size_t kMaxAuth = 7 + kIdLen + 1 + kMaxSecret;

#define IOT_HTTP_STR2(x) #x
#define IOT_HTTP_STR(x) IOT_HTTP_STR2(x)
// max= asks the server for no more downlinks per response than the inbox holds; the rest stay queued on the server.
constexpr const char* kMessagesPath = "/messages?max=" IOT_HTTP_STR(IOT_INBOX_SLOTS);
constexpr const char* kCommandsPath = "/commands?wait=0&max=" IOT_HTTP_STR(IOT_INBOX_SLOTS);

[[nodiscard]] Result endpointUrl(const char* base, const char* suffix, char (&out)[kMaxUrl + 1]);

class ArraySplitter {
public:
    ArraySplitter(char* buf, size_t cap);
    void reset();
    void feed(const char* data, size_t len, Inbox& inbox);
    uint32_t dropped() const { return dropped_; }

private:
    void append(char c);
    void emit(Inbox& inbox);

    char* buf_;
    size_t cap_;
    size_t len_ = 0;
    uint32_t depth_ = 0;
    bool inString_ = false;
    bool escape_ = false;
    bool overflow_ = false;
    uint32_t dropped_ = 0;
};

}
