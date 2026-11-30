#include "iot_http.h"

#include <string.h>

#include "iot_assert.h"

namespace iot {

Result endpointUrl(const char* base, const char* suffix, char (&out)[kMaxUrl + 1]) {
    IOT_ASSERT(base != nullptr);
    IOT_ASSERT(suffix != nullptr);
    out[0] = '\0';
    if (base == nullptr || suffix == nullptr) {
        return Result::Invalid;
    }
    size_t n = strnlen(base, kMaxUrl + 1);
    const size_t s = strnlen(suffix, kMaxUrl + 1);
    if (n > 0 && n <= kMaxUrl && base[n - 1] == '/') {
        --n;
    }
    if (n + s > kMaxUrl) {  // also catches a base longer than kMaxUrl
        return Result::Invalid;
    }
    memcpy(out, base, n);
    memcpy(out + n, suffix, s);
    out[n + s] = '\0';
    return Result::Ok;
}

ArraySplitter::ArraySplitter(char* buf, size_t cap) : buf_(buf), cap_(cap) {
    IOT_ASSERT(buf != nullptr);
    IOT_ASSERT(cap > 0);
}

void ArraySplitter::reset() {
    len_ = 0;
    depth_ = 0;
    inString_ = false;
    escape_ = false;
    overflow_ = false;
}

void ArraySplitter::append(char c) {
    IOT_ASSERT(depth_ >= 2);
    IOT_ASSERT(len_ <= cap_);
    if (len_ < cap_) {
        buf_[len_++] = c;
    } else {
        overflow_ = true;
    }
}

void ArraySplitter::emit(Inbox& inbox) {
    IOT_ASSERT(depth_ == 1);
    IOT_ASSERT(len_ <= cap_);
    if (overflow_) {
        ++dropped_;
    } else {
        (void)inbox.push(buf_, len_);  // a full inbox counts its own drop
    }
    len_ = 0;
    overflow_ = false;
}

// ponytail: a top-level element that is not an object (a string holding '{') would confuse the
// splitter. The server only sends envelope objects, and the parser rejects what comes out.
// Track strings at depth 1 if another server ever sends mixed arrays.
void ArraySplitter::feed(const char* data, size_t len, Inbox& inbox) {
    IOT_ASSERT(data != nullptr || len == 0);
    for (size_t i = 0; i < len; ++i) {
        const char c = data[i];
        if (depth_ < 2) {
            if (depth_ == 0 && c == '[') {
                depth_ = 1;
            } else if (depth_ == 1 && c == '{') {
                depth_ = 2;
                append(c);
            } else if (depth_ == 1 && c == ']') {
                depth_ = 0;
            }
            continue;  // commas, whitespace and anything else between objects
        }
        append(c);
        if (inString_) {
            if (escape_) {
                escape_ = false;
            } else if (c == '\\') {
                escape_ = true;
            } else if (c == '"') {
                inString_ = false;
            }
        } else if (c == '"') {
            inString_ = true;
        } else if (c == '{' || c == '[') {
            ++depth_;
        } else if (c == '}' || c == ']') {
            --depth_;
            if (depth_ == 1) {
                emit(inbox);
            }
        }
    }
    IOT_ASSERT(depth_ < 2 || len_ > 0);
}

}  // namespace iot
