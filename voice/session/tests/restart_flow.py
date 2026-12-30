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
#include "topology.hpp"
using namespace std;
using P=voice::DiscordPhase;
constexpr int TIMER_MODIFY_STATE=1,SYNCHRONIZE=2,WAIT_OBJECT_0=0,FALSE=0;
struct Handle{int h=0;};
struct LARGE_INTEGER{int QuadPart;};
struct SessionWatch{struct Input{int Get(){return 0;}}input;};
enum State{AudioSessionStateActive,AudioSessionStateInactive};
enum Fault{None,Gap,LostChat,ChatNotActive,SkipZero,Busy,Extra,Missing,NoAck,Swapped,Reset,WrongRate,Early};
namespace restart {
trial::Link data;
uint64_t t=1000,down=0;
unsigned before=0,k=0;
Fault fault=None;
bool many=false;
uint64_t ms(){return t;}
struct Sink{
 Handle wake;
 bool game=false;
 unsigned count()const{
  if(!game)return fault==LostChat&&down&&t>=down+17;
  return k+(down?1+(t>=down+32&&fault!=NoAck):0);
 }
 uint64_t at(unsigned index,unsigned kind)const{
  if(index==k&&kind==1)return down;
  return index==k+1&&kind==2&&count()==k+2?down+32:0;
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
int CreateWaitableTimerExW(void*,void*,unsigned,unsigned){return 1;}
bool SetWaitableTimer(int,LARGE_INTEGER*,int,void*,void*,int){return true;}
int WaitForSingleObject(int,int){
 t+=fault==Gap?11:2;
 if(t>=down+20){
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
using namespace restart;
void Sleep(int){}
void replay(Fault test){
 t=1000;down=0;k=0;fault=test;
 auto& l=restart::data;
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
 RestartWatch watch;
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
 for(int i=0;i<32;i++)assert(poll());
 assert(watch.phase(tr.status())==P::RestartWatch&&!watch.safe());
 for(int edge=0;edge<2;edge++){
  before=l.locks.load();down=t+=10;
  if(test==Missing)t+=22;
  assert(watch.pending());
  bool urgent=false;
  const bool ok=watch.advance(urgent);
  assert(urgent);
  if((test!=None&&test!=Swapped&&test!=Reset&&test!=Early)||(edge&&test==Early)){
   assert(!ok&&!tr.ready(11));return;
  }
  assert(ok);k+=2;down=0;
  assert(poll());
  assert(watch.phase(tr.status())==(edge?P::RestartVerify:P::RestartReturn));
  if(!edge){
   if(test==Swapped)(many?r.extra[0]:r.chat).id=L"other";
   if(test==Reset)l.locks.fetch_add(2);
   if(test==Swapped||test==Reset){assert(!poll()&&!tr.ready(11));return;}
   for(int i=0;i<(test==Early?3:30);i++)assert(poll()&&!tr.ready(11));
  }
 }
 for(int i=0;i<58;i++)assert(poll()&&!tr.ready(11));
 assert(poll()&&tr.ready(11)&&watch.safe());
 assert(watch.target()==(many?9u:0u));
 down=t+=10;assert(!watch.safe());
 bool urgent=false;assert(!watch.advance(urgent)&&!watch.safe());
}
int main(){
 for(bool multi:{false,true}){many=multi;for(int i=None;i<=Early;i++)replay(Fault(i));}
}
'''
code = code.replace('class RestartWatch {','void Sleep(int); using restart::WaitForSingleObject;\nclass RestartWatch {')
with TemporaryDirectory() as tmp:
    source = Path(tmp) / 'restart_flow.cpp'
    source.write_text(code)
    binary = source.with_suffix('')
    subprocess.run(['g++','-O2','-std=c++17','-I.','-Wall','-Wextra','-Werror',str(source),'-o',str(binary)],check=True)
    subprocess.run([str(binary)],check=True,timeout=10)
    print('PASS restart watch: single and multi-SFX, two timed stops, third stop revocation and 24 denied traces')
