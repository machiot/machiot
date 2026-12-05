#include "iot_assert.h"
#include "iot_device.h"

namespace iot {

namespace {

// An integer field of desired.i2c, or 0 (Go's zero value) when it is absent or not an integer.
int64_t intOr0(ArduinoJson::JsonVariantConst v) {
    return v.is<int64_t>() ? v.as<int64_t>() : 0;
}

constexpr Ack kInvalid = Ack::rejected(AckReason::Invalid);
constexpr Ack kUnsupported = Ack::rejected(AckReason::Unsupported);

// Bounded writer for the JSON text of an AckDetail. Starting one rewrites the detail (gen + 1).
class DetailOut {
public:
    explicit DetailOut(AckDetail& d) : d_(d) {
        ++d_.gen;
        d_.text[0] = '\0';
    }
    void raw(const char* s) {
        for (size_t i = 0; s[i] != '\0' && i < kAckDetailBytes; ++i) {
            put(s[i]);
        }
    }
    void num(uint32_t v) {
        char digits[10];
        uint8_t k = 0;
        do {
            digits[k++] = static_cast<char>('0' + v % 10U);
            v /= 10U;
        } while (v != 0U && k < sizeof digits);
        while (k > 0U) {
            put(digits[--k]);
        }
    }
    void hex(const uint8_t* b, size_t len) {
        static const char kHex[] = "0123456789ABCDEF";
        for (size_t i = 0; i < len && i < kI2cMaxXfer; ++i) {
            put(kHex[b[i] >> 4]);
            put(kHex[b[i] & 0x0FU]);
        }
    }

private:
    void put(char c) {
        IOT_ASSERT(n_ + 1U < kAckDetailBytes);  // kAckDetailBytes is sized for the largest result
        if (n_ + 1U < kAckDetailBytes) {
            d_.text[n_++] = c;
            d_.text[n_] = '\0';
        }
    }
    AckDetail& d_;
    size_t n_ = 0;
};

int8_t nibble(char c) {
    if (c >= '0' && c <= '9') return static_cast<int8_t>(c - '0');
    if (c >= 'a' && c <= 'f') return static_cast<int8_t>(c - 'a' + 10);
    if (c >= 'A' && c <= 'F') return static_cast<int8_t>(c - 'A' + 10);
    return -1;
}

// The byte count of one op, or 0 when it breaks a protocol §4.2 rule. A null w or r counts as absent.
// isRead tells which it is. A write is decoded into out unless out is nullptr.
size_t opBytes(ArduinoJson::JsonVariantConst op, uint8_t maxXfer, bool& isRead, uint8_t* out) {
    const ArduinoJson::JsonVariantConst w = op["w"];
    const ArduinoJson::JsonVariantConst r = op["r"];
    isRead = !r.isNull();
    if (!op.is<ArduinoJson::JsonObjectConst>() || w.isNull() == r.isNull()) {
        return 0;
    }
    if (isRead) {
        const int64_t n = r.is<int64_t>() ? r.as<int64_t>() : 0;
        return (n >= 1 && n <= maxXfer) ? static_cast<size_t>(n) : 0U;
    }
    if (!w.is<const char*>()) {
        return 0;
    }
    const ArduinoJson::JsonString s = w.as<ArduinoJson::JsonString>();
    if (s.size() == 0U || s.size() % 2U != 0U || s.size() / 2U > maxXfer) {
        return 0;
    }
    for (size_t i = 0; i < s.size(); i += 2U) {
        const int8_t hi = nibble(s.c_str()[i]);
        const int8_t lo = nibble(s.c_str()[i + 1U]);
        if (hi < 0 || lo < 0) {
            return 0;
        }
        if (out != nullptr) {
            out[i / 2U] = static_cast<uint8_t>((hi << 4) | lo);
        }
    }
    return s.size() / 2U;
}

int64_t intOrNeg(ArduinoJson::JsonVariantConst v) {
    return v.is<int64_t>() ? v.as<int64_t>() : -1;
}

// One job, in protocol §3.2's order: j and a, every, op count, each op, total waits, total reads.
// Writes are decoded into pool at used, which grows by their size.
// NOLINTNEXTLINE(readability-function-size): one linear pass over the job's fields, in wire order
AckReason parseJob(ArduinoJson::JsonVariantConst v, uint8_t maxXfer, I2cJob& job, uint8_t* pool, size_t& used) {
    const int64_t j = intOrNeg(v["j"]);
    const int64_t a = intOrNeg(v["a"]);
    const int64_t every = intOrNeg(v["every"]);
    const ArduinoJson::JsonArrayConst ops = v["ops"].as<ArduinoJson::JsonArrayConst>();
    if (j < 0 || j > 255 || a < kI2cAddrMin || a > kI2cAddrMax) {
        return AckReason::BadOp;
    }
    if (every < kI2cEveryMin || every > kI2cEveryMax) {
        return AckReason::BadPeriod;
    }
    if (ops.size() > kI2cMaxOps) {
        return AckReason::TooManyOps;
    }
    if (ops.size() == 0U) {
        return AckReason::BadOp;
    }
    job = I2cJob{};
    job.j = static_cast<uint8_t>(j);
    job.a = static_cast<uint8_t>(a);
    job.every = static_cast<uint32_t>(every);
    uint32_t read = 0;
    uint32_t wait = 0;
    for (const ArduinoJson::JsonVariantConst op : ops) {  // at most kI2cMaxOps, checked above
        const ArduinoJson::JsonVariantConst w = op["w"];
        const ArduinoJson::JsonVariantConst r = op["r"];
        const ArduinoJson::JsonVariantConst d = op["d"];
        const int set = (w.isNull() ? 0 : 1) + (r.isNull() ? 0 : 1) + (d.isNull() ? 0 : 1);
        if (!op.is<ArduinoJson::JsonObjectConst>() || set != 1) {
            return AckReason::BadOp;
        }
        I2cJobOp& o = job.ops[job.opCount];
        if (!w.isNull()) {
            bool isRead = false;
            const size_t len = opBytes(op, maxXfer, isRead, nullptr);
            if (len == 0U || used + len > kI2cJobWriteBytes) {
                return AckReason::BadOp;
            }
            (void)opBytes(op, maxXfer, isRead, pool + used);
            o = I2cJobOp{I2cOpKind::Write, static_cast<uint8_t>(len), static_cast<uint8_t>(used)};
            used += len;
        } else if (!r.isNull()) {
            const int64_t len = intOrNeg(r);
            if (len < 1) {
                return AckReason::BadOp;
            }
            if (len > kI2cMaxJobRead) {
                return AckReason::ReadTooBig;
            }
            o = I2cJobOp{I2cOpKind::Read, static_cast<uint8_t>(len), 0};
            read += static_cast<uint32_t>(len);
        } else {
            const int64_t ms = intOrNeg(d);
            if (ms < 1) {
                return AckReason::BadOp;
            }
            if (ms > kI2cMaxJobWait) {
                return AckReason::WaitTooLong;
            }
            o = I2cJobOp{I2cOpKind::Wait, static_cast<uint8_t>(ms), 0};
            wait += static_cast<uint32_t>(ms);
        }
        ++job.opCount;
    }
    if (wait > kI2cMaxJobWait) {
        return AckReason::WaitTooLong;
    }
    if (read > kI2cMaxJobRead) {
        return AckReason::ReadTooBig;
    }
    return AckReason::None;
}

}  // namespace

void Device::takeBusPins() {
    const int16_t sda = profile_.pinIndex(bus_.sda);
    const int16_t scl = profile_.pinIndex(bus_.scl);
    if (sda >= 0) {
        pins_[sda] = PinState{};
    }
    if (scl >= 0) {
        pins_[scl] = PinState{};
    }
}

AckReason Device::applyDesiredI2c(ArduinoJson::JsonVariantConst want) {
    if (bus_.running()) {
        i2c_.end(i2c_.ctx);
    }
    bus_ = I2cBus{};
    jobCount_ = 0;  // bus off or refused: no jobs
    if (want.isNull()) {
        return AckReason::None;
    }
    if (!want.is<ArduinoJson::JsonObjectConst>()) {
        return AckReason::Invalid;
    }
    bus_.set = true;
    bus_.sda = intOr0(want["sda"]);
    bus_.scl = intOr0(want["scl"]);
    bus_.hz = intOr0(want["hz"]);
    if (!hasI2c_ || !profile_.hasCap(kCapI2c)) {
        bus_.err = AckReason::Unsupported;
    } else if (!profile_.i2cAllows(bus_.sda, bus_.scl, bus_.hz)) {
        bus_.err = AckReason::Invalid;
    } else if (!i2c_.begin(i2c_.ctx, static_cast<uint8_t>(bus_.sda), static_cast<uint8_t>(bus_.scl),
                           static_cast<uint32_t>(bus_.hz))) {
        bus_.err = AckReason::BusError;
    } else {
        takeBusPins();
        bus_.jobsErr = applyJobs(want["jobs"]);
    }
    return bus_.err;
}

AckReason Device::applyJobs(ArduinoJson::JsonVariantConst list) {
    jobCount_ = 0;
    if (list.isNull()) {
        return AckReason::None;
    }
    if (!list.is<ArduinoJson::JsonArrayConst>()) {
        return AckReason::BadOp;
    }
    const ArduinoJson::JsonArrayConst jobs = list.as<ArduinoJson::JsonArrayConst>();
    if (jobs.size() > kI2cMaxJobs) {
        return AckReason::TooManyJobs;
    }
    size_t used = 0;
    uint32_t rate = 0;  // runs per 1000 s
    uint8_t n = 0;
    for (const ArduinoJson::JsonVariantConst v : jobs) {  // at most kI2cMaxJobs, checked above
        IOT_ASSERT(n < kI2cMaxJobs);
        const AckReason r = parseJob(v, profile_.i2cMaxXfer, jobs_[n], jobBytes_, used);
        if (r != AckReason::None) {
            return r;
        }
        rate += 1000000U / jobs_[n].every;
        ++n;
    }
    if (rate > kI2cMaxRunsPerSec * 1000U) {
        return AckReason::RateTooHigh;
    }
    jobCount_ = n;  // every apply restarts the timers: parseJob cleared ran
    return AckReason::None;
}

bool Device::runDueJob(uint32_t nowMs, int64_t unixMs, MicrosFn usNow, void* ctx, I2cSample& out) {
    IOT_ASSERT(usNow != nullptr);
    IOT_ASSERT(jobCount_ <= kI2cMaxJobs);
    for (uint8_t i = 0; i < jobCount_ && i < kI2cMaxJobs; ++i) {
        I2cJob& job = jobs_[i];
        if (job.ran && nowMs - job.lastMs < job.every) {  // unsigned: right across the millis() wrap
            continue;
        }
        job.ran = true;
        job.lastMs = nowMs;  // not lastMs + every: a late job runs once, not in a burst
        out = I2cSample{};
        out.t = unixMs;
        out.j = job.j;
        runJob(job, usNow, ctx, out);
        return true;
    }
    return false;
}

void Device::runJob(const I2cJob& job, MicrosFn usNow, void* ctx, I2cSample& out) {
    for (uint8_t i = 0; i < job.opCount && i < kI2cMaxOps; ++i) {
        const I2cJobOp& op = job.ops[i];
        if (op.kind == I2cOpKind::Wait) {
            const uint32_t start = usNow(ctx);
            const uint32_t us = op.n * 1000U;
            while (usNow(ctx) - start < us) {
                // busy-wait: at most kI2cMaxJobWait ms per run, checked when the job was applied
            }
            continue;
        }
        I2cResult r = I2cResult::Ok;
        if (op.kind == I2cOpKind::Write) {
            // As i2c.xfer: a read next is a repeated start, anything else ends with a stop.
            const bool stop = i + 1 >= job.opCount || job.ops[i + 1].kind != I2cOpKind::Read;
            r = i2c_.write(i2c_.ctx, job.a, jobBytes_ + op.at, op.n, stop);
        } else {
            IOT_ASSERT(out.n + op.n <= kI2cMaxJobRead);
            r = i2c_.read(i2c_.ctx, job.a, out.data + out.n, op.n);
            out.n = static_cast<uint8_t>(out.n + op.n);
            out.ends = static_cast<uint16_t>(out.ends | (1U << (out.n - 1U)));
        }
        if (r != I2cResult::Ok) {
            out.e = r == I2cResult::Nack ? AckReason::Nack : AckReason::BusError;
            out.n = 0;
            out.ends = 0;
            return;
        }
    }
}

Result Device::setI2c(uint8_t sda, uint8_t scl, uint32_t hz) {
    IOT_ASSERT(!bus_.running());
    if (!hasI2c_ || !i2c_.begin(i2c_.ctx, sda, scl, hz)) {
        return Result::Invalid;
    }
    bus_ = I2cBus{true, sda, scl, hz, AckReason::None, AckReason::None};
    takeBusPins();
    return Result::Ok;
}

I2cResult Device::loopI2c(uint8_t addr, const uint8_t* w, size_t wn, uint8_t* r, size_t rn) {
    if (!bus_.running()) {
        return I2cResult::BusError;
    }
    I2cResult res = I2cResult::Ok;
    if (wn > 0U) {
        res = i2c_.write(i2c_.ctx, addr, w, wn, rn == 0U);
    }
    if (res == I2cResult::Ok && rn > 0U) {
        res = i2c_.read(i2c_.ctx, addr, r, rn);
    }
    return res;
}

Ack Device::opError(I2cResult r, uint8_t op) {
    IOT_ASSERT(r != I2cResult::Ok);
    DetailOut o(detail_);
    o.raw("{\"op\":");
    o.num(op);
    o.raw("}");
    return Ack::error(r == I2cResult::Nack ? AckReason::Nack : AckReason::BusError, detail_);
}

Ack Device::i2cScan(ArduinoJson::JsonObjectConst) {
    if (!bus_.running()) {
        return kUnsupported;
    }
    DetailOut o(detail_);
    o.raw("{\"found\":[");
    bool first = true;
    for (uint8_t at = kI2cAddrMin; at <= kI2cAddrMax; ++at) {
        const I2cResult r = i2c_.probe(i2c_.ctx, at);
        if (r == I2cResult::BusError) {
            return opError(r, 0);  // a stuck bus costs one timeout, not 112
        }
        if (r == I2cResult::Ok) {
            o.raw(first ? "" : ",");
            first = false;
            o.num(at);
        }
    }
    o.raw("]}");
    return Ack::okDetail(detail_);
}

Ack Device::i2cXfer(ArduinoJson::JsonObjectConst a) {
    if (!bus_.running()) {
        return kUnsupported;
    }
    const ArduinoJson::JsonVariantConst at = a["a"];
    const ArduinoJson::JsonArrayConst ops = a["ops"].as<ArduinoJson::JsonArrayConst>();
    const int64_t addr = at.is<int64_t>() ? at.as<int64_t>() : -1;
    if (addr < kI2cAddrMin || addr > kI2cAddrMax || ops.size() < 1U || ops.size() > kI2cMaxOps) {
        return kInvalid;
    }
    // max_xfer is 1..255 by profile validation, so no check of it here.
    const uint8_t maxXfer = profile_.i2cMaxXfer;
    size_t reads = 0;
    bool isRead = false;
    for (const ArduinoJson::JsonVariantConst op : ops) {  // at most kI2cMaxOps, checked above
        const size_t n = opBytes(op, maxXfer, isRead, nullptr);
        if (n == 0U) {
            return kInvalid;
        }
        reads += isRead ? n : 0U;
    }
    if (reads > kI2cMaxRead) {
        return kInvalid;
    }
    const uint8_t chip = static_cast<uint8_t>(addr);
    DetailOut o(detail_);
    o.raw("{\"r\":[");
    bool first = true;
    uint8_t i = 0;
    for (auto it = ops.begin(); it != ops.end() && i < kI2cMaxOps; ++it, ++i) {
        const size_t n = opBytes(*it, maxXfer, isRead, xfer_);
        auto next = it;
        ++next;
        const bool stop = next == ops.end() || (*next)["r"].isNull();  // a read next: repeated start
        const I2cResult r = isRead ? i2c_.read(i2c_.ctx, chip, xfer_, n) : i2c_.write(i2c_.ctx, chip, xfer_, n, stop);
        if (r != I2cResult::Ok) {
            return opError(r, i);  // earlier writes stay done (protocol §4.2)
        }
        if (isRead) {
            o.raw(first ? "\"" : ",\"");
            first = false;
            o.hex(xfer_, n);
            o.raw("\"");
        }
    }
    o.raw("]}");
    return Ack::okDetail(detail_);
}

}  // namespace iot
