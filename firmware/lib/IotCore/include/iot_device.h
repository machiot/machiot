#pragma once

#include <stdint.h>

#include <ArduinoJson.h>

#include "iot_config.h"
#include "iot_dispatch.h"
#include "iot_profile.h"
#include "iot_scheduler.h"
#include "iot_types.h"

namespace iot {

enum class I2cResult : uint8_t { Ok, Nack, BusError };

struct I2cHal {
    void* ctx;
    bool (*begin)(void* ctx, uint8_t sda, uint8_t scl, uint32_t hz);
    void (*end)(void* ctx);
    I2cResult (*probe)(void* ctx, uint8_t addr);
    I2cResult (*write)(void* ctx, uint8_t addr, const uint8_t* data, size_t len, bool stop);
    I2cResult (*read)(void* ctx, uint8_t addr, uint8_t* out, size_t len);
};
inline constexpr I2cHal kNoI2c = {nullptr, nullptr, nullptr, nullptr, nullptr, nullptr};

constexpr I2cResult i2cFromEndTransmission(uint8_t code) {
    return code == 0U ? I2cResult::Ok : (code == 2U ? I2cResult::Nack : I2cResult::BusError);
}

constexpr I2cResult i2cFromRequestFrom(size_t got, size_t want) {
    return got == want ? I2cResult::Ok : (got == 0U ? I2cResult::Nack : I2cResult::BusError);
}

struct I2cBus {
    bool set;
    int64_t sda;
    int64_t scl;
    int64_t hz;
    AckReason err;
    AckReason jobsErr;
    bool running() const { return set && err == AckReason::None; }
};

enum class I2cOpKind : uint8_t { Write, Read, Wait };

struct I2cJobOp {
    I2cOpKind kind;
    uint8_t n;
    uint8_t at;
};

struct I2cJob {
    uint8_t j;
    uint8_t a;
    uint8_t opCount;
    bool ran;
    uint32_t every;
    uint32_t lastMs;
    I2cJobOp ops[kI2cMaxOps];
};

struct I2cSample {
    int64_t t;
    uint8_t j;
    AckReason e;
    uint8_t n;
    uint16_t ends;
    uint8_t data[kI2cMaxJobRead];
};

struct PinHal {
    void* ctx;
    void (*setMode)(void* ctx, uint8_t pin, PinMode mode);
    void (*write)(void* ctx, uint8_t pin, uint8_t level);
    int32_t (*read)(void* ctx, uint8_t pin, PinMode mode);
    void (*pwm)(void* ctx, uint8_t pin, uint16_t dutyPerMille, uint32_t freqHz);
};

struct PinState {
    bool used;
    PinMode mode;
    int32_t value;
    bool hasFs;
    uint8_t fs;
};

struct DeviceConfig {
    int32_t debounceMs = 20;
    int32_t maxRate = 10;
    int32_t overrunAlert = 5;
    bool taskmanEnabled = true;
    uint8_t groups = 0x1F;
    int32_t adcThreshold[kMaxPins];
};

struct OtaJob { char url[kMaxUrl + 1]; char ver[kMaxVer + 1]; char sha256[65]; char sig[kMaxSigB64 + 1]; uint32_t size; };

class LoopRuntime;

class Device {
public:
    Device(const BoardProfile& profile, const PinHal& hal, const I2cHal& i2c = kNoI2c, Scheduler* rt = nullptr);

    [[nodiscard]] Ack pinRead(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pinWrite(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pinMode(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack pwmSet(ArduinoJson::JsonObjectConst a);

    [[nodiscard]] Ack configSet(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack otaStart(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack reboot(ArduinoJson::JsonObjectConst a);

    [[nodiscard]] Ack i2cScan(ArduinoJson::JsonObjectConst a);
    [[nodiscard]] Ack i2cXfer(ArduinoJson::JsonObjectConst a);

    [[nodiscard]] Ack setConfig(ArduinoJson::JsonString k, ArduinoJson::JsonVariantConst v);
    [[nodiscard]] Ack applyDesiredPin(ArduinoJson::JsonObjectConst e);
    [[nodiscard]] AckReason applyDesiredI2c(ArduinoJson::JsonVariantConst want);
    [[nodiscard]] Result setI2c(uint8_t sda, uint8_t scl, uint32_t hz);
    const I2cBus& i2cBus() const { return bus_; }
    [[nodiscard]] I2cResult loopI2c(uint8_t addr, const uint8_t* w, size_t wn, uint8_t* r, size_t rn);
    uint8_t jobCount() const { return jobCount_; }
    bool runDueJob(uint32_t nowMs, int64_t unixMs, MicrosFn usNow, void* ctx, I2cSample& out);

    [[nodiscard]] Result registerCommands(Dispatcher& d);

    const DeviceConfig& config() const { return config_; }
    Scheduler& scheduler() { return tasks_; }
    const Scheduler& scheduler() const { return tasks_; }
    Scheduler& rtScheduler() { return rt_ != nullptr ? *rt_ : tasks_; }
    const Scheduler& rtScheduler() const { return rt_ != nullptr ? *rt_ : tasks_; }
    bool hasRtScheduler() const { return rt_ != nullptr; }
    bool otaActive() const { return otaActive_; }
    const OtaJob& otaJob() const { return otaJob_; }
    void setOtaActive(bool on) { otaActive_ = on; }
    bool rebootRequested() const { return rebootRequested_; }

    void failSafe();
    void setLoopOwner(const LoopRuntime* loop) { loopOwner_ = loop; }
    void loopOut(uint8_t p, int32_t v, uint32_t freqHz);
    AckDetail& ackDetail() { return detail_; }
    [[nodiscard]] Result setPin(uint8_t p, const PinState& s);
    bool pin(uint8_t p, PinState& out) const;
    const BoardProfile& profile() const { return profile_; }
    bool sampleInput(uint8_t i, int32_t& raw, PinMode& mode);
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
    void takeBusPins();
    Ack opError(I2cResult r, uint8_t op);
    AckReason applyJobs(ArduinoJson::JsonVariantConst list);
    void runJob(const I2cJob& job, MicrosFn usNow, void* ctx, I2cSample& out);

    const BoardProfile& profile_;
    PinHal hal_;
    I2cHal i2c_;
    bool hasI2c_;
    PinState pins_[kMaxPins] = {};
    Scheduler tasks_;
    Scheduler* rt_;
    DeviceConfig config_;
    bool otaActive_ = false;
    OtaJob otaJob_ = {};
    bool rebootRequested_ = false;
    const LoopRuntime* loopOwner_ = nullptr;
    I2cBus bus_ = {};
    AckDetail detail_ = {};
    uint8_t xfer_[kI2cMaxXfer] = {};
    I2cJob jobs_[kI2cMaxJobs] = {};
    uint8_t jobCount_ = 0;
    uint8_t jobBytes_[kI2cJobWriteBytes] = {};
};

}
