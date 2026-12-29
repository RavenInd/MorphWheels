// SPDX-License-Identifier: MIT
#include "morphaudio/producer.hpp"
#include <cassert>
#include <cstdio>

int main() {
    using namespace ma;
    for (auto rate : {44100u, 48000u, 96000u, 192000u}) {
        Shared s{};
        s.signature = magic;
        s.rate = rate;
        Mixer mixer;
        std::atomic<bool> done{false};
        std::vector<s16> clip(24000, 16384);
        int result = -1;
        std::thread producer([&] {
            result = publish(s, clip, [] { return true; });
            done = true;
        });

        // Simulate the audio engine on demand. A 60 us sleep can take
        // a full scheduler tick on Windows and make drain time out.
        // Keep the 128-frame buffer and production timeouts unchanged.
        size_t audible = 0;
        while (!done) {
            if (s.epoch.load() == s.acknowledged.load() &&
                s.written.load() == s.consumed.load()) {
                std::this_thread::yield();
                continue;
            }
            float out[128];
            for (auto& sample : out) sample = .25f;
            bool added = false;
            mixer.process(&s, out, out, 128, 1, false, added);
            for (float sample : out) {
                assert(sample == .25f || sample == .75f);
                if (sample == .75f) ++audible;
            }
        }
        producer.join();
        if (result != 0) {
            std::fprintf(stderr, "%u Hz: publish=%d, written=%u, consumed=%u\n",
                         rate, result, s.written.load(), s.consumed.load());
            return 1;
        }
        assert(audible == rate / 2 && s.epoch == 0);
        std::printf("PASS %u Hz: %zu frames, clip + microphone, ring drained\n", rate, audible);
    }
}
