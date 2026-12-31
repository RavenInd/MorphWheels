// SPDX-License-Identifier: MIT
#pragma once
#include "morphaudio/mixer.hpp"
namespace mw {
// All control fields are 32-bit lock-free words. The standard-user player reads
// only these scalars and bounded PCM16. No paths, commands or user handles.
struct Box {
 ma::Word magic,state,stop,pulse,sequence,ack,cancel,bytes,result,blocks,started,probe;
 ma::Word discord,discordPhase,captureStats;
 ma::s16 data[480000];
 // Observer control only. These fields can never authorize audio.
 ma::Word arm,armed,observations[2],observedAt[2];
};
static_assert(offsetof(Box,data)==60 && offsetof(Box,arm)==960060 &&
              offsetof(Box,observations)==960068 && offsetof(Box,observedAt)==960076 && sizeof(Box)==960084);
constexpr unsigned version=0x4d572005;
enum Phase:unsigned {Connecting=1,Active,Closing,Closed,Failed};
constexpr bool validSize(unsigned bytes){return bytes>0 && bytes<=960000 && !(bytes&1);}
}
