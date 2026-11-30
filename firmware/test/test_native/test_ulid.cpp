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
    const uint8_t first[10] = {0x08};  // first 5 random bits are 00001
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
    TEST_ASSERT_FALSE(iot::ulid::isValid("01JC6Z7Q8M2W3X4Y5Z6A7B8C0", 25));   // short
    TEST_ASSERT_FALSE(iot::ulid::isValid("01JC6Z7Q8M2W3X4Y5Z6A7B8C0I", 26));  // I is not Crockford
    TEST_ASSERT_FALSE(iot::ulid::isValid("81JC6Z7Q8M2W3X4Y5Z6A7B8C01", 26));  // over 48-bit time
    TEST_ASSERT_FALSE(iot::ulid::isValid("01jc6z7q8m2w3x4y5z6a7b8c01", 26));  // lower case
}

void runUlidTests() {
    RUN_TEST(testEncodeKnownValues);
    RUN_TEST(testIsValid);
}
