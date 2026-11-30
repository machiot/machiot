#include "esp8266_vendor.h"
#include "iot_hal_esp8266.h"

#include <iot_assert.h>

namespace iot {
namespace esp8266 {

namespace {
I2c& self(void* ctx) {
    IOT_ASSERT(ctx != nullptr);
    return *static_cast<I2c*>(ctx);
}
}  // namespace

I2cHal I2c::hal() { return I2cHal{this, &I2c::begin, &I2c::end, &I2c::probe, &I2c::write, &I2c::read}; }

// Wire.begin(sda, scl) then Wire.setClock(hz). The core's begin cannot fail.
bool I2c::begin(void* ctx, uint8_t sda, uint8_t scl, uint32_t hz) {
    I2c& b = self(ctx);
    b.sda_ = sda;
    b.scl_ = scl;
    Wire.begin(static_cast<int>(sda), static_cast<int>(scl));
    Wire.setClock(hz);
    return true;
}

void I2c::end(void* ctx) {
    const I2c& b = self(ctx);
    pinMode(b.sda_, INPUT);
    pinMode(b.scl_, INPUT);
}

// An empty write: the chip ACKs its address or it does not.
I2cResult I2c::probe(void*, uint8_t addr) {
    Wire.beginTransmission(addr);
    return i2cFromEndTransmission(Wire.endTransmission(static_cast<uint8_t>(1U)));
}

// !stop keeps the bus for the read that follows.
I2cResult I2c::write(void*, uint8_t addr, const uint8_t* data, size_t len, bool stop) {
    Wire.beginTransmission(addr);
    if (Wire.write(data, len) != len) {  // over the 128-byte Wire buffer; max_xfer 128 keeps this from happening
        (void)Wire.endTransmission(static_cast<uint8_t>(1U));
        return I2cResult::BusError;
    }
    return i2cFromEndTransmission(Wire.endTransmission(static_cast<uint8_t>(stop ? 1U : 0U)));
}

I2cResult I2c::read(void*, uint8_t addr, uint8_t* out, size_t len) {
    const size_t got = Wire.requestFrom(addr, len, true);
    for (size_t i = 0; i < got && i < len; ++i) {
        out[i] = static_cast<uint8_t>(Wire.read());
    }
    return i2cFromRequestFrom(got, len);
}

}  // namespace esp8266
}  // namespace iot
