// SPDX-License-Identifier: MIT
#pragma once
#include "game_logic.hpp"
#include <string>

namespace voice {
// The UI sees only this phase. PIDs and opaque WASAPI IDs never leave the helper.
enum class DiscordPhase:unsigned {
 Off,Waiting,Solo,Join,Pair,Ready,Leave,Blocked,Rate
};
struct Recorder {
 unsigned pid=0;
 std::wstring id;
 bool known()const{return pid&&!id.empty();}
 bool operator==(const Recorder& r)const{return pid==r.pid&&id==r.id;}
};
struct Recorders {
 Recorder game,chat;
 bool unknown=false;
 bool valid(unsigned count)const{
  return !unknown&&game.known()&&((count==1&&!chat.pid)||
    (count==2&&chat.known()&&chat.pid!=game.pid));
 }
};

// D2.1: bind while Dota is the only active client. The caller retains the
// original section handle across polls; a recreated graph must change locks.
// Session identities are continuity checks, not an APO-to-PID lookup.
class DiscordTracker {
 using Phase=DiscordPhase;
 using Tick=std::uint64_t;
 Recorders clients;
 Tick last=0,motion=0,start=0;
 unsigned generation=0,blocks=0,first=0,samples=0;
 Phase phase=Phase::Waiting;
 void begin(Phase next,Tick now){
  phase=next;first=blocks;start=now;samples=0;
 }
public:
 Phase status()const{return phase;}
 bool pinned()const{return generation!=0;}
 bool ready(unsigned pid)const{return phase==Phase::Ready&&pid&&clients.game.pid==pid;}
 void reset(Phase why=Phase::Waiting){
  *this=DiscordTracker{};
  phase=why;
 }
 void observe(Tick now,const State& s,const Recorders& seen){
  if(!s.active){reset();return;}
  if(!seen.valid(s.active)||s.fail||s.muted||s.instances!=1||!s.locks||s.signature!=ma::magic){
   reset(Phase::Blocked);return;
  }
  if(s.rate!=48000){reset(Phase::Rate);return;}
  if(pinned()&&(now-last>650||s.locks!=generation||!(clients.game==seen.game)||s.blocks<blocks))
   reset();
  if(!pinned()){
   if(s.active!=1){reset(Phase::Leave);return;}
   generation=s.locks;clients.game=seen.game;
   blocks=s.blocks;motion=now;begin(Phase::Solo,now);
  }
  if(blocks!=s.blocks)motion=now;
  if(now-motion>460){reset(Phase::Blocked);return;}
  blocks=s.blocks;last=now;
  if(s.active==2){
   if(phase==Phase::Solo){reset(Phase::Leave);return;}
   if(!(clients.chat==seen.chat)){
    clients.chat=seen.chat;begin(Phase::Pair,now);
   }
  }else if(clients.chat.pid){
   clients.chat={};phase=Phase::Join;
  }
  if((phase==Phase::Solo||phase==Phase::Pair)&&++samples>=10&&now-start>=1800&&blocks-first>=65)
   phase=phase==Phase::Solo?Phase::Join:Phase::Ready;
 }
 // A transfer can never upgrade from a strict solo route to a shared route
 // halfway through a clip, nor switch to another Discord session.
 Status check(Tick now,const State& s,const Recorders& seen,unsigned pid,unsigned focus,
              unsigned lock,bool paired){
  const auto expected=generation;
  observe(now,s,seen);
  if(!paired)return evaluate(s,pid,focus,lock);
  if(!pid||pid!=focus)return Status::NoFocus;
  if(s.fail)return Status::Fault;
  if(s.muted)return Status::Muted;
  if(!ready(pid)||s.active!=2||!expected||s.locks!=expected||(lock&&lock!=s.locks))
   return Status::Stale;
  return Status::Ready;
 }
};
}
