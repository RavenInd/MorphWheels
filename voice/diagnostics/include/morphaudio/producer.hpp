// SPDX-License-Identifier: MIT
#pragma once
#include "mixer.hpp"
#include <chrono>
#include <thread>
#include <vector>
namespace ma {
// The producer runs outside the audio process. It sends only PCM16 mono.
template<class Alive>
int publish(Shared& s,const std::vector<s16>& src,Alive alive){
 using namespace std::chrono;
 auto wait=[&](auto pred){
  auto until=steady_clock::now()+milliseconds(800);
  while(!pred()){
   if(!alive()||s.signature.load()!=magic||steady_clock::now()>until)return false;
   std::this_thread::sleep_for(milliseconds(2));
  }
  return true;
 };
 if(!alive())return 5;
 if(src.empty()||src.size()>480000||s.signature.load()!=magic)return 3;
 const u32 rate=s.rate.load();
 if(rate<8000||rate>192000)return 3;
 s.epoch.store(0);
 if(!wait([&]{return s.acknowledged.load()==0;}))return 4;
 s.written.store(0);s.epoch.store(1);
 struct End{Shared& v;~End(){v.epoch.store(0);}} end{s};
 if(!wait([&]{return s.acknowledged.load()==1;}))return 4;
 const auto length=u32((src.size()*std::uint64_t(rate)+47999)/48000);
 u32 w=0;
 while(w<length){
  if(!alive()||s.signature.load()!=magic||s.epoch.load()!=1)return 5;
  if(!wait([&]{return w-s.consumed.load()<rate/25;}))return 4;
  const u32 count=length-w<480?length-w:480;
  for(u32 j=0;j<count;j++){
   const auto pos=std::uint64_t(w+j)*48000;
   auto idx=size_t(pos/rate);
   const auto x=src[idx],y=idx+1<src.size()?src[idx+1]:x;
   s.data[(w+j)%capacity]=s16(x+(int(y)-int(x))*double(pos%rate)/rate);
  }
  if(!alive() || s.signature.load()!=magic || s.epoch.load()!=1)return 5;
  w+=count;s.written.store(w);
 }
 return wait([&]{return s.consumed.load()==w;})?0:4;
}
}
