// SPDX-License-Identifier: MIT
#pragma once
#include "game_logic.hpp"
#include <string>
#include <array>
#include "capture_limits.hpp"

namespace voice {
// The UI sees only this phase. PIDs and opaque WASAPI IDs never leave the helper.
enum class DiscordPhase:unsigned {
 Off,Waiting,Solo,Join,Pair,Ready,Ambiguous,Blocked,Rate,ChatSolo,ChatFirst,ReadyChatFirst,
 Recheck,Paused,Recovered,RestartWatch,RestartReturn,RestartVerify,RestartReady
};
struct Recorder {
 unsigned pid=0;
 std::wstring id;
 bool known()const{return pid&&!id.empty();}
 bool operator==(const Recorder& r)const{return pid==r.pid&&id==r.id;}
 bool operator<(const Recorder& r)const{return pid!=r.pid?pid<r.pid:id<r.id;}
};
struct Recorders {
 Recorder game,chat;
 bool unknown=false;
 bool previousChatInactive=false;
 // Keep a canonical set of peers. A browser can expose several session
 // instance IDs in the same process. PID alone is never an identity.
 std::array<Recorder,maxCaptures-2> extra{};
 unsigned more=0;
 unsigned peers()const{return chat.known()?1+more:0;}
 const Recorder& peer(unsigned i)const{return i?extra[i-1]:chat;}
 bool add(bool dota,Recorder r){
  if(unknown||!r.known()){unknown=true;return false;}
  if(dota){
   if(game.pid){unknown=true;return false;}
   game=r;
  }else{
   if(peers()>=maxCaptures-1){unknown=true;return false;}
   if(!chat.known())chat=r;
   else{
    if(r<chat)std::swap(r,chat);
    unsigned i=more++;
    while(i&&r<extra[i-1]){extra[i]=extra[i-1];--i;}
    extra[i]=r;
   }
  }
  return true;
 }
 bool validPeers()const{
  if(unknown||more>extra.size()||(!chat.known()&&(chat.pid||more)))return false;
  for(unsigned i=0;i<peers();++i){
   const auto& p=peer(i);
   if(!p.known()||p.pid==game.pid||p.id==game.id)return false;
   for(unsigned j=0;j<i;++j)if(p.id==peer(j).id)return false;
  }
  return true;
 }
 bool samePeers(const Recorders& r)const{
  return more==r.more&&chat==r.chat&&extra==r.extra;
 }
 void copyPeers(const Recorders& r){chat=r.chat;extra=r.extra;more=r.more;}
 bool valid(unsigned count)const{
  return game.known()&&validPeers()&&count==1+peers();
 }
};

// A pinned mapping lets us distinguish a continuous graph from a new
// section with the same name, generation and endpoints. Pinning alone
// never authorizes playback. Only ready() can do that.
class DiscordTracker {
 friend class RestartProof;
 using Phase=DiscordPhase;
 using Tick=std::uint64_t;
 Recorders clients;
 Recorder retiring;
 Tick last=0,motion=0,start=0;
 unsigned generation=0,blocks=0,first=0,samples=0,streams=0,verifiedTag=0;
 Phase phase=Phase::Waiting;
 bool chatFirst=false,dense=true;
 void begin(Phase next,Tick now){
  phase=next;first=blocks;start=now;samples=0;dense=true;
 }
 bool shortSolo()const{
  // Use only the interval actually observed with one client. Time since
  // the last sample and the first paired block cannot extend this interval.
  return dense&&last>=start&&last-start>=600&&samples>=10&&
         ((phase==Phase::Solo&&blocks-first>=65)||phase==Phase::ChatSolo);
 }
 bool stable(Tick now)const{
  return samples>=10&&now-start>=1800&&blocks-first>=65;
 }
 void unresolved(Tick now,const State& s,const Recorders& seen){
  reset();clients=seen;streams=s.instances;generation=s.locks;blocks=s.blocks;
  last=motion=now;begin(Phase::Ambiguous,now);samples=1;
 }
public:
 Phase status()const{return phase;}
 bool canWatchRestart()const{
  return phase==Phase::Ambiguous&&pinned()&&clients.peers()&&clients.valid(1+clients.peers())&&stable(last);
 }
 bool pinned()const{return generation!=0;}
 unsigned target()const{return phase==Phase::RestartReady?verifiedTag:0;}
 bool ready(unsigned pid)const{
  return (phase==Phase::Ready||phase==Phase::ReadyChatFirst||phase==Phase::Recovered||phase==Phase::RestartReady)
         &&pid&&clients.game.pid==pid;
 }
 const Recorder* previousChat()const{
  if(phase==Phase::Recheck&&retiring.known())return &retiring;
  return phase==Phase::Ambiguous&&pinned()&&streams==1&&clients.peers()==1?&clients.chat:nullptr;
 }
 unsigned pollMs()const{
  switch(phase){
   case Phase::Solo:case Phase::ChatSolo:return 45;
   case Phase::Ambiguous:return 60;
   case Phase::RestartReady:return 35;
   case Phase::ChatFirst:return 125;
   default:return pinned()?100:250;
  }
 }
 void reset(Phase why=Phase::Waiting){
  *this=DiscordTracker{};
  phase=why;
 }
 // Only explicit ERROR_FILE_NOT_FOUND on both sides of the session
 // enumeration qualifies. Never infer absence from a permission error.
 void withoutEffect(Tick now,const State& s,const Recorders& seen){
  if(!s.active){reset();return;}
  if(s.muted||s.fail||s.instances||!seen.validPeers()||!seen.peers()){
   reset(Phase::Blocked);return;
  }
  const bool continuous=(phase==Phase::ChatSolo||phase==Phase::ChatFirst)&&
                        now-last<=650&&clients.samePeers(seen);
  if(now-last>100)dense=false;
  if(seen.game.known()){
   if(!continuous||(phase!=Phase::ChatFirst&&!shortSolo())||!seen.valid(s.active)||
      (clients.game.known()&&!(clients.game==seen.game)))reset(Phase::Ambiguous);
   else clients.game=seen.game;
   return;
  }
  if(s.active!=seen.peers()||seen.game.pid||!s.singleProcess||(s.active==1&&s.owner!=seen.chat.pid)){
   reset(Phase::Blocked);return;
  }
  if(!continuous||clients.game.known()){
   reset();clients=seen;begin(Phase::ChatSolo,now);
  }
  last=now;
  if(phase==Phase::ChatSolo&&++samples>=10&&now-start>=1800)phase=Phase::ChatFirst;
 }
 void observe(Tick now,const State& s,const Recorders& seen,bool busy=false){
  if(!s.active){reset();return;}
  // Never carry a short-restart grant to another stream or across a pause.
  if(phase==Phase::RestartReady&&
     (s.active<2||s.instances!=streams||s.muted||busy||now-last>175||s.locks!=generation||s.blocks<blocks||
      !(clients.game==seen.game)||!(clients.samePeers(seen)))){
   reset(Phase::Blocked);return;
  }
  if(!seen.valid(s.active)||s.fail||!s.usable()||!s.locks||s.signature!=ma::magic){
   reset(Phase::Blocked);return;
  }
  if(s.rate!=48000){reset(Phase::Rate);return;}
  if(pinned()&&(streams!=s.instances||now-last>650||s.locks!=generation||!(clients.game==seen.game)||s.blocks<blocks))
   reset();
  if(now-last>100)dense=false;
  const bool samePair=pinned()&&s.active>1&&clients.samePeers(seen);
  if(s.muted||busy){
   // A mute or a draining queue revokes the grant immediately. Only a
   // previously validated pair may retain a continuously checked baseline.
   if(!samePair||(!ready(seen.game.pid)&&phase!=Phase::Paused)){
    reset(Phase::Blocked);return;
   }
   if(blocks!=s.blocks)motion=now;
   if(now-motion>460){reset(Phase::Blocked);return;}
   blocks=s.blocks;last=now;begin(Phase::Paused,now);return;
  }
  // With more than one effect ONLY the two-edge proof may identify
  // the game. A stable count or a join in either order is insufficient.
  if(s.instances>1&&phase!=Phase::RestartReady){
   if(phase!=Phase::Ambiguous||!samePair||now-motion>460){
    unresolved(now,s,seen);return;
   }
   if(blocks!=s.blocks)motion=now;
   blocks=s.blocks;last=now;++samples;return;
  }
  if(!pinned()){
   const bool fromChat=s.active>1;
   const bool early=shortSolo();
   if(fromChat&&((phase!=Phase::ChatFirst&&!early)||now-last>650||!(clients.samePeers(seen))||
      (clients.game.known()&&!(clients.game==seen.game))||s.locks!=1||s.blocks>128)){
    unresolved(now,s,seen);return;
   }
   reset();chatFirst=fromChat;clients=seen;streams=s.instances;generation=s.locks;
   blocks=s.blocks;motion=now;begin(!fromChat?Phase::Solo:early?Phase::Recheck:Phase::Pair,now);
  }
  if(phase==Phase::RestartReady&&now-motion>220){reset(Phase::Blocked);return;}
  if(blocks!=s.blocks)motion=now;
  if(now-motion>460){reset(Phase::Blocked);return;}
  if(phase==Phase::Ambiguous){
   if(s.active==1){
    reset();observe(now,s,seen);return;
   }
   if(!(clients.samePeers(seen))){
    // A new ID alone proves nothing. Require a positive inactive state
    // for the exact previous peer session and the same live Dota graph.
    if(clients.peers()!=1||seen.peers()!=1||!stable(last)||!seen.previousChatInactive||clients.chat.id==seen.chat.id){
     unresolved(now,s,seen);return;
    }
    retiring=clients.chat;
    clients.copyPeers(seen);begin(Phase::Recheck,now);
   }
  }else if(phase==Phase::Recheck&&retiring.known()){
   // Confirm the old session in multiple independent enumerations. A
   // disappearing entry, even with a new peer ID, is not confirmation.
   if(!samePair||!seen.previousChatInactive){
    if(s.active==1){reset();observe(now,s,seen);}
    else unresolved(now,s,seen);
    return;
   }
   if(samples>=2&&now-start>=200)retiring={};
  }else if(phase==Phase::Paused){
   if(!samePair){reset(Phase::Blocked);return;}
   begin(Phase::Recheck,now);
  }else if(s.active>1){
   if(!(clients.samePeers(seen))){
    if(chatFirst||phase==Phase::Recheck||phase==Phase::Recovered||
       (phase==Phase::Solo&&!shortSolo())){
     unresolved(now,s,seen);return;
    }
    clients.copyPeers(seen);begin(phase==Phase::Solo?Phase::Recheck:Phase::Pair,now);
   }
  }else if(clients.chat.pid){
   clients.copyPeers(seen);
   if(chatFirst||phase==Phase::Recheck||phase==Phase::Recovered){
    chatFirst=false;begin(Phase::Solo,now);
   }else phase=Phase::Join;
  }
  blocks=s.blocks;last=now;
  if(phase==Phase::Solo||phase==Phase::Pair||phase==Phase::Ambiguous||phase==Phase::Recheck)++samples;
  if((phase==Phase::Solo||phase==Phase::Pair)&&stable(now))
   phase=phase==Phase::Solo?Phase::Join:(chatFirst?Phase::ReadyChatFirst:Phase::Ready);
  if(phase==Phase::Recheck&&now-start>=3600&&samples>=30&&blocks-first>=180)
   phase=Phase::Recovered;
 }
 // A transfer can never upgrade from a strict solo route to a shared route
 // halfway through a clip, nor switch to another peer session.
 Status check(Tick now,const State& s,const Recorders& seen,unsigned pid,unsigned focus,
              unsigned lock,bool paired){
  const auto expected=generation;
  if(paired&&(!clients.samePeers(seen)||!(clients.game==seen.game)||!seen.valid(s.active))){
   reset(Phase::Blocked);return Status::Stale;
  }
  observe(now,s,seen);
  if(!paired)return evaluate(s,pid,focus,lock);
  if(!pid||pid!=focus)return Status::NoFocus;
  if(s.fail)return Status::Fault;
  if(s.muted)return Status::Muted;
  if(!ready(pid)||s.active<2||streams!=s.instances||!expected||s.locks!=expected||(lock&&lock!=s.locks))
   return Status::Stale;
  return Status::Ready;
 }
};
}
