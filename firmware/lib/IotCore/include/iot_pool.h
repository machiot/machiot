#pragma once
#include <stddef.h>
#include <stdint.h>
#include <string.h>

#include <ArduinoJson.h>

#include "iot_assert.h"

namespace iot {

// Bump allocator for ArduinoJson over a fixed member buffer (coding standard
// rule 3). Each block has an 8-byte header holding its size. Space returns
// only when every block is freed, so one document's peak must fit in N.
// ponytail: freed inner blocks are not reused before the reset; fine for one
// decode or encode at a time.
template <size_t N>
class FixedPool final : public ArduinoJson::Allocator {
public:
    void* allocate(size_t size) override {
        if (size > N) {  // checked first: kHeader + roundUp(size) would wrap
            ++failures_;
            return nullptr;
        }
        const size_t need = kHeader + roundUp(size);
        if (need > N - used_) {
            ++failures_;
            return nullptr;
        }
        uint8_t* block = &buf_[used_];
        writeSize(block, size);
        used_ += need;
        ++live_;
        IOT_ASSERT(used_ <= N);
        return block + kHeader;
    }

    void deallocate(void* ptr) override {
        if (ptr == nullptr) {
            return;
        }
        IOT_ASSERT(live_ > 0);
        live_ = (live_ > 0) ? live_ - 1 : 0;
        if (live_ == 0) {
            used_ = 0;
        }
    }

    void* reallocate(void* ptr, size_t size) override {
        if (ptr == nullptr) {
            return allocate(size);
        }
        if (size > N) {  // checked first: kHeader + roundUp(size) would wrap
            ++failures_;
            return nullptr;
        }
        uint8_t* block = static_cast<uint8_t*>(ptr) - kHeader;
        IOT_ASSERT(block >= &buf_[0] && block < &buf_[0] + used_);
        const size_t old = readSize(block);
        const size_t start = static_cast<size_t>(block - &buf_[0]);
        if (start + kHeader + roundUp(old) == used_) {  // last block: resize in place
            if (kHeader + roundUp(size) > N - start) {
                ++failures_;
                return nullptr;
            }
            used_ = start + kHeader + roundUp(size);
            writeSize(block, size);
            return ptr;
        }
        if (size <= old) {
            return ptr;  // inner block shrinks in place; its header keeps the capacity
        }
        void* fresh = allocate(size);
        if (fresh != nullptr) {
            memcpy(fresh, ptr, old);
            deallocate(ptr);
        }
        return fresh;
    }

    size_t used() const { return used_; }
    uint32_t failures() const { return failures_; }

private:
    static constexpr size_t kHeader = 8;
    static constexpr size_t roundUp(size_t n) { return (n + 7U) & ~static_cast<size_t>(7U); }
    static void writeSize(uint8_t* block, size_t size) {
        const uint32_t s = static_cast<uint32_t>(size);
        memcpy(block, &s, sizeof s);
    }
    static size_t readSize(const uint8_t* block) {
        uint32_t s = 0;
        memcpy(&s, block, sizeof s);
        return static_cast<size_t>(s);
    }

    alignas(8) uint8_t buf_[N];
    size_t used_ = 0;
    uint32_t live_ = 0;
    uint32_t failures_ = 0;
};

}  // namespace iot
