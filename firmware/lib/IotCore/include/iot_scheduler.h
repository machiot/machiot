#pragma once

#include <stddef.h>
#include <stdint.h>

#include "iot_config.h"
#include "iot_profile.h"
#include "iot_types.h"

namespace iot {

using TaskFn = void (*)(void* ctx, uint32_t nowMs);
using MicrosFn = uint32_t (*)(void* ctx);

struct TaskReport {
    const char* name;
    uint64_t runs;
    uint32_t avgUs;
    uint32_t maxUs;
    uint32_t overruns;
    uint32_t jitterUs;
    uint32_t periodMs;
};

struct LoopReport {
    uint32_t minUs;
    uint32_t avgUs;
    uint32_t maxUs;
    uint8_t cpu;
};

class Scheduler {
public:
    explicit Scheduler(const BoardProfile& profile) : profile_(profile) {}

    [[nodiscard]] Result addTask(const char* name, uint32_t periodMs, uint32_t budgetUs, TaskFn fn, void* ctx);
    void freeze() { frozen_ = true; }
    bool frozen() const { return frozen_; }

    uint8_t tick(uint32_t nowMs);

    bool setPeriod(const char* name, size_t len, uint32_t periodMs);
    bool period(const char* name, uint32_t& out) const;

    void setClock(MicrosFn fn, void* ctx, uint32_t watchdogMs);
    uint8_t size() const { return count_; }
    TaskReport report(uint8_t i) const;
    LoopReport loopReport(uint32_t nowUs) const;
    void resetWindow(uint32_t nowUs);
    uint32_t nearMisses() const { return nearMisses_; }

private:
    struct Task {
        const char* name;
        uint32_t periodMs;
        uint32_t budgetUs;
        TaskFn fn;
        void* ctx;
        uint32_t lastMs;
        bool ran;
        uint32_t startUs;
        uint64_t runs;
        uint32_t sumUs;
        uint32_t n;
        uint32_t maxUs;
        uint32_t ovr;
        uint32_t lateUs;
        uint32_t lateN;
    };
    int16_t find(const char* name, size_t len) const;
    uint32_t clock() const { return micros_ != nullptr ? micros_(clockCtx_) : 0U; }
    void notePass(uint32_t us);
    void run(Task& t, uint32_t nowMs);

    const BoardProfile& profile_;
    Task tasks_[kMaxTasks] = {};
    uint8_t count_ = 0;
    bool frozen_ = false;
    MicrosFn micros_ = nullptr;
    void* clockCtx_ = nullptr;
    uint32_t watchdogUs_ = 0;
    uint32_t nearMisses_ = 0;
    bool ticked_ = false;
    uint32_t prevPassUs_ = 0;
    uint32_t windowUs_ = 0;
    uint32_t busyUs_ = 0;
    uint32_t passSumUs_ = 0;
    uint32_t passN_ = 0;
    uint32_t passMinUs_ = 0xFFFFFFFFU;
    uint32_t passMaxUs_ = 0;
};

}
