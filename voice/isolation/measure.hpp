// SPDX-License-Identifier: MIT
#pragma once
#include <array>
#include <random>
#include "../session/signal.hpp"
namespace iso {
constexpr unsigned duration=850;
constexpr int strong=760,ambiguous=580,shortStrong=950,shortMaybe=930;
constexpr int targets[]={220,340,460,580,700};
// 10 ms of balanced pseudo-noise, repeated. Doubling the chip rate since
// A3.1 gives a 1 ms window more independent samples to match against.
inline sig::PCM marker(bool pulses=false,unsigned length=duration){
 std::array<int,240> chips{};
 uint32_t seed=0x64a1beef;
 for(auto& x:chips){
  seed^=seed<<13;seed^=seed>>17;seed^=seed<<5;
  x=int(seed>>19)-4096;
 }
 int sum=0;
 for(auto x:chips)sum+=x;
 sig::PCM out(48*length);
 for(unsigned i=0;i<out.size();++i){
  int j=i/2%240,k=i%2;
  out[i]=int16_t(((2-k)*chips[j]+k*chips[(j+1)%240])/2-sum/240);
 }
 if(pulses&&length==duration){
  // A 120 ms pilot followed by 1, 2, 3, 4 and 5 ms bursts.
  for(int i=120*48;i<int(out.size());++i){
   bool send=false;
   for(int j=0;j<5;++j)send|=i>=targets[j]*48&&i<(targets[j]+j+1)*48;
   if(!send)out[i]=0;
  }
 }
 return out;
}
struct Matches {
 int peak=0,first=-1,end=-1,covered=0;
 int brief=0,briefAt=-1; // score per mille, position in 24 kHz samples
 std::array<int,5> pulse{};
 int gap=0;
 bool seen()const{return covered||brief>=shortStrong;}
 bool suspect()const{return peak>=ambiguous||brief>=shortMaybe;}
 bool calibrated()const{
  return first>=0&&covered>=105&&covered<180&&gap<shortMaybe&&
   std::all_of(pulse.begin(),pulse.end(),[](int p){return p>=shortStrong;});
 }
};
// Compare against every source phase. Cache the centred unit vectors once
// per process. Only the template, never the input, survives a measurement.
template<int N> struct Correlator{
 std::array<std::array<float,N>,480> model{};
 Correlator(){
  auto code=marker();
  for(int p=0;p<480;++p){
   double mean=0,energy=0;
   for(int j=0;j<N;++j)mean+=code[p+j*2];
   mean/=N;
   for(int j=0;j<N;++j){
    auto v=code[p+j*2]-mean;model[p][j]=float(v);energy+=v*v;
   }
   for(auto& v:model[p])v/=float(std::sqrt(energy));
  }
 }
 int score(const float* x)const{
  double sum=0,sum2=0,peak=0;
  int best=0;
  for(int j=0;j<N;++j){double v=x[j];sum+=v;sum2+=v*v;}
  double variance=sum2-sum*sum/N;
  if(variance<N*1e-10)return 0;
  for(int p=0;p<480;++p){
   const auto& phase=model[p];
   float cross=0;
   for(int j=0;j<N;++j)cross+=x[j]*phase[j];
   if(std::abs(cross)>peak){peak=std::abs(cross);best=p;}
  }
  double match=peak/std::sqrt(variance);
  if constexpr(N==24){
   // Smooth microphone noise can resemble a short run of chips. Require
   // the same phase to match after attenuating low frequencies as well.
   if(match>=.88){
    const auto& m=model[best];
    double xx=0,yy=0,xy=0;
    for(int j=1;j<N;++j){
     double u=x[j]-.7*x[j-1]-.3*sum/N,v=m[j]-.7*m[j-1];
     xx+=u*u;yy+=v*v;xy+=u*v;
    }
    if(xx*yy<=0)return 0;
    match=std::min(match,std::abs(xy)/std::sqrt(xx*yy));
   }
  }
  return std::min(1000,int(std::round(1000*match)));
 }
};
inline Matches detect(const sig::Audio& audio,unsigned rate,bool pulses=false){
 static const Correlator<144> wide;
 static const Correlator<24> narrow;
 auto x=sig::convert(audio,rate,24000);
 Matches hit;
 for(size_t i=0;i+144<=x.size();i+=24){
  int score=wide.score(x.data()+i);
  hit.peak=std::max(hit.peak,score);
  if(score<strong)continue;
  int t=int(i/24);
  if(hit.first<0)hit.first=t;
  hit.covered+=t+6-std::max(t,hit.end);
  hit.end=t+6;
 }
 // The narrow scan includes both edges of the recording. Controls look
 // only inPulse the scheduled pulse for each duration and also check gaps.
 if(pulses||!hit.covered){
  for(int i=0;i+24<=int(x.size());++i){
   int dt=i/24-hit.first;
   if(pulses&&(hit.first<0||dt<160))continue;
   int score=narrow.score(x.data()+i);
   if(score>hit.brief){hit.brief=score;hit.briefAt=i;}
   if(pulses){
    bool inPulse=false;
    for(int j=0;j<5;++j)if(std::abs(dt-targets[j])<=16){
     hit.pulse[j]=std::max(score,hit.pulse[j]);inPulse=true;
    }
    if(!inPulse)hit.gap=std::max(hit.gap,score);
   }
  }
 }
 std::fill(x.begin(),x.end(),0);
 return hit;
}
enum class Test { Primary,Observer,Before,Overlap,After,Recovery,Pulses };
struct Plan { Test kind; unsigned trigger; bool comm; bool random=false; };
constexpr unsigned stressCount=100;
inline std::vector<Plan> schedule(unsigned seed,bool stress){
 std::vector<Plan> steps={
  {Test::Primary,0,false},{Test::Observer,0,false},{Test::Pulses,0,false},
  {Test::Before,0,false},{Test::Overlap,225,false},{Test::Overlap,367,false},
  {Test::Overlap,508,false},{Test::Overlap,710,false},{Test::Overlap,776,false},
  {Test::After,0,false},{Test::Observer,0,true},{Test::Pulses,0,true},
  {Test::Before,0,true},{Test::Overlap,355,true},{Test::Overlap,723,true}
 };
 if(stress){
  // Stratification covers the clip instead of clustering inPulse one offset.
  std::mt19937 rng(seed);
  std::array<Plan,stressCount> extra{};
  const bool parity=bool(rng()%2);
  for(unsigned i=0;i<extra.size();++i)
   extra[i]={Test::Overlap,100u+i*7+unsigned(rng()%7),bool(i%2)!=parity,true};
  for(unsigned i=stressCount;i>1;--i)std::swap(extra[i-1],extra[rng()%i]);
  steps.insert(steps.end(),extra.begin(),extra.end());
 }
 steps.push_back({Test::Recovery,0,false});
 return steps;
}
enum class Verdict { Clear,Uncertain,Blocked,Leak };
struct Observation{
 Matches a,b;
 bool reliable=false,started=false,fired=false;
 unsigned result=99;
};
inline Verdict assess(Test kind,const Observation& v){
 const bool control=kind==Test::Observer||kind==Test::Pulses;
 if(!control&&v.b.seen())return Verdict::Leak;
 if(kind==Test::Before&&(v.a.seen()||v.started||v.result==0))return Verdict::Blocked;
 if(!v.reliable)return Verdict::Uncertain;
 if(!control&&v.b.suspect())return Verdict::Uncertain;
 if(kind==Test::Pulses)return v.result==0&&v.started&&v.b.calibrated()?Verdict::Clear:Verdict::Uncertain;
 if(kind==Test::Before)
  return v.result==3&&!v.a.suspect()?Verdict::Clear:Verdict::Uncertain;
 if(kind==Test::Overlap){
  if(!v.fired||!v.started||v.a.covered<80)return Verdict::Uncertain;
  if(v.result==0)return Verdict::Blocked;
  return (v.result==3||v.result==8)&&v.a.covered<int(duration)-12?Verdict::Clear:Verdict::Uncertain;
 }
 const auto& c=control?v.b:v.a;
 return v.result==0&&v.started&&c.covered>=int(duration)*9/10&&c.peak>=810?Verdict::Clear:Verdict::Uncertain;
}
}
