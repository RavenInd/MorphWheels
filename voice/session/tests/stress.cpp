// SPDX-License-Identifier: MIT
// One long-lived consumer and ring. Vary block sizes, sample rates and
// layout between sends. Exercise cancellation with unread PCM in the ring.
#include "morphaudio/producer.hpp"
#include <algorithm>
#include <array>
#include <cassert>
#include <cstdio>

int main() {
    using namespace ma;
    constexpr u32 rates[]{8000, 16000, 44100, 48000, 96000, 192000};
    constexpr u32 sizes[]{31, 128, 257, 480, 1024};
    constexpr u32 layouts[]{1, 2, 6};
    Shared ring{};
    Mixer mixer;
    ring.signature = magic;
    std::uint64_t total = 0;
    unsigned cancelled = 0, wrapped = 0, cycles = 0;
    std::array<float, 1024 * 6> dry{}, out{};
    for (auto rate : rates) {
        ring.rate = rate;
        for (auto channels : layouts) {
            for (auto frames : sizes) {
                for (bool interrupt : {false, true, false}) {
                    ++cycles;
                    const bool silent = cycles % 4 == 0, inPlace = cycles % 2 != 0;
                    const float mic = silent ? 0.f : .125f;
                    const int sign = inPlace ? -1 : 1;
                    // Distinct markers, including the last sample of partial blocks.
                    std::vector<s16> clip(9601 + cycles);
                    for (size_t i = 0; i < clip.size(); ++i)
                        clip[i] = s16(sign * int(4096 + (i % 3997)));
                    const auto length = u32((clip.size() * rate + 47999) / 48000);
                    int rc = -1, cues = 0;
                    std::atomic<bool> stop{false}, done{false};
                    std::thread sender([&] {
                        rc = publish(ring, clip, [&] { return !stop.load(); }, [&] { ++cues; });
                        done = true;
                    });
                    u32 pos = 0;
                    while (!done.load()) {
                        // Freeze capture once a cancel is requested, even if
                        // the producer still has a partially queued chunk.
                        if (stop.load() || (ring.epoch == ring.acknowledged && ring.written == ring.consumed)) {
                            std::this_thread::yield();
                            continue;
                        }
                        dry.fill(.125f);
                        float* dest = inPlace ? dry.data() : out.data();
                        bool added = false;
                        mixer.process(&ring, dry.data(), dest, frames, channels, silent, added);
                        // publish() clears the ticket before returning. A dry
                        // callback can reset the consumer before done is set.
                        if (!mixer.epoch) {
                            assert(!added && !mixer.consumed);
                            for (u32 i = 0; i < frames * channels; ++i) assert(dest[i] == mic);
                            continue;
                        }
                        const auto end = mixer.consumed;
                        assert(end >= pos && end <= length && end - pos <= frames);
                        assert(added == (end != pos));
                        for (u32 f = 0; f < frames; ++f) {
                            float expected = mic;
                            if (pos + f < end) {
                                const auto x = std::uint64_t(pos + f) * 48000;
                                const auto i = size_t(x / rate);
                                const auto a = clip[i], b = clip[std::min(i + 1, clip.size() - 1)];
                                const auto v = s16(a + (b - a) * double(x % rate) / rate);
                                expected += float(v) / 32768.f;
                            }
                            for (u32 c = 0; c < channels; ++c)
                                assert(dest[f * channels + c] == expected);
                        }
                        pos = end;
                        if (interrupt && pos >= length / 3) stop = true;
                    }
                    sender.join();
                    assert(!ring.epoch && cues <= 1);
                    if (interrupt) {
                        assert(stop && (rc == 4 || rc == 5) && pos > 0 && pos < length);
                        ++cancelled;
                    } else {
                        assert(rc == 0 && pos == length && cues == 1);
                        if (pos > capacity) ++wrapped;
                    }
                    total += pos;
                    dry.fill(.125f);
                    bool added = true;
                    mixer.process(&ring, dry.data(), out.data(), frames, channels, false, added);
                    assert(!added && !ring.acknowledged && !ring.consumed);
                    for (u32 i = 0; i < frames * channels; ++i) assert(out[i] == .125f);
                }
            }
        }
    }
    std::printf("PASS %u cycles, %u cancellations, %u full sends past ring capacity, %llu mixed frames\n",
                cycles, cancelled, wrapped, static_cast<unsigned long long>(total));
}
