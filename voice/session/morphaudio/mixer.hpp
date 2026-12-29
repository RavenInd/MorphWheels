// SPDX-License-Identifier: MIT
#pragma once
#include <atomic>
#include <cstdint>
#include <cstddef>

namespace ma {
using u32=std::uint32_t;
using s16=std::int16_t;
using Word=std::atomic<u32>;
constexpr u32 magic=0x4d413031, capacity=16384;
struct Shared {
 Word signature, epoch, written, consumed, acknowledged, heartbeat, rate, reserved;
 s16 data[capacity];
};
static_assert(Word::is_always_lock_free && offsetof(Shared,data)==32 && sizeof(Shared)==32800);
inline float limit(float x) noexcept {return x>1.f?1.f:x< -1.f?-1.f:x;}

// Capture never leaves the audio engine. Only clip samples flow across
// the mapping. The engine owns its cursor, including after a producer crash.
struct Mixer {
 u32 epoch=0, consumed=0;
 void process(Shared* s,const float* input,float* output,u32 frames,u32 channels,bool silent,bool &added) noexcept {
  added=false;
  u32 available=0;
  if(s){
   const u32 ticket=s->epoch.load(std::memory_order_acquire);
   if(epoch!=ticket){
    epoch=ticket;consumed=0;
    s->consumed.store(0,std::memory_order_release);
    s->acknowledged.store(ticket,std::memory_order_release);
   }
   if(ticket){
    const auto n=s->written.load(std::memory_order_acquire)-consumed;
    if(n<=capacity)available=n;
   }
  }
  for(u32 f=0;f<frames;++f){
   const bool active=f<available;
   const float clip=active?float(s->data[(consumed+f)%capacity])/32768.f:0.f;
   for(u32 c=0;c<channels;++c){
    const auto idx=size_t(f)*channels+c;
    const float dry=silent?0.f:input[idx];
    output[idx]=active?limit(dry+clip):dry;
   }
  }
  if(s){
   auto n=available<frames?available:frames;
   consumed+=n;added=n!=0;
   s->consumed.store(consumed,std::memory_order_release);
   s->heartbeat.fetch_add(1,std::memory_order_release);
  }
 }
};
}
