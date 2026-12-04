#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <string.h>

#include <iot_assert.h>

extern "C" uint32_t _FS_start;
extern "C" uint32_t _FS_end;
extern "C" uint32_t _EEPROM_start;

namespace iot {
namespace esp8266 {

namespace {
constexpr uint32_t kMagic = 0x10A7C001UL;
struct Record {
    uint32_t magic;
    Credentials c;
};
constexpr size_t kBytes = sizeof(Record);
static_assert(kBytes <= kOtaOffset, "the credential record must end before the OTA record");

constexpr uint32_t kCaMagic = 0x10A7CA01UL;
struct CaRecord {
    uint32_t magic;
    char pem[kMaxCaPem];
};
static_assert(kCaOffset + sizeof(CaRecord) <= kEepromBytes, "the CA record must fit the sector");

bool write(const Record& r) {
    EEPROM.begin(kEepromBytes);  // vendor RAM copy of the sector, released by end() (D-005)
    EEPROM.put(0, r);
    const bool ok = EEPROM.commit();
    (void)EEPROM.end();
    return ok;
}

constexpr uint32_t kSector = 4096;
constexpr uint32_t kFlashBase = 0x40200000UL;  // where flash is mapped
constexpr size_t kChunk = 64;                  // ESP.flash* need 4-byte aligned buffers and sizes

// The last sector of the FS region. Layout (eagle.flash.4m2m.ld, pinned in platformio.ini): the sketch and OTA
// staging are below _FS_start (esp8266_ota.cpp), the FS region is [_FS_start, _FS_end), and the EEPROM sector
// (credentials at 0, OTA record at kOtaOffset) starts at _EEPROM_start, past _FS_end. So this sector overlaps
// neither the EEPROM nor the OTA record.
uint32_t loopAddr() {
    const uint32_t start = static_cast<uint32_t>(reinterpret_cast<uintptr_t>(&_FS_start)) - kFlashBase;
    const uint32_t end = static_cast<uint32_t>(reinterpret_cast<uintptr_t>(&_FS_end)) - kFlashBase;
    const uint32_t eeprom = static_cast<uint32_t>(reinterpret_cast<uintptr_t>(&_EEPROM_start)) - kFlashBase;
    IOT_ASSERT(end >= start + kSector && end % kSector == 0U);  // eagle.flash.4m2m.ld (platformio.ini)
    IOT_ASSERT(end <= eeprom);  // the FS region ends before the EEPROM sector
    return end - kSector;
}

size_t chunkLen(size_t len, size_t off) { return len - off < kChunk ? len - off : kChunk; }

// The stop record is the sector's only content: "LS" then its flag. Erased or torn flash has no "LS": nothing stored.
bool loadLoop(void*, uint8_t* out, size_t cap, size_t& len) {
    IOT_ASSERT(out != nullptr);
    uint32_t buf[kChunk / 4] = {};
    if (cap < kStopRecordBytes || !ESP.flashRead(loopAddr(), buf, kChunk)) {
        return false;
    }
    const uint8_t* h = reinterpret_cast<const uint8_t*>(buf);
    if (h[0] != 'L' || h[1] != 'S') {
        return false;
    }
    memcpy(out, h, kStopRecordBytes);
    len = kStopRecordBytes;
    return true;
}

// Erase, write and read back (D-010: one sector; a torn write reads back as no record, so the loop runs).
bool saveLoop(void*, const uint8_t* rec, size_t len) {
    IOT_ASSERT(rec != nullptr && len <= kStopRecordBytes);
    const uint32_t addr = loopAddr();
    if (!ESP.flashEraseSector(addr / kSector)) {
        return false;
    }
    uint32_t buf[kChunk / 4] = {};
    for (size_t off = 0; off < len; off += kChunk) {
        memset(buf, 0xFF, kChunk);
        memcpy(buf, rec + off, chunkLen(len, off));
        if (!ESP.flashWrite(addr + off, buf, kChunk)) {
            return false;
        }
    }
    for (size_t off = 0; off < len; off += kChunk) {
        if (!ESP.flashRead(addr + off, buf, kChunk) || memcmp(buf, rec + off, chunkLen(len, off)) != 0) {
            return false;
        }
    }
    return true;
}

const LoopStore kStore = {nullptr, &loadLoop, &saveLoop};
}  // namespace

Result loadCredentials(Credentials& out) {
    out = Credentials{};
    Record r{};
    EEPROM.begin(kEepromBytes);
    EEPROM.get(0, r);
    (void)EEPROM.end();
    r.c.deviceId[kIdLen] = '\0';  // an erased sector reads 0xFF
    r.c.secret[kMaxSecret] = '\0';
    r.c.url[kMaxUrl] = '\0';
    if (r.magic != kMagic || checkCredentials(r.c) != Result::Ok) {
        return Result::Invalid;
    }
    out = r.c;
    IOT_ASSERT(out.deviceId[0] != '\0');
    return Result::Ok;
}

Result saveCredentials(const Credentials& c) {
    IOT_ASSERT(c.deviceId[0] != '\0');
    if (checkCredentials(c) != Result::Ok) {
        return Result::Invalid;
    }
    const bool ok = write(Record{kMagic, c});
    IOT_ASSERT(ok);
    return ok ? Result::Ok : Result::NoSpace;
}

Result loadCa(char (&out)[kMaxCaPem]) {
    CaRecord r{};
    EEPROM.begin(kEepromBytes);
    EEPROM.get(kCaOffset, r);
    (void)EEPROM.end();
    r.pem[kMaxCaPem - 1] = '\0';  // an erased sector reads 0xFF
    const bool ok = r.magic == kCaMagic && r.pem[0] != '\0';
    memcpy(out, r.pem, sizeof out);
    out[0] = ok ? out[0] : '\0';
    return ok ? Result::Ok : Result::Invalid;
}

Result saveCa(const char* pem) {
    IOT_ASSERT(pem != nullptr);
    EEPROM.begin(kEepromBytes);
    CaRecord r{};
    if (pem[0] != '\0') {
        r.magic = kCaMagic;
        strncpy(r.pem, pem, sizeof r.pem - 1);
    }
    EEPROM.put(kCaOffset, r);
    const bool ok = EEPROM.commit();
    (void)EEPROM.end();
    return ok ? Result::Ok : Result::NoSpace;
}

void clearCredentials() {
    (void)write(Record{});
    (void)saveCa("");
    (void)ESP.flashEraseSector(loopAddr() / kSector);  // a factory reset drops the loop, as on ESP32
}

const LoopStore& loopStore() { return kStore; }

}  // namespace esp8266
}  // namespace iot
