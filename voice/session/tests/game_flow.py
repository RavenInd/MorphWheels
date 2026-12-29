"""Run send from the application with fake session state and the real PCM producer/mixer."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
s=Path("session.cpp").read_text()
code=r'''
#include "game_logic.hpp"
#include "box.hpp"
#include <cstring>
#include "morphaudio/producer.hpp"
#include <cwctype>
#include <cassert>
#include <string>
#include <cstdio>
using GUID=unsigned;
#include "link.hpp"
using namespace std;
using DWORD=unsigned;
using ULONGLONG=unsigned long long;
sig::PCM phrase(144000,1800);
atomic_bool cancel{false};
unsigned pid=12;
enum Case{OK,WrongOwner,NoGame,OtherWindow,Muted,Shared,Closed,Changing,Fault,Switched,Stop,Steam,Inactive,Delayed,Silent,SecondRecorder,MidMute,LostFocus,DiscordShared,DiscordSole,Local,LocalWrongUI,LocalOtherOwner,LocalStale,LocalShared,LocalFocus,LocalDiscord,Total};
int scenario;
bool namedProcess(unsigned id,const wchar_t* name){
 return (scenario<Local&&id==pid&&scenario!=NoGame&&wstring(name)==L"dota2.exe")||(scenario==Steam&&id==87&&wstring(name)==L"steam.exe");
}
bool sending=false;
struct Device{};
struct Bridge{mw::Box* box;unsigned localOwner(unsigned view){return view==pid&&scenario!=LocalWrongUI?91:0;}bool alive(){return !cancel.load();}};
using mw::validSize;
unsigned foregroundPid(){return scenario==OtherWindow||((scenario==Switched||scenario==LocalFocus)&&sending)?0:pid;}
ULONGLONG GetTickCount64(){
 return chrono::duration_cast<chrono::milliseconds>(chrono::steady_clock::now().time_since_epoch()).count();
}
void Sleep(unsigned ms){this_thread::sleep_for(chrono::milliseconds(ms));}
struct SessionWatch{
 SessionWatch(const Device&){}
 bool discordConflict()const{return scenario==DiscordSole||scenario==DiscordShared||scenario==LocalDiscord;}
 int calls=0;
 voice::State read(trial::Link& l){
  sending=++calls>2;
  auto st=voice::State{1,pid,true,false,1,1,0,ma::magic,48000,l.blocks.load()};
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
  cancel=false;sending=false;
  trial::Link l{};
  l.locks=1;l.instances=1;l.ring.signature=ma::magic;l.ring.rate=48000;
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
    this_thread::sleep_for(chrono::milliseconds(5));
   }
  });
  mw::Box b{};
  b.bytes.store(phrase.size()*2);
  memcpy(b.data,phrase.data(),b.bytes.load());b.sequence.store(1);
  Bridge br{&b};
  if(scenario>=Local)b.probe.store(scenario==LocalStale?2:1);
  auto rc=send(br,Device{},l,1,pid,b.probe.load());
  bool accepted=rc==0;
  if(scenario==DiscordSole||scenario==DiscordShared||scenario==LocalDiscord)assert(rc==11&&!b.started.load());
  if(scenario==LocalShared||scenario==Shared)assert(rc==3);
  if(scenario==WrongOwner)assert(rc==4);
  live=false;mixer.join();
  if(scenario==OK||scenario==Delayed||scenario==Local)assert(count==144000&&accepted&&b.started.load()==1);
  else if(scenario>=SecondRecorder&&scenario<=LostFocus)assert(!accepted&&count>0&&count<144000&&b.started.load()==1);
  else assert(!accepted&&count==0);
  if(scenario==Silent||scenario==Muted||scenario==WrongOwner||scenario==Inactive||scenario==NoGame||scenario==OtherWindow||scenario==Shared)assert(!b.started.load());
  assert(!l.ring.epoch.load());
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
