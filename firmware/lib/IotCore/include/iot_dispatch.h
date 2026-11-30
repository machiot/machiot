#pragma once
#include <stddef.h>
#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_codec.h"
#include "iot_config.h"
#include "iot_dedupe.h"
#include "iot_types.h"

namespace iot {

// A command handler (protocol §4). args is null when the command has no "a".
// It runs inside Dispatcher::dispatch and must not keep args.
using CommandFn = Ack (*)(ArduinoJson::JsonObjectConst args, void* ctx);

// Fixed command table (deviation D-001) plus the dedupe ring (protocol §6.2).
// Fill it with add(), then freeze() before the first dispatch().
class Dispatcher {
public:
    [[nodiscard]] Result add(const char* name, CommandFn fn, void* ctx);
    void freeze() { frozen_ = true; }
    bool frozen() const { return frozen_; }
    uint8_t size() const { return count_; }

    // The ack for one decoded cmd envelope: duplicate, expiry, body, handler.
    [[nodiscard]] Ack dispatch(const Envelope& cmd, int64_t nowSec);

private:
    struct Entry {
        char name[kMaxCommandName + 1];
        uint8_t len;
        CommandFn fn;
        void* ctx;
    };
    const Entry* lookup(const char* name, size_t len) const;

    Entry table_[kMaxCommands] = {};
    uint8_t count_ = 0;
    bool frozen_ = false;
    DedupeRing seen_;
};

}  // namespace iot
