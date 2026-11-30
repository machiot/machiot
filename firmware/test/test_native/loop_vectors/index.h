#pragma once

#include <stdint.h>

#include <iot_loop_lib.h>

namespace testsupport {

// One scan vector's generated loop (loop_vectors/<stem>.cpp, from loopfmt TestVectorSources).
struct LoopVector {
    const char* stem;  // "scan-ton"
    const iot::loop::Meta* meta;
    void (*restart)(iot::loop::Ctx& c);
    void (*run)(const iot::loop::Inputs& in, iot::loop::Ctx& c);
};

extern const LoopVector kLoopVectors[];
extern const uint8_t kLoopVectorCount;

}  // namespace testsupport
