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
 void chatOnly(unsigned n=17){
  State input{1,32,true};
  for(unsigned i=0;i<n;i++){
   t+=125;route.withoutEffect(t,input,{{},{32,L"discord"},false});
  }
 }
 void fromChat(){
  chatOnly();assert(route.status()==P::ChatFirst&&!route.pinned());
  join();s.locks=1;s.blocks=0;
 }
 void join(){s.active=2;clients.chat={32,L"discord"};}
 void solo(){sample(20);assert(route.status()==P::Join);}
 void pair(){solo();join();sample(20);assert(route.canWatchRestart()&&!route.ready(12));}
 Status check(){return route.check(t+10,s,clients,12,12,7,true);}
};
int main(){
 // A burst of blocks or too few fresh readings cannot arm the fast observer.
 Fixture sparse;sparse.join();sparse.sample(9,90);assert(!sparse.route.canWatchRestart());
 Fixture gap;gap.join();gap.sample(9,70);gap.sample(1,130);gap.sample(2,70);
 assert(!gap.route.canWatchRestart());gap.sample(18);assert(gap.route.canWatchRestart());
 Fixture jump;jump.join();jump.sample(1);jump.s.blocks+=1000;
 for(int j=0;j<12;j++){jump.t+=60;if(j%3==0)++jump.s.blocks;jump.route.observe(jump.t,jump.s,jump.clients);}
 assert(!jump.route.canWatchRestart()&&!jump.route.ready(12));
 Fixture a;a.join();a.sample(40);assert(a.route.status()==P::Ambiguous&&a.route.pinned()&&!a.route.ready(12));
 Fixture b;b.sample(18);b.join();b.sample(25);assert(!b.route.ready(12));
 Fixture c;c.solo();c.join();c.sample(18);assert(!c.route.ready(12));
 c.sample(2);assert(c.route.canWatchRestart()&&!c.route.ready(12)&&!c.route.ready(11)&&c.check()!=Status::Ready);
 assert(c.route.check(c.t+20,c.s,c.clients,12,12,7,false)==Status::Shared);
 assert(c.route.check(c.t+25,c.s,c.clients,12,44,7,true)==Status::NoFocus);
 c.s.active=1;c.clients.chat={};c.sample();assert(c.route.status()==P::Solo);
 c.join();c.sample();assert(!c.route.ready(12));c.sample(19);assert(!c.route.ready(12));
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
 for(int i=0;i<5;i++){stalled.t+=100;stalled.route.observe(stalled.t,stalled.s,stalled.clients);}
 assert(!stalled.route.pinned()&&stalled.route.status()==P::Blocked);stalled.sample(50);assert(!stalled.route.ready(12));
 Fixture reverse;reverse.fromChat();reverse.sample(18);
 assert(reverse.route.status()==P::Ambiguous&&!reverse.route.ready(12));
 reverse.sample(2);assert(reverse.route.canWatchRestart()&&!reverse.route.ready(12));
 assert(reverse.route.check(reverse.t+10,reverse.s,reverse.clients,12,12,1,true)!=Status::Ready);
 reverse.clients.chat.id=L"replacement";reverse.sample(24);assert(!reverse.route.ready(12));
 Fixture startup;startup.fromChat();
 startup.route.withoutEffect(startup.t+120,State{2},startup.clients);
 startup.t+=120;startup.sample(20);assert(!startup.route.ready(12)&&startup.route.canWatchRestart());
 startup.s.active=1;startup.clients.chat={};startup.sample();
 assert(startup.route.status()==P::Solo);
 startup.sample(20);startup.join();startup.sample(20);assert(startup.route.status()==P::Ambiguous);
 for(unsigned fault=0;fault<18;++fault){
  Fixture y;y.fromChat();
  switch(fault){
   case 0:y.t+=800;break;
   case 1:y.clients.chat.pid++;break;
   case 2:y.clients.chat.id=L"replacement";break;
   case 3:y.clients.game.pid=32;break;
   case 4:y.clients.unknown=true;break;
   case 5:y.s.locks=3;break;
   case 6:y.s.blocks=250;break;
   case 7:y.s.instances=2;break;
   case 8:y.s.active++;break;
   case 9:y.s.muted=true;break;
   case 10:y.route.reset(P::Blocked);break;
   case 11:y.route.reset();y.chatOnly(13);break;
   case 12:y.route.withoutEffect(y.t+30,State{2},y.clients);y.clients.game.id=L"reopened";break;
   case 13:y.route.withoutEffect(y.t+400,State{2},y.clients);y.t+=620;break;
   case 14:y.route.withoutEffect(y.t+50,State{1,32,true,true},{{},y.clients.chat,false});break;
   case 15:y.route.withoutEffect(y.t+50,State{1,32,true},{{},y.clients.chat,true});break;
   case 16:y.route.observe(y.t+20,State{1,32,true,false,1,1,0,ma::magic,48000,3},{{},y.clients.chat,false});break;
   case 17:y.route.withoutEffect(y.t+50,State{1,32,true,false,1},{{},y.clients.chat,false});break;
  }
  y.sample(25);assert(!y.route.ready(12));
 }
 // Late attach is never sufficient by itself, no matter how long we wait.
 Fixture late;late.join();late.sample(200);assert(!late.route.ready(12));
 late.clients.chat.id=L"new";late.sample();
 assert(!late.route.canWatchRestart());late.sample(50);
 assert(late.route.canWatchRestart()&&!late.route.ready(12));
 for(int fault=0;fault<9;++fault){
  Fixture x;x.join();x.sample(fault==0?10:22);
  x.clients.chat.id=L"new";
  switch(fault){
   case 1:x.s.locks++;break;
   case 2:x.clients.game.pid++;break;
   case 3:x.clients.game.id=L"changed";break;
   case 4:x.s.blocks=0;break;
   case 5:x.s.instances=2;break;
   case 6:x.t+=700;break;
   case 7:x.clients.chat.id=L"discord";x.clients.chat.pid++;break;
   case 8:x.clients.unknown=true;break;
  }
  x.sample();x.sample(60);assert(!x.route.ready(12));
 }
 for(bool busy:{false,true}){
  Fixture x;x.pair();x.s.muted=!busy;
  x.route.observe(x.t+=100,x.s,x.clients,busy);assert(x.route.status()==P::Blocked&&!x.route.ready(12));
  x.s.muted=false;x.sample(35);assert(!x.route.ready(12));x.sample(4);assert(!x.route.ready(12)&&x.route.canWatchRestart());
  x.s.muted=true;x.sample();x.s.muted=false;x.s.locks++;x.sample(55);assert(!x.route.ready(12));
 }
 for(bool reverse:{false,true}){
  Fixture shortWindow;shortWindow.join();shortWindow.sample(30);
  shortWindow.s.active=1;shortWindow.clients.chat={};
  for(int i=0;i<16;i++){
   shortWindow.t+=50;
   if(reverse)shortWindow.route.withoutEffect(shortWindow.t,State{1,32,true},{{},{32,L"discord"},false});
   else {shortWindow.s.blocks+=5;shortWindow.route.observe(shortWindow.t,shortWindow.s,shortWindow.clients);}
  }
  if(reverse){shortWindow.s.locks=1;shortWindow.s.blocks=0;}
  shortWindow.join();shortWindow.sample(1,50);
  assert(shortWindow.route.status()==P::Ambiguous);shortWindow.sample(35);assert(!shortWindow.route.ready(12));
  shortWindow.sample(3);assert(!shortWindow.route.ready(12)&&shortWindow.route.canWatchRestart());
 }
 Fixture tooBrief;tooBrief.sample(10,50);tooBrief.join();tooBrief.sample(60);
 assert(!tooBrief.route.ready(12));
 puts("PASS D17: no implicit grant after peer replacement, waiting, fast joins, mute or a busy queue");
 puts("PASS Discord: both orders, late attach denied, 19 invalidations and 18 Discord-first refusals");
}
