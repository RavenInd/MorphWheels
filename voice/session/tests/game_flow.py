"""Run send from the application with fake session state and the real PCM producer/mixer."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
s=Path("session.cpp").read_text()
code=r'''
#include "restart.hpp"
#include "box.hpp"
#include <cstring>
#include "morphaudio/producer.hpp"
#include <cwctype>
#include <cassert>
#include <string>
#include <cstdio>
using GUID=unsigned;
#include "topology.hpp"
using namespace std;
using DWORD=unsigned;
using ULONGLONG=unsigned long long;
sig::PCM phrase(144000,1800);
atomic_bool cancel{false};
unsigned pid=12;
enum Case{OK,WrongOwner,NoGame,OtherWindow,Muted,Shared,Closed,Changing,Fault,Switched,Stop,Steam,Inactive,Delayed,Silent,SecondRecorder,MidMute,LostFocus,DiscordShared,DiscordSole,PairOK,PairEarly,PairNoSolo,PairThird,PairReopen,PairRevoke,PairLeave,PairSecondFx,PairDelay,PairMuted,PairGap,PairBusy,PairWrongFocus,PairShort,ChatFirst,ChatChanged,Local,LocalWrongUI,LocalOtherOwner,LocalStale,LocalShared,LocalFocus,LocalDiscord,Total};
int scenario;
bool namedProcess(unsigned id,const wchar_t* name){
 return (scenario<Local&&id==pid&&scenario!=NoGame&&wstring(name)==L"dota2.exe")||(scenario==Steam&&id==87&&wstring(name)==L"steam.exe");
}
bool sending=false, lost=false;
struct Device{};
struct Bridge{mw::Box* box;unsigned localOwner(unsigned view){return view==pid&&scenario!=LocalWrongUI?91:0;}bool alive(){return !cancel.load();}};
using mw::validSize;
unsigned foregroundPid(){return lost||scenario==OtherWindow||((scenario==Switched||scenario==LocalFocus)&&sending)?0:pid;}
ULONGLONG GetTickCount64(){
 return chrono::duration_cast<chrono::milliseconds>(chrono::steady_clock::now().time_since_epoch()).count();
}
void Sleep(unsigned ms){this_thread::sleep_for(chrono::milliseconds(ms));}
struct RestartWatch {unsigned target()const{return 0;}bool safe()const{return false;}};
struct SessionWatch{
 SessionWatch(const Device&){}
 bool discordConflict()const{return (scenario>=PairOK&&scenario<Local)||scenario==DiscordSole||scenario==DiscordShared||scenario==LocalDiscord;}
 int calls=0;
 voice::State read(trial::Link& l,voice::Recorders* recorders = nullptr,const voice::Recorder* = nullptr){
  sending=++calls>2;
  auto st=voice::State{1,pid,true,false,1,1,0,ma::magic,48000,l.blocks.load()};
  if(scenario>=PairOK&&scenario<Local){
   st.active=2;st.locks=l.locks.load();
   if(recorders){
    *recorders={{pid,L"g"},{87,L"d"},false};
    if(scenario==PairShort&&calls==3)recorders->chat.id=L"changed";
    if(l.ring.consumed.load()>=3000){
     if(scenario==PairWrongFocus)lost=true;
     if(scenario==PairGap)this_thread::sleep_for(chrono::milliseconds(185));
     if(scenario==PairThird)st.active=3;
     if(scenario==PairReopen||scenario==ChatChanged)recorders->chat.id=L"reopened";
     if(scenario==PairLeave){st.active=1;recorders->chat={};}
     if(scenario==PairSecondFx)st.instances=2;
     if(scenario==PairMuted)st.muted=true;
    }
   }
  }
  if(scenario>=Local&&scenario!=LocalOtherOwner)st.owner=91;
  if(scenario==LocalShared||scenario==LocalDiscord||scenario==DiscordShared)st.active=2;
  if(scenario==DiscordSole)st.owner=87;
  if(scenario==Silent||(scenario==Delayed&&calls<=2))st.blocks=0;
  if(scenario==WrongOwner||scenario==Steam)st.owner=87;
  if(scenario==Muted)st.muted=true;
  if(scenario==Shared||(scenario==SecondRecorder&&calls>=6))st.active=2;
  if(scenario==MidMute&&calls>=6)st.muted=true;
  if(scenario==LostFocus&&calls>=6)st.owner=91;
  if(scenario==Inactive)st.active=0;
  if(scenario==Fault)st.fail=2;
  if(scenario==Changing&&sending)st.locks++;
  if(scenario==Stop&&sending)cancel=true;
  if(scenario==Closed&&sending)st.active=0;
  return st;
 }
};
'''
transfer=Path("transfer.hpp").read_text()
code+="using mw::Box;\n"+transfer[transfer.index("template<class Valid"):].rstrip()[:-1]
code+=s[s.index("unsigned send("):s.index("void run(")]
code+=r'''
int main(){
 for(scenario=0;scenario<Total;scenario++){
  cancel=false;sending=false;lost=false;
  trial::Link l{};
  l.locks=1;l.instances=1;l.ring.signature=ma::magic;l.ring.rate=48000;
  voice::DiscordTracker route;
  const bool pair=scenario>=PairOK&&scenario<Local;
  if(pair||scenario==LocalDiscord){
   const bool prove=pair&&scenario!=PairEarly&&scenario!=PairNoSolo;
   auto stamp=GetTickCount64()-(prove?2*(45+64*60):0);
   voice::State sample{1,pid,true,false,1,1,0,ma::magic,48000,0};
   voice::Recorders owners{{pid,L"g"},{},false};
   for(int i=0;i<=40;++i){
    if(scenario==ChatFirst||scenario==ChatChanged){
     if(i<20){
      route.withoutEffect(stamp-4000+100*i,voice::State{1,87,true},{{},{87,L"d"},false});
      continue;
     }
    }
    if(i>=(scenario==PairNoSolo?0:scenario==PairEarly?38:20)){sample.active=2;owners.chat={87,L"d"};}
    sample.blocks+=10;
    route.observe(stamp-4000+100*i,sample,owners);
   }
   // Neither join order authorizes a send. Exercise the positive and
   // interrupted sends only after the two real proof transitions.
   assert(!route.ready(pid));
   if(prove){
    voice::RestartProof proof;
    auto now=stamp;
    assert(proof.begin(route,now,sample,owners,false));
    for(unsigned i=0;i<2;i++){
     unsigned gen=sample.locks;
     assert(proof.transition({now+10,now+42,now+25,now+33,now+45,4,gen,gen+1,gen+2,4}));
     now+=45;sample.locks+=2;
     for(int j=0;j<64;j++){
      now+=60;sample.blocks+=6;
      route.observe(now,sample,owners);
      assert(proof.observe(now,sample,owners,false));
     }
    }
    assert(proof.confirm(route));
    l.locks=sample.locks;
   }
   l.blocks=sample.blocks;
  }
  mw::Box b{};
  if(pair||scenario==LocalDiscord)b.discord.store(1);
  if(scenario==PairBusy)l.ring.epoch.store(1);
  atomic_bool live{true};
  int count=0;
  thread mixer([&]{
   ma::Mixer engine;
   float output[960]{};
   while(live.load()){
    bool added=false;
    engine.process(&l.ring,nullptr,output,480,2,true,added);
    l.blocks.fetch_add(1);
    if(added)for(unsigned i=0;i<480;i++){
     if(output[i*2]>0)++count;
     assert(output[i*2]==output[i*2+1]);
    }
    if(scenario==PairRevoke&&count>3000)b.discord.store(0);
    if(scenario==PairDelay&&added&&count==144000)this_thread::sleep_for(chrono::milliseconds(50));
    this_thread::sleep_for(chrono::milliseconds(pair?10:5));
   }
  });
  b.bytes.store(phrase.size()*2);
  memcpy(b.data,phrase.data(),b.bytes.load());b.sequence.store(1);
  Bridge br{&b};
  if(scenario>=Local)b.probe.store(scenario==LocalStale?2:1);
  auto rc=send(br,Device{},l,1,pid,b.probe.load(),b.discord.load()?&route:nullptr);
  if(scenario==PairNoSolo)assert(rc==12);
  if(scenario==PairEarly)assert(rc==12);
  if(scenario==PairDelay)assert(!l.ring.acknowledged.load());
  bool accepted=rc==0;
  if(scenario==DiscordSole||scenario==DiscordShared||scenario==LocalDiscord)assert(rc==11&&!b.started.load());
  if(scenario==LocalShared||scenario==Shared)assert(rc==3);
  if(scenario==WrongOwner)assert(rc==4);
  live=false;mixer.join();
  if(scenario==OK||scenario==Delayed||scenario==PairOK||scenario==PairDelay||scenario==ChatFirst||scenario==Local)assert(count==144000&&accepted&&b.started.load()==1);
  else if((scenario>=SecondRecorder&&scenario<=LostFocus)||(scenario>=PairThird&&scenario<=PairSecondFx)||scenario==PairMuted||scenario==PairGap||scenario==PairWrongFocus||scenario==ChatChanged)assert(!accepted&&count>0&&count<144000&&b.started.load()==1);
  else assert(!accepted&&count==0);
  if(scenario==Silent||scenario==Muted||scenario==WrongOwner||scenario==Inactive||scenario==NoGame||scenario==OtherWindow||scenario==Shared)assert(!b.started.load());
  assert(l.ring.epoch.load()==(scenario==PairBusy?1u:0u));
 }
 printf("PASS send: %d simulated sessions, real PCM publisher and mixer, 144000 frames per accepted session including delayed first callback. Other cases blocked or stopped.\n",Total);
}
'''
with TemporaryDirectory() as tmp:
    cpp=Path(tmp)/'flow.cpp'
    cpp.write_text(code)
    binary=Path(tmp)/'flow'
    subprocess.run(['g++','-O2','-pthread','-std=c++17','-I.','-Wall','-Wextra','-Werror',str(cpp),'-o',str(binary)],check=True)
    subprocess.run([str(binary)],check=True)
