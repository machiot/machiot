#include "esp32_vendor.h"
#include "iot_hal_esp32.h"

namespace iot {
namespace esp32 {

I2cHal I2c::hal() { return I2cHal{this, &I2c::begin, &I2c::end, &I2c::probe, &I2c::write, &I2c::read}; }

bool I2c::begin(void*, uint8_t sda, uint8_t scl, uint32_t hz) {
    return Wire.begin(static_cast<int>(sda), static_cast<int>(scl), hz);
}

void I2c::end(void*) { (void)Wire.end(); }

// An empty write: the chip ACKs its address or it does not.
I2cResult I2c::probe(void*, uint8_t addr) {
    Wire.beginTransmission(addr);
    return i2cFromEndTransmission(Wire.endTransmission(true));
}

// !stop keeps the bus for the read that follows.
I2cResult I2c::write(void*, uint8_t addr, const uint8_t* data, size_t len, bool stop) {
    Wire.beginTransmission(addr);
    if (Wire.write(data, len) != len) {  // over the 128-byte Wire buffer; max_xfer 128 keeps this from happening
        (void)Wire.endTransmission(true);
        return I2cResult::BusError;
    }
    return i2cFromEndTransmission(Wire.endTransmission(stop));
}

I2cResult I2c::read(void*, uint8_t addr, uint8_t* out, size_t len) {
    const size_t got = Wire.requestFrom(static_cast<uint16_t>(addr), len, true);
    for (size_t i = 0; i < got && i < len; ++i) {
        out[i] = static_cast<uint8_t>(Wire.read());
    }
    return i2cFromRequestFrom(got, len);
}

}  // namespace esp32
}  // namespace iot
