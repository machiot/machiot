#include <unity.h>

#include <string.h>

#include <iot_dedupe.h>

#include "support.h"

namespace {

// "01JC6Z7Q8M2W3X4Y5Z6A7B8C" + two decimal digits: a valid ULID for i < 100.
void makeId(unsigned i, char (&out)[iot::kIdLen + 1]) {
    memcpy(out, "01JC6Z7Q8M2W3X4Y5Z6A7B8C", 24);
    out[24] = static_cast<char>('0' + i / 10U);
    out[25] = static_cast<char>('0' + i % 10U);
    out[26] = '\0';
}

void testFindsRememberedAck() {
    iot::DedupeRing ring;
    char id[iot::kIdLen + 1];
    makeId(1, id);
    iot::Ack got = iot::Ack::expired();
    TEST_ASSERT_FALSE(ring.find(id, got));
    TEST_ASSERT_TRUE(got == iot::Ack::expired());  // untouched on a miss
    ring.remember(id, iot::Ack::okValue(7));
    TEST_ASSERT_TRUE(ring.find(id, got));
    TEST_ASSERT_TRUE(got == iot::Ack::okValue(7));
    char other[iot::kIdLen + 1];
    makeId(2, other);
    TEST_ASSERT_FALSE(ring.find(other, got));
}

void testEvictsOldest() {
    iot::DedupeRing ring;
    char id[iot::kIdLen + 1];
    for (unsigned i = 0; i <= iot::kDedupeSize; ++i) {  // kDedupeSize + 1 entries
        makeId(i, id);
        ring.remember(id, iot::Ack::okValue(static_cast<int32_t>(i)));
    }
    iot::Ack got = iot::Ack::ok();
    makeId(0, id);
    TEST_ASSERT_FALSE(ring.find(id, got));  // the oldest was replaced
    for (unsigned i = 1; i <= iot::kDedupeSize; ++i) {
        makeId(i, id);
        TEST_ASSERT_TRUE(ring.find(id, got));
        TEST_ASSERT_TRUE(got == iot::Ack::okValue(static_cast<int32_t>(i)));
    }
}

void testRefusesInvalidId() {
    iot::DedupeRing ring;
    const char bad[iot::kIdLen + 1] = "not-a-ulid-not-a-ulid-0000";
    ring.remember(bad, iot::Ack::ok());
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
    iot::Ack got = iot::Ack::expired();
    TEST_ASSERT_FALSE(ring.find(bad, got));
}

}  // namespace

void runDedupeTests() {
    RUN_TEST(testFindsRememberedAck);
    RUN_TEST(testEvictsOldest);
    RUN_TEST(testRefusesInvalidId);
}
