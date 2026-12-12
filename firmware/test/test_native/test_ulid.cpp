#include <unity.h>

#include <string.h>

#include <iot_ulid.h>

static void testEncodeKnownValues() {
    const uint8_t zero[10] = {};
    char out[iot::kIdLen + 1];
    iot::ulid::encode(0, zero, out);
    TEST_ASSERT_EQUAL_STRING("00000000000000000000000000", out);
    iot::ulid::encode(1, zero, out);
    TEST_ASSERT_EQUAL_STRING("00000000010000000000000000", out);
    const uint8_t first[10] = {0x08};
    iot::ulid::encode((1ULL << 48) - 1, first, out);
    TEST_ASSERT_EQUAL_STRING("7ZZZZZZZZZ1000000000000000", out);
    uint8_t ones[10];
    memset(ones, 0xFF, sizeof ones);
    iot::ulid::encode(0, ones, out);
    TEST_ASSERT_EQUAL_STRING("0000000000ZZZZZZZZZZZZZZZZ", out);
    TEST_ASSERT_TRUE(iot::ulid::isValid(out, strlen(out)));
}

static void testIsValid() {
    TEST_ASSERT_TRUE(iot::ulid::isValid("01JC6Z7Q8M2W3X4Y5Z6A7B8C01", 26));
    TEST_ASSERT_FALSE(iot::ulid::isValid("not-a-ulid", 10));
    TEST_ASSERT_FALSE(iot::ulid::isValid("01JC6Z7Q8M2W3X4Y5Z6A7B8C0", 25));
    TEST_ASSERT_FALSE(iot::ulid::isValid("01JC6Z7Q8M2W3X4Y5Z6A7B8C0I", 26));
    TEST_ASSERT_FALSE(iot::ulid::isValid("81JC6Z7Q8M2W3X4Y5Z6A7B8C01", 26));
    TEST_ASSERT_FALSE(iot::ulid::isValid("01jc6z7q8m2w3x4y5z6a7b8c01", 26));
}

static void testDecode() {
    uint8_t out[16];
    TEST_ASSERT_TRUE(iot::ulid::decode("7ZZZZZZZZZZZZZZZZZZZZZZZZZ", out));
    for (const uint8_t v : out) {
        TEST_ASSERT_EQUAL_HEX8(0xFF, v);
    }
    TEST_ASSERT_TRUE(iot::ulid::decode("00000000000000000000000001", out));
    TEST_ASSERT_EQUAL_HEX8(0x01, out[15]);
    TEST_ASSERT_EQUAL_HEX8(0x00, out[0]);
    TEST_ASSERT_TRUE(iot::ulid::decode("01ARZ3NDEKTSV4RRFFQ69G5FAV", out));  // the ULID spec's example
    const uint8_t want[16] = {0x01, 0x56, 0x3E, 0x3A, 0xB5, 0xD3, 0xD6, 0x76, 0x4C, 0x61, 0xEF, 0xB9, 0x93, 0x02, 0xBD, 0x5B};
    TEST_ASSERT_EQUAL_HEX8_ARRAY(want, out, 16);
    TEST_ASSERT_FALSE(iot::ulid::decode("8ZZZZZZZZZZZZZZZZZZZZZZZZZ", out));
}

void runUlidTests() {
    RUN_TEST(testEncodeKnownValues);
    RUN_TEST(testIsValid);
    RUN_TEST(testDecode);
}
