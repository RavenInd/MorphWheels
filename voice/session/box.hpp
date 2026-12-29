// SPDX-License-Identifier: MIT
#pragma once
#include "morphaudio/mixer.hpp"
namespace mw {
// All control fields are 32-bit lock-free words. The standard-user player reads
// only these scalars and bounded PCM16. No paths, commands or user handles.
struct Box {
 ma::Word magic,state,stop,pulse,sequence,ack,cancel,bytes,result,blocks,started,probe;
 ma::Word discord,discordPhase;
 ma::s16 data[480000];
};
static_assert(offsetof(Box,data)==56 && sizeof(Box)==960056);
constexpr unsigned version=0x4d572003;
enum Phase:unsigned {Connecting=1,Active,Closing,Closed,Failed};
constexpr bool validSize(unsigned bytes){return bytes>0 && bytes<=960000 && !(bytes&1);}
}
