#include <iot_loop_lib.h>

namespace iot {
namespace loop {
namespace gen {

const Meta kMeta = {0, 0, nullptr, nullptr, nullptr};

void restart(Ctx& c) { c.booted = false; }

void run(const Inputs&, Ctx& c) {
    c.out = ScanResult{};
    c.booted = true;
}

}
}
}
