#include "iot_loop_i2c.h"

#include "iot_assert.h"
#include "iot_profile.h"

namespace iot {

void LoopI2c::start() {
    count_ = 0;
    next_ = 0;
    wnext_ = 0;
    rawPending_ = false;
    raw_ = loop::I2cRawWrite{};
    for (uint8_t i = 0; i < meta_.count; ++i) {
        const uint8_t op = meta_.nodes[i].op;
        Kind kind = Kind::Read;
        if (op == static_cast<uint8_t>(loop::Op::I2cRd)) {
            kind = Kind::Read;
        } else if (op == static_cast<uint8_t>(loop::Op::I2cWr)) {
            kind = Kind::Write;
        } else if (op == static_cast<uint8_t>(loop::Op::I2cDisp)) {
            kind = Kind::Disp;
        } else {
            continue;
        }
        IOT_ASSERT(count_ < loop::kMaxI2c);  // loopfmt.Validate allows kMaxI2c
        if (count_ < loop::kMaxI2c) {
            slot_[count_++] = Slot{i, kind, false, false, false, 0, 0, false};
        }
    }
    const BoardProfile& p = device_.profile();
    if (count_ > 0U && !device_.i2cBus().running() && p.i2cPinCount > 0U) {
        (void)device_.setI2c(p.i2cPins[0].sda, p.i2cPins[0].scl, 100000U);  // failed: every read is not ok
    }
}

void LoopI2c::service(uint32_t nowMs, loop::Inputs& in) {
    uint8_t budget = device_.i2cBus().running() ? kLoopI2cPerScan : 0U;
    bool busError = false;
    bool anyRead = false;
    bool anyWrite = false;
    for (uint8_t k = 0; k < count_; ++k) {
        slot_[k].got = false;
        anyRead = anyRead || slot_[k].kind == Kind::Read;
        anyWrite = anyWrite || (slot_[k].kind == Kind::Write && slot_[k].pending);
    }
    // Writes take turns and leave one transaction for the reads, so nacking writes starve neither the reads
    // nor the writes after them.
    // ponytail: a nacked write retries every scan until it acks or a newer value replaces it; add backoff if
    // a missing chip slows the reads
    uint8_t writes = (anyRead && budget > 0U) ? static_cast<uint8_t>(budget - 1U) : budget;
    in.i2cNack = 0U;
    // A raw write takes up to ~3.3 ms at 100 kHz: it leaves one short read in kLoopBudgetUs and no writes, and
    // skips a scan after one it sent while I2C_WR writes wait, so a busy display starves neither.
    const bool sendRaw = rawPending_ && budget > 0U && !(rawLast_ && anyWrite);
    rawLast_ = sendRaw;
    if (sendRaw) {
        const I2cResult r = device_.loopI2c(raw_.addr, raw_.data, raw_.len, nullptr, 0U);
        writes = 0U;
        if (r == I2cResult::BusError) {
            budget = 0U;
            busError = true;
        } else {
            if (r == I2cResult::Nack) {
                in.i2cNack = raw_.addr;  // the display is gone: drop the packet, the loop starts it over
            }
            rawPending_ = false;
            raw_.len = 0U;
            budget = anyRead ? 1U : 0U;
        }
    }
    const uint8_t wbase = wnext_;
    for (uint8_t j = 0; j < count_ && writes > 0U; ++j) {
        const uint8_t k = static_cast<uint8_t>((wbase + j) % count_);
        Slot& s = slot_[k];
        if (s.kind != Kind::Write || !s.pending) {
            continue;
        }
        --budget;
        --writes;
        wnext_ = static_cast<uint8_t>((k + 1U) % count_);
        const I2cResult r = write(s);
        s.pending = r != I2cResult::Ok;
        if (r == I2cResult::BusError) {
            budget = 0;
            writes = 0;
            busError = true;
        }
    }
    const uint8_t base = next_;
    for (uint8_t j = 0; j < count_ && budget > 0U; ++j) {
        const uint8_t k = static_cast<uint8_t>((base + j) % count_);
        Slot& s = slot_[k];
        if (s.kind != Kind::Read || (s.seen && nowMs - s.last < static_cast<uint32_t>(loop::pv(meta_, s.node, 1)))) {
            continue;
        }
        --budget;
        s.seen = true;
        s.last = nowMs;
        next_ = static_cast<uint8_t>((k + 1U) % count_);
        const I2cResult r = read(s);
        s.got = r == I2cResult::Ok;
        if (r == I2cResult::BusError) {
            budget = 0;
            busError = true;
        }
    }
    const bool up = device_.i2cBus().running();
    in.i2cReady = up && !rawPending_ && !busError;
    for (uint8_t k = 0; k < count_; ++k) {
        const Slot& s = slot_[k];
        if (s.kind == Kind::Read) {
            in.value[s.node] = s.v;
            in.ok[s.node] = up && s.ok && (!busError || s.got);  // a BusError scan leaves unread slots not current
        }
    }
}

void LoopI2c::queue(const loop::ScanResult& r) {
    for (uint8_t e = 0; e < r.i2cCount; ++e) {
        for (uint8_t k = 0; k < count_; ++k) {
            if (slot_[k].node == r.i2c[e].node && slot_[k].kind == Kind::Write) {
                slot_[k].v = r.i2c[e].v;
                slot_[k].pending = true;
            }
        }
    }
    if (r.raw.len > 0U && r.raw.len <= loop::kMaxI2cRawBytes) {
        raw_ = r.raw;
        rawPending_ = true;
    }
}

I2cResult LoopI2c::read(Slot& s) {
    const loop::Node& nd = meta_.nodes[s.node];
    const uint8_t reg = loop::i2cReg(nd);
    const uint8_t fmt = loop::i2cFmt(nd);
    const bool raw = (nd.flags & loop::kFlagRaw) != 0U;
    uint8_t b[2] = {};
    const I2cResult r = device_.loopI2c(loop::i2cAddr(nd), &reg, raw ? 0U : 1U, b, loop::i2cWidth(fmt));
    s.ok = r == I2cResult::Ok;
    if (s.ok) {
        s.v = loop::i2cDecode(fmt, b);
    }
    return r;
}

I2cResult LoopI2c::write(const Slot& s) {
    const loop::Node& nd = meta_.nodes[s.node];
    uint8_t b[3] = {};
    const uint8_t n = loop::i2cEncode(nd, s.v, b);
    return device_.loopI2c(loop::i2cAddr(nd), b, n, nullptr, 0U);
}

}  // namespace iot
