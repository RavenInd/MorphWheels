// SPDX-License-Identifier: MIT
#pragma once
#include "discord.hpp"
#include <limits>

namespace voice {
// Observations on ONE pinned mapping. Each close advances locks before
// decrementing instances. An open advances locks again before processing.
// A generation jump alone cannot distinguish turnover from a second client.
struct RestartEdge {
 using Tick=std::uint64_t;
 Tick down=0,up=0,first=0,last=0,back=0,maxGap=0;
 unsigned before=0,mid=0,after=0,checked=0;
 bool valid(unsigned generation)const{
  return generation&&generation<=std::numeric_limits<unsigned>::max()-2&&
    before==generation&&mid==before+1&&after==mid+1&&
    down&&up>down&&up-down<=125&&back>=up&&back-down<=125&&
    first>=down&&last>=first+2&&first<=up&&last<=back&&
    checked>=2&&maxGap<=8;
 }
};

class RestartProof {
 using Tick=std::uint64_t;
 using Phase=DiscordPhase;
 Recorders owners;
 unsigned generation=0,blocks=0,count=0,initial=0,samples=0,streams=0;
 Tick last=0,moved=0,returned=0;
 unsigned advances=0;
 bool regular=true;
 bool abort(){*this=RestartProof{};return false;}
 bool same(const State& s,const Recorders& r,bool busy)const{
  return !busy&&!s.fail&&!s.muted&&s.active>1&&s.usable()&&s.instances==streams&&
    s.signature==ma::magic&&s.rate==48000&&r.valid(s.active)&&
    owners.game==r.game&&owners.samePeers(r);
 }
public:
 bool started()const{return generation!=0;}
 unsigned edges()const{return count;}
 unsigned current()const{return generation;}
 bool begin(const DiscordTracker& tr,Tick t,const State& s,const Recorders& r,bool busy){
  if(!tr.canWatchRestart()||!(tr.clients.game==r.game)||!(tr.clients.samePeers(r))||
     !s.locks||s.locks!=tr.generation||s.blocks<tr.blocks)return abort();
  owners=r;streams=tr.streams;
  if(!same(s,r,busy))return abort();
  generation=s.locks;last=moved=t;blocks=s.blocks;return true;
 }
 bool transition(const RestartEdge& e){
  if(!started()||count>=2||!e.valid(generation)||e.down<last||e.down-last>175||
     (count&&e.down-returned<1500))return abort();
  ++count;generation=e.after;last=returned=e.back;samples=0;initial=0;
  return true;
 }
 bool observe(Tick t,const State& s,const Recorders& r,bool busy){
  if(!started()||!same(s,r,busy)||s.locks!=generation||s.blocks<blocks||
     t<last||t-last>175||t<moved||t-moved>220||
     (count==1&&t-returned>90000))return abort();
  if(count==2){
   if(t-last>100||(samples&&t-moved>100))regular=false;
   if(s.blocks>blocks&&samples)++advances;
  }
  if(s.blocks>blocks)moved=t;
  last=t;blocks=s.blocks;
  if(count==2&&++samples==1)initial=blocks;
  return true;
 }
 bool confirm(DiscordTracker& tr,unsigned tag=0)const{
  if(streams!=tr.streams||tag!=(streams>1?generation:0u))return false;
  // Two independently witnessed edges and 180 new blocks stay mandatory.
  // A large jump in a single sample cannot shorten the stability window.
  const Tick minimum=regular&&advances>=29?1800:3600;
  if(count!=2||samples<30||last-returned<minimum||blocks<initial||blocks-initial<180||
     last-moved>100||tr.phase!=Phase::Ambiguous||tr.generation!=generation||
     !(tr.clients.game==owners.game)||!(tr.clients.samePeers(owners))||
     tr.blocks!=blocks)return false;
  tr.verifiedTag=tag;tr.phase=Phase::RestartReady;
  return true;
 }
};
}
