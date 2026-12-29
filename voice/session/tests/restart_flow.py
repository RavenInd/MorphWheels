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
#include "link.hpp"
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
  data.instances=fault==SkipZero?1:fault==Extra?2:0;
  if(fault==Busy)data.ring.epoch=1;
 }
 if(t>=down+30){
  data.instances=1;data.locks=before+2;data.ring.signature=ma::magic;
  data.ring.rate=fault==WrongRate?44100:48000;
 }
 return 0;
}
struct Monitor{
 Subscription game,chat;
 voice::RestartProof proof;
 trial::Link* link=nullptr;
 GUID endpoint{};
 void attach(int,const voice::Recorders&,trial::Link& l){link=&l;game.sink->game=true;}
''' + src[src.index(' bool unchanged()'):src.rindex('}')] + r'''
using namespace restart;
void Sleep(int){}
void replay(Fault test){
 t=1000;down=0;k=0;fault=test;
 auto& l=restart::data;
 l.version=trial::abi;l.locks=5;l.instances=1;l.blocks=100;l.ring.epoch=0;
 l.ring.signature=ma::magic;l.ring.rate=48000;
 voice::DiscordTracker tr;
 voice::Recorders r{{11,L"game"},{25,L"chat"}};
 SessionWatch sessions;
 RestartWatch watch;
 auto poll=[&](){
  t+=60;l.blocks.fetch_add(6);
  voice::State s{2,11,false,false,1,l.locks.load(),0,ma::magic,48000,l.blocks.load()};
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
   if(test==Swapped)r.chat.id=L"other";
   if(test==Reset)l.locks.fetch_add(2);
   if(test==Swapped||test==Reset){assert(!poll()&&!tr.ready(11));return;}
   for(int i=0;i<(test==Early?3:30);i++)assert(poll()&&!tr.ready(11));
  }
 }
 for(int i=0;i<58;i++)assert(poll()&&!tr.ready(11));
 assert(poll()&&tr.ready(11)&&watch.safe());
 down=t+=10;assert(!watch.safe());
 bool urgent=false;assert(!watch.advance(urgent)&&!watch.safe());
}
int main(){
 for(int i=None;i<=Early;i++)replay(Fault(i));
}
'''
code = code.replace('class RestartWatch {','void Sleep(int); using restart::WaitForSingleObject;\nclass RestartWatch {')
with TemporaryDirectory() as tmp:
    source = Path(tmp) / 'restart_flow.cpp'
    source.write_text(code)
    binary = source.with_suffix('')
    subprocess.run(['g++','-O2','-std=c++17','-I.','-Wall','-Wextra','-Werror',str(source),'-o',str(binary)],check=True)
    subprocess.run([str(binary)],check=True,timeout=10)
    print('PASS restart watch: two timed stops, third stop revocation and 12 denied traces')
