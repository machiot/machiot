#include "iot_dispatch.h"

#include <string.h>

#include "iot_assert.h"

namespace iot {
namespace {

// Length of s, or max + 1 when s is longer than max.
size_t boundedLen(const char* s, size_t max) {
    IOT_ASSERT(s != nullptr);
    size_t n = 0;
    while (n <= max && s[n] != '\0') {  // bound: max + 1 iterations
        ++n;
    }
    IOT_ASSERT(n <= max + 1);
    return n;
}

}  // namespace

Result Dispatcher::add(const char* name, CommandFn fn, void* ctx) {
    IOT_ASSERT(name != nullptr && fn != nullptr);
    IOT_ASSERT(count_ <= kMaxCommands);
    IOT_ASSERT(!frozen_);  // D-001: the table is fixed once frozen
    if (frozen_) {
        return Result::Frozen;
    }
    if (count_ >= kMaxCommands) {
        return Result::NoSpace;
    }
    if (name == nullptr || fn == nullptr) {
        return Result::Invalid;
    }
    const size_t len = boundedLen(name, kMaxCommandName);
    if (len == 0 || len > kMaxCommandName || lookup(name, len) != nullptr) {
        return Result::Invalid;
    }
    Entry& e = table_[count_];
    memcpy(e.name, name, len);
    e.name[len] = '\0';
    e.len = static_cast<uint8_t>(len);
    e.fn = fn;
    e.ctx = ctx;
    ++count_;
    return Result::Ok;
}

const Dispatcher::Entry* Dispatcher::lookup(const char* name, size_t len) const {
    IOT_ASSERT(name != nullptr);
    IOT_ASSERT(count_ <= kMaxCommands);
    for (uint8_t i = 0; i < count_; ++i) {  // bound: kMaxCommands
        if (table_[i].len == len && memcmp(table_[i].name, name, len) == 0) {
            return &table_[i];
        }
    }
    return nullptr;
}

Ack Dispatcher::dispatch(const Envelope& cmd, int64_t nowSec) {
    IOT_ASSERT(frozen_);
    IOT_ASSERT(cmd.type == MsgType::Cmd && cmd.hasExp);
    if (!frozen_ || cmd.type != MsgType::Cmd) {
        return Ack::rejected(AckReason::Unsupported);
    }
    Ack ack = Ack::ok();
    if (seen_.find(cmd.id, ack)) {
        return ack;  // protocol §6.2: resend the original ack, do not execute
    }
    if (nowSec > cmd.exp) {
        return Ack::expired();  // not executed, so not remembered
    }
    const JsonVariantConst n = cmd.body["n"];
    const JsonVariantConst a = cmd.body["a"];
    if (!n.is<const char*>() || (!a.isNull() && !a.is<JsonObjectConst>())) {
        return Ack::rejected(AckReason::Invalid);
    }
    const JsonString name = n.as<JsonString>();
    const Entry* e = name.size() <= kMaxCommandName ? lookup(name.c_str(), name.size()) : nullptr;
    if (e == nullptr) {
        return Ack::rejected(AckReason::Unsupported);
    }
    ack = e->fn(a.as<JsonObjectConst>(), e->ctx);
    seen_.remember(cmd.id, ack);
    return ack;
}

}  // namespace iot
