#pragma once
#include <stddef.h>
#include <stdint.h>

#ifndef IOT_FW_VERSION
#define IOT_FW_VERSION "0.0.0-dev"
#endif

#ifndef IOT_MAX_ENVELOPE_BYTES
#define IOT_MAX_ENVELOPE_BYTES 4096
#endif

#ifndef IOT_TRANSPORT_MQTT
#define IOT_TRANSPORT_MQTT 0
#endif
#ifndef IOT_TRANSPORT_WS
#define IOT_TRANSPORT_WS 0
#endif
#ifndef IOT_TRANSPORT_HTTP
#define IOT_TRANSPORT_HTTP 0
#endif

#ifndef IOT_FEATURE_PINS
#define IOT_FEATURE_PINS 1
#endif
#ifndef IOT_FEATURE_TELEM
#define IOT_FEATURE_TELEM 1
#endif
#ifndef IOT_FEATURE_TASKMAN
#define IOT_FEATURE_TASKMAN 1
#endif
#ifndef IOT_FEATURE_I2C
#define IOT_FEATURE_I2C 1
#endif
#ifndef IOT_FEATURE_LOOP
#define IOT_FEATURE_LOOP 1
#endif
#ifndef IOT_LOOP_TRACE
#define IOT_LOOP_TRACE 0
#endif
#ifndef IOT_HTTP_POLL_MS
#define IOT_HTTP_POLL_MS 2000
#endif
#ifndef IOT_ALLOW_PLAINTEXT
#define IOT_ALLOW_PLAINTEXT 0
#endif
#ifndef IOT_OTA_WINDOW_MS
#define IOT_OTA_WINDOW_MS 120000
#endif

#ifndef IOT_INBOX_SLOTS
#define IOT_INBOX_SLOTS 4
#endif
#ifndef IOT_SAMPLER_PINS
#define IOT_SAMPLER_PINS IOT_MAX_PINS
#endif
#ifndef IOT_LOG_LEVEL
#define IOT_LOG_LEVEL 1
#endif
#ifndef IOT_MDNS
#define IOT_MDNS 1
#endif

#ifndef IOT_JSON_POOL_BYTES
#define IOT_JSON_POOL_BYTES 16384
#endif

#ifndef IOT_MAX_PINS
#define IOT_MAX_PINS 48
#endif

namespace iot {
constexpr size_t kMaxEnvelopeBytes = IOT_MAX_ENVELOPE_BYTES;
constexpr size_t kJsonPoolBytes = IOT_JSON_POOL_BYTES;
constexpr size_t kIdLen = 26;
constexpr uint8_t kDedupeSize = 32;
constexpr uint8_t kMaxCommands = 16;
constexpr size_t kMaxCommandName = 23;
constexpr uint8_t kMaxPins = IOT_MAX_PINS;  // the largest board profile; the protocol allows 48
constexpr uint8_t kSamplerPins = IOT_SAMPLER_PINS;
static_assert(kMaxPins >= 1 && kMaxPins <= 48, "IOT_MAX_PINS must be 1..48");
static_assert(kSamplerPins <= kMaxPins, "IOT_SAMPLER_PINS must not exceed kMaxPins");
constexpr uint8_t kMaxProfileTasks = 8;
// Seven tasks exist (sample_inputs, taskman, telemetry, loop, i2c_jobs, transport, ota); one slot spare. A missing
// slot fails boot loudly (addTask returns NoSpace and main asserts). Each slot is 68 bytes.
constexpr uint8_t kMaxTasks = 8;
constexpr uint8_t kMaxTaskName = 23;
constexpr int32_t kProtoVersion = 1;
constexpr uint8_t kMaxDesiredConfig = 64;
constexpr uint8_t kI2cAddrMin = 0x08;
constexpr uint8_t kI2cAddrMax = 0x77;
constexpr uint8_t kI2cMaxOps = 16;
constexpr uint8_t kI2cMaxXfer = 255;
// An ack with the largest id, ts, seq, status and reason, without its detail (test_codec checks it).
constexpr size_t kAckOverheadBytes = 192;
// The protocol allows 512 read bytes per command; a small envelope allows only what its ack can carry
// (hex, so two characters a byte), else the reply would not fit and no ack would go out.
constexpr size_t kI2cMaxReadFit = (kMaxEnvelopeBytes - kAckOverheadBytes - 8U - 3U * kI2cMaxOps) / 2U;
constexpr size_t kI2cMaxRead = kI2cMaxReadFit < 512U ? kI2cMaxReadFit : 512U;
constexpr size_t kAckDetailBytes = 8U + 2U * kI2cMaxRead + 3U * kI2cMaxOps;
static_assert(kMaxEnvelopeBytes > kAckOverheadBytes + 8U + 3U * kI2cMaxOps + 256U, "an ack fits one full-size read");
static_assert(kAckDetailBytes >= 13U + 4U * (kI2cAddrMax - kI2cAddrMin + 1U), "a scan that finds every address fits");
constexpr uint8_t kI2cMaxJobs = 4;
constexpr uint32_t kI2cEveryMin = 100;
constexpr uint32_t kI2cEveryMax = 60000;
constexpr uint8_t kI2cMaxJobRead = 16;
constexpr uint8_t kI2cMaxJobWait = 50;
constexpr uint32_t kI2cMaxRunsPerSec = 10;
constexpr uint8_t kI2cJobWriteBytes = 128;
constexpr uint8_t kI2cMaxSamples = 16;
constexpr int64_t kI2cBatchAgeMs = 1000;
constexpr size_t kI2cEnvelopeOverhead = 128;
static_assert(kI2cMaxJobRead <= 16U, "I2cSample::ends has one bit per read byte");
constexpr uint32_t kTaskmanPeriodMs = 30000;
constexpr uint32_t kTelemetryPeriodMs = 30000;
constexpr uint32_t kSampleInputsPeriodMs = 10;
constexpr uint32_t kSampleInputsBudgetUs = 500;
constexpr uint32_t kLoopPeriodMs = 50;
constexpr uint32_t kLoopBudgetUs = 5000;
constexpr uint8_t kLoopEventQueue = 8;
constexpr bool kTransportMqtt = IOT_TRANSPORT_MQTT != 0;
constexpr bool kTransportWs = IOT_TRANSPORT_WS != 0;
constexpr bool kTransportHttp = IOT_TRANSPORT_HTTP != 0;
constexpr uint32_t kHttpPollMs = IOT_HTTP_POLL_MS;
enum class Transport : uint8_t { Mqtt, Ws, Http };
constexpr Transport kTransport = kTransportWs ? Transport::Ws : (kTransportHttp ? Transport::Http : Transport::Mqtt);
static_assert(static_cast<int>(kTransportMqtt) + static_cast<int>(kTransportWs) + static_cast<int>(kTransportHttp) <= 1,
              "set at most one IOT_TRANSPORT_* flag");
constexpr bool kFeaturePins = IOT_FEATURE_PINS != 0;
constexpr bool kFeatureTelem = IOT_FEATURE_TELEM != 0;
constexpr bool kFeatureTaskman = IOT_FEATURE_TASKMAN != 0;
constexpr bool kFeatureI2c = IOT_FEATURE_I2C != 0;
constexpr bool kFeatureLoop = IOT_FEATURE_LOOP != 0;
constexpr bool kLoopTrace = IOT_LOOP_TRACE != 0;
constexpr bool kFeatureSampler = kFeaturePins || kFeatureLoop;
constexpr bool kAllowPlaintext = IOT_ALLOW_PLAINTEXT != 0;
constexpr bool kLog = IOT_LOG_LEVEL > 0;
constexpr bool kMdns = IOT_MDNS != 0;
constexpr uint8_t kInboxSlots = IOT_INBOX_SLOTS;
constexpr size_t kMaxTopic = 48;
constexpr size_t kMaxHost = 63;
constexpr size_t kMaxUrl = 127;
constexpr size_t kMaxSecret = 64;
constexpr uint32_t kOtaWindowMs = IOT_OTA_WINDOW_MS;
constexpr size_t kMaxVer = 31;
static_assert(sizeof(IOT_FW_VERSION) - 1U <= kMaxVer, "IOT_FW_VERSION is longer than kMaxVer (31)");
static_assert(sizeof(IOT_FW_VERSION) > 1U, "IOT_FW_VERSION is empty");
constexpr size_t kMaxSig = 72;
constexpr size_t kMaxSigB64 = 96;
constexpr uint32_t kOtaMaxImage = 4UL << 20;
static_assert(kOtaWindowMs >= 30000U, "IOT_OTA_WINDOW_MS must be at least 30 s, like ota.rollback_window");
constexpr size_t kMaxProvisionResponse = 1024;
constexpr uint32_t kBackoffMinMs = 1000;
constexpr uint32_t kBackoffMaxMs = 60000;
static_assert(kInboxSlots >= 1 && kInboxSlots <= 8, "IOT_INBOX_SLOTS must be 1..8");
static_assert(kMaxDesiredConfig >= kMaxProfileTasks + kMaxPins + 6U, "room for every protocol §5.2 key a profile allows");

static_assert(kHttpPollMs >= 500 && kHttpPollMs <= 20000, "IOT_HTTP_POLL_MS must be 500..20000");

static_assert(kMaxEnvelopeBytes <= 4096, "protocol §2: envelopes are at most 4096 bytes");
static_assert(kDedupeSize >= 32, "protocol §6.2: remember at least 32 command IDs");
}
