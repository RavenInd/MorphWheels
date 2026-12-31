"""Replay a WASAPI timeline against the helper's actual event, timer and polling gates."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

src = Path("restart_windows.hpp").read_text()
code = r'''
#include "restart.hpp"
#include <cassert>
#include <memory>
#include <cwctype>
using GUID=unsigned;
#include "restart_sampler.hpp"
namespace mw {
using namespace std;
using P=voice::DiscordPhase;
constexpr int TIMER_MODIFY_STATE=1,SYNCHRONIZE=2,WAIT_OBJECT_0=0,FALSE=0;
struct Handle{int h=0;};
struct LARGE_INTEGER{int QuadPart;};
struct SessionWatch{struct Input{int Get(){return 0;}}input;};
enum State{AudioSessionStateActive,AudioSessionStateInactive};
enum Fault{None,Gap,LostChat,ChatNotActive,SkipZero,Busy,Extra,Missing,NoAck,Swapped,Reset,WrongRate,Early,Delayed,Hole,AlreadyDown,Short,NoTimer};
namespace restart { unsigned GetTickCount64(); void Sleep(int); }
using restart::GetTickCount64;
using restart::Sleep;
namespace restart {
trial::Link data;
atomic<uint64_t> t{1000},down{0};
atomic<unsigned> emitted{0};
// Only the sampling thread updates the synthetic graph, and only
// inside burst(). Its idle ticks must not advance the artificial clock.
bool sampling=false;
unsigned before=0,k=0;
Fault fault=None;
bool many=false;
uint64_t ms(){return t;}
struct Sink{
 Handle wake;
 bool game=false;
 unsigned count()const{
  if(!game)return fault==LostChat&&down&&t>=down+17;
  return emitted.load();
 }
 uint64_t read(unsigned index)const{
  if(index==k)sampling=true;
  if(index==k && fault==Delayed && t<down+4)return 0;
  if(index==k && fault==Hole)return 0;
  if(index==k)return (down<<3)|1;
  return index==k+1&&count()==k+2?((down+32)<<3)|2:0;
 }

};
struct Subscription{
 Sink storage;
 Sink* sink=&storage;
 bool is(State st)const{
  if(!sink->game)return st==AudioSessionStateActive&&fault!=ChatNotActive;
  return st==(t<down+32?AudioSessionStateInactive:AudioSessionStateActive);
 }
};
unsigned GetTickCount64(){return unsigned(restart::t.load());}
void Sleep(int){}
constexpr int COINIT_MULTITHREADED=0;
bool FAILED(int result){return result<0;}
int CoInitializeEx(void*,int){return 0;}
void CoUninitialize(){}
void SetEvent(int){}
int CreateWaitableTimerExW(void*,void*,unsigned,unsigned){return fault==NoTimer?0:1;}
bool SetWaitableTimer(int,LARGE_INTEGER*,int,void*,void*,int){return true;}
int WaitForSingleObject(int timer,int){
 if(!timer || !sampling){this_thread::yield();return 0;}
 t+=fault==Gap?11:2;
 if(t>=down+(fault==Short?28:20)){
  data.ring.signature=0;data.locks=before+1;
  data.instances=(many?1:0)+(fault==SkipZero?1:fault==Extra?2:0);
  if(many){data.streams[1].tag=0;++data.blocks;}
  if(fault==Busy)data.ring.epoch=1;
 }
 if(t>=down+30){
  data.instances=many?2:1;data.locks=before+2;data.ring.signature=ma::magic;
  if(many){
   data.streams[1].tag=before+2;data.streams[1].blocks=0;
   if(fault==WrongRate)data.streams[1].queue.rate=44100;
  }
  data.ring.rate=fault==WrongRate?44100:48000;
 }
 if(t>=down+32&&fault!=NoAck){emitted.store(k+2);sampling=false;}
 return 0;
}
struct Monitor{
 Subscription game,peers[voice::maxCaptures-1];
 unsigned peerCount=1;
 trial::StreamEdges streams;
 voice::RestartProof proof;
 trial::Link* link=nullptr;
 GUID endpoint{};
 void attach(int,const voice::Recorders& r,trial::Link& l){
  link=&l;game.sink->game=true;peerCount=r.peers();
  assert(streams.begin(l,l.instances.load(),l.locks.load()));
 }
''' + src[src.index(' bool activePeers()'):src.rindex('}')] + r'''
}
using namespace mw;
using namespace mw::restart;
void replay(Fault test,int latency=0){
 emitted=0;sampling=false;
 t=1000;down=0;k=0;fault=test;
 auto& l=mw::restart::data;
 l.version=trial::abi;l.locks=5;l.instances=many?2:1;l.blocks=100;l.ring.epoch=0;
 l.ring.signature=ma::magic;l.ring.rate=48000;
 voice::DiscordTracker tr;
 voice::Recorders r{{11,L"game"},{25,L"chat"}};
 if(many){
  assert(r.add(false,{65,L"third"}));
  for(int i=0;i<2;i++){
   auto& stream=l.streams[i];
   stream.tag=i?5:1;stream.blocks=0;stream.queue.rate=48000;stream.queue.signature=ma::magic;
  }
 }
 SessionWatch sessions;
 static Box box{};
 box.arm=0;box.armed=0;
 RestartWatch watch(box);
 auto poll=[&](){
  t+=60;l.blocks.fetch_add(6);
  voice::State s{2,11,false,false,1,l.locks.load(),0,ma::magic,48000,l.blocks.load()};
  if(many){
   s.active=3;s.instances=2;s.perStream=true;
   l.streams[1].blocks.fetch_add(6);
  }
  tr.observe(t,s,r);
  return watch.observe(sessions,l,tr,s,r,false);
 };
 for(int i=0;i<11;i++){assert(poll());assert(watch.phase(tr.status())!=P::RestartWatch);}
 assert(poll()); // 660 ms and 66 blocks
 assert(watch.phase(tr.status())==P::RestartWatch&&!watch.safe());
 box.arm=9;
 bool urgent=false;
 for(unsigned i=0;box.armed!=9;i++){
  assert(i<10000000);
  if(!watch.advance(urgent)){assert(test==NoTimer);return;}
  this_thread::yield();
 }
 assert(watch.advance(urgent)&&!urgent);
 for(int edge=0;edge<2;edge++){
  before=l.locks.load();down=t+=10;
  if(test==Missing)t+=22;
  if(edge)t+=latency;
  if(test==AlreadyDown){t+=12;l.instances=0;l.locks=before+1;}
  emitted.store(k+1);
  assert(watch.pending());
  if(test==None&&latency==14){
   // Stall the main helper through the entire transition. The sampler
   // must see the zero and the return without assistance from advance().
   for(unsigned n=0;emitted.load()!=k+2;n++){assert(n<10000000);this_thread::yield();}
   assert(!tr.ready(11));
  }
  urgent=false;
  bool ok=true;
  for(unsigned i=0;ok&&!urgent;i++){
   assert(i<10000000);
   ok=watch.advance(urgent);this_thread::yield();
  }
  const auto reason=box.observations[edge].load()&255;
  if(test==Gap)assert(reason==unsigned(Reason::Gap));
  if(test==Hole)assert(reason==unsigned(Reason::Publication));
  if(test==Short)assert(reason==unsigned(Reason::TooShort));
  if(test==AlreadyDown||test==Missing||(edge&&latency>16))assert(reason==unsigned(Reason::Late));
  if((test!=None&&test!=Delayed&&test!=Swapped&&test!=Reset&&test!=Early)||(edge&&(test==Early||latency>16))){
   assert(!ok&&!tr.ready(11));return;
  }
  assert(ok&&reason==unsigned(Reason::Accepted));
  if(edge&&latency)assert(((box.observations[edge].load()>>8)&255)==unsigned(latency));
  k+=2;down=0;
  assert(poll());
  assert(watch.phase(tr.status())==(edge?P::RestartVerify:P::RestartReturn));
  if(!edge){
   if(test==Swapped)(many?r.extra[0]:r.chat).id=L"other";
   if(test==Reset)l.locks.fetch_add(2);
   if(test==Swapped||test==Reset){assert(!poll()&&!tr.ready(11));return;}
   // Cover the faster Dota pair (~1.75 s), mixer fallback (~5 s) and an early return.
   const int polls=test==Early?3:(latency?82:27);
   for(int i=0;i<polls;i++)assert(poll()&&!tr.ready(11));
  }
 }
 // After the first observation require 180 more fresh blocks.
 for(int i=0;i<29;i++)assert(poll()&&!tr.ready(11));
 assert(poll()&&tr.ready(11)&&watch.safe());
 if(!latency&&test==None){
  assert(t-1000<4700);
  printf("Replay: %u SFX, shared to verified %llu ms (simulated clock, no process startup)\n",many?2:1,(unsigned long long)(t-1000));
 }
 assert(watch.target()==(many?9u:0u));
 box.arm=0;
 assert(watch.advance(urgent)&&box.observations[1].load());
 down=t+=10;emitted=5;assert(!watch.safe());
 urgent=false;assert(!watch.advance(urgent)&&!watch.safe());
}
int main(){
 for(bool multi:{false,true}){many=multi;for(int i=None;i<=NoTimer;i++)replay(Fault(i));
  for(int lag=0;lag<=22;++lag)replay(None,lag);
 }
}
'''
with TemporaryDirectory() as tmp:
    source = Path(tmp) / 'restart_flow.cpp'
    source.write_text(code)
    binary = source.with_suffix('')
    subprocess.run(['g++','-pthread','-O2','-std=c++17','-I.','-Wall','-Wextra','-Werror',str(source),'-o',str(binary)],check=True)
    subprocess.run([str(binary)],check=True,timeout=10)
    print('PASS restart watch: single and multi-SFX, two timed stops, 0-22 ms delays, late publication, peer revocation, timer failure and missing evidence')
