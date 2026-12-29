// SPDX-License-Identifier: MIT
#include <morphaudio/producer.hpp>
#include <cassert>
#include <cstdio>
int main() {
    ma::Shared queue{};
    const std::vector<ma::s16> clip(64, 42);
    auto alive = [] { return true; };
    assert(ma::publish(queue, clip, alive) == 3);
    queue.signature = ma::magic;
    queue.rate = 7999;
    assert(ma::publish(queue, clip, alive) == 3);
    queue.rate = 48000;
    assert(ma::publish(queue, {}, alive) == 3);
    assert(ma::publish(queue, std::vector<ma::s16>(480001), alive) == 3);
    assert(ma::publish(queue, clip, [] { return false; }) == 5);
    assert(queue.epoch == 0);
    int calls = 0;
    // No running consumer. Revoke permission in the acknowledgement wait.
    assert(ma::publish(queue, clip, [&] { return ++calls < 3; }) == 4);
    assert(queue.epoch == 0 && queue.written == 0);
    std::puts("PASS input limits, permission revocation and reset");
}
