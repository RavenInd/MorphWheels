// SPDX-License-Identifier: MIT
// Reuse the exact mapping, stream queues and OS doubles in diagnosis.cpp.
#define main diagnosisTests
#include "diagnosis.cpp"
#undef main
#include "../topology.hpp"
#include "../discord.hpp"
using namespace voice;

void sessions(){
 Recorders r{},reverse{};
 assert(r.add(true,{10,L"game"}));
 assert(r.add(false,{400,L"obs"}));
 assert(r.add(false,{300,L"web-2"}));
 assert(r.add(false,{300,L"web-1"}));
 assert(reverse.add(false,{300,L"web-1"}));
 assert(reverse.add(false,{400,L"obs"}));
 assert(reverse.add(false,{300,L"web-2"}));
 assert(reverse.add(true,{10,L"game"}));
 assert(r.valid(4)&&reverse.valid(4)&&r.samePeers(reverse));
 auto invalid=r;
 invalid.add(false,{10,L"second game"});
 assert(!invalid.valid(5));
 invalid=r;invalid.add(false,{100,L"web-1"});assert(!invalid.valid(5));
 invalid=r;assert(!invalid.add(false,{0,L"unknown"})&&!invalid.valid(4));
 invalid=r;assert(!invalid.add(true,{11,L"game2"})&&!invalid.valid(4));
 invalid=r;
 for(unsigned i=4;i<maxCaptures;++i)assert(invalid.add(false,{211+i,std::to_wstring(i)}));
 assert(invalid.valid(maxCaptures)&&!invalid.add(false,{31,L"excess"})&&!invalid.valid(maxCaptures));
 for(bool otherFirst:{false,true}){
  DiscordTracker tr;
  State s{1,10,true,false,1,1,0,ma::magic,48000,0};
  Recorders game{{10,L"game"},{}};
  auto peers=r;peers.game={};
  for(unsigned i=0;i<=20;++i){
   if(otherFirst)tr.withoutEffect(i*100,State{3,400,true},peers);
   else{s.blocks+=10;tr.observe(i*100,s,game);}
  }
  assert(!tr.ready(10));s.active=4;
  for(unsigned i=21;i<=41;++i){s.blocks+=10;tr.observe(i*100,s,i%2?reverse:r);}
  assert(tr.canWatchRestart()&&!tr.ready(10)&&!tr.ready(300));
  assert(tr.check(4110,s,r,10,10,1,true)!=Status::Ready);
  auto swapped=r;swapped.extra[1].id=L"replacement";
  assert(tr.check(4120,s,swapped,10,10,1,true)!=Status::Ready&&!tr.ready(10));
 }
 // Multiple SFX must remain unresolved without both edges, even after solo.
 DiscordTracker tr;
 State s{1,10,true,false,1,1,0,ma::magic,48000,0};
 for(unsigned i=0;i<=20;++i){s.blocks+=10;tr.observe(i*100,s,{{10,L"game"},{}});}
 s.active=4;s.instances=3;s.locks=3;s.perStream=true;
 for(unsigned i=21;i<100;++i){s.blocks+=30;tr.observe(i*100,s,r);assert(!tr.ready(10));}
 assert(tr.canWatchRestart());
}
void isolation(){
 scenario=Good;
 Mapping game,chat,web,return1,return2,late;
 chat.open(guid,48000);game.open(guid,48000);web.open(guid,48000);
 assert(!game.ready()&&!web.ready()&&!chat.ready());
 trial::StreamEdges proof;
 assert(proof.begin(data,3,3));
 game.close();assert(proof.reduced(data,4));
 return1.open(guid,48000);assert(proof.back(data,5,1000));
 assert(proof.target==5);
 auto wrong=proof;
 chat.close();assert(!wrong.reduced(data,6));
 chat.open(guid,48000);
 assert(!proof.valid(data));
 assert(proof.begin(data,3,7));
 return1.close();assert(proof.reduced(data,8));
 return2.open(guid,48000);assert(proof.back(data,9,1500));
 assert(proof.target==9&&proof.valid(data)&&!proof.confirmed(1500));
 for(unsigned i=1;i<=180;++i){
  assert(!return2.ready()&&!chat.ready()&&!web.ready());
  assert(proof.progress(data,1500+i*10));
 }
 assert(proof.confirmed(3300)&&!proof.progress(data,3600));
 trial::Grant stale;
 assert(!stale.bind(data,9,8)&&!stale.bind(data,999,9)&&!stale.bind(data,chat.tag,9));
 chat.stream->queue.reserved.store(9);
 assert(!chat.ready()); // audio callback also rejects an unrelated slot
 chat.stream->queue.reserved.store(0);
 trial::Grant selection;
 assert(selection.bind(data,9,9));
 assert(!stale.bind(data,9,9));
 auto& queue=selection.slot->queue;
 queue.data[0]=8192;queue.written=1;queue.epoch=1;
 const float mic[]={.125f,-.25f};float out[2]={};
 for(auto* stream:{&chat,&return2,&web}){
  ma::Mixer mixer{};bool added=false;
  mixer.process(stream->ready(),mic,out,1,2,false,added);
  assert(added==(stream==&return2));
  assert(out[0]==(added?.375f:.125f)&&out[1]==(added?0.f:-.25f));
 }
 assert(queue.consumed==1&&data.ring.epoch==0);
 late.open(guid,48000);assert(!selection.active(data));
 assert(!return2.ready()&&!late.ready()&&!chat.ready()&&!web.ready());
 late.close();assert(!return2.ready());
 return2.close();late.open(guid,48000);
 assert(!late.ready()&&!late.stream->queue.epoch&&!late.stream->queue.reserved);
}
int main(){
 sessions();isolation();assert(!views&&!handles&&!pinned);
 puts("PASS D12: multiple apps, tab IDs, order, unresolved graph, targeted audio, dry peers and stale grants");
}
