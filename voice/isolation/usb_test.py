"""Exercise the real USB workflow against scripted endpoint state and fake WASAPI."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

here = Path(__file__).resolve().parent
src = (here / "usb.hpp").read_text()
pre = r'''
#include "stats.hpp"
#include <cassert>
#include <string>
#include <atomic>
#include <memory>
#include <iostream>
using namespace std;
using namespace iso;
enum Case { Good,Missing,StillOnline,WrongId,Interrupted,NoQueue,StaleAudio,FailedRepeat,
            BadControl,OtherOwner,Silent,Cancel,Expired,Busy,Delayed,Late,FlaggedSilence,
            Muted,Lost,NoPackets,Suspect,NoBlocks,CancelledWhileSilent,BlockedAfter,
            LeakAfter,OneClick,LateFirstPacket,Last };
Case mode;
long long tick;
bool prompted;
int calls;
Ticks now(){return tick*ms;}
void Sleep(int dt){tick+=dt;}
wstring number(int n){return to_wstring(n);}
wstring interval(Ticks n){return to_wstring(n);}
struct Problem{wstring message;};
void expect(bool yes,wstring text){if(!yes)throw Problem{text};}
struct Device{wstring id=L"original";};
const wchar_t* name(Test){return L"step";}
auto _wcsicmp=[](auto x,auto y){return wcscmp(x,y);};
const wchar_t* summary(Verdict v){return v==Verdict::Clear?L"ОК":L"НЕПОЛНО";}
int listenStart,listenStop,waits,opens;
struct Trial {
 Device d;
 wstring log;
 atomic_bool cancelled{false};
 void active(){
  expect(!(mode==Cancel&&prompted),L"cancelled");
  expect(!(mode==CancelledWhileSilent&&listenStart&&tick-listenStart>=1800),L"cancelled");
 }
 Verdict run(Plan p){
  ++calls;
  if(calls==1){assert(p.kind==Test::Primary);if(mode==BadControl)return Verdict::Uncertain;}
  if(calls==2)assert(p.kind==Test::Recovery);
  if(calls==3)assert(p.kind==Test::Observer);
  if(calls==4){
   assert(p.kind==Test::Overlap);
   if(mode==BlockedAfter)return Verdict::Blocked;
   if(mode==LeakAfter)return Verdict::Leak;
   if(mode==Silent||mode==FlaggedSilence)return Verdict::Uncertain;
  }
  if(mode==FailedRepeat&&calls>1)return Verdict::Uncertain;
  return Verdict::Clear;
 }
};
bool present(const Device& d){
 assert(d.id==L"original");
 if(mode==StillOnline||tick<350)return true;
 if(tick==550)return true; // a single transient online observation
 return mode!=Missing&&tick>=1600;
}
Device resolve(wstring&){return Device{mode==WrongId?L"different":L"original"};}
struct Ptr{void* Get(){return nullptr;}};
Ptr enumerator(){return {};}
using BOOL=int;
constexpr BOOL FALSE=0;
struct Volume{
 int GetMute(BOOL* b){*b=mode==Muted;return 0;}
 int GetMasterVolumeLevelScalar(float* v){*v=.8f;return 0;}
};
struct SessionWatch{Ptr input;Volume level;Volume* volume=&level;explicit SessionWatch(const Device&){}};
void guard(void*,bool){}
struct Client{int GetService(int){return 0;}};
struct Stream{
 Client value;Client* client=&value;
 Stream(void*,const Device&,wstring&){}
 void start(){}
};
#define IID_PPV_ARGS(x) 0
using HRESULT=int;using UINT32=unsigned;using DWORD=unsigned;using BYTE=unsigned char;
const int S_OK=0,AUDCLNT_S_BUFFER_EMPTY=1;
bool FAILED(int h){return h<0;}
bool SUCCEEDED(int h){return !FAILED(h);}
void check(int h,const wchar_t* msg){expect(h>=0,msg);}
struct IAudioCaptureClient{
 int GetNextPacketSize(unsigned* n){*n=0;return mode==Interrupted&&prompted?-1:0;}
 int GetBuffer(BYTE**,UINT32*,DWORD*,void*,void*){return 0;}
 int ReleaseBuffer(unsigned){return 0;}
};
template<typename T>struct ComPtr{T value;T* operator->(){return &value;}};
namespace route{wstring code(int){return L"hr";}}
unsigned GetCurrentProcessId(){return 42;}
unsigned foregroundPid(){return 42;}
namespace trial{struct Link{atomic_uint instances{1},fail{0},blocks{0},locks{1};ma::Shared ring{};};}
wstring endpoint(const Device& d){return d.id;}
namespace mw{
struct Box{atomic_uint started{0};};
struct StreamLink{
 trial::Link link;
 explicit StreamLink(wstring id){assert(id==L"original");if(mode==Busy)link.ring.epoch=1;}
 trial::Link* current(){if(mode!=NoBlocks)++link.blocks;return mode==NoQueue?nullptr:&link;}
};
template<class F,class G> unsigned guardedTransfer(Box& b,const Device&,trial::Link&,int,
 const sig::PCM& clip,unsigned pid,F live,G focus){
 assert(pid==focus()&&clip.size()==480000);assert(live());b.started=1;
 if(!live())return 9;
 return mode==Expired?0:8;
}
}
struct Receiver{
 struct Channel{
  bool ready=true,opened=true,stop=false;
  atomic_uint livePackets{0},soundPackets{0};
 } storage;
 Channel* c=&storage;unsigned pid=7;
 Receiver(wstring id,bool child,bool comm,bool pulses,bool longListen){
  assert(child&&!comm&&!pulses&&longListen&&id==L"original");++opens;
 }
 void start(){listenStart=int(tick);}
 void waitFor(bool ok){assert(ok);}
 void verify(){
  const auto elapsed=int(tick)-listenStart;
  const int packets=mode==NoPackets?0:max(0,elapsed/10-1);
  c->livePackets=packets;
  const int delay=mode==Delayed?120:mode==Late?1480:0;
  if(mode==Silent||mode==FlaggedSilence||mode==CancelledWhileSilent)c->soundPackets=0;
  else if(mode==OneClick)c->soundPackets=1;
  else c->soundPackets=max(0,packets-delay);
 }
 Stats result(){
  assert(c->stop);verify();listenStop=int(tick);
  Stats s;
  s.rate=48000;s.channels=2;s.start=s.first=ms*listenStart;s.last=now()-10*ms;
  s.packets=c->livePackets;s.frames=s.packets*480;s.activePackets=c->soundPackets;
  if(mode==LateFirstPacket){
   s.first+=200*ms;s.packets-=20;s.frames=s.packets*480;s.activePackets=s.packets;
  }
  if(mode==FlaggedSilence)s.silent=s.packets;
  if(mode==Lost)s.lost=1;
  if(mode==Suspect)s.hits.brief=940;
  if(mode==StaleAudio)s.hits.brief=998;
  for(unsigned i=0;i<s.frames;i++)s.sample(i,i/480+s.activePackets>=s.packets?.001:0);
  return s;
 }
};
bool owners(void*,int,unsigned){return mode!=OtherOwner;}
wstring row(const wchar_t*,const Stats&){return L"line";}
'''
body = src[src.index("enum class UsbStage"):src.index("// Check the same")]
body += src[src.index("inline void waitState"):].rstrip()[:-1]
post = r'''
int main(){
 for(int i=0;i<Last;++i){
  mode=Case(i);calls=0;tick=0;prompted=false;
  listenStart=listenStop=waits=opens=0;UsbReport report;
  Trial t;Verdict result=Verdict::Uncertain;
  try{
   result=usb(t,[](UsbStage s,unsigned left=0){
    if(s==UsbStage::Unplug)prompted=true;
    if(s==UsbStage::Waiting){assert(left>0&&left<15);++waits;}
   },report);
  }catch(const Problem&){}
  if(mode==Good||mode==Interrupted)assert(result==Verdict::Clear&&calls==4&&tick>=2300);
  else if(mode==Delayed||mode==Late){
   assert(result==Verdict::Clear&&calls==4&&opens==1);
   assert(listenStop-listenStart>=(mode==Late?14800:1200)&&listenStop-listenStart<=15000);
   assert(t.log.find(L"первые 600 мс 0")!=wstring::npos);
   assert(report.signal&&report.safeToProbe&&waits>0);
  }
  else if(mode==Silent||mode==FlaggedSilence||mode==OneClick){
   assert(result==Verdict::Uncertain&&calls==4&&opens==1&&waits==14);
   assert(listenStop-listenStart==15000&&!report.signal&&report.safeToProbe);
   assert(report.heading(result).find(L"метка прошла")!=wstring::npos);
   assert(report.a==L"ОК"&&report.b==L"ОК");
  }
  else if(mode==LateFirstPacket)assert(result==Verdict::Uncertain&&calls==4&&report.signal&&report.safeToProbe);
  else if(mode==BlockedAfter)assert(result==Verdict::Blocked&&calls==4);
  else if(mode==LeakAfter)assert(result==Verdict::Leak&&calls==4);
  else if(mode==Lost||mode==Suspect||mode==NoPackets||mode==Muted||mode==OtherOwner||mode==CancelledWhileSilent)
   assert(result==Verdict::Uncertain&&calls==1&&!report.safeToProbe);
  else if(mode==StaleAudio)assert(result==Verdict::Leak&&calls==1);
  else assert(result==Verdict::Uncertain);
 }
 Stats sample;
 sample.rate=48000;sample.first=sample.start=ms;sample.last=ms*591;
 sample.frames=28320;sample.packets=59;
 assert(sample.continuous()&&!sample.valid()&&!sample.drySignal());
 cout<<"PASS A3.2 regression: 59 packets and 28320 zero frames, delayed signal, silent marker controls"<<endl;
 cout<<"PASS "<<int(Last)<<" USB simulations, including stale audio, timeouts, wrong endpoint and cancellation"<<endl;
}
'''
with TemporaryDirectory() as tmp:
    path = Path(tmp) / "usb.cpp"
    path.write_text(pre + body + post)
    exe = Path(tmp) / "check"
    subprocess.run(["g++", "-std=c++17", "-O2", "-Wall", "-Wextra", "-Werror", "-I", str(here),
                    str(path), "-o", str(exe)], check=True)
    subprocess.run([str(exe)], check=True)
