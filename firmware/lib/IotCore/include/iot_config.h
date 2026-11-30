#pragma once
#include <stddef.h>
#include <stdint.h>

// The only header that may define configuration macros (coding standard rule 8).
// Board, transport and feature selection macros. Feature macros default to 1, so a build
// that sets none keeps everything; a preset or an fwbuild recipe sets some to 0. docs/firmware/features.md.

// The firmware version reported in hello "fw". Release builds set it from the
// firmware/vX.Y.Z tag (scripts/release.py); it must equal the uploaded OTA version.
#ifndef IOT_FW_VERSION
#define IOT_FW_VERSION "0.0.0-dev"
#endif

// Largest envelope this device accepts or sends (protocol §2). A board may lower it.
#ifndef IOT_MAX_ENVELOPE_BYTES
#define IOT_MAX_ENVELOPE_BYTES 4096
#endif

// Transport selection. Exactly one is 1 in a board build (checked in the board's main.cpp).
#ifndef IOT_TRANSPORT_MQTT
#define IOT_TRANSPORT_MQTT 0
#endif
#ifndef IOT_TRANSPORT_WS
#define IOT_TRANSPORT_WS 0
#endif
#ifndef IOT_TRANSPORT_HTTP
#define IOT_TRANSPORT_HTTP 0
#endif

// Compiled features. 0 leaves the module's code and RAM out and its cap out of hello.caps.
#ifndef IOT_FEATURE_PINS
#define IOT_FEATURE_PINS 1  // pin.* and pwm.set; caps gpio, adc, pwm
#endif
#ifndef IOT_FEATURE_TELEM
#define IOT_FEATURE_TELEM 1  // the telemetry task and telem messages
#endif
#ifndef IOT_FEATURE_TASKMAN
#define IOT_FEATURE_TASKMAN 1  // the taskman stats task and taskman.* config; cap taskman
#endif
#ifndef IOT_FEATURE_I2C
#define IOT_FEATURE_I2C 1  // i2c.* commands, i2c jobs and their batch; cap i2c
#endif
#ifndef IOT_FEATURE_LOOP
#define IOT_FEATURE_LOOP 1  // the loop runtime and its commands; cap loop
#endif
// Generated loops store every node's value in Ctx::slot (tests only: 256 bytes of RAM).
#ifndef IOT_LOOP_TRACE
#define IOT_LOOP_TRACE 0
#endif
// HTTP transport: how often to ask GET /v1/device/commands for downlinks (protocol §7.3).
#ifndef IOT_HTTP_POLL_MS
#define IOT_HTTP_POLL_MS 2000
#endif
// 1 accepts mqtt:// and http:// URLs, for a server in dev_mode only (docs/security.md).
#ifndef IOT_ALLOW_PLAINTEXT
#define IOT_ALLOW_PLAINTEXT 0
#endif
// Inbound envelopes a transport can hold between main-loop passes (kMaxEnvelopeBytes each).
// OTA window: how long a new image has to confirm itself before it rolls back.
#ifndef IOT_OTA_WINDOW_MS
#define IOT_OTA_WINDOW_MS 120000
#endif

#ifndef IOT_INBOX_SLOTS
#define IOT_INBOX_SLOTS 4
#endif
// Pins the input sampler tracks (sampler RAM is per slot). A board profile may not exceed it.
#ifndef IOT_SAMPLER_PINS
#define IOT_SAMPLER_PINS 48
#endif
// 0 compiles every log string out (release builds).
#ifndef IOT_LOG_LEVEL
#define IOT_LOG_LEVEL 1
#endif
// 1 resolves a plaintext "*.local" server with mDNS (dev servers on DHCP). ESP32 only; not a recipe feature.
#ifndef IOT_MDNS
#define IOT_MDNS 1
#endif

// Bytes for the JSON document pool. Must hold one decoded maximum-size envelope;
// the near-limit test in test_codec.cpp checks it.
#ifndef IOT_JSON_POOL_BYTES
#define IOT_JSON_POOL_BYTES 16384
#endif

// Bytes for the provisioning request and response documents (one at a time). The ESP8266 sets 8192.
#ifndef IOT_PROVISION_POOL_BYTES
#define IOT_PROVISION_POOL_BYTES 12288
#endif

namespace iot {
constexpr size_t kMaxEnvelopeBytes = IOT_MAX_ENVELOPE_BYTES;
constexpr size_t kJsonPoolBytes = IOT_JSON_POOL_BYTES;
constexpr size_t kProvisionPoolBytes = IOT_PROVISION_POOL_BYTES;
constexpr size_t kIdLen = 26;           // ULID characters, without the NUL
constexpr uint8_t kDedupeSize = 32;     // remembered command IDs
constexpr uint8_t kMaxCommands = 16;    // command table entries
constexpr size_t kMaxCommandName = 23;  // characters, without the NUL
constexpr uint8_t kMaxPins = 48;         // pins per board profile (profiles/cheader.go maxPins)
constexpr uint8_t kSamplerPins = IOT_SAMPLER_PINS;  // pins the input sampler tracks; <= kMaxPins
static_assert(kSamplerPins <= kMaxPins, "IOT_SAMPLER_PINS must not exceed kMaxPins");
constexpr uint8_t kMaxProfileTasks = 8;  // task bounds per board profile (profiles/cheader.go maxTasks)
constexpr uint8_t kMaxTasks = 16;        // scheduler task table (task-manager.md)
constexpr uint8_t kMaxTaskName = 23;     // characters, without the NUL
constexpr int32_t kProtoVersion = 1;       // the protocol version this firmware speaks (protocol §6.5)
constexpr uint8_t kMaxDesiredConfig = 64;  // hello.desired.config entries applied per server hello
// I2C limits (protocol §4).
constexpr uint8_t kI2cAddrMin = 0x08;
constexpr uint8_t kI2cAddrMax = 0x77;
constexpr uint8_t kI2cMaxOps = 16;    // ops per i2c.xfer
constexpr uint8_t kI2cMaxXfer = 255;  // the largest max_xfer a profile may set (profiles.validateI2C)
constexpr size_t kI2cMaxRead = 512;   // read bytes per i2c.xfer
// An ack's detail text: {"r":[ ]} plus a quoted hex string and a comma per read op, and the NUL.
constexpr size_t kAckDetailBytes = 8U + 2U * kI2cMaxRead + 3U * kI2cMaxOps;
static_assert(kAckDetailBytes >= 13U + 4U * (kI2cAddrMax - kI2cAddrMin + 1U), "a scan that finds every address fits");
// I2C jobs (protocol §3.2) and the i2c message batch (protocol §3.9).
constexpr uint8_t kI2cMaxJobs = 4;
constexpr uint32_t kI2cEveryMin = 100;       // ms
constexpr uint32_t kI2cEveryMax = 60000;     // ms
constexpr uint8_t kI2cMaxJobRead = 16;       // bytes read by one run, all read ops together
constexpr uint8_t kI2cMaxJobWait = 50;       // ms of d ops in one run
constexpr uint32_t kI2cMaxRunsPerSec = 10;   // all jobs together
constexpr uint8_t kI2cJobWriteBytes = 128;   // decoded w bytes of all jobs together; more is bad_op (firmware limit)
constexpr uint8_t kI2cMaxSamples = 16;       // samples in one i2c message
constexpr int64_t kI2cBatchAgeMs = 1000;     // the oldest sample's age that sends the batch
constexpr size_t kI2cEnvelopeOverhead = 128; // bytes kept for the header around the i2c body
static_assert(kI2cMaxJobRead <= 16U, "I2cSample::ends has one bit per read byte");
// Default task.taskman.period: the stats report interval (task-manager.md).
constexpr uint32_t kTaskmanPeriodMs = 30000;
constexpr uint32_t kTelemetryPeriodMs = 30000;  // task.telemetry.period default (protocol §5.2)
// The built-in sample_inputs task (task-manager.md): default period and budget.
constexpr uint32_t kSampleInputsPeriodMs = 10;
constexpr uint32_t kSampleInputsBudgetUs = 500;
constexpr uint32_t kLoopPeriodMs = 50;    // task.loop.period default
constexpr uint32_t kLoopBudgetUs = 5000;  // a scan over this faults the loop
constexpr uint8_t kLoopEventQueue = 8;
constexpr bool kTransportMqtt = IOT_TRANSPORT_MQTT != 0;
constexpr bool kTransportWs = IOT_TRANSPORT_WS != 0;
constexpr bool kTransportHttp = IOT_TRANSPORT_HTTP != 0;
constexpr uint32_t kHttpPollMs = IOT_HTTP_POLL_MS;
// The compiled transport. Native builds set no flag and get Mqtt; board main.cpp files require exactly one.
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
// The input sampler serves pin events and loop triggers; neither feature means no sample_inputs task.
constexpr bool kFeatureSampler = kFeaturePins || kFeatureLoop;
constexpr bool kAllowPlaintext = IOT_ALLOW_PLAINTEXT != 0;
constexpr bool kLog = IOT_LOG_LEVEL > 0;
constexpr bool kMdns = IOT_MDNS != 0;
constexpr uint8_t kInboxSlots = IOT_INBOX_SLOTS;
constexpr size_t kMaxTopic = 48;  // "d/" + 26-char id + "/up/" + type, with room
constexpr size_t kMaxHost = 63;
constexpr size_t kMaxUrl = 127;
constexpr size_t kMaxSecret = 64;  // secrets and tokens are 43 characters
// OTA. The window matches the default of the server's ota.rollback_window.
constexpr uint32_t kOtaWindowMs = IOT_OTA_WINDOW_MS;
constexpr size_t kMaxVer = 31;                // device limit on the version string
static_assert(sizeof(IOT_FW_VERSION) - 1U <= kMaxVer, "IOT_FW_VERSION is longer than kMaxVer (31)");
static_assert(sizeof(IOT_FW_VERSION) > 1U, "IOT_FW_VERSION is empty");
constexpr size_t kMaxSig = 72;                // largest DER ECDSA P-256 signature
constexpr size_t kMaxSigB64 = 96;             // its padded base64
constexpr uint32_t kOtaMaxImage = 4UL << 20;  // 6c ota.MaxImage
static_assert(kOtaWindowMs >= 30000U, "IOT_OTA_WINDOW_MS must be at least 30 s, like ota.rollback_window");
constexpr size_t kMaxProvisionResponse = 1024;
constexpr uint32_t kBackoffMinMs = 1000;
constexpr uint32_t kBackoffMaxMs = 60000;
static_assert(kInboxSlots >= 1 && kInboxSlots <= 8, "IOT_INBOX_SLOTS must be 1..8");
static_assert(kMaxDesiredConfig >= kMaxProfileTasks + kMaxPins + 6U, "room for every protocol §5.2 key a profile allows");

// The server marks a device offline after 90 s (devices.offline_after); the poll must stay well inside that.
static_assert(kHttpPollMs >= 500 && kHttpPollMs <= 20000, "IOT_HTTP_POLL_MS must be 500..20000");

static_assert(kMaxEnvelopeBytes <= 4096, "protocol §2: envelopes are at most 4096 bytes");
static_assert(kDedupeSize >= 32, "protocol §6.2: remember at least 32 command IDs");
}  // namespace iot
