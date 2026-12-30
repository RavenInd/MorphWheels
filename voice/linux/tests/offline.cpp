// Exercise production callbacks without a server, real microphone or speakers.
// Link with -Wl,--wrap=pw_filter_get_dsp_buffer (see installer/nixos/README.md).
#define main morphvoice_main
#include "../pipewire.cpp"
#undef main
#include <cassert>
#include <cmath>

static std::array<float, 256> output;
extern "C" void* __wrap_pw_filter_get_dsp_buffer(void*, uint32_t count) {
    assert(count == output.size());
    output.fill(1);
    return output.data();
}

static bool silent() {
    for (auto f : output) if (f != 0) return false;
    return true;
}

static spa_io_position positionAt(uint32_t hz) {
    spa_io_position pos{};
    pos.clock.duration = output.size();
    pos.clock.rate = {1, hz};
    return pos;
}

static void checkRate(uint32_t hz) {
    Job j;
    j.pcm.assign(4800, 16384); // exactly 100 ms, never played
    auto pos = positionAt(hz);
    render(&j, &pos);
    assert(silent() && j.cursor == 0);
    j.armed = true;
    unsigned frames = 0;
    for (int i = 0; i < 64 && !j.finished; ++i) {
        render(&j, &pos);
        for (auto f : output) {
            if (f == 0) continue;
            assert(std::abs(f - .4f) < .00001f);
            ++frames;
        }
    }
    assert(j.finished && !j.fault && std::abs(int(frames) - int(hz / 10)) <= 1);
    render(&j, &pos);
    assert(silent());
}

static void linkEvent(Job& j, uint32_t id, const char* from, const char* serial) {
    const spa_dict_item props[] = {
        {PW_KEY_OBJECT_SERIAL, serial}, {PW_KEY_LINK_INPUT_NODE, "11"},
        {PW_KEY_LINK_INPUT_PORT, "12"}, {PW_KEY_LINK_OUTPUT_NODE, from}
    };
    const auto dict = SPA_DICT_INIT_ARRAY(props);
    seen(&j, id, 0, PW_TYPE_INTERFACE_Link, 0, &dict);
}

static void checkRoute(unsigned scenario) {
    Job j;
    j.node = 11;
    j.own = 20;
    j.ports.push_back({12, 13, 112, 113});
    j.pcm.assign(4800, 16384);
    // A reused id with a different serial is insufficient.
    linkEvent(j, 13, "10", "999");
    assert(!j.ports[0].original);
    linkEvent(j, 13, "10", "113");
    j.connecting = true;
    linkEvent(j, 21, "20", "121");
    assert(j.ports[0].original && j.ports[0].joined && !j.failed);
    auto pos = positionAt(48000);
    j.armed = true;
    render(&j, &pos);
    assert(!silent());
    const auto before = j.cursor;
    if (scenario == 0) removed(&j, 13);       // original mic link
    if (scenario == 1) removed(&j, 11);       // target node
    if (scenario == 2) removed(&j, 12);       // target port
    if (scenario == 3) linkEvent(j, 14, "19", "114"); // extra input
    assert(!j.armed && j.failed);
    render(&j, &pos);
    assert(silent() && j.cursor == before);
}

int main() {
    for (auto hz : {44100u, 48000u, 96000u}) checkRate(hz);
    for (unsigned i = 0; i < 4; ++i) checkRoute(i);
    Job j;
    j.armed = true;
    auto pos = positionAt(0);
    render(&j, &pos);
    assert(j.fault && silent());
    puts("PASS offline PipeWire callbacks: 3 rates, drain, stale serial, 4 route changes, invalid rate");
}
