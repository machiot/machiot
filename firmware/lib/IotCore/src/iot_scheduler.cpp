#include "iot_scheduler.h"

#include <string.h>

#include "iot_assert.h"

namespace iot {
namespace {

// Length of s, capped: returns at most max + 1 (same pattern as the Dispatcher).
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

int16_t Scheduler::find(const char* name, size_t len) const {
    IOT_ASSERT(name != nullptr);
    IOT_ASSERT(count_ <= kMaxTasks);
    for (uint8_t i = 0; i < count_ && i < kMaxTasks; ++i) {
        if (strncmp(tasks_[i].name, name, len) == 0 && tasks_[i].name[len] == '\0') {
            return static_cast<int16_t>(i);
        }
    }
    return -1;
}

Result Scheduler::addTask(const char* name, uint32_t periodMs, uint32_t budgetUs, TaskFn fn, void* ctx) {
    IOT_ASSERT(fn != nullptr);
    IOT_ASSERT(name != nullptr);
    if (frozen_) {
        return Result::Frozen;
    }
    const size_t len = name == nullptr ? 0U : boundedLen(name, kMaxTaskName);
    if (fn == nullptr || len == 0U || len > kMaxTaskName || find(name, len) >= 0) {
        return Result::Invalid;
    }
    const int16_t b = profile_.taskIndex(name, len);
    if (b >= 0 && (periodMs < profile_.tasks[b].minMs || periodMs > profile_.tasks[b].maxMs)) {
        return Result::Invalid;
    }
    if (count_ >= kMaxTasks) {
        return Result::NoSpace;
    }
    Task& t = tasks_[count_];
    t = Task{};
    t.name = name;
    t.periodMs = periodMs;
    t.budgetUs = budgetUs;
    t.fn = fn;
    t.ctx = ctx;
    ++count_;
    return Result::Ok;
}

uint8_t Scheduler::tick(uint32_t nowMs) {
    IOT_ASSERT(frozen_);
    if (!frozen_) {
        return 0;
    }
    const uint32_t passUs = clock();
    if (ticked_) {
        notePass(passUs - prevPassUs_);  // unsigned: correct across the wrap
    }
    ticked_ = true;
    prevPassUs_ = passUs;
    uint8_t ran = 0;
    for (uint8_t i = 0; i < count_ && i < kMaxTasks; ++i) {
        Task& t = tasks_[i];
        if (t.ran && nowMs - t.lastMs < t.periodMs) {  // unsigned: correct across the wrap
            continue;
        }
        run(t, nowMs);
        ++ran;
    }
    IOT_ASSERT(ran <= count_);
    return ran;
}

void Scheduler::run(Task& t, uint32_t nowMs) {
    IOT_ASSERT(t.fn != nullptr);
    const uint32_t startUs = clock();
    if (t.ran && t.periodMs > 0U) {
        const uint32_t gap = startUs - t.startUs;
        const uint32_t want = t.periodMs * 1000U;  // at most 3600 s: fits 32 bits
        t.lateUs += gap > want ? gap - want : 0U;
        ++t.lateN;
    }
    t.ran = true;
    t.lastMs = nowMs;  // not lastMs + period: a late task runs once, not in a burst
    t.startUs = startUs;
    t.fn(t.ctx, nowMs);
    const uint32_t us = clock() - startUs;
    ++t.runs;
    ++t.n;
    t.sumUs += us;
    busyUs_ += us;
    // cppcheck-suppress unsignedLessThanZero // false positive: cppcheck reads clock() - startUs as 0
    t.maxUs = us > t.maxUs ? us : t.maxUs;
    // cppcheck-suppress unsignedLessThanZero // same false positive
    if (t.budgetUs != 0U && us > t.budgetUs) {
        ++t.ovr;  // cooperative: the run is not stopped, it is counted and reported
    }
    IOT_ASSERT(t.n != 0U);
}

void Scheduler::notePass(uint32_t us) {
    IOT_ASSERT(passN_ < 0xFFFFFFFFU);
    ++passN_;
    passSumUs_ += us;
    passMinUs_ = us < passMinUs_ ? us : passMinUs_;
    passMaxUs_ = us > passMaxUs_ ? us : passMaxUs_;
    if (watchdogUs_ != 0U && us > watchdogUs_) {
        ++nearMisses_;
    }
    IOT_ASSERT(passMinUs_ <= passMaxUs_);
}

void Scheduler::setClock(MicrosFn fn, void* ctx, uint32_t watchdogMs) {
    IOT_ASSERT(fn != nullptr);
    IOT_ASSERT(watchdogMs <= 3600000U);  // * 800 must fit in 32 bits
    micros_ = fn;
    clockCtx_ = ctx;
    watchdogUs_ = (watchdogMs <= 3600000U ? watchdogMs : 0U) * 800U;
    resetWindow(clock());
}

TaskReport Scheduler::report(uint8_t i) const {
    IOT_ASSERT(i < count_);
    const Task& t = tasks_[i < count_ ? i : 0U];
    TaskReport r{};
    r.name = t.name;
    r.runs = t.runs;
    r.avgUs = t.n == 0U ? 0U : t.sumUs / t.n;
    r.maxUs = t.maxUs;
    r.overruns = t.ovr;
    r.jitterUs = t.lateN == 0U ? 0U : t.lateUs / t.lateN;
    r.periodMs = t.periodMs;
    IOT_ASSERT(r.avgUs <= r.maxUs);
    return r;
}

LoopReport Scheduler::loopReport(uint32_t nowUs) const {
    LoopReport r{};
    if (passN_ != 0U) {
        r.minUs = passMinUs_;
        r.avgUs = passSumUs_ / passN_;
        r.maxUs = passMaxUs_;
    }
    const uint32_t wall = nowUs - windowUs_;
    const uint64_t pct = wall == 0U ? 0U : static_cast<uint64_t>(busyUs_) * 100U / wall;
    r.cpu = static_cast<uint8_t>(pct > 100U ? 100U : pct);
    IOT_ASSERT(r.cpu <= 100U);
    IOT_ASSERT(r.minUs <= r.maxUs);
    return r;
}

void Scheduler::resetWindow(uint32_t nowUs) {
    IOT_ASSERT(count_ <= kMaxTasks);
    for (uint8_t i = 0; i < count_ && i < kMaxTasks; ++i) {
        Task& t = tasks_[i];
        t.sumUs = 0;
        t.n = 0;
        t.maxUs = 0;
        t.ovr = 0;
        t.lateUs = 0;
        t.lateN = 0;
    }
    busyUs_ = 0;
    passSumUs_ = 0;
    passN_ = 0;
    passMinUs_ = 0xFFFFFFFFU;
    passMaxUs_ = 0;
    windowUs_ = nowUs;
    IOT_ASSERT(passN_ == 0U);
}

bool Scheduler::setPeriod(const char* name, size_t len, uint32_t periodMs) {
    const int16_t b = profile_.taskIndex(name, len);
    IOT_ASSERT(b >= 0 && periodMs >= profile_.tasks[b].minMs && periodMs <= profile_.tasks[b].maxMs);
    const int16_t i = find(name, len);
    if (i < 0) {
        return false;
    }
    tasks_[i].periodMs = periodMs;
    return true;
}

bool Scheduler::period(const char* name, uint32_t& out) const {
    IOT_ASSERT(name != nullptr);
    if (name == nullptr) {
        return false;
    }
    const int16_t i = find(name, boundedLen(name, kMaxTaskName));
    if (i < 0) {
        return false;
    }
    out = tasks_[i].periodMs;
    return true;
}

}  // namespace iot
