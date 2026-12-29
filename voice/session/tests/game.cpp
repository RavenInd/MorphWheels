// SPDX-License-Identifier: MIT
#include "../game_logic.hpp"
#include "../morphaudio/producer.hpp"
#include <cassert>
#include <cstdio>
#include <limits>
#include <algorithm>
int main(){
 using namespace voice;
 using S=Status;
 const unsigned game=34;
 State good{1,game,true,false,1,1,0,ma::magic,48000,20};
 assert(evaluate(good,game,game)==S::Ready);
 assert(evaluate(good,game,0)==S::NoFocus);
 assert(evaluate(good,0,0)==S::NoFocus);
 assert(evaluate(good,game,game,2)==S::Stale);
 for(unsigned active=0;active<3;active++)
 for(unsigned instances=0;instances<3;instances++)
 for(unsigned mult=0;mult<2;mult++)
 for(unsigned mute=0;mute<2;mute++)
 for(unsigned error=0;error<4;error++)
 for(unsigned same=0;same<2;same++){
  auto s=good;
  s.active=active;s.instances=instances;s.singleProcess=!mult;
  s.muted=mute;s.fail=error;s.owner=same?game:77;
  assert((evaluate(s,game,game)==S::Ready)==
   (active==1&&instances==1&&!mult&&!mute&&!error&&same));
 }
 assert(fresh(100,80,60)&&!fresh(100,75,80)&&!fresh(590,80,60));
 assert(fresh(40,0xfffffff0u,0xffffffe0u)&&!fresh(40,0xffffffe0u,0xfffffff0u));
 sig::Audio quiet(3*48000,0);
 assert(prepare(quiet,48000).empty());
 quiet[100]=std::numeric_limits<float>::quiet_NaN();
 assert(prepare(quiet,48000).empty());
 quiet[100]=0;
 // Three distinct pulses, in chronological order, with the reported -33 dBFS peak.
 quiet[12000]=.02239f;quiet[55000]=-.012f;quiet[125000]=.015f;
 auto pcm=prepare(quiet,48000);
 assert(pcm.size()==144000&&pcm[12000]>5000&&pcm[55000]<0&&pcm[125000]>0);
 assert(std::count_if(pcm.begin(),pcm.end(),[](auto n){return n!=0;})==3);
 for(unsigned rate:{16000,44100,48000,96000,192000}){
  sig::Audio raw(rate*3,.9f);
  auto v=prepare(raw,rate);
  assert(v.size()==144000&&v[0]==0&&v.back()==0);
  assert(*std::max_element(v.begin(),v.end())<=7865);
 }
 puts("PASS game: 288 gating combinations, F8 freshness/wrap, one 3-second phrase in order without test tones, normalization and silence.");
}
