#include <unity.h>

#include <iot_types.h>

using iot::AckReason;
using iot::AckStatus;
using iot::MsgType;

static void testAckStatusNames() {
    TEST_ASSERT_EQUAL_STRING("ok", iot::toString(AckStatus::Ok));
    TEST_ASSERT_EQUAL_STRING("rejected", iot::toString(AckStatus::Rejected));
    TEST_ASSERT_EQUAL_STRING("expired", iot::toString(AckStatus::Expired));
    TEST_ASSERT_EQUAL_STRING("error", iot::toString(AckStatus::Error));
}

static void testAckReasonNames() {
    TEST_ASSERT_EQUAL_STRING("", iot::toString(AckReason::None));
    TEST_ASSERT_EQUAL_STRING("unsupported", iot::toString(AckReason::Unsupported));
    TEST_ASSERT_EQUAL_STRING("reserved_pin", iot::toString(AckReason::ReservedPin));
    TEST_ASSERT_EQUAL_STRING("input_only", iot::toString(AckReason::InputOnly));
    TEST_ASSERT_EQUAL_STRING("out_of_range", iot::toString(AckReason::OutOfRange));
    TEST_ASSERT_EQUAL_STRING("invalid", iot::toString(AckReason::Invalid));
    TEST_ASSERT_EQUAL_STRING("busy", iot::toString(AckReason::Busy));
    TEST_ASSERT_EQUAL_STRING("unsupported_version", iot::toString(AckReason::UnsupportedVersion));
    TEST_ASSERT_EQUAL_STRING("nack", iot::toString(AckReason::Nack));
    TEST_ASSERT_EQUAL_STRING("bus_error", iot::toString(AckReason::BusError));
    TEST_ASSERT_EQUAL_STRING("storage", iot::toString(AckReason::Storage));
    TEST_ASSERT_EQUAL_STRING("too_many_jobs", iot::toString(AckReason::TooManyJobs));
    TEST_ASSERT_EQUAL_STRING("bad_period", iot::toString(AckReason::BadPeriod));
    TEST_ASSERT_EQUAL_STRING("bad_op", iot::toString(AckReason::BadOp));
    TEST_ASSERT_EQUAL_STRING("too_many_ops", iot::toString(AckReason::TooManyOps));
    TEST_ASSERT_EQUAL_STRING("read_too_big", iot::toString(AckReason::ReadTooBig));
    TEST_ASSERT_EQUAL_STRING("wait_too_long", iot::toString(AckReason::WaitTooLong));
    TEST_ASSERT_EQUAL_STRING("rate_too_high", iot::toString(AckReason::RateTooHigh));
}

static void testMsgTypeRoundTrip() {
    const char* names[] = {"hello", "state", "event", "telem", "stats", "cmd", "ack", "i2c"};
    for (const char* name : names) {
        MsgType t = MsgType::Hello;
        TEST_ASSERT_TRUE_MESSAGE(iot::parseMsgType(name, t), name);
        TEST_ASSERT_EQUAL_STRING(name, iot::toString(t));
    }
    MsgType t = MsgType::Hello;
    TEST_ASSERT_FALSE(iot::parseMsgType("Telem", t));  // values are case-sensitive
    TEST_ASSERT_FALSE(iot::parseMsgType("", t));
}

static void testAckFactories() {
    const iot::Ack a = iot::Ack::okValue(7);
    TEST_ASSERT_TRUE(a.status == AckStatus::Ok && a.hasValue && a.value == 7);
    const iot::Ack r = iot::Ack::rejected(AckReason::Busy);
    TEST_ASSERT_TRUE(r.status == AckStatus::Rejected && r.reason == AckReason::Busy && !r.hasValue);
    TEST_ASSERT_TRUE(iot::Ack::expired() ==
                     (iot::Ack{AckStatus::Expired, AckReason::None, false, 0, iot::AckValue::Int, nullptr, 0U}));
    static iot::AckDetail d{};
    d.gen = 3;
    const iot::Ack rd = iot::Ack::rejectedDetail(AckReason::OutOfRange, d);
    TEST_ASSERT_TRUE(rd.status == AckStatus::Rejected && rd.reason == AckReason::OutOfRange);
    TEST_ASSERT_TRUE(rd.detailText() == d.text);
    ++d.gen;  // a newer detail hides the old text
    TEST_ASSERT_NULL(rd.detailText());
    const iot::Ack f = iot::Ack::failed(AckReason::Storage);
    TEST_ASSERT_TRUE(f.status == AckStatus::Error && f.reason == AckReason::Storage && !f.hasValue);
    TEST_ASSERT_NULL(f.detailText());
}

void runTypesTests() {
    RUN_TEST(testAckStatusNames);
    RUN_TEST(testAckReasonNames);
    RUN_TEST(testMsgTypeRoundTrip);
    RUN_TEST(testAckFactories);
}
