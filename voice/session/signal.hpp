// SPDX-License-Identifier: MIT
#pragma once
#include "morphaudio/mixer.hpp"
#include <vector>
#include <cmath>
#include <algorithm>
#include <cstdint>
namespace sig {
using PCM=std::vector<int16_t>;
using Audio=std::vector<float>;
constexpr int rate=48000, mark=5760;
inline float chirp(int i,bool reverse=false){
 double t=double(i)/rate, span=double(mark)/rate;
 double a=reverse?1960:650,b=reverse?650:1960;
 return float(.115*std::sin(6.283185307179586*(a*t+.5*(b-a)*t*t/span))*
   std::min({1.,t*110,(span-t)*110}));
}
inline float peak(const Audio& a){
 float v=0;for(auto x:a)if(std::isfinite(x))v=std::max(v,std::abs(x));return v;
}
inline Audio convert(const Audio& a,unsigned from,unsigned to){
 if(!from||!to||a.empty())return {};
 Audio b(a.size()*to/from);
 for(size_t i=0;i<b.size();i++){
  auto j=i*from/to;float f=float(i*from%to)/float(to);
  b[i]=a[j]+(a[std::min(j+1,a.size()-1)]-a[j])*f;
 }
 return b;
}
inline PCM phrase(const Audio& original,unsigned hz){
 Audio a=convert(original,hz,rate);
 float gain=std::clamp(.31f/std::max(.0001f,peak(a)),.22f,3.5f);
 PCM out;
 auto stamp=[&](bool rev){for(int i=0;i<mark;i++)out.push_back(int16_t(chirp(i,rev)*32767));};
 stamp(false);out.insert(out.end(),2880,0);
 for(size_t i=0;i<a.size();i++){
  float env=std::min({1.f,float(i)/360.f,float(a.size()-1-i)/360.f});
  out.push_back(int16_t(ma::limit(a[i]*gain*env)*32767));
 }
 out.insert(out.end(),2880,0);stamp(true);return out;
}
inline Audio simulate(const Audio& voice,const PCM& packet){
 ma::Mixer m;ma::Shared s{};s.epoch.store(1);Audio v(voice.size());
 for(size_t i=0;i<voice.size();i+=480){
  auto n=std::min<size_t>(480,voice.size()-i),w=std::min(packet.size(),i+n);
  for(auto j=i;j<w;j++)s.data[j%ma::capacity]=packet[j];
  s.written.store(uint32_t(w));bool added;
  m.process(&s,voice.data()+i,v.data()+i,uint32_t(n),1,false,added);
 }
 return v;
}
struct Hit {double score=0;int pos=-1;};
// Search each feature separately on an 8 kHz grid, then refine to 48 kHz.
inline Hit find(const Audio& a,bool rev,int lo,int hi){
 if(a.size()<mark)return {};
 float m[mark];double norm=0;
 for(int i=0;i<mark;i++){m[i]=chirp(i,rev);if(i%6==0)norm+=m[i]*m[i];}
 Hit h;int last=std::min<int>(int(a.size())-mark,hi);
 auto at=[&](int s){
  double cross=0,sq=0;
  for(int i=0;i<mark;i+=6){double v=a[s+i];cross+=m[i]*v;sq+=v*v;}
  if(sq<.00001)return;
  double v=std::abs(cross)/std::sqrt(norm*sq);
  if(v>h.score)h={v,s};
 };
 for(int i=std::max(0,lo);i<=last;i+=6)at(i);
 int best=h.pos;
 for(int i=std::max(0,best-6);i<=std::min(best+6,last);i++)at(i);
 return h;
}
struct Result {Hit a,b;bool ok;};
inline Result detect(const Audio& received,int packetSize){
 Hit a=find(received,false,0,rate);
 int end=a.pos+packetSize-mark;
 Hit b=find(received,true,end-rate/6,end+rate/6);
 return {a,b,a.score>.32&&b.score>.32&&a.pos>=0&&b.pos>a.pos};
}
}
