#pragma once

#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_device.h"
#include "iot_dispatch.h"
#include "iot_loop_i2c.h"
#include "iot_loop_lib.h"
#include "iot_loop_store.h"
#include "iot_messages.h"
#include "iot_sampler.h"
#include "iot_scheduler.h"

namespace iot {

// Runs the compiled loop loop::gen: pins, watchers and PARAMs from gen::kMeta.
// It runs from boot unless loop.stop set the stop flag; a fault stops scanning until loop.run.
class LoopRuntime {
public:
    LoopRuntime(Device& device, Sampler& sampler, const LoopStore& store);

    // loop.stop, loop.run, loop.param, loop.in, loop.force; nothing without the loop cap (they ack unsupported).
    [[nodiscard]] Result registerCommands(Dispatcher& d);

    void boot();  // after Device::failSafe(), before the network: runs unless the stop flag is set
    Ack run();    // flag cleared, outputs to fail-safe, State and PARAMs back to the compiled defaults
    Ack stop();   // flag set, outputs to fail-safe; already stopped is ok and writes nothing
    // desired.loop.run: true starts only a stopped loop (a running one keeps its state, a fault stays),
    // false stops a running or faulted one. False only when the store failed.
    bool setDesired(bool run);
    bool running() const { return state_ == State::Run; }
    const char* state() const;   // hello.loop.state: "run", "stop" or "fault"
    const char* reason() const;  // hello.loop.r: the fault reason, nullptr unless faulted
    LoopHello hello() const;

    loop::Reason setParam(uint8_t i, int32_t v) { return loop::setParam(c_, loop::gen::kMeta, i, v); }
    // Link loss: the REMOTEs go stale and virtual presses let go; the outputs stay.
    void unlink() {
        loop::unlink(c_);
        sampler_.releaseAll();
    }
    // TaskFn for the scheduler task "loop": latch, scan, write. i is the task's index in s.
    static void task(void* ctx, uint32_t nowMs);
    void setTaskIndex(const Scheduler& s, uint8_t i) {
        sched_ = &s;
        taskIdx_ = i;
    }
    bool pop(LoopEvent& e);
    void clearQueue() { head_ = count_ = 0; }
    uint8_t telemetry(LoopReading* out, uint8_t cap) const;  // the EMIT_TELEM values now
    uint32_t dropped() const { return dropped_; }

    Ack stopCmd(ArduinoJson::JsonObjectConst) { return stop(); }
    Ack runCmd(ArduinoJson::JsonObjectConst) { return run(); }
    Ack param(ArduinoJson::JsonObjectConst a);
    Ack in(ArduinoJson::JsonObjectConst a);
    Ack force(ArduinoJson::JsonObjectConst a);
    Ack tune(ArduinoJson::JsonObjectConst a);  // loop.tune and desired.loop.tune

private:
    enum class State : uint8_t { Stop, Run, Fault };

    [[nodiscard]] bool saveStop(bool stopped);
    [[nodiscard]] bool startPins();  // false when a loop pin could not be configured
    void enter();                    // after failSafe(): State, PARAMs, pins, watchers
    void scan(uint32_t nowMs);
    void fault(const char* r);
    void push(const LoopEvent& e, uint32_t nowMs, bool limited);

    Device& device_;
    Sampler& sampler_;
    LoopStore store_;  // by value: callers may pass a temporary
    loop::Ctx c_ = {};
    loop::Inputs in_ = {};
    LoopI2c i2c_;  // the loop's I2C reads and writes, around each scan
    int8_t watcher_[loop::kMaxNodes] = {};
    int8_t pinIdx_[loop::kMaxNodes] = {};
    State state_ = State::Stop;
    const char* reason_ = nullptr;
    const Scheduler* sched_ = nullptr;
    uint8_t taskIdx_ = 0;
    uint32_t seenOverruns_ = 0;
    LoopEvent queue_[kLoopEventQueue] = {};
    uint8_t head_ = 0;
    uint8_t count_ = 0;
    uint32_t windowMs_ = 0;
    uint32_t windowCount_ = 0;
    uint32_t dropped_ = 0;
};

}  // namespace iot
