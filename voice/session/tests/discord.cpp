// SPDX-License-Identifier: MIT
#include "../discord.hpp"
#include <cassert>
#include <cstdio>
using namespace voice;
using P=DiscordPhase;
struct Fixture {
 DiscordTracker route;
 State s{1,12,true,false,1,7,0,ma::magic,48000,30};
 Recorders clients{{12,L"game"},{},false};
 unsigned t=0;
 void sample(unsigned count=1,unsigned step=100){
  for(unsigned i=0;i<count;i++){
   t+=step;s.blocks+=10;route.observe(t,s,clients);
  }
 }
 void join(){s.active=2;clients.chat={32,L"discord"};}
 void solo(){sample(20);assert(route.status()==P::Join);}
 void pair(){solo();join();sample(20);assert(route.ready(12));}
 Status check(){return route.check(t+10,s,clients,12,12,7,true);}
};
int main(){
 Fixture a;a.join();a.sample(40);assert(a.route.status()==P::Leave&&!a.route.pinned());
 Fixture b;b.sample(18);b.join();b.sample(25);assert(!b.route.pinned());
 Fixture c;c.solo();c.join();c.sample(18);assert(!c.route.ready(12));
 c.sample(2);assert(c.route.ready(12)&&!c.route.ready(11)&&c.check()==Status::Ready);
 assert(c.route.check(c.t+20,c.s,c.clients,12,12,7,false)==Status::Shared);
 assert(c.route.check(c.t+25,c.s,c.clients,12,44,7,true)==Status::NoFocus);
 c.s.active=1;c.clients.chat={};c.sample();assert(c.route.status()==P::Join);
 c.join();c.sample();assert(!c.route.ready(12));c.sample(19);assert(c.route.ready(12));
 for(unsigned fault=0;fault<19;fault++){
  Fixture x;x.pair();
  switch(fault){
   case 0:x.s.active=3;break;
   case 1:x.clients.game.pid++;break;
   case 2:x.clients.chat.pid++;break;
   case 3:x.clients.game.id=L"other";break;
   case 4:x.clients.chat.id=L"other";break;
   case 5:x.clients.chat.id.clear();break;
   case 6:x.clients.unknown=true;break;
   case 7:x.s.rate=44100;break;
   case 8:x.s.fail=1;break;
   case 9:x.s.muted=true;break;
   case 10:x.s.instances=2;break;
   case 11:x.s.locks++;break;
   case 12:x.s.blocks=0;break;
   case 13:x.s.signature=0;break;
   case 14:x.s.instances=0;break;
   case 15:x.t+=900;break;
   case 16:x.s.active=1;x.clients.chat={};break;
   case 17:x.clients.chat.pid=x.clients.game.pid;break;
   case 18:x.route.reset();break;
  }
  assert(x.check()!=Status::Ready&&!x.route.ready(12));
 }
 Fixture stalled;stalled.pair();
 for(int i=0;i<6;i++){stalled.t+=100;stalled.route.observe(stalled.t,stalled.s,stalled.clients);}
 assert(!stalled.route.pinned());
 puts("PASS Discord: solo-first, two dwell windows, strict fallback, 19 invalidations and stalled callbacks");
}
