// SPDX-License-Identifier: MIT
#pragma once
#include "signal.hpp"
namespace voice {
// One clip in chronological order, with no test tones or live audio baked in.
inline sig::PCM prepare(const sig::Audio& input,unsigned rate){
 if(rate<8000||rate>192000||input.empty()||input.size()>rate*4u)return {};
 if(std::any_of(input.begin(),input.end(),[](float x){return !std::isfinite(x);}))return {};
 auto a=sig::convert(input,rate,48000);
 const float peak=sig::peak(a);
 if(peak<.004f)return {};
 const float scale=std::min(8.f,.24f/peak);
 sig::PCM result(a.size());
 for(size_t i=0;i<a.size();i++){
  float fade=std::min({1.f,float(i)/360.f,float(a.size()-1-i)/360.f});
  result[i]=int16_t(ma::limit(a[i]*scale*fade)*32767);
 }
 return result;
}
enum class Status {Ready,NoFocus,NoMic,Shared,Other,Muted,Fault,NoApo,Stale};
struct State{
 unsigned active=0,owner=0;
 bool singleProcess=false,muted=false;
 unsigned instances=0,locks=0,fail=0,signature=0,rate=0,blocks=0;
 bool perStream=false; // complete D12 directory, never inferred from a count
 bool usable()const{return instances==1||(perStream&&instances>1&&instances<=active);}
};
inline Status evaluate(const State& s,unsigned target,unsigned foreground,unsigned lock=0){
 if(!target||target!=foreground)return Status::NoFocus;
 if(s.fail)return Status::Fault;
 if(s.muted)return Status::Muted;
 if(!s.active)return Status::NoMic;
 if(s.active!=1||!s.singleProcess||s.instances>1)return Status::Shared;
 if(!s.owner||s.owner!=target)return Status::Other;
 if(!s.locks||s.instances!=1||s.signature!=ma::magic||s.rate<8000||s.rate>192000)return Status::NoApo;
 if(lock&&lock!=s.locks)return Status::Stale;
 return Status::Ready;
}
inline bool fresh(unsigned now,unsigned pressed,unsigned armTime){
 // Unsigned differences handle wraparound of the Win32 message clock.
 return now-pressed<=450u && pressed-armTime<0x80000000u;
}
inline bool canWait(Status reason){
 return reason==Status::NoMic||reason==Status::NoApo||reason==Status::Ready;
}
}
