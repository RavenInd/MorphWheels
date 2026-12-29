// SPDX-License-Identifier: MIT
#pragma once
#include "game_logic.hpp"
#include <string>

namespace voice {
// The UI sees only this phase. PIDs and opaque WASAPI IDs never leave the helper.
enum class DiscordPhase:unsigned {
 Off,Waiting,Solo,Join,Pair,Ready,Ambiguous,Blocked,Rate,ChatSolo,ChatFirst,ReadyChatFirst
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

// Learn either Dota with a live SFX or Discord with no section. Never infer
// ownership from a snapshot of two apps sharing a single SFX. The caller
// retains the original section handle for the entire live observation.
// Session identities are continuity checks, not an APO-to-PID lookup.
class DiscordTracker {
 using Phase=DiscordPhase;
 using Tick=std::uint64_t;
 Recorders clients;
 Tick last=0,motion=0,start=0;
 unsigned generation=0,blocks=0,first=0,samples=0;
 Phase phase=Phase::Waiting;
 bool chatFirst=false;
 void begin(Phase next,Tick now){
  phase=next;first=blocks;start=now;samples=0;
 }
public:
 Phase status()const{return phase;}
 bool pinned()const{return generation!=0;}
 bool ready(unsigned pid)const{
  return (phase==Phase::Ready||phase==Phase::ReadyChatFirst)&&pid&&clients.game.pid==pid;
 }
 void reset(Phase why=Phase::Waiting){
  *this=DiscordTracker{};
  phase=why;
 }
 // Called only for an absent section (ERROR_FILE_NOT_FOUND) before and
 // after enumerating capture sessions. An access or mapping error is not
 // evidence that Discord bypasses the effect.
 void withoutEffect(Tick now,const State& s,const Recorders& seen){
  if(!s.active){reset();return;}
  if(s.muted||s.fail||s.instances||seen.unknown||!seen.chat.known()){
   reset(Phase::Blocked);return;
  }
  const bool continuous=(phase==Phase::ChatSolo||phase==Phase::ChatFirst)&&
                        now-last<=650&&clients.chat==seen.chat;
  if(s.active==2){
   // WASAPI can expose the new session just before the APO mapping.
   // Keep the last solo timestamp, so this grace period cannot extend.
   if(!continuous||phase!=Phase::ChatFirst||!seen.valid(2)||
      (clients.game.known()&&!(clients.game==seen.game)))reset(Phase::Ambiguous);
   else clients.game=seen.game;
   return;
  }
  if(s.active!=1||seen.game.pid||!s.singleProcess||s.owner!=seen.chat.pid){
   reset(Phase::Blocked);return;
  }
  if(!continuous||clients.game.known()){
   reset();clients.chat=seen.chat;begin(Phase::ChatSolo,now);
  }
  last=now;
  if(phase==Phase::ChatSolo&&++samples>=10&&now-start>=1800)phase=Phase::ChatFirst;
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
   const bool fromChat=s.active==2;
   if(fromChat&&(phase!=Phase::ChatFirst||now-last>650||!(clients.chat==seen.chat)||
      (clients.game.known()&&!(clients.game==seen.game))||s.locks!=1||s.blocks>128)){
    reset(Phase::Ambiguous);return;
   }
   reset();chatFirst=fromChat;clients=seen;generation=s.locks;
   blocks=s.blocks;motion=now;begin(fromChat?Phase::Pair:Phase::Solo,now);
  }
  if(blocks!=s.blocks)motion=now;
  if(now-motion>460){reset(Phase::Blocked);return;}
  blocks=s.blocks;last=now;
  if(s.active==2){
   if(phase==Phase::Solo||(chatFirst&&!(clients.chat==seen.chat))){
    reset(Phase::Ambiguous);return;
   }
   if(!(clients.chat==seen.chat)){
    clients.chat=seen.chat;begin(Phase::Pair,now);
   }
  }else if(clients.chat.pid){
   clients.chat={};
   if(chatFirst){chatFirst=false;begin(Phase::Solo,now);}
   else phase=Phase::Join;
  }
  if((phase==Phase::Solo||phase==Phase::Pair)&&++samples>=10&&now-start>=1800&&blocks-first>=65)
   phase=phase==Phase::Solo?Phase::Join:(chatFirst?Phase::ReadyChatFirst:Phase::Ready);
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
