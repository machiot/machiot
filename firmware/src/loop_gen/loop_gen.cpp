// The loop of a build without a recipe: no nodes. fwbuild replaces this file with a
// recipe's generated source (loopfmt.Generate, namespace iot::loop::gen).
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

}  // namespace gen
}  // namespace loop
}  // namespace iot
