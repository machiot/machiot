#pragma once

#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_config.h"
#include "iot_dispatch.h"
#include "iot_profile.h"
#include "iot_scheduler.h"
#include "iot_types.h"

namespace iot {

// Result of one I2C transaction: Ok = ACK, Nack = no chip answered, BusError = the bus failed.
enum class I2cResult : uint8_t { Ok, Nack, BusError };

// I2C bus access, filled once by the board HAL (16c) and never changed (D-001). All pointers set, or all null.
struct I2cHal {
    void* ctx;
    bool (*begin)(void* ctx, uint8_t sda, uint8_t scl, uint32_t hz);
    void (*end)(void* ctx);
    I2cResult (*probe)(void* ctx, uint8_t addr);
    I2cResult (*write)(void* ctx, uint8_t addr, const uint8_t* data, size_t len, bool stop);  // !stop: repeated start
    I2cResult (*read)(void* ctx, uint8_t addr, uint8_t* out, size_t len);
};
inline constexpr I2cHal kNoI2c = {nullptr, nullptr, nullptr, nullptr, nullptr, nullptr};  // a board without a bus

// Arduino Wire codes to I2cResult, shared by the board HALs. endTransmission: 0 ok,
// 2 address NACK, anything else (too long, data NACK, timeout, other) a bus failure.
constexpr I2cResult i2cFromEndTransmission(uint8_t code) {
    return code == 0U ? I2cResult::Ok : (code == 2U ? I2cResult::Nack : I2cResult::BusError);
}

// requestFrom returns the bytes received: 0 means no chip answered its address, any other
// count that is not the one asked for means the bus failed part way.
constexpr I2cResult i2cFromRequestFrom(size_t got, size_t want) {
    return got == want ? I2cResult::Ok : (got == 0U ? I2cResult::Nack : I2cResult::BusError);
}

// The bus from desired.i2c, as state reports it (protocol §3.3).
struct I2cBus {
    bool set;  // desired.i2c is an object
    int64_t sda;
    int64_t scl;
    int64_t hz;
    AckReason err;  // why the bus was refused; None while it runs
    AckReason jobsErr;  // why desired.i2c.jobs was refused (protocol §3.2); None when they run or there are none
    bool running() const { return set && err == AckReason::None; }
};

enum class I2cOpKind : uint8_t { Write, Read, Wait };

// One decoded job op: a write of n bytes from the job pool at `at`, a read of n bytes, or a wait of n ms.
struct I2cJobOp {
    I2cOpKind kind;
    uint8_t n;
    uint8_t at;
};

// One desired.i2c.jobs entry (protocol §3.2), checked and decoded when the hello is applied.
struct I2cJob {
    uint8_t j;
    uint8_t a;
    uint8_t opCount;
    bool ran;         // false until the first run after an apply: the job is due
    uint32_t every;   // ms
    uint32_t lastMs;  // millis() at the last run
    I2cJobOp ops[kI2cMaxOps];
};

// One job run in an i2c message (protocol §3.9). e is None, Nack or BusError. data holds the n bytes
// of all read ops in order; bit i of ends marks the last byte of one read op.
struct I2cSample {
    int64_t t;  // Unix ms
    uint8_t j;
    AckReason e;
    uint8_t n;
    uint16_t ends;
    uint8_t data[kI2cMaxJobRead];
};

// Pin hardware access, filled once by the board HAL (9d) and never changed (D-001).
struct PinHal {
    void* ctx;
    void (*setMode)(void* ctx, uint8_t pin, PinMode mode);
    void (*write)(void* ctx, uint8_t pin, uint8_t level);
    int32_t (*read)(void* ctx, uint8_t pin, PinMode mode);  // digital level or raw ADC
    void (*pwm)(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz);  // freqHz 0 keeps the frequency
};

struct PinState {
    bool used;  // configured by pin.mode or setPin
    PinMode mode;
    int32_t value;  // level, ADC reading or duty
    bool hasFs;     // outputs only
    uint8_t fs;
};

// Values set by config.set (protocol §5.2). Defaults from §5.2 and task-manager.md.
struct DeviceConfig {
    int32_t debounceMs = 20;
    int32_t maxRate = 10;
    int32_t overrunAlert = 5;
    bool taskmanEnabled = true;
    uint8_t groups = 0x1F;           // bit i = kMetricGroups[i]
    int32_t adcThreshold[kMaxPins];  // same index as profile.pins; -1 = unset (set by the Device constructor)
};

// The ota.start arguments, kept for the ota task. NUL-terminated.
struct OtaJob { char url[kMaxUrl + 1]; char ver[kMaxVer + 1]; char sha256[65]; char sig[kMaxSigB64 + 1]; uint32_t size; };

class LoopRuntime;

class Device {
public:
    // rt: a second scheduler for sample_inputs and loop, ticked by its own task (ESP32).
    // nullptr: one scheduler runs everything.
    Device(const BoardProfile& profile, const PinHal& hal, const I2cHal& i2c = kNoI2c, Scheduler* rt = nullptr);

    // Protocol §4 commands. A rejection changes nothing and calls no HAL function.
    [[nodiscard]] Ack pinRead(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pinWrite(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pinMode(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pwmSet(ArduinoJson::JsonObjectConst a);

    // config.set, ota.start and reboot: same checks and order as commands.go.
    [[nodiscard]] Ack configSet(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack otaStart(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack reboot(ArduinoJson::JsonObjectConst a);  // 9c3 sends the ack, then restarts

    // i2c.scan and i2c.xfer (protocol §4.2–4.3). Bus off: unsupported, before the arguments are read.
    // Results and {"op": i} go in the Device's AckDetail; nack and bus_error are s "error".
    [[nodiscard]] Ack i2cScan(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack i2cXfer(ArduinoJson::JsonObjectConst a);

    // hello.desired (9c3). Same checks as the commands; never bypasses one (network input).
    [[nodiscard]] Ack setConfig(ArduinoJson::JsonString k, ArduinoJson::JsonVariantConst v);
    // {p, m, v[, fs]}: pin.mode, then pin.write (output) or pwm.set with duty v (pwm).
    [[nodiscard]] Ack applyDesiredPin(ArduinoJson::JsonObjectConst e);
    // hello.desired.i2c, applied before the pins. null turns the bus off. Stops a running bus, then
    // starts the new one; returns why it was refused (Unsupported, Invalid, BusError) or None.
    [[nodiscard]] AckReason applyDesiredI2c(ArduinoJson::JsonVariantConst want);
    // given.i2c in the vectors: starts the bus with no profile check. Invalid without an I2cHal or when begin fails.
    [[nodiscard]] Result setI2c(uint8_t sda, uint8_t scl, uint32_t hz);
    const I2cBus& i2cBus() const { return bus_; }
    // One loop bus transaction (LoopI2c): write w (repeated start when a read follows), then read rn bytes.
    // BusError when the bus is not running.
    [[nodiscard]] I2cResult loopI2c(uint8_t addr, const uint8_t* w, size_t wn, uint8_t* r, size_t rn);
    uint8_t jobCount() const { return jobCount_; }  // jobs from desired.i2c.jobs; 0 when refused or bus off
    // The i2c_jobs task (protocol §3.2): runs the first due job into out; false when none is due. A job
    // is due on the first call after an apply, then every `every` ms (rollover-safe). A d op busy-waits
    // on usNow. The first failing op ends the run with e Nack or BusError and no read bytes.
    bool runDueJob(uint32_t nowMs, int64_t unixMs, MicrosFn usNow, void* ctx, I2cSample& out);

    // Adds pin.mode, pin.write, pin.read, pwm.set, config.set, ota.start, reboot, ping, i2c.scan and i2c.xfer with ctx = this.
    // Returns the first add() result that is not Ok. The caller freezes the dispatcher.
    // The dispatcher keeps `this`: a Device must not move or be copied after registration.
    [[nodiscard]] Result registerCommands(Dispatcher& d);

    const DeviceConfig& config() const { return config_; }
    Scheduler& scheduler() { return tasks_; }
    const Scheduler& scheduler() const { return tasks_; }
    Scheduler& rtScheduler() { return rt_ != nullptr ? *rt_ : tasks_; }
    const Scheduler& rtScheduler() const { return rt_ != nullptr ? *rt_ : tasks_; }
    bool hasRtScheduler() const { return rt_ != nullptr; }
    bool otaActive() const { return otaActive_; }
    const OtaJob& otaJob() const { return otaJob_; }
    void setOtaActive(bool on) { otaActive_ = on; }  // the OTA task; the vectors' given.ota_active
    bool rebootRequested() const { return rebootRequested_; }

    void failSafe();  // outputs to fs, pwm to 0
    // The running compiled loop owns the pins: pin.write, pin.mode and pwm.set are rejected busy.
    void setLoopOwner(const LoopRuntime* loop) { loopOwner_ = loop; }  // LoopRuntime sets itself in its constructor
    // A loop output write: level (non-zero is 1) on an output, duty on a PWM pin; freqHz 0 keeps it.
    // Pins not configured as output or PWM are ignored. The validator guarantees the mode.
    void loopOut(uint8_t p, int32_t v, uint32_t freqHz);
    AckDetail& ackDetail() { return detail_; }  // shared with LoopRuntime: one detail in flight
    [[nodiscard]] Result setPin(uint8_t p, const PinState& s);  // no command checks (protocol §9 given.pins)
    bool pin(uint8_t p, PinState& out) const;                    // false when p is not configured
    const BoardProfile& profile() const { return profile_; }
    // Sampler path. i is the profile pin index. Reads a configured input or ADC pin through
    // PinHal.read, as pin.read does; false for an unused, output or pwm pin, or i past pinCount.
    bool sampleInput(uint8_t i, int32_t& raw, PinMode& mode);
    // Stores a debounced level or reading so state reports it. Outputs and unused pins are ignored.
    void storeInput(uint8_t i, int32_t v);

private:
    AckReason usablePin(bool has, int64_t p, int16_t& idx) const;
    void apply(int16_t idx, const PinState& s);
    Ack setGroups(ArduinoJson::JsonVariantConst v);
    Ack setThreshold(const char* digits, size_t len, ArduinoJson::JsonVariantConst v);
    Ack setTaskPeriod(const char* name, size_t len, ArduinoJson::JsonVariantConst v);
    Ack pwmWith(ArduinoJson::JsonObjectConst a, const char* dutyKey);
    bool loopRunning() const;
    bool onBus(int64_t p) const { return bus_.running() && (p == bus_.sda || p == bus_.scl); }
    void takeBusPins();  // the bus wins over pins: drops SDA's and SCL's state
    Ack opError(I2cResult r, uint8_t op);  // s "error", r nack or bus_error, d {"op": op}
    AckReason applyJobs(ArduinoJson::JsonVariantConst list);  // desired.i2c.jobs on a running bus
    void runJob(const I2cJob& job, MicrosFn usNow, void* ctx, I2cSample& out);

    const BoardProfile& profile_;
    PinHal hal_;
    I2cHal i2c_;
    bool hasI2c_;
    PinState pins_[kMaxPins] = {};  // same index as profile_.pins
    Scheduler tasks_;
    Scheduler* rt_;  // nullptr: rtScheduler() is tasks_
    DeviceConfig config_;
    bool otaActive_ = false;
    OtaJob otaJob_ = {};
    bool rebootRequested_ = false;
    const LoopRuntime* loopOwner_ = nullptr;
    I2cBus bus_ = {};
    AckDetail detail_ = {};
    uint8_t xfer_[kI2cMaxXfer] = {};  // one op's bytes: a decoded write or a read
    I2cJob jobs_[kI2cMaxJobs] = {};
    uint8_t jobCount_ = 0;
    uint8_t jobBytes_[kI2cJobWriteBytes] = {};  // every job's decoded w bytes
};

}  // namespace iot
