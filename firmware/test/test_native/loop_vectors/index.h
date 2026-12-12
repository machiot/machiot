#pragma once

#include <stdint.h>

#include <iot_loop_lib.h>

namespace testsupport {

struct LoopVector {
    const char* stem;
    const iot::loop::Meta* meta;
    void (*restart)(iot::loop::Ctx& c);
    void (*run)(const iot::loop::Inputs& in, iot::loop::Ctx& c);
};

extern const LoopVector kLoopVectors[];
extern const uint8_t kLoopVectorCount;

}
