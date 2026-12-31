// SPDX-License-Identifier: MIT
#include "../restart.hpp"
#include <cassert>
using namespace voice;
using T=std::uint64_t;
// Relative QPC times and lock counts from the two D9 stops.
constexpr RestartEdge first{12749,12781,12770,12779,12794,3,5,6,7,5};
constexpr RestartEdge second{20469,20500,20490,20498,20527,2,7,8,9,5};
struct Fixture {
 Recorders pair{{11,L"game"},{25,L"chat"}};
 State s{2,11,false,false,1,5,0,ma::magic,48000,13083};
 T now=10730;
 DiscordTracker tr;
 RestartProof proof;
 Fixture(){
  for(;now<=12730;now+=50){
   tr.observe(now,s,pair);s.blocks+=5;
   if(now<11380)assert(!tr.canWatchRestart());
   if(now==11380)assert(tr.canWatchRestart()&&!tr.ready(11));
  }
  now-=50;assert(proof.begin(tr,now,s,pair,false));
 }
 void until(T end){
  while(now<end){
   now=std::min(end,now+60);s.blocks+=6;
   tr.observe(now,s,pair);assert(proof.observe(now,s,pair,false));
   assert(!tr.ready(11));
  }
 }
 void edge(const RestartEdge& e){
  assert(proof.transition(e));now=e.back;s.locks=e.after;s.blocks+=3;
  tr.observe(now,s,pair);assert(proof.observe(now,s,pair,false));assert(!proof.confirm(tr));
 }
 void accept(){
  edge(first);until(20450);assert(!proof.confirm(tr));edge(second);
  until(now+1799);assert(!proof.confirm(tr));until(now+1);
  assert(proof.confirm(tr)&&tr.ready(11)&&!tr.ready(25));
  assert(tr.status()==DiscordPhase::RestartReady);
  assert(tr.check(now+1,s,pair,11,11,9,true)==Status::Ready);
 }
};
int main(){
 // Delay, too few blocks and a single counter jump cannot unlock fast mode.
 for(int fault=0;fault<3;fault++){
  Fixture f;f.edge(first);f.until(20450);f.edge(second);
  for(int i=1;i<=30;i++){
   f.now+=60;
   if(fault==0&&i==3)f.now+=70;
   if(fault==0)f.s.blocks+=6;
   if(fault==1)f.s.blocks+=5;
   if(fault==2&&!(i%2))f.s.blocks+=12;
   f.tr.observe(f.now,f.s,f.pair);assert(f.proof.observe(f.now,f.s,f.pair,false));
  }
  assert(!f.proof.confirm(f.tr)&&!f.tr.ready(11));
  f.until(second.back+3599);
  if(fault!=1)assert(!f.proof.confirm(f.tr));
  f.until(second.back+3600);assert(f.proof.confirm(f.tr));
 }
 // Invalidate rather than extending the check if the peer changes mid-window.
 {Fixture f;f.edge(first);f.until(20450);f.edge(second);f.until(second.back+1750);
  f.pair.chat.id=L"replacement";assert(!f.proof.observe(f.now+50,f.s,f.pair,false));
  assert(!f.proof.confirm(f.tr)&&!f.tr.ready(11));}
 for(int i=0;i<10;i++){
  Fixture f;auto e=first;
  switch(i){
   case 0:e.first=0;break;
   case 1:e.checked=1;break;
   case 2:e.mid=5;break;
   case 3:e.after=8;break;
   case 4:e.down=12782;break;
   case 5:e.maxGap=9;break;
   case 6:e.back=12900;break;
   case 7:e.last=e.first+1;break;
   case 8:e.first=e.up+1;break;
   case 9:e.before=3;e.mid=4;e.after=5;break;
  }
  assert(!f.proof.transition(e)&&!f.proof.started());
 }
 {Fixture f;f.edge(first);assert(!f.proof.transition({12800,12832,12820,12828,12844,2,7,8,9,5}));}
 {Fixture f;f.edge(first);f.pair.chat.id=L"new";assert(!f.proof.observe(f.now+1,f.s,f.pair,false));}
 {Fixture f;f.edge(first);assert(!f.proof.observe(f.now+176,f.s,f.pair,false));}
 {Fixture f;f.edge(first);assert(!f.proof.observe(f.now+1,f.s,f.pair,true));}
 for(int i=0;i<11;i++){
  Fixture f;f.accept();
  switch(i){
   case 0:f.pair.chat.id=L"new";break;
   case 1:f.pair.game.pid++;break;
   case 2:f.s.locks+=2;break;
   case 3:f.s.muted=true;break;
   case 4:f.s.rate=44100;break;
   case 5:f.s.instances=2;break;
   case 6:f.now+=200;break;
   case 7:f.s.blocks=0;break;
   case 8:f.s.active=3;break;
   case 9:f.pair.unknown=true;break;
   case 10:f.s.fail=1;break;
  }
  assert(f.tr.check(f.now+10,f.s,f.pair,11,11,9,true)!=Status::Ready&&!f.tr.ready(11));
 }
}
