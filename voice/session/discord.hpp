// SPDX-License-Identifier: MIT
#pragma once
#include "game_logic.hpp"
#include <string>
#include <array>
#include "capture_limits.hpp"

namespace voice {
// The UI sees only this phase. PIDs and opaque WASAPI IDs never leave the helper.
// Retain the original numeric values for the client and diagnostic reports.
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
 Tick last=0,motion=0,start=0;
 unsigned generation=0,blocks=0,first=0,samples=0,streams=0,verifiedTag=0;
 // A faster baseline only starts the observer. It cannot grant a route.
 unsigned advances=0;
 bool regular=true;
 Phase phase=Phase::Waiting;
 void begin(Phase next,Tick now){
  phase=next;first=blocks;start=now;samples=0;
 }
 bool stable(Tick now)const{
  if(samples<10||blocks<first||blocks-first<65||now<start)return false;
  if(phase==Phase::Ambiguous&&regular&&advances>=9&&now>=motion&&now-motion<=100)
   return now-start>=650;
  return now-start>=1800;
 }
public:
 Phase status()const{return phase;}
 bool canWatchRestart()const{
  return phase==Phase::Ambiguous&&pinned()&&clients.peers()&&clients.valid(1+clients.peers())&&stable(last);
 }
 bool pinned()const{return generation!=0;}
 unsigned target()const{return phase==Phase::RestartReady?verifiedTag:0;}
 bool ready(unsigned pid)const{
  return phase==Phase::RestartReady&&pid&&clients.game.pid==pid;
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
  // A peer without SFX is useful UI information, never proof of which
  // session owns a future SFX. Discard all observations on game arrival.
  if(seen.game.known()){
   reset(seen.valid(s.active)?Phase::Ambiguous:Phase::Blocked);return;
  }
  if(s.active!=seen.peers()||seen.game.pid||!s.singleProcess||(s.active==1&&s.owner!=seen.chat.pid)){
   reset(Phase::Blocked);return;
  }
  if((phase!=Phase::ChatSolo&&phase!=Phase::ChatFirst)||now-last>650||!clients.samePeers(seen)){
   reset();clients=seen;begin(Phase::ChatSolo,now);
  }
  last=now;
  if(phase==Phase::ChatSolo&&++samples>=10&&now-start>=1800)phase=Phase::ChatFirst;
 }
 void observe(Tick now,const State& s,const Recorders& seen,bool busy=false){
  if(!s.active){reset();return;}
  if(!seen.valid(s.active)||s.fail||s.muted||busy||!s.usable()||!s.locks||s.signature!=ma::magic){
   reset(Phase::Blocked);return;
  }
  if(s.rate!=48000){reset(Phase::Rate);return;}
  const bool shared=s.active>1;
  const bool same=pinned()&&streams==s.instances&&s.locks==generation&&s.blocks>=blocks&&
                  clients.game==seen.game&&clients.samePeers(seen);
  if(phase==Phase::RestartReady){
   if(!shared||!same||now-last>175||now-motion>220){reset(Phase::Blocked);return;}
  }else if(!same||now-last>650){
   // WASAPI can group several streams under one session ID. Even a
   // single SFX could belong to a peer. Only RestartProof::confirm may
   // promote a shared route, irrespective of join order or time elapsed.
   reset();clients=seen;streams=s.instances;generation=s.locks;blocks=s.blocks;
   motion=now;begin(shared?Phase::Ambiguous:Phase::Solo,now);
  }
  if(now-motion>460){reset(Phase::Blocked);return;}
  if(phase==Phase::Ambiguous&&samples){
   if(now<last||now-last>100||now-motion>150)regular=false;
   if(blocks!=s.blocks)++advances;
  }
  if(blocks!=s.blocks)motion=now;
  blocks=s.blocks;last=now;
  if(phase==Phase::Solo||phase==Phase::Ambiguous)++samples;
  if(phase==Phase::Solo&&stable(now))phase=Phase::Join;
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
