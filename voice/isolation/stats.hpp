// SPDX-License-Identifier: MIT
#pragma once
#include "measure.hpp"
namespace iso {
using Ticks=long long;
constexpr Ticks ms=10000;
constexpr unsigned usbListenMs=15000;
constexpr unsigned usbInitialMs=600;
constexpr unsigned minSoundPackets=3;

// Packet continuity, microphone activity and a recognised marker are three
// different observations. Silence must never turn into an isolation pass.
struct Stats{
 Matches hits;
 unsigned rate=0,channels=0,frames=0,packets=0,silent=0,nonzero=0,lost=0,badTime=0;
 unsigned activePackets=0,firstActiveFrame=0,initialNonzero=0;
 bool comm=false;
 Ticks request=0,start=0,first=0,last=0;
 void sample(unsigned frame,double sum){
  if(std::abs(sum)<=1e-8)return;
  if(!nonzero)firstActiveFrame=frame;
  if(frame<rate*usbInitialMs/1000)++initialNonzero;
  ++nonzero;
 }
 bool ordered()const{
  return rate&&packets>=5&&frames>=rate/10&&!lost&&!badTime&&first&&last>first&&
         first>=start-100*ms;
 }
 bool continuous()const{return ordered()&&first<=start+100*ms;}
 bool valid()const{return continuous()&&silent<packets&&nonzero;}
 bool drySignal()const{return ordered()&&nonzero&&silent<packets&&activePackets>=minSoundPackets;}
};
}
