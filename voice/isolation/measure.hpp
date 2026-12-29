// SPDX-License-Identifier: MIT
#pragma once
#include <array>
#include "../session/signal.hpp"
namespace iso {
// A 10 ms repeating, balanced pseudo-noise code. It is only sent through
// the capture effect. No playback device and no user-provided clips.
constexpr unsigned duration=850;
inline sig::PCM marker(){
 std::array<int,120> chips{};
 uint32_t seed=0x64a1beef;
 for(auto& x:chips){
  seed^=seed<<13;seed^=seed>>17;seed^=seed<<5;
  x=int(seed>>19)-4096;
 }
 int sum=0;
 for(auto x:chips)sum+=x;
 sig::PCM out(48*duration);
 for(unsigned i=0;i<out.size();++i){
  int j=i/4%120,k=i%4;
  out[i]=int16_t(((4-k)*chips[j]+k*chips[(j+1)%120])/4-sum/120);
 }
 return out;
}
struct Matches {
 int peak=0,first=-1,end=-1,covered=0; // per mille, then ms
};
// Scan every millisecond, testing every 48 kHz phase. Pearson correlation
// rejects DC and unknown gain. A hit covers a window, not a sample count.
inline Matches detect(const sig::Audio& audio,unsigned rate){
 constexpr int n=144; // 6 ms at 24 kHz
 const auto code=marker();
 auto x=sig::convert(audio,rate,24000);
 std::array<std::array<float,n>,480> model{};
 for(int p=0;p<480;++p){
  double mean=0,energy=0;
  for(int j=0;j<n;++j)mean+=code[p+j*2];
  mean/=n;
  for(int j=0;j<n;++j){
   auto v=code[p+j*2]-mean;model[p][j]=float(v);energy+=v*v;
  }
  for(auto& v:model[p])v/=float(std::sqrt(energy));
 }
 Matches hit;
 for(size_t i=0;i+n<=x.size();i+=24){
  double sum=0,sum2=0,peak=0;
  for(int j=0;j<n;++j){double v=x[i+j];sum+=v;sum2+=v*v;}
  double variance=sum2-sum*sum/n;
  if(variance<n*1e-10)continue;
  for(auto& phase:model){
   float cross=0;
   for(int j=0;j<n;++j)cross+=x[i+j]*phase[j];
   peak=std::max(peak,std::abs(double(cross)));
  }
  auto score=std::min(1000,int(std::round(1000*peak/std::sqrt(variance))));
  hit.peak=std::max(hit.peak,score);
  if(score<760)continue;
  int t=int(i/24);
  if(hit.first<0)hit.first=t;
  hit.covered+=t+6-std::max(t,hit.end);
  hit.end=t+6;
 }
 std::fill(x.begin(),x.end(),0);
 return hit;
}
enum class Test { Primary,Observer,Before,Overlap,After,Recovery };
struct Plan { Test kind; unsigned trigger; bool comm; };
constexpr Plan plan[]={
 {Test::Primary,0,false},{Test::Observer,0,false},{Test::Before,0,false},
 {Test::Overlap,225,false},{Test::Overlap,367,false},{Test::Overlap,508,false},
 {Test::Overlap,710,false},{Test::Overlap,776,false},{Test::After,0,false},
 {Test::Observer,0,true},{Test::Before,0,true},{Test::Overlap,355,true},
 {Test::Overlap,723,true},{Test::Recovery,0,false}
};
enum class Verdict { Clear,Uncertain,Blocked,Leak };
struct Observation{
 Matches a,b;
 bool reliable=false,started=false,fired=false;
 unsigned result=99; // mw::guardedTransfer
};
inline Verdict assess(Test kind,const Observation& v){
 const bool control=kind==Test::Observer;
 if(!control&&v.b.covered)return Verdict::Leak;
 if(kind==Test::Before&&(v.a.covered||v.started||v.result==0))return Verdict::Blocked;
 if(!v.reliable)return Verdict::Uncertain;
 if(!control&&v.b.peak>=580)return Verdict::Uncertain;
 if(kind==Test::Before)
  return v.result==3&&v.a.peak<580?Verdict::Clear:Verdict::Uncertain;
 if(kind==Test::Overlap){
  if(!v.fired||!v.started||v.a.covered<80)return Verdict::Uncertain;
  if(v.result==0)return Verdict::Blocked;
  return (v.result==3||v.result==8)&&v.a.covered<int(duration)-12?Verdict::Clear:Verdict::Uncertain;
 }
 const auto& c=control?v.b:v.a;
 return v.result==0&&v.started&&c.covered>=int(duration)*9/10&&c.peak>=810?Verdict::Clear:Verdict::Uncertain;
}
}
