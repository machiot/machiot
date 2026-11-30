#include <string.h>
#include <unity.h>

#include <vector>

#include "fake_hal.h"
#include "iot_loop_store.h"

namespace {

void testNoLoopStore() {
    uint8_t buf[4] = {};
    size_t len = 7;
    TEST_ASSERT_TRUE(iot::kNoLoopStore.load(iot::kNoLoopStore.ctx, buf, sizeof buf, len));
    TEST_ASSERT_TRUE(iot::loopStopped(iot::kNoLoopStore));  // no store: the loop stays stopped
    TEST_ASSERT_FALSE(iot::kNoLoopStore.save(iot::kNoLoopStore.ctx, buf, sizeof buf));
}

void testFakeLoopStore() {
    testsupport::FakeLoopStore s;
    const iot::LoopStore h = s.hal();
    uint8_t buf[iot::kStopRecordBytes] = {};
    size_t len = 0;
    TEST_ASSERT_FALSE(h.load(h.ctx, buf, sizeof buf, len));  // empty
    const uint8_t rec[] = {1, 2, 3};
    TEST_ASSERT_TRUE(h.save(h.ctx, rec, sizeof rec));
    TEST_ASSERT_TRUE(h.load(h.ctx, buf, sizeof buf, len));
    TEST_ASSERT_EQUAL_size_t(3, len);
    TEST_ASSERT_EQUAL_HEX8_ARRAY(rec, buf, 3);
    s.fail = true;
    TEST_ASSERT_FALSE(h.save(h.ctx, buf, 1));
    TEST_ASSERT_EQUAL_size_t(3, s.data.size());  // a failed save keeps the old record
    TEST_ASSERT_EQUAL_UINT32(1, s.saves);
}

void testStopRecord() {
    uint8_t rec[iot::kStopRecordBytes] = {};
    TEST_ASSERT_EQUAL_size_t(3, iot::encodeStop(true, rec));
    TEST_ASSERT_TRUE(rec[0] == 'L' && rec[1] == 'S' && rec[2] == 1);
    TEST_ASSERT_EQUAL_size_t(3, iot::encodeStop(false, rec));
    TEST_ASSERT_EQUAL_UINT8(0, rec[2]);
    testsupport::FakeLoopStore s;
    TEST_ASSERT_FALSE(iot::loopStopped(s.hal()));  // nothing stored: run
    const std::vector<std::vector<uint8_t>> notStopped = {{'L', 'S', 0}, {'L', 'S', 2}, {'L', 'X', 1}, {'L', 'S'}};
    for (const auto& d : notStopped) {
        s.data = d;
        TEST_ASSERT_FALSE(iot::loopStopped(s.hal()));
    }
    s.data = {'L', 'S', 1};
    TEST_ASSERT_TRUE(iot::loopStopped(s.hal()));
    s.failLoad = true;
    TEST_ASSERT_FALSE(iot::loopStopped(s.hal()));
    s.failLoad = false;
    s.data.assign(1034, 0);  // larger than a stop record (an old-format record): not stopped
    TEST_ASSERT_FALSE(iot::loopStopped(s.hal()));
}

}  // namespace

void runLoopStoreTests() {
    RUN_TEST(testNoLoopStore);
    RUN_TEST(testFakeLoopStore);
    RUN_TEST(testStopRecord);
}
