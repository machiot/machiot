#include <unity.h>

#include <stdint.h>
#include <string.h>

#include <ArduinoJson.h>
#include <iot_pool.h>

static void testAllocateAndReset() {
    iot::FixedPool<256> pool;
    void* a = pool.allocate(10);
    void* b = pool.allocate(20);
    TEST_ASSERT_NOT_NULL(a);
    TEST_ASSERT_NOT_NULL(b);
    TEST_ASSERT_EQUAL_UINT32(0, reinterpret_cast<uintptr_t>(b) % 8);
    TEST_ASSERT_NULL(pool.allocate(1000));
    TEST_ASSERT_EQUAL_UINT32(1, pool.failures());
    pool.deallocate(a);
    TEST_ASSERT_TRUE(pool.used() > 0);
    pool.deallocate(b);
    TEST_ASSERT_EQUAL_UINT32(0, pool.used());
}

static void testReallocate() {
    iot::FixedPool<256> pool;
    void* a = pool.allocate(8);
    memcpy(a, "abcdefg", 8);
    void* last = pool.allocate(8);
    TEST_ASSERT_EQUAL_PTR(last, pool.reallocate(last, 64));  // last block grows in place
    void* moved = pool.reallocate(a, 32);                    // inner block moves
    TEST_ASSERT_NOT_NULL(moved);
    TEST_ASSERT_EQUAL_STRING("abcdefg", static_cast<char*>(moved));
    TEST_ASSERT_NULL(pool.reallocate(moved, 4096));
}

static void testHugeSizeFailsWithoutWrapping() {
    // SIZE_MAX would wrap kHeader + roundUp(size) to a small value if unguarded.
    iot::FixedPool<256> pool;
    void* a = pool.allocate(8);
    void* last = pool.allocate(8);
    TEST_ASSERT_NULL(pool.allocate(SIZE_MAX));
    TEST_ASSERT_EQUAL_UINT32(1, pool.failures());
    TEST_ASSERT_NULL(pool.reallocate(last, SIZE_MAX));
    TEST_ASSERT_EQUAL_UINT32(2, pool.failures());
    TEST_ASSERT_NOT_NULL(a);
}

static void testJsonDocumentReusesPool() {
    iot::FixedPool<8192> pool;  // ArduinoJson's first pool block alone is ~4 KB on host
    JsonDocument doc(&pool);
    for (int i = 0; i < 100; ++i) {
        TEST_ASSERT_FALSE(deserializeJson(doc, "{\"a\":[1,2,3],\"b\":\"some text here\"}"));
    }
    TEST_ASSERT_EQUAL_INT(3, doc["a"][2].as<int>());
    TEST_ASSERT_EQUAL_UINT32(0, pool.failures());
    doc.clear();
    TEST_ASSERT_EQUAL_UINT32(0, pool.used());
}

void runPoolTests() {
    RUN_TEST(testAllocateAndReset);
    RUN_TEST(testReallocate);
    RUN_TEST(testHugeSizeFailsWithoutWrapping);
    RUN_TEST(testJsonDocumentReusesPool);
}
