"""Exercise the real USB workflow against scripted endpoint state and fake WASAPI."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

here = Path(__file__).resolve().parent
src = (here / "usb.hpp").read_text()
pre = r'''
#include "measure.hpp"
#include <cassert>
#include <string>
#include <atomic>
#include <memory>
#include <iostream>
using namespace std;
using namespace iso;
enum Case { Good,Missing,StillOnline,WrongId,Interrupted,NoQueue,StaleAudio,FailedRepeat,
            BadControl,OtherOwner,Silent,Cancel,Expired,Busy,Last };
Case mode;
long long tick;
bool prompted;
int calls;
using Ticks=long long;
constexpr int ms=1;
Ticks now(){return tick;}
void Sleep(int dt){tick+=dt;}
wstring number(int n){return to_wstring(n);}
wstring interval(Ticks n){return to_wstring(n);}
struct Problem{wstring message;};
void expect(bool yes,wstring text){if(!yes)throw Problem{text};}
struct Device{wstring id=L"original";};
const wchar_t* name(Test){return L"step";}
auto _wcsicmp=[](auto x,auto y){return wcscmp(x,y);};
struct Trial {
 Device d;
 wstring log;
 atomic_bool cancelled{false};
 void active(){expect(!(mode==Cancel&&prompted),L"cancelled");}
 Verdict run(Plan p){
  ++calls;
  if(calls==1){assert(p.kind==Test::Primary);if(mode==BadControl)return Verdict::Uncertain;}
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
struct SessionWatch{Ptr input;explicit SessionWatch(const Device&){}};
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
namespace trial{struct Link{atomic_uint instances{1},fail{0};ma::Shared ring{};};}
wstring endpoint(const Device& d){return d.id;}
namespace mw{
struct Box{atomic_uint started{0};};
struct StreamLink{
 trial::Link link;
 explicit StreamLink(wstring id){assert(id==L"original");if(mode==Busy)link.ring.epoch=1;}
 trial::Link* current(){return mode==NoQueue?nullptr:&link;}
};
template<class F,class G> unsigned guardedTransfer(Box& b,const Device&,trial::Link&,int,
 const sig::PCM& clip,unsigned pid,F live,G focus){
 assert(pid==focus()&&clip.size()==480000);assert(live());b.started=1;
 if(!live())return 9;
 return mode==Expired?0:8;
}
}
struct Stats{Matches hits;bool valid()const{return mode!=Silent;}};
struct Receiver{
 struct Channel{bool ready=true,opened=true,stop=false;} storage;
 Channel* c=&storage;unsigned pid=7;
 Receiver(wstring id,bool child,bool comm){assert(child&&!comm&&id==L"original");}
 void start(){}
 void waitFor(bool ok){assert(ok);}
 Stats result(){assert(c->stop);Stats s;if(mode==StaleAudio)s.hits.brief=998;return s;}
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
  Trial t;Verdict result=Verdict::Uncertain;
  try{
   result=usb(t,[](UsbStage s){if(s==UsbStage::Unplug)prompted=true;});
  }catch(const Problem&){}
  if(mode==Good||mode==Interrupted)assert(result==Verdict::Clear&&calls==4&&tick>=2300);
  else if(mode==StaleAudio)assert(result==Verdict::Leak&&calls==1);
  else assert(result==Verdict::Uncertain);
 }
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
