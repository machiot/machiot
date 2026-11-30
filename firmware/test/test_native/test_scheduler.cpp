#include <unity.h>

#include <iot_profile.h>
#include <iot_scheduler.h>

#include "support.h"

namespace {

using iot::Result;

// Records the order tasks ran in: 'a' or 'b'.
struct Log {
    char order[16];
    uint8_t n;
};
void taskA(void* c, uint32_t) {
    Log& l = *static_cast<Log*>(c);
    if (l.n < sizeof l.order) l.order[l.n++] = 'a';
}
void taskB(void* c, uint32_t) {
    Log& l = *static_cast<Log*>(c);
    if (l.n < sizeof l.order) l.order[l.n++] = 'b';
}

// A fake micros() clock that each Job advances by its cost when it runs.
struct Clock {
    uint32_t us;
};
uint32_t clockNow(void* c) { return static_cast<Clock*>(c)->us; }
struct Job {
    Clock* clock;
    uint32_t cost;
};
void work(void* c, uint32_t) {
    Job& j = *static_cast<Job*>(c);
    j.clock->us += j.cost;
}

const iot::BoardProfile& esp32() { return *iot::findProfile("esp32-devkit"); }

void testAddTaskRules() {
    iot::Scheduler s(esp32());
    Log l{};
    TEST_ASSERT_TRUE(s.addTask("", 0, 100, taskA, &l) == Result::Invalid);
    TEST_ASSERT_TRUE(s.addTask("a_name_that_is_far_too_long", 0, 100, taskA, &l) == Result::Invalid);
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 4, 500, taskA, &l) == Result::Invalid);  // profile: 5-1000 ms
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 1001, 500, taskA, &l) == Result::Invalid);
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, taskA, &l) == Result::Ok);
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, taskB, &l) == Result::Invalid);  // duplicate
    TEST_ASSERT_TRUE(s.addTask("blink", 1, 100, taskB, &l) == Result::Ok);  // not in the profile: fixed period
    TEST_ASSERT_TRUE(s.addTask("nofn", 0, 100, nullptr, &l) == Result::Invalid);
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
    s.freeze();
    TEST_ASSERT_TRUE(s.frozen());
    TEST_ASSERT_TRUE(s.addTask("late", 0, 100, taskA, &l) == Result::Frozen);

    static const char* const names[] = {"t00", "t01", "t02", "t03", "t04", "t05", "t06", "t07", "t08",
                                        "t09", "t10", "t11", "t12", "t13", "t14", "t15", "t16"};
    iot::Scheduler full(esp32());
    for (uint8_t i = 0; i < iot::kMaxTasks; ++i) {
        TEST_ASSERT_TRUE(full.addTask(names[i], 0, 100, taskA, &l) == Result::Ok);
    }
    TEST_ASSERT_TRUE(full.addTask(names[iot::kMaxTasks], 0, 100, taskA, &l) == Result::NoSpace);
}

void testTickRunsDueTasksInOrder() {
    iot::Scheduler s(esp32());
    Log l{};
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, taskA, &l) == Result::Ok);
    TEST_ASSERT_TRUE(s.addTask("transport", 0, 1000, taskB, &l) == Result::Ok);
    TEST_ASSERT_EQUAL_UINT8(0, s.tick(1000));  // not frozen yet
    TEST_ASSERT_EQUAL_UINT32(1, testsupport::takeAsserts());
    s.freeze();
    TEST_ASSERT_EQUAL_UINT8(2, s.tick(1000));  // the first tick runs every task
    TEST_ASSERT_EQUAL_UINT8(1, s.tick(1009));  // only the every-tick task
    TEST_ASSERT_EQUAL_UINT8(2, s.tick(1010));
    TEST_ASSERT_EQUAL_UINT8(5, l.n);
    TEST_ASSERT_EQUAL_CHAR_ARRAY("abbab", l.order, 5);
}

void testTickSurvivesRollover() {
    iot::Scheduler s(esp32());
    Log l{};
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, taskA, &l) == Result::Ok);
    s.freeze();
    TEST_ASSERT_EQUAL_UINT8(1, s.tick(0xFFFFFFFAU));
    TEST_ASSERT_EQUAL_UINT8(0, s.tick(0xFFFFFFFFU));  // 5 ms later
    TEST_ASSERT_EQUAL_UINT8(0, s.tick(3));            // 9 ms later, across the wrap
    TEST_ASSERT_EQUAL_UINT8(1, s.tick(4));            // 10 ms later
}

void testSetPeriod() {
    iot::Scheduler s(esp32());
    Log l{};
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, taskA, &l) == Result::Ok);
    s.freeze();
    uint32_t per = 0;
    TEST_ASSERT_TRUE(s.period("sample_inputs", per));
    TEST_ASSERT_EQUAL_UINT32(10, per);
    TEST_ASSERT_TRUE(s.setPeriod("sample_inputs.period", 13, 50));  // a name inside a config key
    TEST_ASSERT_TRUE(s.period("sample_inputs", per));
    TEST_ASSERT_EQUAL_UINT32(50, per);
    TEST_ASSERT_FALSE(s.setPeriod("telemetry", 9, 60000));  // in the profile, not registered
    TEST_ASSERT_FALSE(s.period("telemetry", per));
    TEST_ASSERT_EQUAL_UINT8(1, s.tick(0));
    TEST_ASSERT_EQUAL_UINT8(0, s.tick(49));
    TEST_ASSERT_EQUAL_UINT8(1, s.tick(50));
}

void testMeasuresRunsAndOverruns() {
    constexpr uint32_t kBase = 0xFFFFF000U;  // micros() wraps during the test
    iot::Scheduler s(esp32());
    Clock clk{kBase};
    Job fast{&clk, 200};
    Job slow{&clk, 2000};
    s.setClock(&clockNow, &clk, 30000);
    TEST_ASSERT_TRUE(s.addTask("sample_inputs", 10, 500, work, &fast) == Result::Ok);
    TEST_ASSERT_TRUE(s.addTask("transport", 0, 0, work, &slow) == Result::Ok);  // budget 0: exempt
    s.freeze();
    TEST_ASSERT_EQUAL_UINT8(2, s.size());

    TEST_ASSERT_EQUAL_UINT8(2, s.tick(0));
    fast.cost = 700;          // over the 500 us budget
    clk.us = kBase + 12000;   // 2 ms late for the 10 ms period
    TEST_ASSERT_EQUAL_UINT8(2, s.tick(12));

    const iot::TaskReport a = s.report(0);
    TEST_ASSERT_EQUAL_STRING("sample_inputs", a.name);
    TEST_ASSERT_TRUE(a.runs == 2U);
    TEST_ASSERT_EQUAL_UINT32(450, a.avgUs);
    TEST_ASSERT_EQUAL_UINT32(700, a.maxUs);
    TEST_ASSERT_EQUAL_UINT32(1, a.overruns);
    TEST_ASSERT_EQUAL_UINT32(2000, a.jitterUs);
    TEST_ASSERT_EQUAL_UINT32(10, a.periodMs);
    const iot::TaskReport b = s.report(1);
    TEST_ASSERT_EQUAL_UINT32(2000, b.maxUs);
    TEST_ASSERT_EQUAL_UINT32(0, b.overruns);  // 2000 us, but no budget
    TEST_ASSERT_EQUAL_UINT32(0, b.jitterUs);

    const iot::LoopReport l = s.loopReport(clk.us);
    TEST_ASSERT_EQUAL_UINT32(12000, l.minUs);  // one pass: tick(0) to tick(12)
    TEST_ASSERT_EQUAL_UINT32(12000, l.avgUs);
    TEST_ASSERT_EQUAL_UINT32(12000, l.maxUs);
    TEST_ASSERT_EQUAL_UINT8(33, l.cpu);  // 4900 us of tasks in 14700 us

    s.resetWindow(clk.us);
    const iot::TaskReport z = s.report(0);
    TEST_ASSERT_TRUE(z.runs == 2U);  // since boot
    TEST_ASSERT_EQUAL_UINT32(0, z.avgUs);
    TEST_ASSERT_EQUAL_UINT32(0, z.maxUs);
    TEST_ASSERT_EQUAL_UINT32(0, z.overruns);
    TEST_ASSERT_EQUAL_UINT32(0, z.jitterUs);
    const iot::LoopReport lz = s.loopReport(clk.us);
    TEST_ASSERT_EQUAL_UINT32(0, lz.maxUs);
    TEST_ASSERT_EQUAL_UINT8(0, lz.cpu);
}

void testWatchdogNearMiss() {
    iot::Scheduler s(esp32());
    Clock clk{0};
    Job j{&clk, 10};
    s.setClock(&clockNow, &clk, 30);  // 80% of 30 ms = 24000 us
    TEST_ASSERT_TRUE(s.addTask("blink", 0, 100, work, &j) == Result::Ok);
    s.freeze();
    s.tick(0);
    clk.us = 24000;  // a 24000 us pass is not over 80%
    s.tick(24);
    TEST_ASSERT_EQUAL_UINT32(0, s.nearMisses());
    clk.us = 50000;
    s.tick(50);
    TEST_ASSERT_EQUAL_UINT32(1, s.nearMisses());
    s.resetWindow(clk.us);
    TEST_ASSERT_EQUAL_UINT32(1, s.nearMisses());  // since boot, not per window
}

}  // namespace

void runSchedulerTests() {
    RUN_TEST(testAddTaskRules);
    RUN_TEST(testTickRunsDueTasksInOrder);
    RUN_TEST(testTickSurvivesRollover);
    RUN_TEST(testSetPeriod);
    RUN_TEST(testMeasuresRunsAndOverruns);
    RUN_TEST(testWatchdogNearMiss);
}
